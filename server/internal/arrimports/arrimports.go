// Package arrimports makes a film or episode that Radarr or Sonarr has just
// imported playable within a couple of minutes, instead of at the next
// scheduled library scan (up to 30 minutes later). It runs in the worker
// as the arr-imports job (cmd/worker), every CheckEvery.
//
// Why: Radarr and Sonarr saying a title is Available (package arr reads it
// from them) only means they have the file. Movie Night plays what its own
// libraries' scan has found (media-scan) and what its copy of Jellyfin's
// library lists (the library sync), and both ran only every 30 minutes, so
// a film imported a minute after a scan showed Available with no Play
// button for most of half an hour.
//
// How it notices: each run asks Radarr and Sonarr for their history since
// the newest event it has seen (/history/since: two small calls, a few
// hundred bytes when nothing happened). An event that changes which files
// a title has (fileEvents: an import, a file deleted or renamed) makes the
// libraries of that kind owe a scan and Jellyfin's library owe a sync.
// Then the owed work is done, here, in this run.
//
// Why the history and not the status map's pull (arr.Map) or a webhook:
//
//   - the status map is pulled by the API when pages are viewed, so it
//     notices nothing while nobody looks; the person who requested a film
//     and comes back an hour later should find Play, not trigger the work
//     then. It is also the whole film and show lists (megabytes), far more
//     than this needs every minute;
//   - a Radarr/Sonarr Connect webhook would be instant but needs setting up
//     in both apps by hand, and silently does nothing when it isn't. The
//     history needs nothing set up: the same URL and key requests use;
//   - every import counts, not only a title Movie Night lacks: an upgrade
//     replaces a file Movie Night already plays (the old path is gone), a
//     deleted file must leave the library, and a new episode of a show
//     already here must be found. "Not in the library yet" would miss all
//     of those.
//
// What it costs, and the bounds on it:
//
//   - the scan is incremental (only new and changed files are probed: about
//     3 s on the live install) and only the libraries of the kind imported
//     (Radarr: films, Sonarr: shows). At most one per CheckEvery;
//   - the Jellyfin library sync reads the whole library (about 40 s live),
//     so several imports share one: everything seen by a run is covered by
//     that run's one sync (a season pack of ten episodes is one sync), and a
//     triggered sync starts at most once per SyncGap, so a stream of imports
//     costs Jellyfin one sync per SyncGap, never one per file;
//   - the job is in the "library" job group with the scheduled library sync
//     (cmd/worker), so the two never run at once; a library being scanned
//     already (Scan now, the media-scan job) keeps its scan owed for the
//     next run rather than running two scans of it (libraries.ScanFor);
//     only that library is owed, not every library of its kind again.
//
// What is owed survives a restart or a leader change: the cursors and the
// owed work are one row in app_settings (stateKey), written before the work
// starts and after it ends, so work cut short is done by the next run.
// A failed scan or sync is reported (the run fails) and not owed again:
// the scheduled jobs try every 30 minutes anyway, and retrying a broken
// Jellyfin every minute would only repeat the error. A Radarr or Sonarr
// that can't be read keeps its cursor, so its imports are seen once it
// answers again.
//
// Requests for single episodes are followed here too (Work.Requests): a
// show's status is whole seasons, so an episode request is marked done by
// itself once every asked episode can be played (episodes.Done). That runs
// at the end of every run, not only one that scanned or synced: Jellyfin's
// scheduled sync, or a scan an admin started, can be what finds the file.
// It costs one indexed query while no episode request is open.
//
// Up next follows by itself: the library sync marks the shows whose
// episodes in Jellyfin changed (migration 0029) and the up-next-changes job
// works them out within upnext.ChangesEvery; Movie Night's own files are
// looked up live by Home.
package arrimports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"movienight/server/internal/clients"
	"movienight/server/internal/settings"
)

// CheckEvery is how often the history is read (the arr-imports job's
// interval). With a scan of a few seconds and a sync of about 40, a file
// imported just after a run is playable about CheckEvery + 45 s later.
const CheckEvery = time.Minute

// SyncGap is the least time between the starts of two Jellyfin library
// syncs started here. The sync reads the whole library, so a burst of
// imports (several requests finishing together) is coalesced: the first
// import syncs at the next run, the rest wait at most SyncGap and share one.
const SyncGap = 2 * time.Minute

// overlap is how far before the newest event seen each read starts. Their
// events are dated when written, and two written together (a season pack's
// episodes) can be stored in a different order than dated: reading a few
// minutes back and skipping the ids already seen catches a late one.
const overlap = 5 * time.Minute

// lookback bounds how far back a read goes, after a worker was down for a
// while or Radarr was switched off and on again: older imports have been
// covered by the scheduled 30-minute scan and sync since, and a read of
// days of history would be all of it in one unpaged answer.
const lookback = time.Hour

// stateKey is the app_settings row holding the cursors and owed work.
const stateKey = "arr_imports"

// fileEvents are the history events that change which files a title has,
// as Radarr (v3+) and Sonarr (v3, v4) spell them. Grabs, failed downloads
// and ignored ones change no file.
var fileEvents = map[string]bool{
	"downloadFolderImported": true, // both: a finished download moved into the library
	"movieFolderImported":    true, // Radarr: a file found in a film's folder (manual or disk import)
	"seriesFolderImported":   true, // Sonarr: the same for a show
	"movieFileDeleted":       true, // Radarr: a file deleted (or replaced by an upgrade)
	"episodeFileDeleted":     true, // Sonarr: the same
	"movieFileRenamed":       true, // Radarr: renamed, so its path changed
	"episodeFileRenamed":     true, // Sonarr: the same
}

// The library kinds a source's imports are scanned for (media_libraries.kind).
const (
	Movies = "movies"
	Shows  = "shows"
)

// Work is what an import sets going. Either may be nil: that part is not
// set up on this install (no media libraries, no Jellyfin).
type Work struct {
	// Scan scans every media library of these kinds and these libraries
	// (libraries.ScanFor); busy is those being scanned already, which stay
	// owed.
	Scan func(ctx context.Context, kinds []string, ids []int32) (busy []int32, err error)
	// Sync reads Jellyfin's library (jfsync.Service.Library).
	Sync func(ctx context.Context) error
	// Requests marks the episode requests now playable in full done
	// (episodes.Done.Run), after the rest of the run; n is how many.
	Requests func(ctx context.Context) (n int, err error)
}

// Watcher is the job.
type Watcher struct {
	clients  *clients.Set
	settings *settings.Service
	work     Work
	log      *slog.Logger
	now      func() time.Time
	// Gap is SyncGap (the browser tests' server sets 0: every import there
	// is synced at once, its runs being seconds apart).
	Gap time.Duration
}

// New makes the job. Its clients are read per run (tests swap them).
func New(cl *clients.Set, st *settings.Service, work Work, log *slog.Logger) *Watcher {
	return &Watcher{clients: cl, settings: st, work: work, log: log, now: time.Now, Gap: SyncGap}
}

// SetNow changes the clock SyncGap and the first cursor are read from
// (tests only: Radarr's and Sonarr's own dates stay theirs).
func (w *Watcher) SetNow(now func() time.Time) { w.now = now }

// Enabled reports whether there is anything to watch and anything to do:
// Radarr or Sonarr, and media libraries or Jellyfin.
func (w *Watcher) Enabled() bool {
	watch := w.clients.Radarr.Enabled() || w.clients.Sonarr.Enabled()
	return watch && (w.work.Scan != nil || w.work.Sync != nil)
}

// cursor is the newest event of one source seen so far: its date and the
// highest id read up to it.
type cursor struct {
	At time.Time `json:"at"`
	ID int       `json:"id"`
}

// state is the stateKey row.
type state struct {
	Radarr cursor `json:"radarr"`
	Sonarr cursor `json:"sonarr"`
	// Scan is the library kinds owed a scan, Busy the libraries owed one
	// that were being scanned when asked; Sync, Jellyfin owed a sync.
	Scan []string `json:"scan,omitempty"`
	Busy []int32  `json:"busy,omitempty"`
	Sync bool     `json:"sync,omitempty"`
	// SyncedAt is when the last sync started here (SyncGap counts from it).
	SyncedAt time.Time `json:"synced_at"`
}

// Summary is what one run did, for the log.
type Summary struct {
	Radarr, Sonarr int  // new file events read
	Scanned        bool // libraries scanned
	Synced         bool // Jellyfin's library read
	Waiting        bool // something is still owed (a busy library, or SyncGap)
	Done           int  // episode requests marked done (playable in full)
}

// Did reports whether the run saw or did anything.
func (s Summary) Did() bool { return s.Radarr+s.Sonarr > 0 || s.Scanned || s.Synced || s.Done > 0 }

func (s Summary) String() string {
	return fmt.Sprintf("%d Radarr and %d Sonarr file events; libraries scanned %t; Jellyfin synced %t; still owed %t; episode requests done %d",
		s.Radarr, s.Sonarr, s.Scanned, s.Synced, s.Waiting, s.Done)
}

// source is Radarr or Sonarr as the run reads them.
type source struct {
	name    string
	kind    string // the libraries its files go in
	enabled bool
	history func(ctx context.Context, since time.Time) ([]clients.HistoryEvent, error)
	cursor  *cursor
	seen    *int // Summary.Radarr or .Sonarr
}

// Run reads both histories, then does the work owed (see the package
// comment). Errors of each part are joined: one source or one kind of work
// failing does not stop the rest.
func (w *Watcher) Run(ctx context.Context) (Summary, error) {
	var sum Summary
	st, err := w.load(ctx)
	if err != nil {
		return sum, err
	}
	before := st
	before.Scan, before.Busy = slices.Clone(st.Scan), slices.Clone(st.Busy)
	var errs []error
	for _, src := range []source{
		{"Radarr", Movies, w.clients.Radarr.Enabled(), w.clients.Radarr.HistorySince, &st.Radarr, &sum.Radarr},
		{"Sonarr", Shows, w.clients.Sonarr.Enabled(), w.clients.Sonarr.HistorySince, &st.Sonarr, &sum.Sonarr},
	} {
		if !src.enabled {
			continue
		}
		n, err := w.read(ctx, src)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s's history could not be read: %w", src.name, err))
			continue
		}
		*src.seen = n
		if n == 0 {
			continue
		}
		if w.work.Scan != nil && !slices.Contains(st.Scan, src.kind) {
			st.Scan = append(st.Scan, src.kind)
		}
		if w.work.Sync != nil {
			st.Sync = true
		}
	}
	// Saved before the work: a run cut short (a shutdown mid-sync) leaves
	// the events read and the work still owed for the next run.
	if !same(st, before) {
		if err := w.save(ctx, st); err != nil {
			return sum, errors.Join(append(errs, err)...)
		}
	}
	if len(st.Scan)+len(st.Busy) > 0 || st.Sync {
		errs = append(errs, w.doOwed(ctx, &st, &sum)...)
		if ctx.Err() != nil {
			return sum, ctx.Err() // the owed work stays saved as it was
		}
		if err := w.save(ctx, st); err != nil {
			errs = append(errs, err)
		}
	}
	// Last, so a file the scan or sync above found counts at once.
	if w.work.Requests != nil {
		n, err := w.work.Requests(ctx)
		sum.Done = n
		if err != nil {
			errs = append(errs, fmt.Errorf("checking the episode requests: %w", err))
		}
	}
	return sum, errors.Join(errs...)
}

// doOwed runs the scans and the sync owed, updating st.
func (w *Watcher) doOwed(ctx context.Context, st *state, sum *Summary) []error {
	var errs []error
	// Scans first: they are quick, and a file in Movie Night's own library
	// plays from it whatever Jellyfin does.
	if len(st.Scan)+len(st.Busy) > 0 {
		if w.work.Scan == nil {
			st.Scan, st.Busy = nil, nil // libraries switched off since it was owed
		} else {
			busy, err := w.work.Scan(ctx, st.Scan, st.Busy)
			if ctx.Err() != nil {
				return errs
			}
			st.Scan, st.Busy, sum.Scanned = nil, busy, true
			if err != nil {
				errs = append(errs, fmt.Errorf("scanning the libraries after an import: %w", err))
			}
		}
	}
	if st.Sync && w.work.Sync == nil {
		st.Sync = false // Jellyfin switched off since it was owed
	}
	if st.Sync {
		if now := w.now(); now.Sub(st.SyncedAt) >= w.Gap {
			st.Sync, st.SyncedAt = false, now
			err := w.work.Sync(ctx)
			if ctx.Err() != nil {
				st.Sync = true
				return errs
			}
			sum.Synced = true
			if err != nil {
				errs = append(errs, fmt.Errorf("reading Jellyfin's library after an import: %w", err))
			}
		}
	}
	sum.Waiting = len(st.Busy) > 0 || st.Sync
	return errs
}

// read reads one source's history since its cursor and moves the cursor
// on; n is how many events not seen before change files.
//
// An event is new when its id is above the highest seen, or its date is
// after the newest seen. Ids alone would miss everything after Radarr's
// database is recreated (its ids start again at 1); dates alone would read
// the events at the cursor's own date twice (their "since" is at-or-after).
func (w *Watcher) read(ctx context.Context, src source) (n int, err error) {
	c := src.cursor
	if c.At.IsZero() {
		// The first run on this install (or after the row was removed):
		// from now, minus the overlap, so an import made while the worker
		// was being started is not lost. Older ones are the schedule's.
		c.At = w.now()
	}
	since := c.At.Add(-overlap)
	if floor := w.now().Add(-lookback); since.Before(floor) {
		since = floor
	}
	events, err := src.history(ctx, since)
	if err != nil {
		return 0, err
	}
	next := *c
	for _, e := range events {
		if e.ID <= c.ID && !e.Date.After(c.At) {
			continue // seen before
		}
		if fileEvents[e.EventType] {
			n++
		}
		if e.Date.After(next.At) {
			next.At = e.Date
		}
		next.ID = max(next.ID, e.ID)
	}
	*c = next
	return n, nil
}

func (w *Watcher) load(ctx context.Context) (state, error) {
	var st state
	if _, err := w.settings.App(ctx, stateKey, &st); err != nil {
		return state{}, fmt.Errorf("the import watcher's state could not be read: %w", err)
	}
	return st, nil
}

func (w *Watcher) save(ctx context.Context, st state) error {
	if err := w.settings.SetApp(ctx, stateKey, st); err != nil {
		return fmt.Errorf("the import watcher's state could not be saved: %w", err)
	}
	return nil
}

// same reports whether two states are equal (a run that saw nothing new
// writes nothing: one read per minute, no write).
func same(a, b state) bool {
	return a.Radarr.ID == b.Radarr.ID && a.Radarr.At.Equal(b.Radarr.At) &&
		a.Sonarr.ID == b.Sonarr.ID && a.Sonarr.At.Equal(b.Sonarr.At) &&
		slices.Equal(a.Scan, b.Scan) && slices.Equal(a.Busy, b.Busy) && a.Sync == b.Sync && a.SyncedAt.Equal(b.SyncedAt)
}

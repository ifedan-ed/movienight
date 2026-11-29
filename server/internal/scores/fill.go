package scores

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"movienight/server/internal/clients"
	"movienight/server/internal/settings"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
)

// The fill: the worker's scores-fill job asks MDBList for the scores of
// titles ahead of time, so a title page reads them kept instead of waiting
// on MDBList, and still has them when MDBList is down.
//
// What it asks for, in order (the phases, each one's due titles worked out
// when it is reached, so a title done in one is not asked again in the
// next): the library, what people watched or started, every other title
// Movie Night keeps, then the search catalog. A title is due when it was
// never asked, asked longer than Fresh ago, or, when MDBList had no entry
// for it, longer than UnknownAgain ago (ScoresDue in db/queries).
//
// How much it spends: MDBList's allowance is a number of requests a day per
// key, shared by everything that uses the key (title pages, the lists
// sync, the search fallback, any other app). The fill keeps to a share of
// it (SCORES_FILL_SHARE, a percentage): it stops once fewer than the rest
// are left, so the rest stays for what people do. MDBList states the
// allowance in the headers of every answer; the fill reads it there, and
// from /user when it has no count for the current day (the first run of a
// day) or an answer came without the headers. When the share is used, the
// run stops and the next one after MDBList's reset (midnight UTC) carries
// on; the count is kept in app_settings, so a restart neither forgets it
// nor spends it twice.
//
// Batches: MDBList looks up to 200 titles of one kind in one request. Its
// documentation doesn't say whether that costs one request or one per
// title, so the fill measures it: the drop in the remaining count over a
// batch, per title asked, is the cost it plans the next batch with
// (pessimistic, one request a title, until measured; requests other
// callers make meanwhile only make it more careful). A batch never asks for
// more titles than the share has room for at that cost.

// StateKey is where the fill keeps its count (app_settings).
const StateKey = "scores_fill"

// Pause is the wait between two batch requests: the fill is background work
// and has no reason to spend the day's share in a burst.
const Pause = 2 * time.Second

// Phase is one part of the fill's order.
type Phase string

const (
	Library Phase = "library"
	Viewed  Phase = "viewed"
	Known   Phase = "known"
	Catalog Phase = "catalog"
)

// Phases is the fill's order.
var Phases = []Phase{Library, Viewed, Known, Catalog}

// CatalogKeys lists the search catalog's titles as title keys, in the
// order to ask for them (catalog.Service.Keys).
type CatalogKeys func(ctx context.Context) ([]string, error)

// state is the fill's count, as MDBList last stated it, and the cost of one
// title in a batch as last measured.
type state struct {
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	Reset     time.Time `json:"reset"`
	PerTitle  float64   `json:"per_title"`
}

// Filler is the fill.
type Filler struct {
	pool    *pgxpool.Pool
	q       *store.Queries
	mdb     *clients.MDBList
	st      *settings.Service
	share   int
	catalog CatalogKeys
	log     *slog.Logger
	now     func() time.Time
	pause   time.Duration
}

// NewFiller makes the fill. share is the percentage of MDBList's daily
// allowance it may spend (1 to 100); catalog is nil when there is no search
// catalog (CATALOG_ENABLED false): the fill then stops after Known.
func NewFiller(pool *pgxpool.Pool, mdb *clients.MDBList, st *settings.Service, share int, catalog CatalogKeys, log *slog.Logger) *Filler {
	return &Filler{pool: pool, q: store.New(pool), mdb: mdb, st: st, share: share, catalog: catalog, log: log,
		now: time.Now, pause: Pause}
}

// Summary is what one run did.
type Summary struct {
	// Requests made and titles asked for; of those, Saved had an entry at
	// MDBList and Unknown had none.
	Requests, Asked, Saved, Unknown int
	// Phase is the last phase worked on.
	Phase Phase
	// Stopped says why the run ended: "done" (every title fresh), "share"
	// (the day's share is used), "refused" (MDBList refused).
	Stopped string
	// Left is the requests MDBList had left at the end, and Reset when its
	// count starts again.
	Left  int
	Reset time.Time
}

func (s Summary) String() string {
	return fmt.Sprintf("%d requests, %d titles asked (%d with scores, %d unknown to MDBList); reached %s; stopped: %s; %d requests left until %s",
		s.Requests, s.Asked, s.Saved, s.Unknown, s.Phase, s.Stopped, s.Left, s.Reset.Format(time.RFC3339))
}

// reserve is the part of the allowance the fill leaves to others.
func (f *Filler) reserve(limit int) int {
	return int(math.Ceil(float64(limit) * float64(100-f.share) / 100))
}

// Run works through the phases until every title is fresh, the share is
// used, or MDBList refuses (none an error: the next run carries on). An
// error is MDBList failing, or Postgres; what was saved before it stays.
func (f *Filler) Run(ctx context.Context) error {
	sum, err := f.Fill(ctx)
	if sum.Requests > 0 || err != nil {
		f.log.InfoContext(ctx, "outside scores filled", "result", sum.String())
	}
	return err
}

// Fill is Run returning what it did.
func (f *Filler) Fill(ctx context.Context) (Summary, error) {
	var st state
	if _, err := f.st.App(ctx, StateKey, &st); err != nil {
		return Summary{}, err
	}
	if st.PerTitle <= 0 {
		st.PerTitle = 1 // until measured: the dearer of the two possibilities
	}
	sum := Summary{}
	finish := func(stop string, err error) (Summary, error) {
		sum.Stopped, sum.Left, sum.Reset = stop, st.Remaining, st.Reset
		// Kept even when the run ends because the worker is stopping.
		return sum, errors.Join(err, f.st.SetApp(context.WithoutCancel(ctx), StateKey, st))
	}
	for _, phase := range Phases {
		// The share already used today: stop before working out what is
		// due (the catalog's titles are a read of the whole index).
		if f.counted(st) && f.room(st) < 1 {
			return finish("share", nil)
		}
		sum.Phase = phase
		due, err := f.due(ctx, phase)
		if err != nil {
			return finish("", err)
		}
		// One kind per batch request: films, then shows, each in the
		// phase's order.
		for _, media := range []string{"movie", "tv"} {
			ids := due[media]
			for len(ids) > 0 {
				if stop, err := f.batch(ctx, &st, &sum, media, &ids); err != nil || stop != "" {
					return finish(stop, err)
				}
			}
		}
	}
	return finish("done", nil)
}

// counted reports whether st is MDBList's count of the current day.
func (f *Filler) counted(st state) bool {
	return !st.Reset.IsZero() && f.now().Before(st.Reset)
}

// room is how many titles the share has room for today at the measured
// cost of one.
func (f *Filler) room(st state) int {
	return int(math.Floor(float64(st.Remaining-f.reserve(st.Limit)) / st.PerTitle))
}

// due is the phase's due titles by kind, in order.
func (f *Filler) due(ctx context.Context, phase Phase) (map[string][]int, error) {
	now := f.now()
	p := store.ScoresDueParams{Phase: string(phase), Keys: []string{},
		FreshBefore: now.Add(-Fresh), UnknownBefore: now.Add(-UnknownAgain)}
	if phase == Catalog {
		if f.catalog == nil {
			return nil, nil
		}
		keys, err := f.catalog(ctx)
		if err != nil {
			return nil, fmt.Errorf("the search catalog's titles could not be read: %w", err)
		}
		p.Keys = keys
	}
	rows, err := f.q.ScoresDue(ctx, p)
	if err != nil {
		return nil, err
	}
	out := map[string][]int{}
	for _, r := range rows {
		out[r.MediaType] = append(out[r.MediaType], int(r.TmdbID))
	}
	return out, nil
}

// batch asks for the next titles of ids (as many as the share has room
// for, at most clients.MaxBatch), saves the answer and takes them off ids.
// A non-empty stop ends the run without an error.
func (f *Filler) batch(ctx context.Context, st *state, sum *Summary, media string, ids *[]int) (stop string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// A new day at MDBList (or never counted): ask it what is left.
	if !f.counted(*st) {
		a, err := f.mdb.UserAllowance(ctx)
		if stop, err := f.failed(st, err); stop != "" || err != nil {
			return stop, err
		}
		st.Limit, st.Remaining, st.Reset = a.Limit, a.Remaining, a.Reset
	}
	n := min(len(*ids), clients.MaxBatch, f.room(*st))
	if n < 1 {
		return "share", nil
	}
	if sum.Requests > 0 && f.pause > 0 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(f.pause):
		}
	}
	ask := (*ids)[:n]
	infos, a, err := f.mdb.MediaInfoBatch(ctx, media, ask)
	if stop, err := f.failed(st, err); stop != "" || err != nil {
		return stop, err
	}
	sum.Requests++
	if !a.Known() {
		// The documentation says every answer has the headers; one without
		// them is counted from /user instead of guessed.
		if a, err = f.mdb.UserAllowance(ctx); err != nil {
			return f.failed(st, err)
		}
	}
	// The cost of a title in a batch, measured when the count before and
	// after are of the same day (at least one request a batch).
	if a.Reset.Equal(st.Reset) {
		st.PerTitle = float64(max(st.Remaining-a.Remaining, 1)) / float64(n)
	}
	st.Limit, st.Remaining, st.Reset = a.Limit, a.Remaining, a.Reset
	saved, unknown, err := f.save(ctx, media, ask, infos)
	if err != nil {
		return "", err
	}
	sum.Asked += n
	sum.Saved += saved
	sum.Unknown += unknown
	*ids = (*ids)[n:]
	// Kept after every batch: a worker stopped mid-run resumes with the
	// right count.
	return "", f.st.SetApp(ctx, StateKey, *st)
}

// failed sorts an MDBList error: a refusal stops the run until the time
// MDBList names (its count is kept: nothing left until then), anything else
// is the run's error.
func (f *Filler) failed(st *state, err error) (string, error) {
	if err == nil {
		return "", nil
	}
	var refused *clients.MDBListRefused
	if !errors.As(err, &refused) {
		return "", err
	}
	if a := refused.Allowance; a.Known() {
		st.Limit, st.Reset = a.Limit, a.Reset
	}
	if !refused.Until.IsZero() && refused.Until.After(st.Reset) {
		st.Reset = refused.Until
	}
	// Refused while the breaker is open (no time named): left to the next
	// run, which asks /user again once the count is of a past day.
	st.Remaining = 0
	return "refused", nil
}

// save keeps a batch's answer in one transaction: the scores of the titles
// MDBList sent, and "unknown" for the ones it left out.
func (f *Filler) save(ctx context.Context, media string, asked []int, infos map[int]clients.JSON) (saved, unknown int, err error) {
	err = pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		q := f.q.WithTx(tx)
		for _, id := range asked {
			key := titles.Key(media, id)
			if info, ok := infos[id]; ok {
				if _, err := Save(ctx, q, key, info); err != nil {
					return err
				}
				saved++
				continue
			}
			if err := MarkUnknown(ctx, q, key); err != nil {
				return err
			}
			unknown++
		}
		return nil
	})
	return saved, unknown, err
}

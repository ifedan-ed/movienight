package episodes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/asked"
	"movienight/server/internal/clients"
	"movienight/server/internal/store"
)

// Done marks requests for single episodes done once every asked episode can
// be played here: Movie Night's own libraries hold its file, or Jellyfin's
// library lists it with a file. The worker's arr-imports job runs it after
// each of its checks (internal/arrimports), so a request turns "available"
// on the Requests page within a minute or two of the scan or sync that
// found its last episode.
//
// Films and seasons need nothing of the kind: their status is their
// title's, which Radarr and Sonarr give whole. An episode request is a few
// episodes of a show that may be "available" for other seasons long before,
// so it is followed by itself.
//
// What it costs: one indexed query when nothing is open (the usual case);
// else, per open request, one query of the show's files and one Jellyfin
// call per season the request is in. Jellyfin is asked directly, not
// through the season page's two-minute cache, so a sync just done counts.
type Done struct {
	q *store.Queries
	// files is the (season, episode) pairs Movie Night's libraries hold of
	// a show (libraries.Service.Episodes); nil when there are none.
	files func(ctx context.Context, showID int) ([][2]int, error)
	jf    *clients.Jellyfin
	// uid is the Jellyfin user whose view of the library is read (the
	// install's JELLYFIN_USER_ID); "" leaves Jellyfin out.
	uid string
	log *slog.Logger
}

// NewDone makes the check. files may be nil (no media libraries), jf nil or
// uid "" (no Jellyfin).
func NewDone(q *store.Queries, files func(ctx context.Context, showID int) ([][2]int, error), jf *clients.Jellyfin, uid string, log *slog.Logger) *Done {
	if jf != nil && !jf.Enabled() {
		jf = nil
	}
	return &Done{q: q, files: files, jf: jf, uid: uid, log: log}
}

// Run checks every open episode request and marks those now playable in
// full; n is how many it marked. A show it can't read is logged and checked
// again next run; the others go on.
func (d *Done) Run(ctx context.Context) (n int, err error) {
	open, err := d.q.OpenEpisodeRequests(ctx)
	if err != nil || len(open) == 0 {
		return 0, err
	}
	// Several requests of one show (two profiles, or a kid and a grown-up)
	// share its reads: the files once per show, Jellyfin once per season.
	r := reads{d: d, files: map[int]map[[2]int]bool{}, jf: map[[2]int]map[int]bool{}, jfOf: map[int]string{}}
	var done []int32
	var errs []error
	for _, req := range open {
		eps := asked.Decode(req.Episodes)
		if len(eps) == 0 {
			continue
		}
		all := true
		for _, e := range eps {
			ok, err := r.playable(ctx, int(req.TmdbID), e)
			if err != nil {
				errs = append(errs, fmt.Errorf("show %d: %w", req.TmdbID, err))
				all = false
				break
			}
			if all = ok; !all {
				break
			}
		}
		if all {
			done = append(done, req.ID)
		}
	}
	if len(done) > 0 {
		if err := d.q.MarkRequestsDone(ctx, done); err != nil {
			return 0, err
		}
	}
	return len(done), errors.Join(errs...)
}

// reads is one run's reads of the libraries, kept for its length.
type reads struct {
	d     *Done
	files map[int]map[[2]int]bool // show -> its files' episodes
	jf    map[[2]int]map[int]bool // (show, season) -> Jellyfin's episodes
	jfOf  map[int]string          // show -> its Jellyfin series ("": none)
}

// playable reports whether one episode of a show can be played here: in
// Movie Night's own files first (no Jellyfin call when it is there), then in
// Jellyfin's library.
func (r *reads) playable(ctx context.Context, showID int, ep [2]int) (bool, error) {
	d := r.d
	if d.files != nil {
		have, ok := r.files[showID]
		if !ok {
			eps, err := d.files(ctx, showID)
			if err != nil {
				return false, err
			}
			have = make(map[[2]int]bool, len(eps))
			for _, e := range eps {
				have[e] = true
			}
			r.files[showID] = have
		}
		if have[ep] {
			return true, nil
		}
	}
	if d.jf == nil || d.uid == "" {
		return false, nil
	}
	series, ok := r.jfOf[showID]
	if !ok {
		show := int32(showID)
		id, err := d.q.LibraryItemFor(ctx, store.LibraryItemForParams{MediaType: "tv", TmdbID: &show})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		series, r.jfOf[showID] = id, id // "" when not in Jellyfin's library (yet)
	}
	if series == "" {
		return false, nil
	}
	key := [2]int{showID, ep[0]}
	have, ok := r.jf[key]
	if !ok {
		items, err := d.jf.Episodes(ctx, series, d.uid, ep[0])
		if err != nil {
			return false, err
		}
		have = map[int]bool{}
		for k := range playableItems(items) {
			have[k[1]] = true
		}
		r.jf[key] = have
	}
	return have[ep[1]], nil
}

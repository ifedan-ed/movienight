// Package upnext works out, in the worker, the next episode of every show
// each profile is watching, and keeps it in up_next_episodes for Home's Up
// next row (package rw/home reads it in the row's one query).
//
// Why in the worker: the next episode of a show nobody has in a library is
// only known from TMDB (the show's seasons, each season's episodes and air
// dates), and Home is the most visited page. Asking TMDB there, per show,
// per view, would make Home as slow as TMDB and spend its allowance on
// every visit. Here it is asked once per show for everyone who watches it,
// through the shared TMDB cache (package tmdbcache, 6 hours), and Home
// reads the answer from Postgres.
//
// What a profile gets, per show watched in the last Window (from any
// source: played here, Jellyfin, Kodi, ticked by hand, imported):
//
//   - the episode after the furthest one watched (season and episode,
//     specials left out), when TMDB lists it with an air date. One not out
//     yet is kept too: Home shows its card from that date on, in the
//     person's zone, so it appears on the day without waiting for a run;
//   - its name and still, and whether it is new: out after the person last
//     watched the show (a date in their zone). That is how a new episode of
//     a show they are caught up with is noticed;
//   - its Jellyfin item, when Jellyfin's library holds that episode (Movie
//     Night's own files are looked up live by Home).
//
// A show the person is caught up with and TMDB knows nothing further of
// gets no row (finished, or between seasons with none announced). Nothing
// marks a show as dropped: one not watched for Window falls out.
//
// Two jobs run it (cmd/worker). Every RefreshEvery, for everyone: new
// episodes come out and TMDB changes, which nothing here hears of. And every
// ChangesEvery, for what is marked stale since (migration 0029), so a change
// shows on Home within minutes:
//
//   - a profile whose episode history changed: an episode watched (played
//     here, Jellyfin, Kodi, ticked by hand, imported) moves the card on; one
//     unticked or removed from history moves it back. Postgres marks the
//     profile (a trigger on history, in the same transaction as the
//     change), so no writer of history can forget to;
//   - a show whose episodes in Jellyfin's library changed: a requested
//     episode that has landed plays instead of offering Request. The library
//     sync (package jfsync), the one writer of the library, marks it when a
//     series' episode count or last-added date differs from its last read;
//     the sync runs every 30 minutes, and within about two minutes of
//     Sonarr importing an episode (package arrimports).
//     Only that show is worked out again, for everyone watching it: no other
//     show is asked about. Movie Night's own libraries need no mark: Home
//     looks their files up live.
//
// A run takes the marks it read and deletes exactly those (each holds a
// seq, renewed when marked again), so a mark made while it ran is kept for
// the next run, never lost.
package upnext

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"movienight/server/internal/cache"
	"movienight/server/internal/clients"
	"movienight/server/internal/config"
	"movienight/server/internal/episodes"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
	"movienight/server/internal/tmdbcache"
	"movienight/server/internal/users"
)

// Window is how recently a show must have been watched to be "watching"
// it, as Jellyfin's Next up does by default (365 days): a show left years
// ago (often only an imported history) is not up next.
const Window = 365 * 24 * time.Hour

// RefreshEvery and ChangesEvery are the two jobs' intervals (cmd/worker).
// A changes run with nothing marked is one small query, so it runs every
// minute: an episode Sonarr imported is synced from Jellyfin within about
// two minutes (package arrimports), and Up next should not then wait five
// more to turn to Play.
const (
	RefreshEvery = 3 * time.Hour
	ChangesEvery = time.Minute
)

// AtOnce bounds parallel upstream calls (TMDB, Jellyfin) of one run: the
// worker shares TMDB's allowance with every Home and title page.
const AtOnce = 4

// MaxShows bounds the distinct shows one run asks TMDB about (each costs a
// details call and a season call at most, both usually from the cache).
// Beyond it, the shows watched longest ago keep the rows they have until a
// run reaches them. Far above any family install; it only stops a huge
// imported history from turning one run into thousands of calls.
const MaxShows = 2000

// GiveUpAfter is how many TMDB failures in a row end a run's calls: TMDB is
// down or refusing, and asking about every other show would only wait on
// it. Those shows keep the rows they had; the run is recorded failed.
const GiveUpAfter = 5

// Titles is the title cache (titles.Service): the shows given a row are
// made sure of there, so Home finds their names and pictures without
// asking TMDB either.
type Titles interface {
	Ensure(ctx context.Context, keys []string, maxFetch int) (map[string]*titles.Meta, error)
}

// Service is the job.
type Service struct {
	q        *store.Queries
	titles   Titles
	cache    *cache.Cache
	clients  *clients.Set
	cfg      *config.Config
	log      *slog.Logger
	now      func() time.Time
	// maxShows is MaxShows (a field so tests can make it small).
	maxShows int
}

// New makes the job's service.
func New(q *store.Queries, t Titles, c *cache.Cache, cl *clients.Set, cfg *config.Config, log *slog.Logger) *Service {
	return &Service{q: q, titles: t, cache: c, clients: cl, cfg: cfg, log: log, now: time.Now, maxShows: MaxShows}
}

// SetLimits changes the now and MaxShows a run uses (tests only).
func (s *Service) SetLimits(now func() time.Time, maxShows int) {
	if now != nil {
		s.now = now
	}
	if maxShows > 0 {
		s.maxShows = maxShows
	}
}

// Summary is what one run did, for the log.
type Summary struct {
	Profiles int // profiles whose rows were written
	Shows    int // distinct shows asked about
	Rows     int // next episodes kept
	Failed   int // shows TMDB could not answer for (their rows kept)
}

// RefreshAll works out everyone's next episodes (the RefreshEvery job).
// The marks made before it started are covered by it and cleared; those
// made while it ran are left to the next changes run.
func (s *Service) RefreshAll(ctx context.Context) (Summary, error) {
	st, err := s.readStale(ctx)
	if err != nil {
		return Summary{}, err
	}
	sum, err := s.refresh(ctx, scope{all: true})
	if err != nil {
		return sum, err
	}
	return sum, s.clearStale(ctx, st)
}

// RefreshChanged works out the next episodes of what is marked stale (the
// ChangesEvery job): every show of each marked profile, and each marked
// show for everyone watching it. When TMDB failed for some shows the marks
// stay, so the next run tries again.
func (s *Service) RefreshChanged(ctx context.Context) (Summary, error) {
	st, err := s.readStale(ctx)
	if err != nil {
		return Summary{}, err
	}
	if len(st.profiles) == 0 && len(st.shows) == 0 {
		return Summary{}, nil
	}
	sum, err := s.refresh(ctx, scope{profiles: st.profiles, shows: st.shows})
	if err != nil {
		return sum, err // the marks stay: these are tried again
	}
	return sum, s.clearStale(ctx, st)
}

// stale is the marks one run read: the ids, and each one's seq.
type stale struct {
	profiles, shows       []int32
	profileSeqs, showSeqs []int64
}

func (s *Service) readStale(ctx context.Context) (stale, error) {
	rows, err := s.q.UpNextStale(ctx)
	if err != nil {
		return stale{}, fmt.Errorf("reading what Up next has to work out again: %w", err)
	}
	var st stale
	for _, r := range rows {
		if r.Kind == "p" {
			st.profiles, st.profileSeqs = append(st.profiles, r.ID), append(st.profileSeqs, r.Seq)
		} else {
			st.shows, st.showSeqs = append(st.shows, r.ID), append(st.showSeqs, r.Seq)
		}
	}
	return st, nil
}

// clearStale deletes the marks read, unless marked again since.
func (s *Service) clearStale(ctx context.Context, st stale) error {
	if len(st.profiles) == 0 && len(st.shows) == 0 {
		return nil
	}
	return s.q.UpNextClearStale(ctx, store.UpNextClearStaleParams{
		Users: nonNil(st.profiles), UserSeqs: nonNil64(st.profileSeqs),
		Shows: nonNil(st.shows), ShowSeqs: nonNil64(st.showSeqs)})
}

// scope is what one run works out.
type scope struct {
	// all: every profile and show, and the rows of profiles no longer
	// watching anything are cleared (the full run).
	all bool
	// profiles: every show of these profiles.
	profiles []int32
	// shows: these shows, for everyone watching them (and only these: their
	// other shows' rows are left as they are).
	shows []int32
}

// watching is one profile's show: the furthest regular episode watched and
// the newest watch.
type watching struct {
	show     int
	top      [2]int
	lastAt   time.Time
	location *time.Location
}

// refresh works out and writes the next episodes of what sc names. A run
// cut short by TMDB failing still writes what it has and reports the
// failures (Summary.Failed and an error).
func (s *Service) refresh(ctx context.Context, sc scope) (Summary, error) {
	rows, err := s.watching(ctx, sc)
	if err != nil {
		return Summary{}, fmt.Errorf("reading the shows people watch: %w", err)
	}
	byUser := map[int32][]watching{}
	newest := map[int]time.Time{} // per show, its newest watch by anyone (which shows MaxShows keeps)
	for _, r := range rows {
		w := watching{show: int(r.TmdbID), top: [2]int{int(r.TopSeason), int(r.TopEpisode)}, lastAt: r.LastAt,
			location: users.LocationOf(r.TimeZone, s.cfg.Location)}
		byUser[r.UserID] = append(byUser[r.UserID], w)
		if r.LastAt.After(newest[w.show]) {
			newest[w.show] = r.LastAt
		}
	}
	shows := make([]int, 0, len(newest))
	for id := range newest {
		shows = append(shows, id)
	}
	sort.Slice(shows, func(i, j int) bool {
		return newest[shows[i]].After(newest[shows[j]]) || (newest[shows[i]].Equal(newest[shows[j]]) && shows[i] < shows[j])
	})
	var skipped []int
	if len(shows) > s.maxShows {
		skipped = shows[s.maxShows:]
		shows = shows[:s.maxShows]
		s.log.WarnContext(ctx, "Up next: more shows than one run asks TMDB about; the oldest keep their rows",
			"shows", len(shows)+len(skipped), "asked", len(shows))
	}

	// The show's details once for everyone who watches it, then the
	// seasons the next episodes are in, once per season.
	f := &fetcher{s: s}
	details := f.all(ctx, shows, func(ctx context.Context, id int) (clients.JSON, error) {
		return tmdbcache.Details(ctx, s.cache, s.clients.TMDB, "tv", id)
	})
	type next struct{ season, episode int }
	nexts := map[int32]map[int]next{}
	seasonsWanted := map[[2]int]bool{}
	for uid, list := range byUser {
		nexts[uid] = map[int]next{}
		for _, w := range list {
			d, ok := details[w.show]
			if !ok || d == nil || w.top[0] < 1 {
				continue // TMDB failed, has no such show, or only specials were watched
			}
			sn, en, ok := episodes.After(episodes.SeasonCounts(d), w.top[0], w.top[1])
			if !ok {
				continue // caught up with everything TMDB lists
			}
			nexts[uid][w.show] = next{sn, en}
			seasonsWanted[[2]int{w.show, sn}] = true
		}
	}
	seasonKeys := make([][2]int, 0, len(seasonsWanted))
	for k := range seasonsWanted {
		seasonKeys = append(seasonKeys, k)
	}
	sort.Slice(seasonKeys, func(i, j int) bool {
		return seasonKeys[i][0] < seasonKeys[j][0] || (seasonKeys[i][0] == seasonKeys[j][0] && seasonKeys[i][1] < seasonKeys[j][1])
	})
	seasons := f.all2(ctx, seasonKeys, func(ctx context.Context, k [2]int) (clients.JSON, error) {
		return tmdbcache.Season(ctx, s.cache, s.clients.TMDB, k[0], k[1])
	})
	inJellyfin, err := s.jellyfinEpisodes(ctx, seasonKeys)
	if err != nil {
		return Summary{}, err
	}

	// A show TMDB failed for keeps its rows (theirs, everyone's), and so do
	// the shows beyond MaxShows.
	keep := append([]int32{}, toInt32(skipped)...)
	for _, id := range shows {
		if _, ok := details[id]; !ok {
			keep = append(keep, int32(id))
		}
	}
	failedSeasons := map[int]bool{}
	for _, k := range seasonKeys {
		if _, ok := seasons[k]; !ok {
			failedSeasons[k[0]] = true
		}
	}
	for id := range failedSeasons {
		keep = append(keep, int32(id))
	}

	sum := Summary{Shows: len(shows), Failed: len(shows) - len(details) + len(failedSeasons)}
	writeFor, err := s.writeFor(ctx, sc, byUser)
	if err != nil {
		return sum, err
	}
	kept := map[string]bool{}
	for _, uid := range writeFor {
		// A profile reached only through a marked show has only that show's
		// rows rewritten; one marked itself has all of them.
		only := []int32{}
		if !sc.all && !slices.Contains(sc.profiles, uid) {
			only = sc.shows
		}
		p := store.SaveUpNextEpisodesParams{UserID: uid, Keep: nonNil(keep), OnlyShows: only, Shows: []int32{}, Seasons: []int32{},
			Episodes: []int32{}, Names: []string{}, AirDates: []string{}, Stills: []string{}, News: []bool{}, JellyfinIds: []string{}}
		for _, w := range byUser[uid] {
			nx, ok := nexts[uid][w.show]
			if !ok || failedSeasons[w.show] {
				continue
			}
			ep := findEpisode(seasons[[2]int{w.show, nx.season}], nx.episode)
			if ep == nil {
				continue // the season lists fewer episodes than the show's count, or no air date yet
			}
			// New: out after the day the person last watched the show, both
			// dates in their zone.
			isNew := ep.airDate > w.lastAt.In(w.location).Format("2006-01-02")
			p.Shows = append(p.Shows, int32(w.show))
			p.Seasons = append(p.Seasons, int32(nx.season))
			p.Episodes = append(p.Episodes, int32(nx.episode))
			p.Names = append(p.Names, ep.name)
			p.AirDates = append(p.AirDates, ep.airDate)
			p.Stills = append(p.Stills, ep.still)
			p.News = append(p.News, isNew)
			p.JellyfinIds = append(p.JellyfinIds, inJellyfin[[3]int{w.show, nx.season, nx.episode}])
			kept[titles.Key("tv", w.show)] = true
		}
		if err := s.q.SaveUpNextEpisodes(ctx, p); err != nil {
			return sum, fmt.Errorf("writing profile %d's next episodes: %w", uid, err)
		}
		sum.Profiles++
		sum.Rows += len(p.Shows)
	}
	// Only titles never cached are fetched (one call each, at most once:
	// the nightly titles job keeps them fresh after). A failure leaves the
	// card's name to Home's own Ensure; it is logged, not the run's error.
	keys := make([]string, 0, len(kept))
	for k := range kept {
		keys = append(keys, k)
	}
	if _, err := s.titles.Ensure(ctx, keys, len(keys)); err != nil {
		s.log.WarnContext(ctx, "Up next: the shows' titles could not be cached", "err", err)
	}
	if f.gaveUp || sum.Failed > 0 {
		return sum, fmt.Errorf("TMDB could not be read for %d shows; their Up next stays as it was", sum.Failed)
	}
	return sum, nil
}

// watching is UpNextWatching for sc: everyone's shows, or the marked
// profiles' shows and the marked shows' watchers, one row per profile and
// show (a marked profile watching a marked show is read by both).
func (s *Service) watching(ctx context.Context, sc scope) ([]store.UpNextWatchingRow, error) {
	since := s.now().Add(-Window)
	if sc.all {
		return s.q.UpNextWatching(ctx, store.UpNextWatchingParams{Since: since, Users: []int32{}, Shows: []int32{}})
	}
	var out []store.UpNextWatchingRow
	// Empty arrays mean "no limit" to the query: each half is asked only
	// when it names something.
	if len(sc.profiles) > 0 {
		rows, err := s.q.UpNextWatching(ctx, store.UpNextWatchingParams{Since: since, Users: sc.profiles, Shows: []int32{}})
		if err != nil {
			return nil, err
		}
		out = rows
	}
	if len(sc.shows) > 0 {
		rows, err := s.q.UpNextWatching(ctx, store.UpNextWatchingParams{Since: since, Users: []int32{}, Shows: sc.shows})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if !slices.Contains(sc.profiles, r.UserID) {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// writeFor is the profiles whose rows a run writes: those it read, and in
// the full run everyone with rows too, so a profile no longer watching
// anything (its last show over a year ago) has them cleared. A marked
// profile is written even when it watches nothing now (every watch of its
// shows removed): its rows go.
func (s *Service) writeFor(ctx context.Context, sc scope, byUser map[int32][]watching) ([]int32, error) {
	out := make([]int32, 0, len(byUser))
	for uid := range byUser {
		out = append(out, uid)
	}
	extra := sc.profiles
	if sc.all {
		var err error
		if extra, err = s.q.UpNextProfilesWithRows(ctx); err != nil {
			return nil, err
		}
	}
	for _, uid := range extra {
		if _, ok := byUser[uid]; !ok {
			out = append(out, uid)
		}
	}
	return out, nil
}

// episode is what Up next shows of one episode.
type episode struct{ name, airDate, still string }

// findEpisode is the episode numbered n in a TMDB season, nil when the
// season does not list it or lists it without a whole air date.
func findEpisode(season clients.JSON, n int) *episode {
	list, _ := season["episodes"].([]any)
	for _, x := range list {
		e, _ := x.(map[string]any)
		if num, ok := e["episode_number"].(float64); !ok || int(num) != n {
			continue
		}
		date, _ := e["air_date"].(string)
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil
		}
		out := &episode{airDate: date}
		out.name, _ = e["name"].(string)
		out.still, _ = e["still_path"].(string)
		return out
	}
	return nil
}

// jellyfinEpisodes is the Jellyfin item of each wanted episode (show,
// season, episode) Jellyfin's library holds, read per season as the
// install's Jellyfin user (JELLYFIN_USER_ID) sees it, for the shows in
// Jellyfin's library. None without Jellyfin. Jellyfin failing for a season
// is logged and leaves those episodes without an item (their cards offer a
// request until the next run finds them).
func (s *Service) jellyfinEpisodes(ctx context.Context, wanted [][2]int) (map[[3]int]string, error) {
	out := map[[3]int]string{}
	if !s.cfg.JellyfinEnabled() || s.cfg.JellyfinUserID == "" || len(wanted) == 0 {
		return out, nil
	}
	ids := map[int32]bool{}
	for _, k := range wanted {
		ids[int32(k[0])] = true
	}
	list := make([]int32, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	rows, err := s.q.UpNextSeries(ctx, list)
	if err != nil {
		return nil, err
	}
	series := map[int]string{}
	for _, r := range rows {
		series[int(r.TmdbID)] = r.JellyfinID
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	gate := make(chan struct{}, AtOnce)
	failed := 0
	for _, k := range wanted {
		sid, ok := series[k[0]]
		if !ok {
			continue
		}
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			got, err := episodes.JellyfinSeason(ctx, s.cache, s.clients.Jellyfin, sid, s.cfg.JellyfinUserID, k[1])
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
				return
			}
			for se, it := range got {
				if id, _ := it["Id"].(string); id != "" {
					out[[3]int{k[0], se[0], se[1]}] = id
				}
			}
		}()
	}
	wg.Wait()
	if failed > 0 {
		s.log.WarnContext(ctx, "Up next: Jellyfin's episodes could not be read for some seasons", "seasons", failed)
	}
	return out, nil
}

// fetcher makes a run's TMDB calls, AtOnce at a time, and stops asking once
// GiveUpAfter calls in a row have failed.
type fetcher struct {
	s      *Service
	mu     sync.Mutex
	inARow int
	gaveUp bool
}

// call is one call through the breaker; ok false when it failed or was
// not made.
func (f *fetcher) call(ctx context.Context, fn func(context.Context) (clients.JSON, error)) (clients.JSON, bool) {
	f.mu.Lock()
	if f.gaveUp {
		f.mu.Unlock()
		return nil, false
	}
	f.mu.Unlock()
	got, err := fn(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		f.inARow++
		if f.inARow >= GiveUpAfter && !f.gaveUp {
			f.gaveUp = true
			f.s.log.WarnContext(ctx, "Up next: TMDB keeps failing; this run asks no more", "err", err)
		}
		return nil, false
	}
	f.inARow = 0
	return got, true
}

// all is call for each show id; the answer has an entry (nil: TMDB has no
// such show) for every one that was answered.
func (f *fetcher) all(ctx context.Context, ids []int, fn func(context.Context, int) (clients.JSON, error)) map[int]clients.JSON {
	keys := make([][2]int, len(ids))
	for i, id := range ids {
		keys[i] = [2]int{id, 0}
	}
	got := f.all2(ctx, keys, func(ctx context.Context, k [2]int) (clients.JSON, error) { return fn(ctx, k[0]) })
	out := make(map[int]clients.JSON, len(got))
	for k, v := range got {
		out[k[0]] = v
	}
	return out
}

// all2 is all for (show, season) keys.
func (f *fetcher) all2(ctx context.Context, keys [][2]int, fn func(context.Context, [2]int) (clients.JSON, error)) map[[2]int]clients.JSON {
	out := make(map[[2]int]clients.JSON, len(keys))
	var mu sync.Mutex
	var wg sync.WaitGroup
	gate := make(chan struct{}, AtOnce)
	for _, k := range keys {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			got, ok := f.call(ctx, func(ctx context.Context) (clients.JSON, error) { return fn(ctx, k) })
			if ok {
				mu.Lock()
				out[k] = got
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

func toInt32(xs []int) []int32 {
	out := make([]int32, len(xs))
	for i, x := range xs {
		out[i] = int32(x)
	}
	return out
}

// nonNil is xs, or an empty slice: pgx sends nil as NULL, and "= ANY(NULL)"
// matches nothing where an empty array is meant.
func nonNil(xs []int32) []int32 {
	if xs == nil {
		return []int32{}
	}
	return xs
}

func nonNil64(xs []int64) []int64 {
	if xs == nil {
		return []int64{}
	}
	return xs
}

// String is the summary for the log.
func (s Summary) String() string {
	return "profiles " + strconv.Itoa(s.Profiles) + ", shows " + strconv.Itoa(s.Shows) + ", episodes " +
		strconv.Itoa(s.Rows) + ", failed " + strconv.Itoa(s.Failed)
}

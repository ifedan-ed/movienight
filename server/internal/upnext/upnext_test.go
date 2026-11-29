package upnext_test

// The Up next job against the real Postgres and Valkey, with TMDB and
// Jellyfin faked: which shows get a next episode and which none, what is
// kept of it (name, air date, still, new, Jellyfin item), one TMDB call per
// show for everyone who watches it, the later runs after new watches, and
// the bounds on what one run asks TMDB.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/store"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/upnext"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type env struct {
	s   *testenv.Server
	f   *testenv.Fakes
	svc *upnext.Service
}

func start(t *testing.T) *env {
	t.Helper()
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	d := s.App.RW
	return &env{s: s, f: f, svc: upnext.New(d.Q, d.Titles, d.Cache, s.App.Clients, d.Cfg, quiet)}
}

// person makes a profile (signing in creates it) and returns its id.
func (e *env) person(t *testing.T, name string) int32 {
	t.Helper()
	c := e.s.Client(name, true)
	if r := c.Do(t, http.MethodGet, "/api/v1/me", nil); r.StatusCode != 200 {
		t.Fatal(r.Body)
	}
	var id int32
	if err := e.s.Pool.QueryRow(context.Background(), `SELECT id FROM users WHERE username = $1`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// watched records an episode watch, ago.
func (e *env) watched(t *testing.T, user int32, show, season, episode int, ago time.Duration) {
	t.Helper()
	e.s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source)
		VALUES ($1, 'episode', $2, $3, $4, 'Show', now() - make_interval(secs => $5), 'player')`,
		user, show, season, episode, ago.Seconds())
}

type row struct {
	Season, Episode int
	Name, AirDate   string
	Still, JF       *string
	New             bool
}

// rows is a profile's kept next episodes by show.
func (e *env) rows(t *testing.T, user int32) map[int]row {
	t.Helper()
	rs, err := e.s.Pool.Query(context.Background(), `SELECT tmdb_id, season, episode, name, air_date::text, still_path, jellyfin_id, is_new
		FROM up_next_episodes WHERE user_id = $1`, user)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	out := map[int]row{}
	for rs.Next() {
		var id int
		var r row
		if err := rs.Scan(&id, &r.Season, &r.Episode, &r.Name, &r.AirDate, &r.Still, &r.JF, &r.New); err != nil {
			t.Fatal(err)
		}
		out[id] = r
	}
	return out
}

// detailCalls counts the calls starting with prefix that are not the
// title cache's small details call (credits are only in the full one, and
// seasons are counted as they are).
func detailCalls(e *env, prefix string) int {
	n := 0
	for _, c := range e.f.TMDB.Calls() {
		if strings.HasPrefix(c, prefix) && (strings.Contains(c, "/season/") || strings.Contains(c, "credits")) {
			n++
		}
	}
	return n
}

func day(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }

func dates(from, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = day(from + i)
	}
	return out
}

func TestEveryWatchedShowGetsItsNextEpisodeFromOneTMDBCallForEveryone(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice, bob, carol := e.person(t, "alice"), e.person(t, "bob"), e.person(t, "carol")
	// Show 500 is still running: season 1 long out, season 2 out up to
	// yesterday, its sixth episode in a week.
	e.f.TMDB.SetShow(500, "Returning Series", dates(-400, 10), append(dates(-5, 5), day(7)))
	// Alice is in season 2, last watched 10 days ago: episodes 3 to 5 came
	// out since (new). Bob finished season 1 an hour ago: season 2 was out
	// before that (not new).
	e.watched(t, alice, 500, 2, 2, 10*24*time.Hour)
	e.watched(t, alice, 500, 1, 4, 20*24*time.Hour)
	e.watched(t, bob, 500, 1, 10, time.Hour)
	// Alice: show 1399 finished (TMDB's made-up show ended after S3E10);
	// show 501 only a special watched; show 502 between episodes, its next
	// one in ten days (kept, with its date). Carol watched show 503 two
	// years ago: not watching it any more.
	e.watched(t, alice, 1399, 3, 10, 2*time.Hour)
	e.watched(t, alice, 501, 0, 1, time.Hour)
	e.f.TMDB.SetShow(502, "Returning Series", []string{day(-3), day(10)})
	e.watched(t, alice, 502, 1, 1, 24*time.Hour)
	e.watched(t, carol, 503, 1, 1, 2*365*24*time.Hour)

	sum, err := e.svc.RefreshAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a := e.rows(t, alice)
	if len(a) != 2 {
		t.Fatal(a)
	}
	if r := a[500]; r.Season != 2 || r.Episode != 3 || r.Name != "Episode 3" || r.AirDate != day(-3) || !r.New ||
		r.Still == nil || *r.Still != "/st500-2-3.jpg" || r.JF != nil {
		t.Fatalf("%+v", r)
	}
	if r := a[502]; r.Season != 1 || r.Episode != 2 || r.AirDate != day(10) || !r.New {
		t.Fatalf("not out yet, but kept with its date: %+v", r)
	}
	if r := e.rows(t, bob)[500]; r.Season != 2 || r.Episode != 1 || r.New {
		t.Fatalf("%+v", r)
	}
	if len(e.rows(t, carol)) != 0 {
		t.Fatal("a show watched two years ago")
	}
	// One details call per show, however many watch it, and one call per
	// season a next episode is in; nothing for the show only years ago.
	// (The title cache's own call, for a show given a row and never cached,
	// is the small one: counted apart.)
	for path, want := range map[string]int{"GET /tv/500?": 1, "GET /tv/500/season/2?": 1, "GET /tv/1399?": 1,
		"GET /tv/1399/season/": 0, "GET /tv/502?": 1, "GET /tv/503": 0, "GET /tv/501/season/": 0} {
		if got := detailCalls(e, path); got != want {
			t.Errorf("%s: %d calls, want %d", path, got, want)
		}
	}
	if got := e.f.TMDB.Count("GET /tv/500?") - detailCalls(e, "GET /tv/500?"); got != 1 {
		t.Errorf("title cache calls for show 500: %d", got)
	}
	if sum.Shows != 4 || sum.Rows != 3 || sum.Failed != 0 {
		t.Fatalf("%+v", sum)
	}
	// A second run within the cache's hours asks TMDB nothing.
	e.f.TMDB.Reset()
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(e.f.TMDB.Calls()); n != 0 {
		t.Fatal(e.f.TMDB.Calls())
	}
}

func TestNewIsAfterTheDayOfTheLastWatchInThePersonsZone(t *testing.T) {
	e := start(t)
	alice := e.person(t, "alice")
	// The next episode came out today in Kiritimati (UTC+14). Alice watched
	// the show at 00:30 there today (10:30 yesterday in UTC): not new,
	// though in UTC her watch was the day before it came out.
	kir, _ := time.LoadLocation("Pacific/Kiritimati")
	now := time.Now().In(kir)
	today := now.Format("2006-01-02")
	at := time.Date(now.Year(), now.Month(), now.Day(), 0, 30, 0, 0, kir)
	if at.After(time.Now()) {
		at = at.AddDate(0, 0, -1)
		today = at.Format("2006-01-02")
	}
	e.f.TMDB.SetShow(500, "Returning Series", []string{"2020-01-01", today})
	e.s.Exec(t, `UPDATE users SET time_zone = 'Pacific/Kiritimati' WHERE id = $1`, alice)
	e.s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source)
		VALUES ($1, 'episode', 500, 1, 1, 'Show', $2, 'player')`, alice, at)
	if _, err := e.svc.RefreshAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t, alice)[500]; r.Episode != 2 || r.New {
		t.Fatalf("%+v", r)
	}
	// The same watch for someone in New York was the day before: new.
	e.s.Exec(t, `UPDATE users SET time_zone = 'America/New_York' WHERE id = $1`, alice)
	if _, err := e.svc.RefreshAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t, alice)[500]; !r.New {
		t.Fatalf("%+v", r)
	}
}

func TestANewWatchMovesTheNextEpisodeOnAtTheNextChangesRun(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice, bob := e.person(t, "alice"), e.person(t, "bob")
	e.f.TMDB.SetShow(500, "Ended", dates(-100, 10))
	e.watched(t, alice, 500, 1, 2, 48*time.Hour)
	e.watched(t, bob, 500, 1, 5, 48*time.Hour)
	// The changes run before any full run does everyone (each watch marked
	// its profile).
	if _, err := e.svc.RefreshChanged(ctx); err != nil {
		t.Fatal(err)
	}
	if e.rows(t, alice)[500].Episode != 3 || e.rows(t, bob)[500].Episode != 6 {
		t.Fatal(e.rows(t, alice), e.rows(t, bob))
	}
	var bobAt time.Time
	_ = e.s.Pool.QueryRow(ctx, `SELECT computed_at FROM up_next_episodes WHERE user_id = $1`, bob).Scan(&bobAt)
	// Nothing watched since: nothing is worked out again.
	sum, err := e.svc.RefreshChanged(ctx)
	if err != nil || sum.Profiles != 0 {
		t.Fatal(sum, err)
	}
	// Alice watches episodes 3 and 4 (however it is recorded): only she is
	// worked out again.
	e.watched(t, alice, 500, 1, 3, time.Minute)
	e.watched(t, alice, 500, 1, 4, 0)
	sum, err = e.svc.RefreshChanged(ctx)
	if err != nil || sum.Profiles != 1 {
		t.Fatal(sum, err)
	}
	if r := e.rows(t, alice)[500]; r.Episode != 5 {
		t.Fatalf("%+v", r)
	}
	var again time.Time
	_ = e.s.Pool.QueryRow(ctx, `SELECT computed_at FROM up_next_episodes WHERE user_id = $1`, bob).Scan(&again)
	if !again.Equal(bobAt) {
		t.Fatal("bob's row written again")
	}
	// Caught up with an ended show: the row goes.
	for ep := 5; ep <= 10; ep++ {
		e.watched(t, alice, 500, 1, ep, 0)
	}
	if _, err := e.svc.RefreshChanged(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.rows(t, alice)) != 0 {
		t.Fatal(e.rows(t, alice))
	}
}

func TestTheEpisodeInJellyfinsLibraryIsKeptWithItsItem(t *testing.T) {
	e := start(t)
	alice := e.person(t, "alice")
	e.s.SeedLibrary(t) // show 1399 is Jellyfin's "b"x32; the fake lists every episode
	e.watched(t, alice, 1399, 1, 3, time.Hour)
	if _, err := e.svc.RefreshAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := e.rows(t, alice)[1399]
	if r.Episode != 4 || r.JF == nil || !strings.HasPrefix(*r.JF, "ep104") {
		t.Fatalf("%+v", r)
	}
	if n := e.f.Jellyfin.Count("GET /Shows/" + strings.Repeat("b", 32) + "/Episodes"); n != 1 {
		t.Fatal(n)
	}
}

// upNextCard is the person's Up next card of a show on Home (the API the
// website and apps read), nil when there is none.
func upNextCard(t *testing.T, e *env, name string, show int) map[string]any {
	t.Helper()
	var got struct {
		Rows []struct {
			Items []map[string]any `json:"items"`
		} `json:"rows"`
	}
	r := e.s.Client(name, true).Do(t, http.MethodGet, "/api/v1/rows/continue?tab=shows", nil)
	if r.StatusCode != 200 {
		t.Fatal(r.Body)
	}
	if err := json.Unmarshal([]byte(r.Body), &got); err != nil {
		t.Fatal(err)
	}
	for _, row := range got.Rows {
		for _, it := range row.Items {
			if it["key"] == "tv:"+strconv.Itoa(show) {
				return it
			}
		}
	}
	return nil
}

// computedAt is when a profile's row of a show was last written.
func (e *env) computedAt(t *testing.T, user int32, show int) time.Time {
	t.Helper()
	var at time.Time
	if err := e.s.Pool.QueryRow(context.Background(), `SELECT computed_at FROM up_next_episodes WHERE user_id = $1 AND tmdb_id = $2`,
		user, show).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// A requested episode landing in Jellyfin's library: the library sync
// notices the show's episodes changed, and the next changes run gives the
// card its Jellyfin item, so it plays, without waiting for the full run.
// Only that show is worked out again: nobody else's rows, no other show
// asked about.
func TestAnEpisodeLandingInJellyfinPlaysAfterTheNextChangesRun(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice, bob := e.person(t, "alice"), e.person(t, "bob")
	library := e.s.App.RW.JFSync
	// Jellyfin has S1E1 to E3 of show 1399; Alice has watched E3.
	e.f.Jellyfin.SetEpisodes(1, 3)
	if _, err := library.Library(ctx); err != nil {
		t.Fatal(err)
	}
	e.watched(t, alice, 1399, 1, 3, time.Hour)
	e.watched(t, alice, 500, 1, 1, 2*time.Hour)
	e.f.TMDB.SetShow(500, "Ended", dates(-100, 10))
	e.watched(t, bob, 500, 1, 2, time.Hour)
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t, alice)[1399]; r.Episode != 4 || r.JF != nil {
		t.Fatalf("%+v", r)
	}
	if c := upNextCard(t, e, "alice", 1399); c == nil || c["playable"] != false || c["episode"] != 4.0 {
		t.Fatal(c)
	}
	// A library read with nothing changed marks nothing: the changes run
	// has nothing to do.
	if _, err := library.Library(ctx); err != nil {
		t.Fatal(err)
	}
	if sum, err := e.svc.RefreshChanged(ctx); err != nil || sum.Profiles != 0 {
		t.Fatal(sum, err)
	}

	// Sonarr's download of E4 lands and Jellyfin's library has it.
	e.f.Jellyfin.SetEpisodes(1, 4)
	if _, err := library.Library(ctx); err != nil {
		t.Fatal(err)
	}
	aliceOther, bobAt := e.computedAt(t, alice, 500), e.computedAt(t, bob, 500)
	e.f.TMDB.Reset()
	sum, err := e.svc.RefreshChanged(ctx)
	if err != nil || sum.Profiles != 1 || sum.Shows != 1 {
		t.Fatal(sum, err)
	}
	r := e.rows(t, alice)[1399]
	if r.Episode != 4 || r.JF == nil || !strings.HasPrefix(*r.JF, "ep104") {
		t.Fatalf("%+v", r)
	}
	if c := upNextCard(t, e, "alice", 1399); c == nil || c["playable"] != true || c["jellyfin_id"] != *r.JF {
		t.Fatal(c)
	}
	// Show 500 was not asked about, and its rows were not written again.
	if n := e.f.TMDB.Count("GET /tv/500"); n != 0 {
		t.Fatal(e.f.TMDB.Calls())
	}
	if !e.computedAt(t, alice, 500).Equal(aliceOther) || !e.computedAt(t, bob, 500).Equal(bobAt) {
		t.Fatal("a show whose episodes did not change was written again")
	}
	// The mark is used up.
	if sum, err := e.svc.RefreshChanged(ctx); err != nil || sum.Profiles != 0 {
		t.Fatal(sum, err)
	}
}

// A series gone from Jellyfin's library is a change too: its card stops
// offering to play an item that no longer exists.
func TestAShowLeavingJellyfinIsWorkedOutAgain(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice := e.person(t, "alice")
	library := e.s.App.RW.JFSync
	if _, err := library.Library(ctx); err != nil {
		t.Fatal(err)
	}
	e.watched(t, alice, 1399, 1, 3, time.Hour)
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t, alice)[1399]; r.JF == nil {
		t.Fatalf("%+v", r)
	}
	e.f.Jellyfin.RemoveShow()
	if _, err := library.Library(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RefreshChanged(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t, alice)[1399]; r.Episode != 4 || r.JF != nil {
		t.Fatalf("%+v", r)
	}
}

// An episode unticked (the season page) or a watch removed (a title's
// history): the next changes run moves Up next back to the episode after
// the one now furthest watched, and a show with no watch left loses its row.
func TestAnUnwatchedEpisodeMovesTheNextEpisodeBackAtTheNextChangesRun(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice, bob := e.person(t, "alice"), e.person(t, "bob")
	e.f.TMDB.SetShow(500, "Ended", dates(-100, 10))
	for ep := 1; ep <= 4; ep++ {
		e.watched(t, alice, 500, 1, ep, time.Duration(10-ep)*time.Hour)
	}
	e.watched(t, bob, 500, 1, 2, time.Hour)
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.rows(t, alice)[500]; r.Episode != 5 {
		t.Fatalf("%+v", r)
	}
	bobAt := e.computedAt(t, bob, 500)
	c := e.s.Client("alice", true)
	if r := c.Do(t, http.MethodPost, "/api/v1/title/tv/500/episodes", `{"episodes": [{"season": 1, "episode": 4}], "watched": false}`); r.StatusCode != 200 {
		t.Fatal(r.Body)
	}
	sum, err := e.svc.RefreshChanged(ctx)
	if err != nil || sum.Profiles != 1 {
		t.Fatal(sum, err)
	}
	if r := e.rows(t, alice)[500]; r.Episode != 4 {
		t.Fatalf("%+v", r)
	}
	if card := upNextCard(t, e, "alice", 500); card == nil || card["episode"] != 4.0 {
		t.Fatal(card)
	}
	if !e.computedAt(t, bob, 500).Equal(bobAt) {
		t.Fatal("bob's row written again")
	}
	// Every remaining watch removed from the title's history: no row.
	var ids []string
	rs, err := e.s.Pool.Query(ctx, `SELECT id::text FROM history WHERE user_id = $1 AND tmdb_id = 500`, alice)
	if err != nil {
		t.Fatal(err)
	}
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rs.Close()
	if r := c.Do(t, http.MethodPost, "/api/v1/title/tv/500/unwatch", `{"ids": [`+strings.Join(ids, ",")+`]}`); r.StatusCode != 200 {
		t.Fatal(r.Body)
	}
	if _, err := e.svc.RefreshChanged(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.rows(t, alice)) != 0 {
		t.Fatal(e.rows(t, alice))
	}
}

// A mark made again while a run works (here: between the run reading the
// marks and clearing them) is kept for the next run, not lost with the
// one the run took.
func TestAMarkMadeDuringARunIsKeptForTheNext(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice := e.person(t, "alice")
	e.f.TMDB.SetShow(500, "Ended", dates(-100, 10))
	e.watched(t, alice, 500, 1, 1, time.Hour)
	var seq int64
	if err := e.s.Pool.QueryRow(ctx, `SELECT seq FROM up_next_stale_profiles WHERE user_id = $1`, alice).Scan(&seq); err != nil {
		t.Fatal("a new watch did not mark its profile: ", err)
	}
	// The run's clean-up deletes only the seq it read.
	e.watched(t, alice, 500, 1, 2, 0)
	if err := e.s.App.RW.Q.UpNextClearStale(ctx, store.UpNextClearStaleParams{Users: []int32{alice}, UserSeqs: []int64{seq},
		Shows: []int32{}, ShowSeqs: []int64{}}); err != nil {
		t.Fatal(err)
	}
	if sum, err := e.svc.RefreshChanged(ctx); err != nil || sum.Profiles != 1 {
		t.Fatal(sum, err)
	}
	if r := e.rows(t, alice)[500]; r.Episode != 3 {
		t.Fatalf("%+v", r)
	}
}

// A film's watch changes no next episode: it marks nothing.
func TestAFilmWatchMarksNothing(t *testing.T) {
	e := start(t)
	alice := e.person(t, "alice")
	e.s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, title, watched_at, source) VALUES ($1, 'movie', 603, 'M', now(), 'manual')`, alice)
	if sum, err := e.svc.RefreshChanged(context.Background()); err != nil || sum.Profiles != 0 {
		t.Fatal(sum, err)
	}
}

func TestTMDBFailingStopsTheRunAndKeepsTheRowsItHad(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice := e.person(t, "alice")
	shows := []int{510, 511, 512, 513, 514, 515, 516, 517, 518, 519}
	for i, id := range shows {
		e.f.TMDB.SetShow(id, "Ended", dates(-100, 10))
		e.watched(t, alice, id, 1, 1, time.Duration(i+1)*time.Hour)
	}
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	// TMDB down, and nothing in the cache.
	if err := e.s.KV.Do(ctx, e.s.KV.B().Flushall().Build()).Error(); err != nil {
		t.Fatal(err)
	}
	e.f.TMDB.Reset()
	for _, id := range shows {
		e.f.TMDB.Fail("GET /tv/"+strconv.Itoa(id), http.StatusServiceUnavailable)
	}
	if _, err := e.svc.RefreshAll(ctx); err == nil {
		t.Fatal("a run TMDB failed for is not a failure")
	}
	// It stopped asking after GiveUpAfter failures in a row (the calls
	// already under way, AtOnce at a time, finish).
	if n := e.f.TMDB.Count("GET /tv/"); n < upnext.GiveUpAfter || n > upnext.GiveUpAfter+upnext.AtOnce-1 {
		t.Fatalf("%d calls", n)
	}
	if len(e.rows(t, alice)) != len(shows) {
		t.Fatal("rows lost while TMDB was down", e.rows(t, alice))
	}
}

func TestOneRunAsksAboutAtMostMaxShowsTheNewestFirst(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	alice := e.person(t, "alice")
	for i, id := range []int{520, 521, 522} {
		e.f.TMDB.SetShow(id, "Ended", dates(-100, 10))
		e.watched(t, alice, id, 1, 1, time.Duration(i+1)*time.Hour)
	}
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.s.KV.Do(ctx, e.s.KV.B().Flushall().Build()).Error(); err != nil {
		t.Fatal(err)
	}
	e.f.TMDB.Reset()
	e.svc.SetLimits(nil, 2)
	if _, err := e.svc.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if e.f.TMDB.Count("GET /tv/522") != 0 || detailCalls(e, "GET /tv/520?") != 1 || detailCalls(e, "GET /tv/521?") != 1 {
		t.Fatal(e.f.TMDB.Calls())
	}
	if len(e.rows(t, alice)) != 3 {
		t.Fatal("the show beyond the bound lost its row", e.rows(t, alice))
	}
}

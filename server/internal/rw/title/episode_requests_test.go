package title_test

// Requests of single episodes (POST /request with "episodes"), against the
// fake Sonarr: what reaches Sonarr, how they merge with season and
// whole-show requests, what is kept, and what the season and Requests
// pages then say.

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"movienight/server/internal/episodes"
	"movienight/server/internal/testenv"
)

// liveQuick is live with the request's wait for a new show's episodes
// polling every 20 ms, so a test of the wait takes no seconds.
func liveQuick(t *testing.T) (*testenv.Server, *testenv.Fakes) {
	s, f := live(t)
	s.App.RW.Arr.EpisodesPoll = 20 * time.Millisecond
	return s, f
}

// episodeStatuses is a season page's request status of each episode.
func episodeStatuses(t *testing.T, c *testenv.Client, show, season int) (map[int]any, bool) {
	t.Helper()
	d := ok(t, c, "GET", fmt.Sprintf("/api/v1/title/tv/%d/season/%d", show, season))
	out := map[int]any{}
	for _, x := range d["episodes"].([]any) {
		e := x.(map[string]any)
		out[int(e["number"].(float64))] = e["request"]
	}
	return out, d["can_request"] == true
}

// keptEpisodes is every kept request's episodes column for a show, oldest
// first.
func keptEpisodes(t *testing.T, s *testenv.Server, show int) []string {
	t.Helper()
	rows, err := s.Pool.Query(context.Background(), `SELECT episodes::text FROM requests WHERE tmdb_id = $1 ORDER BY id`, show)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestAnEpisodeRequestAddsTheShowWithOnlyThoseEpisodesWanted(t *testing.T) {
	s, f := liveQuick(t)
	// Sonarr lists a new show's episodes only after its refresh: the
	// request waits for them.
	f.Sonarr.RefreshReads = 3
	alice := s.Client("alice", true)
	r := ok(t, alice, "POST", "/api/v1/title/tv/1399/request",
		`{"episodes": [{"season": 1, "episode": 4}, {"season": 1, "episode": 3}, {"season": 1, "episode": 3}]}`)
	if r["already"] != false || r["state"].(map[string]any)["request"] != "pending" {
		t.Fatal(r)
	}
	eps := r["episodes"].([]any)
	if len(eps) != 2 || eps[0].(map[string]any)["episode"] != 3.0 || eps[0].(map[string]any)["request"] != "pending" {
		t.Fatal("each asked episode's status, sorted, without repeats:", eps)
	}
	// Added with nothing else wanted (Sonarr's "none", no season search),
	// then the two episodes monitored and searched for by id.
	show := f.Sonarr.Show(1399)
	opts := show["addOptions"].(map[string]any)
	if opts["monitor"] != "none" || opts["searchForMissingEpisodes"] != false || show["monitored"] != true {
		t.Fatal(show)
	}
	for _, x := range show["seasons"].([]any) {
		if x.(map[string]any)["monitored"] == true {
			t.Fatal("a season was monitored for an episode request", x)
		}
	}
	for e := 1; e <= 10; e++ {
		on, _ := f.Sonarr.Episode(1399, 1, e)
		if on != (e == 3 || e == 4) {
			t.Fatalf("episode 1x%d monitored %t", e, on)
		}
	}
	cmds := f.Sonarr.Commands
	if len(cmds) != 1 || cmds[0]["name"] != "EpisodeSearch" || len(cmds[0]["episodeIds"].([]any)) != 2 {
		t.Fatal(cmds)
	}
	// Kept as asked, as pairs.
	if got := keptEpisodes(t, s, 1399); len(got) != 1 || got[0] != "[[1, 3], [1, 4]]" {
		t.Fatal(got)
	}
	// The season page says so per episode; the show's page says season 1
	// is wanted (its other episodes can still be asked for).
	st, can := episodeStatuses(t, alice, 1399, 1)
	if !can || st[3] != "pending" || st[4] != "pending" || st[5] != nil {
		t.Fatal(can, st)
	}
	d := ok(t, alice, "GET", "/api/v1/title/tv/1399")
	for _, x := range d["seasons"].([]any) {
		season := x.(map[string]any)
		if want := map[float64]any{1: "pending"}[season["number"].(float64)]; season["status"] != want {
			t.Fatal(season)
		}
	}

	// Asking again for 1x3 is no new request; with 1x5 beside it, only 1x5
	// is new, and only it is kept and searched for.
	if again := ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 1, "episode": 3}]}`); again["already"] != true {
		t.Fatal(again)
	}
	ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 1, "episode": 3}, {"season": 1, "episode": 5}]}`)
	if got := keptEpisodes(t, s, 1399); len(got) != 2 || got[1] != "[[1, 5]]" {
		t.Fatal(got)
	}
	if last := f.Sonarr.Commands[len(f.Sonarr.Commands)-1]; len(last["episodeIds"].([]any)) != 1 {
		t.Fatal(last)
	}
	if f.Sonarr.Count("POST /api/v3/series") != 1 {
		t.Fatal("added twice", f.Sonarr.Calls())
	}

	// The season asked for after: monitored whole, and an episode of it
	// asked for after that is no new request.
	ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"seasons": [1]}`)
	for e := 1; e <= 10; e++ {
		if on, _ := f.Sonarr.Episode(1399, 1, e); !on {
			t.Fatalf("1x%d not wanted after the season was asked for", e)
		}
	}
	if again := ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 1, "episode": 9}]}`); again["already"] != true {
		t.Fatal(again)
	}
}

func TestAnEpisodeOfAShowSonarrHasIsMonitoredWithoutAddingIt(t *testing.T) {
	s, f := liveQuick(t)
	f.Sonarr.Have(1399, nil, []int{1}) // season 1 here, nothing wanted
	alice := s.Client("alice", true)
	// 1x2 has its file: nothing to do, nothing kept, nothing searched.
	if r := ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 1, "episode": 2}]}`); r["already"] != true {
		t.Fatal(r)
	}
	if len(f.Sonarr.Commands) != 0 || len(keptEpisodes(t, s, 1399)) != 0 {
		t.Fatal(f.Sonarr.Commands)
	}
	// 2x1 isn't: monitored and searched for, the show not added again.
	r := ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 2, "episode": 1}]}`)
	if r["already"] != false || f.Sonarr.Count("POST /api/v3/series") != 0 {
		t.Fatal(r, f.Sonarr.Calls())
	}
	if on, _ := f.Sonarr.Episode(1399, 2, 1); !on {
		t.Fatal("2x1 not monitored")
	}
	if on, _ := f.Sonarr.Episode(1399, 2, 2); on {
		t.Fatal("2x2 monitored, not asked for")
	}
	st, _ := episodeStatuses(t, alice, 1399, 1)
	if st[2] != "available" {
		t.Fatal(st)
	}
	// Downloading shows per episode (the request forgot the season's
	// live read, so this is Sonarr's answer now).
	f.Sonarr.DownloadAfterSearch = true
	ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 2, "episode": 7}]}`)
	st, _ = episodeStatuses(t, alice, 1399, 2)
	if st[7] != "processing" || st[1] != "pending" || st[2] != nil {
		t.Fatal(st)
	}
}

func TestAnEpisodeSonarrDoesntListIsRefusedByName(t *testing.T) {
	s, f := liveQuick(t)
	f.Sonarr.Have(1399, nil, nil)
	r := call(t, s.Client("alice", true), http.StatusUnprocessableEntity, "POST", "/api/v1/title/tv/1399/request",
		`{"episodes": [{"season": 1, "episode": 2}, {"season": 1, "episode": 30}]}`)
	if r["detail"] != "Sonarr: doesn't list S01E30 of this show; ask for the season instead" {
		t.Fatal(r)
	}
	// Nothing was monitored, nothing kept.
	if on, _ := f.Sonarr.Episode(1399, 1, 2); on || len(keptEpisodes(t, s, 1399)) != 0 {
		t.Fatal("a refused request changed something")
	}
}

func TestAnEpisodeRequestInDryRunIsKeptAndNothingSent(t *testing.T) {
	e := start(t)
	r := ok(t, e.alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 2, "episode": 1}]}`)
	if r["episodes"].([]any)[0].(map[string]any)["request"] != "dry_run" {
		t.Fatal(r)
	}
	if got := keptEpisodes(t, e.s, 1399); len(got) != 1 || got[0] != "[[2, 1]]" {
		t.Fatal(got)
	}
	if e.f.Sonarr.Count("POST") != 0 || e.f.Sonarr.Count("PUT") != 0 {
		t.Fatal(e.f.Sonarr.Calls())
	}
	call(t, e.alice, 422, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": -1, "episode": 1}]}`)
}

func TestAnEpisodeRequestIsDoneOnceEveryEpisodePlays(t *testing.T) {
	s, _ := liveQuick(t)
	alice := s.Client("alice", true)
	ok(t, alice, "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 1, "episode": 3}, {"season": 1, "episode": 4}]}`)
	mediaStatus := func() any {
		t.Helper()
		items := ok(t, alice, "GET", "/api/v1/requests")["items"].([]any)
		if len(items) != 1 {
			t.Fatal(items)
		}
		c := items[0].(map[string]any)
		if eps := c["request_episodes"].([]any); len(eps) != 2 {
			t.Fatal(c)
		}
		return c["media_status"]
	}
	if got := mediaStatus(); got != "pending" {
		t.Fatal(got)
	}
	// The job's check: one of the two plays here, then both.
	here := map[[2]int]bool{{1, 3}: true}
	files := func(context.Context, int) ([][2]int, error) {
		var out [][2]int
		for k := range here {
			out = append(out, k)
		}
		return out, nil
	}
	done := episodes.NewDone(s.App.RW.Q, files, nil, "", slog.Default())
	if n, err := done.Run(context.Background()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	here[[2]int{1, 4}] = true
	if n, err := done.Run(context.Background()); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if got := mediaStatus(); got != "available" {
		t.Fatal(got)
	}
	// Done is done: the next run reads nothing.
	if n, err := done.Run(context.Background()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestTheShowsPageStillRequestsTheWholeShow(t *testing.T) {
	s, f := liveQuick(t)
	ok(t, s.Client("alice", true), "POST", "/api/v1/title/tv/1399/request", `{"episodes": [{"season": 1, "episode": 3}]}`)
	// "Request all" after: every season but the specials, and every one
	// of their episodes, wanted.
	ok(t, s.Client("alice", true), "POST", "/api/v1/title/tv/1399/request")
	for _, x := range f.Sonarr.Show(1399)["seasons"].([]any) {
		season := x.(map[string]any)
		if (season["seasonNumber"].(float64) > 0) != (season["monitored"] == true) {
			t.Fatal(season)
		}
	}
	if on, _ := f.Sonarr.Episode(1399, 3, 10); !on {
		t.Fatal("3x10 not wanted")
	}
}

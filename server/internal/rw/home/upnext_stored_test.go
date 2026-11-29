package home_test

// Up next with the worker's next episodes (internal/upnext): a show in no
// library gets a card to request its episode, with Sonarr's status for its
// season; one in
// a library plays and gets the episode's name; a new episode is marked and
// comes to the front; one not out yet in the person's zone has no card; a
// kid sees only what is within their limit.

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/upnext"
)

func day(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }

func dates(from, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = day(from + i)
	}
	return out
}

// workOut runs the worker's Up next job once.
func workOut(t *testing.T, s *testenv.Server) {
	t.Helper()
	d := s.App.RW
	svc := upnext.New(d.Q, d.Titles, d.Cache, s.App.Clients, d.Cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := svc.RefreshAll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// sonarrChanged makes the next page read Sonarr afresh (the shared map's
// pulls are stamped; without the stamps the next read pulls at once), as
// the map would after its TTLs.
func sonarrChanged(t *testing.T, s *testenv.Server) {
	t.Helper()
	if err := s.KV.Do(context.Background(), s.KV.B().Del().Key("arr:library:at", "arr:queue:at").Build()).Error(); err != nil {
		t.Fatal(err)
	}
}

func TestUpNextHasTheNextEpisodeOfEveryShowWatchedInALibraryOrNot(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	alice := s.Client("alice", true)
	get(t, alice, "/api/v1/home")
	// Show 500: season 2 came out over the last five days; Alice last
	// watched it ten days ago, at S2E2. In no library.
	f.TMDB.SetShow(500, "Returning Series", dates(-400, 10), append(dates(-5, 5), day(7)))
	watched(t, s, "alice", "episode", 500, n(2), n(2), 10*24*time.Hour)
	// Show 504: its first season requested in Sonarr, watched five days ago.
	f.TMDB.SetShow(504, "Ended", dates(-100, 10))
	watched(t, s, "alice", "episode", 504, n(1), n(1), 5*24*time.Hour)
	f.Sonarr.Have(504, []int{1}, nil)
	sonarrChanged(t, s)
	// Show 508: its next episode is in Movie Night's own library.
	f.TMDB.SetShow(508, "Ended", dates(-100, 10))
	libraryShow(t, s, 508, []int{1, 2})
	watched(t, s, "alice", "episode", 508, n(1), n(1), 6*24*time.Hour)
	// Show 512: the next episode comes out in three days: no card yet.
	f.TMDB.SetShow(512, "Returning Series", []string{day(-20), day(3)})
	watched(t, s, "alice", "episode", 512, n(1), n(1), time.Hour)
	workOut(t, s)
	f.TMDB.Reset()

	got := upNext(t, alice, "shows")
	// The new episode's day (three days ago) is its activity: first.
	if k := keysOf(got); len(k) != 3 || k[0] != "tv:500" || k[1] != "tv:504" || k[2] != "tv:508" {
		t.Fatal(k)
	}
	e := got[0]
	if e["subtitle"] != "S2 · E3 – Episode 3" || e["playable"] != false || e["request"] != nil || e["new"] != true ||
		e["air_date"] != day(-3) || e["still"] != "/st500-2-3.jpg" || e["season"] != 2.0 || e["episode"] != 3.0 || e["title"] != "Show 500" {
		t.Fatal(e)
	}
	if got[1]["playable"] != false || got[1]["request"] != "pending" || got[1]["new"] != false {
		t.Fatal(got[1])
	}
	// The library's card, with the episode's name now.
	if got[2]["playable"] != true || got[2]["subtitle"] != "S1 · E2 – Episode 2" || got[2]["request"] != nil {
		t.Fatal(got[2])
	}
	// Home asked TMDB nothing (the titles were cached by the job's run of
	// the first Home above, or are read from Postgres).
	if n := f.TMDB.Count("GET /tv/"); n > 0 {
		for _, c := range f.TMDB.Calls() {
			t.Log(c)
		}
		t.Fatalf("%d TMDB calls while rendering Up next", n)
	}
	// Downloading its season in Sonarr: processing, with how far. Another
	// season of it being here doesn't make this episode's card "available".
	f.Sonarr.Have(500, []int{2}, []int{1})
	f.Sonarr.Download(500, 2)
	sonarrChanged(t, s)
	if e := upNext(t, alice, "shows")[0]; e["request"] != "processing" || e["download"].(map[string]any)["percent"] != 40.0 {
		t.Fatal(e)
	}
	// Watched since the job ran: the card waits for the job instead of
	// offering the episode just watched.
	watched(t, s, "alice", "episode", 500, n(2), n(3), 0)
	if k := keysOf(upNext(t, alice, "shows")); len(k) != 2 || k[0] != "tv:504" {
		t.Fatal(k)
	}
	if len(upNext(t, alice, "movies")) != 0 {
		t.Fatal("episodes in the films tab")
	}
}

func TestANextEpisodeIsUpNextFromItsDayInThePersonsZone(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	carol, dave := s.Client("carol", true), s.Client("dave", true)
	get(t, carol, "/api/v1/home")
	get(t, dave, "/api/v1/home")
	// It comes out today in Kiritimati (UTC+14), where Carol is; in
	// Honolulu (UTC-10), where Dave is, it is still the day before.
	kir, _ := time.LoadLocation("Pacific/Kiritimati")
	f.TMDB.SetShow(516, "Returning Series", []string{day(-30), time.Now().In(kir).Format("2006-01-02")})
	s.Exec(t, `UPDATE users SET time_zone = 'Pacific/Kiritimati' WHERE username = 'carol'`)
	s.Exec(t, `UPDATE users SET time_zone = 'Pacific/Honolulu' WHERE username = 'dave'`)
	watched(t, s, "carol", "episode", 516, n(1), n(1), 3*24*time.Hour)
	watched(t, s, "dave", "episode", 516, n(1), n(1), 3*24*time.Hour)
	workOut(t, s)
	if k := keysOf(upNext(t, carol, "shows")); len(k) != 1 || k[0] != "tv:516" {
		t.Fatal(k)
	}
	if k := keysOf(upNext(t, dave, "shows")); len(k) != 0 {
		t.Fatal("out before its day where Dave is", k)
	}
}

func TestAKidSeesOnlyNextEpisodesWithinTheirLimit(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	alice, kid := s.Client("alice", true), s.Client("kid", true)
	get(t, alice, "/api/v1/home")
	get(t, kid, "/api/v1/home")
	s.Exec(t, `UPDATE users SET account_id = (SELECT id FROM users WHERE username = 'alice'), is_kid = true, max_age = 7,
		kid_requests = 'approval' WHERE username = 'kid'`)
	// 520 is for everyone (TV-Y), 521 for adults (TV-MA): the fakes'
	// certifications by id.
	f.TMDB.SetShow(520, "Ended", dates(-100, 10))
	f.TMDB.SetShow(521, "Ended", dates(-100, 10))
	watched(t, s, "kid", "episode", 520, n(1), n(1), time.Hour)
	watched(t, s, "kid", "episode", 521, n(1), n(1), time.Hour)
	workOut(t, s)
	got := upNext(t, kid, "shows")
	if k := keysOf(got); len(k) != 1 || k[0] != "tv:520" || got[0]["playable"] != false {
		t.Fatal(k, got)
	}
}

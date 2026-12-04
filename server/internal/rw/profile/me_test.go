package profile_test

import (
	"context"
	"strings"
	"testing"

	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/testenv/fakes"
)

func TestFirstVisitCreatesThePerson(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	me := s.Client("alice", true).Do(t, "GET", "/api/v1/me", nil).Map(t)
	stats := me["stats"].(map[string]any)
	if me["user"] != "alice" || me["email"] != "alice@example.org" || me["is_admin"] != false || stats["movies"] != 0.0 {
		t.Fatal(me)
	}
	limits := me["limits"].(map[string]any)
	features := me["features"].(map[string]any)
	if limits["text_max_chars"] != 5000.0 || limits["batch_max_items"] != 1000.0 || features["requests"] != true ||
		features["dry_run"] != true || len(me["admin_notices"].([]any)) != 0 {
		t.Fatal(me)
	}
}

func TestOwnerIsAdminAndTheAliasIsTheSamePerson(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	owner := s.Client("owner", true)
	if owner.Do(t, "GET", "/api/v1/me", nil).Map(t)["is_admin"] != true {
		t.Fatal("owner is not an admin")
	}
	owner.Do(t, "POST", "/api/v1/title/movie/603/watchlist", nil)
	me := s.Client("owner-alt", true).Do(t, "GET", "/api/v1/me", nil).Map(t)
	if me["user"] != "owner" || me["stats"].(map[string]any)["watchlist"] != 1.0 {
		t.Fatal(me)
	}
}

func TestAdminsSeeTheNoticesAndOthersDont(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	s.Exec(t, `INSERT INTO app_settings (key, value) VALUES ('status:library_sync',
		'{"ok": false, "problem": "Jellyfin didn''t answer", "at": "2026-10-09T18:30:00+00:00", "kept": 1200, "last_good_at": "2026-10-08T18:30:00+00:00"}')`)
	notices := s.Client("owner", true).Do(t, "GET", "/api/v1/me", nil).Map(t)["admin_notices"].([]any)
	if len(notices) != 1 || !strings.Contains(notices[0].(string), "1,200 titles") {
		t.Fatal(notices)
	}
	if n := s.Client("alice", true).Do(t, "GET", "/api/v1/me", nil).Map(t)["admin_notices"].([]any); len(n) != 0 {
		t.Fatal(n)
	}
}

func TestHistoryPagesWithCardsAndEachEpisodesOwnMarks(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	alice := s.Client("alice", true)
	alice.Do(t, "GET", "/api/v1/me", nil)
	// 45 films on 45 days, and one episode with its own heart and rating.
	s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, title, watched_at, source)
		SELECT u.id, 'movie', 600 + n, 'Movie ' || (600 + n), timestamptz '2026-09-01T20:00:00Z' + n * interval '1 day', 'manual'
		FROM users u, generate_series(1, 45) n WHERE u.username = 'alice'`)
	s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source)
		SELECT id, 'episode', 1399, 1, 2, 'Show 1399', '2026-11-01T20:00:00Z', 'manual' FROM users WHERE username = 'alice'`)
	alice.Do(t, "POST", "/api/v1/title/tv/1399/episode/1/2/favorite", nil)
	alice.Do(t, "PUT", "/api/v1/title/tv/1399/episode/1/2/rating", `{"rating": 8}`)
	var first struct {
		Items []struct {
			MediaType       string `json:"media_type"`
			Card            *struct{ Title string }
			EpisodeFavorite bool `json:"episode_favorite"`
			EpisodeRating   *int `json:"episode_rating"`
		}
		More  bool
		Total int
	}
	alice.Do(t, "GET", "/api/v1/history", nil).JSON(t, &first)
	if len(first.Items) != 40 || !first.More || first.Total != 46 {
		t.Fatalf("%d %v %d", len(first.Items), first.More, first.Total)
	}
	ep := first.Items[0]
	if ep.MediaType != "episode" || !ep.EpisodeFavorite || ep.EpisodeRating == nil || *ep.EpisodeRating != 8 || ep.Card.Title != "Show 1399" {
		t.Fatalf("%+v", ep)
	}
	var second struct {
		Items []any
		More  bool
	}
	alice.Do(t, "GET", "/api/v1/history?page=2", nil).JSON(t, &second)
	if len(second.Items) != 6 || second.More {
		t.Fatal(len(second.Items), second.More)
	}
	var shows struct{ Total int }
	alice.Do(t, "GET", "/api/v1/history?media=tv", nil).JSON(t, &shows)
	if shows.Total != 1 {
		t.Fatal(shows.Total)
	}
}

func TestRequestsShowAsCardsAndSayWhatCantBeShown(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	ctx := context.Background()
	alice := s.Client("alice", true)
	alice.Do(t, "GET", "/api/v1/me", nil) // alice exists
	if _, err := s.App.Users.GetOrCreate(ctx, "bob", "", "Bob"); err != nil {
		t.Fatal(err)
	}
	// Bob's film is downloading in Radarr; alice asked for one TMDB
	// doesn't know (not shown, but counted) and, earlier, one that is here.
	f.Radarr.Have(603, false, true)
	f.Radarr.Download(603)
	f.Radarr.Have(604, true, true)
	s.Exec(t, `INSERT INTO requests (user_id, media_type, tmdb_id, status, created_at)
		SELECT id, 'movie', 603, 'requested', '2026-11-01T10:00:00Z' FROM users WHERE username = 'bob'`)
	s.Exec(t, `INSERT INTO requests (user_id, media_type, tmdb_id, status, created_at)
		SELECT id, 'movie', $1, 'requested', '2026-11-01T09:00:00Z' FROM users WHERE username = 'alice'`, fakes.NoSuchTitle)
	s.Exec(t, `INSERT INTO requests (user_id, media_type, tmdb_id, status, created_at)
		SELECT id, 'movie', 604, 'declined', '2026-10-01T09:00:00Z' FROM users WHERE username = 'alice'`)
	type page struct {
		Items []struct {
			Key           string
			RequestStatus string `json:"request_status"`
			MediaStatus   string `json:"media_status"`
			RequestedBy   string `json:"requested_by"`
			RequestedAt   string `json:"requested_at"`
			Progress      *struct{ Percent int }
		}
		Total    int
		NotShown int `json:"not_shown"`
	}
	var got page
	r := alice.Do(t, "GET", "/api/v1/requests", nil)
	r.JSON(t, &got)
	if len(got.Items) != 2 || got.Total != 3 || got.NotShown != 1 {
		t.Fatal(r.Body)
	}
	first, second := got.Items[0], got.Items[1]
	if first.Key != "movie:603" || first.RequestStatus != "requested" || first.MediaStatus != "processing" ||
		first.RequestedBy != "Bob" || first.Progress == nil || first.Progress.Percent != 40 ||
		first.RequestedAt != "2026-11-01T10:00:00.000000+00:00" {
		t.Fatal(r.Body)
	}
	if second.Key != "movie:604" || second.RequestStatus != "declined" || second.MediaStatus != "available" || second.RequestedBy != "alice" {
		t.Fatal(r.Body)
	}
	// Hers only.
	var mine page
	alice.Do(t, "GET", "/api/v1/requests?mine=true", nil).JSON(t, &mine)
	if mine.Total != 2 || len(mine.Items) != 1 || mine.Items[0].Key != "movie:604" {
		t.Fatalf("%+v", mine)
	}
	// Radarr down: the page still shows the requests, without a status.
	f.Radarr.Fail("/api/v3/movie", 500)
	if r := alice.Do(t, "GET", "/api/v1/requests", nil); r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
}

func TestTheRatePromptAsksOnceAndNotNowIsKept(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	alice := s.Client("alice", true)
	if r := alice.Do(t, "GET", "/api/v1/rate-prompt", nil); r.Body != `{"item":null}` {
		t.Fatal(r.Body)
	}
	alice.Do(t, "POST", "/api/v1/title/movie/603/watched", `{}`)
	item := alice.Do(t, "GET", "/api/v1/rate-prompt", nil).Map(t)["item"].(map[string]any)
	if item["key"] != "movie:603" || item["title"] != "Movie 603" || item["poster"] != "/p603.jpg" {
		t.Fatal(item)
	}
	alice.Do(t, "POST", "/api/v1/rate-prompt/dismiss", `{"key": "movie:603"}`)
	if r := alice.Do(t, "GET", "/api/v1/rate-prompt", nil); r.Body != `{"item":null}` {
		t.Fatal(r.Body)
	}
	if r := alice.Do(t, "POST", "/api/v1/rate-prompt/dismiss", `{"key": "nonsense"}`); r.StatusCode != 422 {
		t.Fatal(r.StatusCode)
	}
}

// A job retried by itself (the search catalog, the IMDb ratings) whose
// latest run failed is a notice until a run works; an older failure under
// a run that since worked, a job never retried, and a partly read catalog
// build that the retry notice covers are not repeated.
func TestAdminsSeeAJobBeingRetried(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	s.Exec(t, `INSERT INTO job_runs (job, due_at, finished_at, error, worker, attempts, retry_at) VALUES
		('catalog', '2026-11-29T03:00:00Z', '2026-12-04T10:00:00Z', 'search catalog: no title could be read from TMDB', 'w', 3, '2026-12-04T10:15:00Z'),
		('imdb', '2026-12-03T02:30:00Z', '2026-12-03T02:31:00Z', 'IMDb down', 'w', 1, '2026-12-03T02:32:00Z'),
		('imdb', '2026-12-04T02:30:00Z', '2026-12-04T02:31:00Z', NULL, 'w', 1, NULL),
		('plays', '2026-12-04T10:00:00Z', '2026-12-04T10:00:01Z', 'Jellyfin down', 'w', 1, NULL)`)
	s.Exec(t, `INSERT INTO app_settings (key, value) VALUES ('catalog_status', '{"at": "2026-12-04T10:00:00Z", "titles": 0, "failed_pages": 90}')`)
	notices := s.Client("owner", true).Do(t, "GET", "/api/v1/me", nil).Map(t)["admin_notices"].([]any)
	if len(notices) != 1 {
		t.Fatal(notices)
	}
	n := notices[0].(string)
	for _, want := range []string{"search catalog build", "failed 3 times", "no title could be read from TMDB", "tries again by itself at"} {
		if !strings.Contains(n, want) {
			t.Fatalf("%q lacks %q", n, want)
		}
	}
	// A try under way: said so, and only finished tries count as failed.
	s.Exec(t, `UPDATE job_runs SET finished_at = NULL, attempts = 4 WHERE job = 'catalog'`)
	n = s.Client("owner", true).Do(t, "GET", "/api/v1/me", nil).Map(t)["admin_notices"].([]any)[0].(string)
	if !strings.Contains(n, "failed 3 times") || !strings.Contains(n, "being tried again now") {
		t.Fatal(n)
	}
	// It worked: the notice goes.
	s.Exec(t, `UPDATE job_runs SET finished_at = now(), error = NULL, retry_at = NULL WHERE job = 'catalog'`)
	if n := s.Client("owner", true).Do(t, "GET", "/api/v1/me", nil).Map(t)["admin_notices"].([]any); len(n) != 0 {
		t.Fatal(n)
	}
}

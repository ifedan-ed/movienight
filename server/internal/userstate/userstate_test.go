package userstate_test

import (
	"context"
	"strings"
	"testing"

	"movienight/server/internal/store"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/titles"
)

func TestStateIsReadForThePagesTitlesOnly(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	s.SeedLibrary(t)
	s.Exec(t, `INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'alice', false, now()), (2, 'bob', false, now())`)
	// Two watches of movie 603 on one New York evening (a manual mark and a
	// Jellyfin play: 23:30 and 03:00 UTC the next day are the same local
	// day), one more a week later; three distinct episodes of show 1399, one
	// of them twice; bob's watch does not count for alice.
	s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source) VALUES
		(1, 'movie', 603, NULL, NULL, 'Movie 603', '2026-10-01T23:30:00Z', 'manual'),
		(1, 'movie', 603, NULL, NULL, 'Movie 603', '2026-10-02T03:00:00Z', 'jellyfin'),
		(1, 'movie', 603, NULL, NULL, 'Movie 603', '2026-10-09T20:00:00Z', 'manual'),
		(1, 'episode', 1399, 1, 1, 'Show 1399', '2026-10-01T20:00:00Z', 'manual'),
		(1, 'episode', 1399, 1, 1, 'Show 1399', '2026-10-05T20:00:00Z', 'manual'),
		(1, 'episode', 1399, 1, 2, 'Show 1399', '2026-10-01T20:00:00Z', 'manual'),
		(1, 'episode', 1399, 2, 1, 'Show 1399', '2026-10-01T20:00:00Z', 'manual'),
		(2, 'movie', 604, NULL, NULL, 'Movie 604', '2026-10-01T20:00:00Z', 'manual')`)
	s.Exec(t, `INSERT INTO watchlist (user_id, media_type, tmdb_id, added_at, source, removed_at) VALUES
		(1, 'movie', 604, now(), 'app', NULL), (1, 'movie', 605, now(), 'app', now())`)
	s.Exec(t, `INSERT INTO user_ratings (user_id, media_type, tmdb_id, rating, rated_at, source) VALUES (1, 'tv', 1399, 9, now(), 'app')`)
	s.Exec(t, `INSERT INTO favorites (user_id, media_type, tmdb_id, added_at, source) VALUES (1, 'movie', 603, now(), 'app')`)

	st, err := s.App.RW.State.Load(context.Background(), store.User{ID: 1}, []string{"movie:603", "tv:1399", "movie:604", "movie:605", "nonsense"})
	if err != nil {
		t.Fatal(err)
	}
	m603, s1399, m604, m605 := st.Of("movie", 603), st.Of("tv", 1399), st.Of("movie", 604), st.Of("movie", 605)
	if m603.Watched != 2 || !m603.Favorite || !m603.InLibrary || *m603.JellyfinID != strings.Repeat("a", 32) {
		t.Fatalf("movie 603: %+v", m603)
	}
	if !strings.HasSuffix(*m603.JellyfinURL, "/web/#/details?id="+strings.Repeat("a", 32)) {
		t.Fatal(*m603.JellyfinURL)
	}
	if s1399.Watched != 3 || s1399.Rating == nil || *s1399.Rating != 9 || !s1399.InLibrary {
		t.Fatalf("show 1399: %+v", s1399)
	}
	if !m604.Watchlist || m604.Watched != 0 || m605.Watchlist {
		t.Fatalf("604 %+v 605 %+v", m604, m605)
	}
}

func TestTheStateQueryUsesItsIndexes(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	plan := s.Explain(t, store.StateForTitlesSQL, []string{"movie", "tv"}, []int32{603, 1399}, int32(1), "America/New_York", false)
	// A kid's page reads the age ratings too: by key, never the whole cache.
	kid := s.Explain(t, store.StateForTitlesSQL, []string{"movie", "tv"}, []int32{603, 1399}, int32(1), "America/New_York", true)
	if strings.Contains(kid, "Seq Scan on titles") || !strings.Contains(kid, "titles_pkey") {
		t.Errorf("a kid's page reads the titles whole:\n%s", kid)
	}
	for _, table := range []string{"history", "watchlist", "user_ratings", "favorites", "library_items", "media_files"} {
		if strings.Contains(plan, "Seq Scan on "+table) {
			t.Errorf("%s is scanned whole:\n%s", table, plan)
		}
	}
	if !strings.Contains(plan, "ix_history_user_tmdb") {
		t.Errorf("history is not read by person and title:\n%s", plan)
	}
	// The libraries are looked up by title, not read whole.
	if !strings.Contains(plan, "ix_media_files_title") || strings.Contains(plan, "(tmdb_id IS NOT NULL)") {
		t.Errorf("the library is not read by title:\n%s", plan)
	}
}

func TestRadarrAndSonarrStatusIsPulledOnceAndSharedByEveryPage(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	s.Exec(t, `INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'alice', false, now())`)
	f.Radarr.Have(603, false, true)
	f.Radarr.Download(603)
	f.Sonarr.Have(1399, []int{1, 2, 3}, []int{1, 2, 3})
	f.Sonarr.Have(1400, []int{2}, []int{1})
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		st, err := s.App.RW.State.Load(ctx, store.User{ID: 1}, []string{"movie:603", "tv:1399", "tv:1400", "movie:1"})
		if err != nil {
			t.Fatal(err)
		}
		m, done, part, none := st.Of("movie", 603), st.Of("tv", 1399), st.Of("tv", 1400), st.Of("movie", 1)
		if m.Request == nil || *m.Request != "processing" || m.Progress == nil || m.Progress.Percent != 40 {
			t.Fatalf("603: %+v", m)
		}
		// Sonarr has every season: available (the library shows it by its
		// next scan).
		if done.Request == nil || *done.Request != "available" || done.InLibrary {
			t.Fatalf("1399: %+v", done)
		}
		if part.Request == nil || *part.Request != "partial" || none.Request != nil {
			t.Fatalf("1400: %+v, 1: %+v", part, none)
		}
	}
	// One pull of each list and each queue for five pages.
	if n := f.Radarr.Count("GET /api/v3/movie"); n != 1 {
		t.Fatalf("Radarr's films were read %d times for five pages", n)
	}
	if n := f.Sonarr.Count("GET /api/v3/series"); n != 1 {
		t.Fatalf("Sonarr's shows were read %d times for five pages", n)
	}
	if n := f.Radarr.Count("GET /api/v3/queue"); n != 1 {
		t.Fatalf("Radarr's queue was read %d times for five pages", n)
	}
}

func TestAKidsCardsKeepOnlyTitlesWithinItsLimit(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	s.Exec(t, `INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'parent', false, now())`)
	s.Exec(t, `INSERT INTO users (id, username, is_admin, created_at, account_id, is_kid, max_age)
		VALUES (2, 'parent~kid', false, now(), 1, true, 10)`)
	ctx := context.Background()
	// 120 is G and 122 PG in the fake TMDB, 121 R; 9000001 TMDB doesn't know.
	keys := []string{"movie:120", "movie:121", "movie:122", "movie:9000001"}
	metas, err := s.App.RW.Titles.Ensure(ctx, keys, len(keys))
	if err != nil {
		t.Fatal(err)
	}
	ordered := []*titles.Meta{metas["movie:120"], metas["movie:121"], metas["movie:122"]}
	kid, err := s.App.RW.Titles.GetMany(ctx, []string{"movie:120"})
	if err != nil || kid["movie:120"].MinAge == nil || *kid["movie:120"].MinAge != 0 || !kid["movie:120"].AgesRead {
		t.Fatalf("the age rating wasn't kept with the title: %+v %v", kid["movie:120"], err)
	}
	ten := int16(10)
	st, err := s.App.RW.State.Load(ctx, store.User{ID: 2, IsKid: true, MaxAge: &ten}, keys)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, c := range st.Cards(ordered) {
		got = append(got, c.TMDBID)
	}
	if len(got) != 2 || got[0] != 120 || got[1] != 122 {
		t.Fatalf("a kid up to 10 got %v", got)
	}
	if st.Allowed("movie", 9000001) {
		t.Fatal("a title with no rating is allowed on a kid's profile")
	}
	// The parent: everything, and no age query branch.
	st, err = s.App.RW.State.Load(ctx, store.User{ID: 1}, keys)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(st.Cards(ordered)); n != 3 {
		t.Fatalf("the parent got %d cards", n)
	}
}

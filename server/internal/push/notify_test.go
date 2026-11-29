package push_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"

	"movienight/server/internal/push"
	"movienight/server/internal/store"
	"movienight/server/internal/testbase"
)

// sent keeps what the notifier sent, by token.
type sent struct {
	mu   sync.Mutex
	msgs map[string][]push.Message
}

func (s *sent) Send(_ context.Context, token string, _ bool, m push.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.msgs == nil {
		s.msgs = map[string][]push.Message{}
	}
	s.msgs[token] = append(s.msgs[token], m)
	return nil
}

func TestEachKindGoesOnceToTheRightPhonesAndCanBeSwitchedOff(t *testing.T) {
	pool, kv := testbase.Conns(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// One account (1) with a grown-up profile (2) and a kid (3); a phone on
	// each, and a phone of another account (4).
	exec(`INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'home', false, now()), (4, 'other', false, now())`)
	exec(`INSERT INTO users (id, username, is_admin, account_id, created_at) VALUES (2, 'home~a', false, 1, now())`)
	exec(`INSERT INTO users (id, username, is_admin, account_id, is_kid, max_age, kid_requests, created_at) VALUES (3, 'home~k', false, 1, true, 10, 'approval', now())`)
	exec(`INSERT INTO app_tokens (id, user_id, profile_id, name, token_hash, scope, created_at) VALUES
		(10, 1, 2, 'grown-up phone', 'h10', 'app', now()), (11, 1, 3, 'kid phone', 'h11', 'app', now()), (12, 4, NULL, 'other', 'h12', 'app', now())`)
	exec(`INSERT INTO push_devices (app_token_id, platform, token) VALUES (10, 'ios', 'grown'), (11, 'ios', 'kid'), (12, 'ios', 'other')`)
	exec(`INSERT INTO titles (key, media_type, tmdb_id, title, detailed, fetched_at) VALUES ('movie:508947', 'movie', 508947, 'Turning Red', false, now()), ('tv:1396', 'tv', 1396, 'Breaking Bad', false, now())`)
	// The kid asked; the kid's request of a film arrived in a library after.
	exec(`INSERT INTO request_approvals (id, profile_id, media_type, tmdb_id) VALUES (5, 3, 'movie', 508947)`)
	exec(`INSERT INTO requests (id, user_id, media_type, tmdb_id, status, created_at) VALUES (6, 3, 'movie', 508947, 'requested', now() - interval '1 hour')`)
	exec(`INSERT INTO media_libraries (id, name, kind, paths) VALUES (1, 'Films', 'movies', '{/m}')`)
	exec(`INSERT INTO media_files (library_id, path, size, mtime, probe, media_type, parsed_title, tmdb_id) VALUES (1, '/m/tr.mkv', 1, 1, '{}', 'movie', 'Turning Red', 508947)`)
	// A new episode of a show the grown-up watches, out today.
	exec(`INSERT INTO up_next_episodes (user_id, tmdb_id, season, episode, name, air_date, is_new) VALUES (2, 1396, 5, 9, 'Blood Money', current_date, true)`)

	s := &sent{}
	n := push.NewNotifier(store.New(pool), s, kv, slog.New(slog.NewTextHandler(io.Discard, nil)))
	sum, err := n.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Approvals != 1 || sum.Arrivals != 1 || sum.Episodes != 1 {
		t.Fatalf("told %+v", sum)
	}
	if g := s.msgs["grown"]; len(g) != 2 || g[0].Category != "MN_APPROVAL" || g[0].Data["approval_id"] != int32(5) || g[1].Title != "Breaking Bad" {
		t.Errorf("the grown-up's phone got %+v", g)
	}
	if k := s.msgs["kid"]; len(k) != 1 || k[0].Title != "Ready to watch" || k[0].Link != "movienight://title/movie/508947" {
		t.Errorf("the kid's phone got %+v", k)
	}
	if len(s.msgs["other"]) != 0 {
		t.Error("another account's phone was told")
	}

	// Once only.
	s.msgs = nil
	if sum, _ := n.Run(ctx); sum.Sent != 0 {
		t.Errorf("told again: %+v", sum)
	}

	// A TV asking to sign in to the account: the grown-up, once a minute,
	// unless the grown-up switched TVs off.
	n.TVWantsIn(ctx, "home", "Living room TV", "ABCD2345")
	n.TVWantsIn(ctx, "home", "Living room TV", "WXYZ6789")
	n.TVWantsIn(ctx, "nobody", "TV", "ABCD2345")
	if g := s.msgs["grown"]; len(g) != 1 || g[0].Body != "Living room TV · ABCD-2345" || g[0].Data["code"] != "ABCD2345" || len(s.msgs["kid"]) != 0 {
		t.Errorf("TV: %+v", s.msgs)
	}
	exec(`INSERT INTO push_prefs (user_id, tv) VALUES (2, false)`)
	exec(`DELETE FROM push_told_episodes`)
	kv.Do(ctx, kv.B().Del().Key("push:tv:1").Build())
	s.msgs = nil
	n.TVWantsIn(ctx, "home", "Living room TV", "ABCD2345")
	if len(s.msgs["grown"]) != 0 {
		t.Error("told a profile that switched TVs off")
	}
	exec(`UPDATE push_prefs SET episodes = false WHERE user_id = 2`)
	if sum, _ := n.Run(ctx); len(s.msgs["grown"]) != 0 || sum.Episodes != 1 {
		t.Errorf("episodes switched off: %+v %+v", sum, s.msgs)
	}
}

// An episode request tells its requester once its episodes are all here
// (done_at), never because another episode of the show landed; a whole-show
// request still goes on any episode.
func TestEpisodeRequestsWaitForTheirOwnEpisodes(t *testing.T) {
	pool, kv := testbase.Conns(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'home', false, now())`)
	exec(`INSERT INTO app_tokens (id, user_id, name, token_hash, scope, created_at) VALUES (10, 1, 'phone', 'h10', 'app', now())`)
	exec(`INSERT INTO push_devices (app_token_id, platform, token) VALUES (10, 'ios', 'phone')`)
	exec(`INSERT INTO media_libraries (id, name, kind, paths) VALUES (1, 'Shows', 'shows', '{/s}')`)
	// An episode request (S1 E3) and, of another show, a whole-show request.
	exec(`INSERT INTO requests (id, user_id, media_type, tmdb_id, status, episodes, created_at)
		VALUES (1, 1, 'tv', 100, 'requested', '[{"season":1,"episode":3}]', now() - interval '1 hour'),
		       (2, 1, 'tv', 200, 'requested', '[]', now() - interval '1 hour')`)
	// Another episode of each show lands.
	exec(`INSERT INTO media_files (library_id, path, size, mtime, probe, media_type, parsed_title, season, episode, tmdb_id)
		VALUES (1, '/s/a.mkv', 1, 1, '{}', 'tv', 'A', 1, 5, 100), (1, '/s/b.mkv', 1, 1, '{}', 'tv', 'B', 1, 1, 200)`)

	s := &sent{}
	n := push.NewNotifier(store.New(pool), s, kv, slog.New(slog.NewTextHandler(io.Discard, nil)))
	sum, err := n.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Arrivals != 1 || len(s.msgs["phone"]) != 1 || s.msgs["phone"][0].Link != "movienight://title/tv/200" {
		t.Fatalf("before its episode: %+v %+v", sum, s.msgs)
	}
	// The worker marks the episode request done: now it is news.
	exec(`UPDATE requests SET done_at = now() WHERE id = 1`)
	s.msgs = nil
	if sum, _ := n.Run(ctx); sum.Arrivals != 1 || s.msgs["phone"][0].Link != "movienight://title/tv/100" {
		t.Errorf("after done_at: %+v %+v", sum, s.msgs)
	}
}

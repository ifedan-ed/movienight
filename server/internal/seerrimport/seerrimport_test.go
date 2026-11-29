package seerrimport_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"movienight/server/internal/seerrimport"
	"movienight/server/internal/testbase"
)

// seerr is a stand-in for Seerr's GET /api/v1/request, paged as Seerr
// pages it, with its request shape.
func seerr(t *testing.T, reqs []map[string]any) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "seerr-key" || r.URL.Path != "/api/v1/request" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		take, _ := strconv.Atoi(r.URL.Query().Get("take"))
		skip, _ := strconv.Atoi(r.URL.Query().Get("skip"))
		end := min(len(reqs), skip+take)
		page := []map[string]any{}
		if skip < end {
			page = reqs[skip:end]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"pageInfo": map[string]any{"pages": 1, "results": len(reqs)}, "results": page})
	}))
	t.Cleanup(s.Close)
	return s
}

func req(id, status, user int, media string, tmdb int, at string, seasons ...int) map[string]any {
	ss := []map[string]any{}
	for _, n := range seasons {
		ss = append(ss, map[string]any{"id": n + 100, "seasonNumber": n, "status": 2})
	}
	return map[string]any{"id": id, "status": status, "createdAt": at, "updatedAt": at, "type": media, "is4k": false,
		"media":   map[string]any{"id": id + 1000, "tmdbId": tmdb, "tvdbId": nil, "mediaType": media, "status": 5},
		"seasons": ss, "requestedBy": map[string]any{"id": user, "displayName": "Seerr user " + strconv.Itoa(user)}}
}

func TestSeerrsHistoryIsImportedOnceAndToTheRightPeople(t *testing.T) {
	pool, _ := testbase.Conns(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'dan', true, now()), (2, 'ada', false, now()), (3, 'kid', false, now())`)
	exec(`INSERT INTO seerr_user_map (seerr_user_id, user_id) VALUES (1, 1)`)
	// Made here through Seerr before (request 11): the row names the kid's
	// profile, which Seerr knew only as the account's user. It keeps the kid.
	exec(`INSERT INTO requests (user_id, media_type, tmdb_id, status, seerr_request_id, created_at)
		VALUES (3, 'movie', 603, 'requested', 11, now())`)
	s := seerr(t, append([]map[string]any{
		req(11, 5, 1, "movie", 603, "2025-01-02T10:00:00.000Z"),
		req(12, 2, 1, "tv", 1399, "2025-01-03T10:00:00.000Z", 1, 2),
		req(13, 3, 1, "movie", 604, "2025-01-04T10:00:00.000Z"),
		req(14, 1, 1, "movie", 605, "2025-01-05T10:00:00.000Z"), // waiting for approval: never sent
		req(15, 2, 7, "movie", 606, "2025-01-06T10:00:00.000Z"), // Seerr user 7: nobody here yet
		req(16, 2, 1, "movie", 0, "2025-01-07T10:00:00.000Z"),   // no TMDB id
	}, manyFor(1, 150)...))
	o := seerrimport.Options{URL: s.URL, APIKey: "seerr-key", DryRun: true}
	rep, err := seerrimport.Run(ctx, pool, http.DefaultClient, o)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Read != 156 || rep.Added != 152 || rep.Updated != 1 || rep.Waiting != 1 || rep.NoTitle != 1 || rep.Unmapped[7] != 1 {
		t.Fatalf("%+v", rep)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM requests`).Scan(&n)
	if n != 1 {
		t.Fatal("-dry wrote", n)
	}
	var out strings.Builder
	rep.Write(&out, true)
	if !strings.Contains(out.String(), "Seerr user 7 (Seerr user 7): 1 requests not imported") || !strings.Contains(out.String(), "-map 7=USERNAME") {
		t.Fatal(out.String())
	}

	// For real, with Seerr user 7 named; twice: the second adds nothing.
	o.DryRun, o.Map = false, map[int]string{7: "ada"}
	for i := 0; i < 2; i++ {
		rep, err = seerrimport.Run(ctx, pool, http.DefaultClient, o)
		if err != nil {
			t.Fatal(err)
		}
	}
	if rep.Added != 0 || rep.Updated != 154 || len(rep.Unmapped) != 0 {
		t.Fatalf("second run: %+v", rep)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM requests`).Scan(&n)
	if n != 154 {
		t.Fatal(n)
	}
	var who int32
	var seasons []int32
	var status, at string
	_ = pool.QueryRow(ctx, `SELECT user_id, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM requests WHERE seerr_request_id = 11`).Scan(&who, &at)
	if who != 3 || at != "2025-01-02" {
		t.Fatal("the row made here lost its profile or kept its own time", who, at)
	}
	_ = pool.QueryRow(ctx, `SELECT user_id, seasons, status FROM requests WHERE seerr_request_id = 12`).Scan(&who, &seasons, &status)
	if who != 1 || len(seasons) != 2 || seasons[1] != 2 || status != "requested" {
		t.Fatal(who, seasons, status)
	}
	_ = pool.QueryRow(ctx, `SELECT status FROM requests WHERE seerr_request_id = 13`).Scan(&status)
	_ = pool.QueryRow(ctx, `SELECT user_id FROM requests WHERE seerr_request_id = 15`).Scan(&who)
	if status != "declined" || who != 2 {
		t.Fatal(status, who)
	}
	// A -map naming nobody is refused before anything is written.
	o.Map = map[int]string{7: "nobody"}
	if _, err := seerrimport.Run(ctx, pool, http.DefaultClient, o); err == nil || !strings.Contains(err.Error(), "no user or profile") {
		t.Fatal(err)
	}
	// A wrong key is Seerr's refusal, said.
	o.Map, o.APIKey = nil, "wrong"
	if _, err := seerrimport.Run(ctx, pool, http.DefaultClient, o); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatal(err)
	}
}

// manyFor is n approved film requests by one Seerr user, so the import
// reads more than one page.
func manyFor(user, n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = req(1000+i, 2, user, "movie", 20000+i, "2025-02-01T10:00:00.000Z")
	}
	return out
}

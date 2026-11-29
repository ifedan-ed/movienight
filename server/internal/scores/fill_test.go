package scores_test

// The background fill of outside scores, against the fake MDBList (its
// allowance, batch lookups, refusals and failures) over real HTTP, through
// the real client, and the real Postgres.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/valkey-io/valkey-go"

	"movienight/server/internal/clients"
	"movienight/server/internal/scores"
	"movienight/server/internal/settings"
	"movienight/server/internal/store"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv/fakes"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type env struct {
	pool   *pgxpool.Pool
	kv     valkey.Client
	mdb    *fakes.MDBList
	client *clients.MDBList
	f      *scores.Filler
	// clock is the fill's "now"; a test moves it to start MDBList's next day.
	clock time.Time
}

func start(t *testing.T, share int, catalog scores.CatalogKeys) *env {
	t.Helper()
	pool, kv := testbase.Conns(t)
	e := &env{pool: pool, kv: kv, mdb: fakes.NewMDBList(t), clock: time.Now()}
	e.client = clients.NewMDBList(clients.Upstream(), e.mdb.URL, "k", kv, quiet)
	e.f = scores.NewFiller(pool, e.client, settings.New(store.New(pool)), share, catalog, quiet)
	scores.SetPause(e.f, 0)
	scores.SetClock(e.f, func() time.Time { return e.clock })
	return e
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (e *env) fill(t *testing.T) scores.Summary {
	t.Helper()
	sum, err := e.f.Fill(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// known puts titles in the titles table (the "known" phase), films by
// default, "tv:<id>" for shows, each with the given TMDB vote count.
func (e *env) known(t *testing.T, votes int, keys ...string) {
	t.Helper()
	for _, k := range keys {
		media, id := "movie", 0
		if strings.HasPrefix(k, "tv:") {
			media = "tv"
		}
		fmt.Sscanf(k[strings.Index(k, ":")+1:], "%d", &id)
		e.exec(t, `INSERT INTO titles (key, media_type, tmdb_id, title, vote_count, detailed, fetched_at)
			VALUES ($1::text, $2, $3, $1::text, $4, true, now())`, k, media, id, votes)
	}
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// batches is the fake's batch lookups as "movie 1 2", "show 3".
func (e *env) batches() []string {
	var out []string
	for _, b := range e.mdb.BatchesSoFar() {
		out = append(out, strings.Join(b, " "))
	}
	return out
}

func TestTheLibraryFirstThenWhatWasWatchedThenKnownTitlesThenTheCatalog(t *testing.T) {
	e := start(t, 70, func(context.Context) ([]string, error) {
		// The catalog's order, and a title an earlier phase already did.
		return []string{"tv:80", "movie:70", "movie:51"}, nil
	})
	// Library: film 10 added before show 20 and film 11; film 10 is a
	// known title too (asked once only).
	e.exec(t, `INSERT INTO library_items (jellyfin_id, media_type, tmdb_id, title, date_added, synced_at) VALUES
		('a', 'movie', 10, 'Ten', now() - interval '2 days', now()),
		('b', 'tv', 20, 'Twenty', now() - interval '1 day', now()),
		('c', 'movie', 11, 'Eleven', now(), now())`)
	// Watched: film 30 last week, an episode of show 40, and film 31 started.
	e.exec(t, `INSERT INTO users (id, username, is_admin, created_at) VALUES (1, 'alice', false, now())`)
	e.exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, title, watched_at, source) VALUES
		(1, 'movie', 30, 'Thirty', now() - interval '7 days', 'manual'),
		(1, 'episode', 40, 'Forty', now() - interval '1 day', 'manual')`)
	e.exec(t, `INSERT INTO watch_progress (user_id, key, media_type, tmdb_id, updated_at) VALUES (1, 'movie:31', 'movie', 31, now())`)
	// Known: the most voted on first.
	e.known(t, 5, "movie:10", "movie:50")
	e.known(t, 900, "movie:51")
	e.known(t, 1, "tv:60")

	sum := e.fill(t)
	want := []string{"movie 11 10", "show 20", "movie 31 30", "show 40", "movie 51 50", "show 60", "movie 70", "show 80"}
	if got := e.batches(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("asked in this order:\n%v\nwant\n%v", got, want)
	}
	if sum.Stopped != "done" || sum.Requests != 8 || sum.Asked != 11 || sum.Saved != 11 || sum.Unknown != 0 {
		t.Fatalf("%+v", sum)
	}
	if n := e.count(t, `SELECT count(*) FROM title_extras WHERE rt_critics = 83 AND imdb_rating = 8.7 AND NOT mdblist_unknown`); n != 11 {
		t.Fatal("scores saved:", n)
	}
	// Everything fresh: the next run asks MDBList nothing at all.
	e.mdb.Reset()
	if sum := e.fill(t); sum.Requests != 0 || sum.Stopped != "done" || len(e.mdb.Calls()) != 0 {
		t.Fatal(sum, e.mdb.Calls())
	}
	// A week on, the library is refreshed first again.
	e.exec(t, `UPDATE title_extras SET fetched_at = now() - interval '8 days'`)
	e.exec(t, `UPDATE title_extras SET fetched_at = now() - interval '9 days' WHERE key = 'movie:50'`)
	e.f.Fill(context.Background())
	if got := e.batches()[8]; got != "movie 11 10" {
		t.Fatal("first after a week:", got)
	}
	if got := e.batches()[12]; got != "movie 50 51" { // the longest since asked first
		t.Fatal("known after a week:", got)
	}
}

func TestTheFillKeepsToItsShareAndCarriesOnTheNextDay(t *testing.T) {
	e := start(t, 70, nil)
	// A batch costing one request a title (MDBList's documentation leaves
	// it open), 10 requests a day: the fill may spend 7 of them.
	e.mdb.BatchCostsPerTitle = true
	reset := e.clock.Add(time.Hour)
	e.mdb.SetAllowance(10, 10, reset)
	var keys []string
	for i := 1; i <= 20; i++ {
		keys = append(keys, fmt.Sprintf("movie:%d", i))
	}
	e.known(t, 1, keys...)

	sum := e.fill(t)
	if sum.Stopped != "share" || sum.Asked != 7 || e.mdb.Left() != 3 || sum.Left != 3 || !sum.Reset.Equal(reset.Truncate(time.Second)) {
		t.Fatalf("%+v, %d left at MDBList", sum, e.mdb.Left())
	}
	// Later the same day (another worker, after a restart): the kept count
	// says the share is used, and MDBList is not asked at all.
	e.mdb.Reset()
	if sum := e.fill(t); sum.Stopped != "share" || sum.Requests != 0 || len(e.mdb.Calls()) != 0 {
		t.Fatal(sum, e.mdb.Calls())
	}
	// The three left are for title pages: one opened now is answered.
	if info, err := e.client.MediaInfo(context.Background(), "movie", 603); err != nil || info == nil {
		t.Fatal("a title page's lookup after the fill's share:", info, err)
	}
	// MDBList's next day: the fill reads the new count and carries on.
	e.clock = reset.Add(time.Minute)
	e.mdb.SetAllowance(10, 10, reset.Add(24*time.Hour))
	sum = e.fill(t)
	if sum.Stopped != "share" || sum.Asked != 7 || e.mdb.Count("GET /user") != 1 {
		t.Fatalf("%+v %v", sum, e.mdb.Calls())
	}
	if n := e.count(t, `SELECT count(*) FROM title_extras`); n != 14 {
		t.Fatal("titles with scores after two days:", n)
	}
}

func TestABatchCostingOneRequestCoversManyTitles(t *testing.T) {
	e := start(t, 70, nil)
	e.mdb.SetAllowance(10, 10, e.clock.Add(time.Hour))
	var keys []string
	for i := 1; i <= 500; i++ {
		keys = append(keys, fmt.Sprintf("movie:%d", i))
	}
	e.known(t, 1, keys...)
	// Planned as one request a title until measured (7 titles), then the
	// measured cost lets each batch grow to MDBList's 200.
	sum := e.fill(t)
	sizes := []int{}
	for _, b := range e.mdb.BatchesSoFar() {
		sizes = append(sizes, len(b)-1)
	}
	if fmt.Sprint(sizes) != "[7 42 200 200 51]" || sum.Stopped != "done" || sum.Asked != 500 || e.mdb.Left() != 5 {
		t.Fatalf("%v %+v, %d left", sizes, sum, e.mdb.Left())
	}
}

func TestATitleMDBListDoesntKnowIsAskedAgainOnlyAfterALongWhile(t *testing.T) {
	e := start(t, 70, nil)
	unknown := fmt.Sprintf("movie:%d", fakes.NoSuchTitle+1)
	e.known(t, 1, "movie:603", unknown)
	if sum := e.fill(t); sum.Saved != 1 || sum.Unknown != 1 {
		t.Fatal(sum)
	}
	if n := e.count(t, `SELECT count(*) FROM title_extras WHERE key = $1 AND mdblist_unknown`, unknown); n != 1 {
		t.Fatal("not recorded as unknown")
	}
	// A week on: the known title is due again, the unknown one isn't.
	e.exec(t, `UPDATE title_extras SET fetched_at = now() - interval '8 days'`)
	e.mdb.Reset()
	if sum := e.fill(t); sum.Asked != 1 || e.batches()[1] != "movie 603" {
		t.Fatal(sum, e.batches())
	}
	// After scores.UnknownAgain it is asked again.
	e.exec(t, `UPDATE title_extras SET fetched_at = now() - $1::interval WHERE key = $2`,
		fmt.Sprintf("%d hours", int(scores.UnknownAgain.Hours())+1), unknown)
	if sum := e.fill(t); sum.Asked != 1 || sum.Unknown != 1 || e.batches()[2] != fmt.Sprintf("movie %d", fakes.NoSuchTitle+1) {
		t.Fatal(sum, e.batches())
	}
}

func TestARefusalStopsTheFillUntilMDBListsResetAndLeavesItAloneMeanwhile(t *testing.T) {
	e := start(t, 70, nil)
	reset := e.clock.Add(3 * time.Hour)
	e.mdb.SetAllowance(1000, 1000, reset)
	e.known(t, 1, "movie:1")
	e.fill(t)
	// Someone else spent the rest of the day's allowance on the same key.
	e.known(t, 1, "movie:2")
	e.mdb.SetAllowance(1000, 0, reset)
	e.mdb.Reset()
	sum := e.fill(t)
	if sum.Stopped != "refused" || sum.Asked != 0 || sum.Left != 0 {
		t.Fatal(sum)
	}
	// MDBList named its reset (Retry-After): every caller leaves it alone
	// until then, not only for ten minutes; the fill doesn't ask either.
	ttl, err := e.kv.Do(context.Background(), e.kv.B().Pttl().Key("breaker:mdblist").Build()).AsInt64()
	if err != nil || time.Duration(ttl)*time.Millisecond < 2*time.Hour {
		t.Fatal("left alone for", time.Duration(ttl)*time.Millisecond, err)
	}
	e.mdb.Reset()
	if sum := e.fill(t); sum.Stopped != "share" || len(e.mdb.Calls()) != 0 {
		t.Fatal(sum, e.mdb.Calls())
	}
}

func TestAnAnswerWithoutTheAllowanceHeadersIsCountedFromUser(t *testing.T) {
	e := start(t, 70, nil)
	e.mdb.NoHeaders = true
	e.known(t, 1, "movie:1", "tv:2")
	sum := e.fill(t)
	// /user at the start of the day, and after each answer without headers.
	if sum.Stopped != "done" || sum.Requests != 2 || e.mdb.Count("GET /user") != 3 {
		t.Fatal(sum, e.mdb.Calls())
	}
}

func TestMDBListFailingIsTheRunsErrorAndRecordsNothing(t *testing.T) {
	e := start(t, 70, nil)
	e.known(t, 1, "movie:1")
	e.mdb.Fail("POST /tmdb/movie", http.StatusBadGateway)
	_, err := e.f.Fill(context.Background())
	var me *clients.MDBListError
	if !errors.As(err, &me) {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM title_extras`); n != 0 {
		t.Fatal("a failed batch recorded titles:", n)
	}
}

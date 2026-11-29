package server_test

// Profiles (internal/profiles): each profile's data is its own, a kid's
// profile is held to its age limit on every path (cards, title pages, Play
// and Play here by address), kids' requests wait for a parent or are off,
// PINs and their guess limit, management refused from a kid's profile, and
// deleting a profile deletes what it did.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"movienight/server/internal/profiles"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/testenv/fakes"
)

// family is one account signed in with a password in a browser (owner is
// the install's OWNER_USERNAME, so an admin), and its profiles.
type family struct {
	s       *testenv.Server
	fakes   *testenv.Fakes
	browser *testenv.Client
}

func newFamily(t *testing.T) *family { return newFamilyWith(t, passwordEnv(t)) }

func newFamilyWith(t *testing.T, env testbase.Env) *family {
	t.Helper()
	s, fk := testenv.StartFaked(t, env)
	makeUser(t, s, "owner", pw)
	c := s.Client("", true)
	if r := signIn(t, c, "owner", pw, "/"); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("sign-in: %d %s", r.StatusCode, r.Body)
	}
	return &family{s: s, fakes: fk, browser: c}
}

type profileOut struct {
	ID       int32  `json:"id"`
	Name     string `json:"name"`
	Kid      bool   `json:"kid"`
	MaxAge   *int   `json:"max_age"`
	Requests string `json:"requests"`
	PIN      bool   `json:"pin"`
	Owner    bool   `json:"owner"`
	Active   bool   `json:"active"`
}

// add makes a profile from c (which must be on a grown-up's profile).
func (f *family) add(t *testing.T, c *testenv.Client, body string) profileOut {
	t.Helper()
	r := c.Do(t, "POST", "/api/v1/profiles", body)
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("add profile: %d %s", r.StatusCode, r.Body)
	}
	var p profileOut
	r.JSON(t, &p)
	return p
}

func pick(t *testing.T, c *testenv.Client, id int32, pin string) *testenv.Response {
	t.Helper()
	return c.Do(t, "POST", fmt.Sprintf("/api/v1/profiles/%d/select", id), fmt.Sprintf(`{"pin":%q}`, pin))
}

func mustPick(t *testing.T, c *testenv.Client, id int32, pin string) {
	t.Helper()
	if r := pick(t, c, id, pin); r.StatusCode != 200 {
		t.Fatalf("select %d: %d %s", id, r.StatusCode, r.Body)
	}
}

// me is /api/v1/me's few fields these tests read.
type meOut struct {
	User    string     `json:"user"`
	IsAdmin bool       `json:"is_admin"`
	Profile profileOut `json:"profile"`
	Count   int        `json:"profile_count"`
	Stats   struct {
		Ratings   int `json:"ratings"`
		Watchlist int `json:"watchlist"`
		Movies    int `json:"movies"`
	} `json:"stats"`
}

func me(t *testing.T, c *testenv.Client) meOut {
	t.Helper()
	var m meOut
	r := c.Do(t, "GET", "/api/v1/me", nil)
	if r.StatusCode != 200 {
		t.Fatalf("/me: %d %s", r.StatusCode, r.Body)
	}
	r.JSON(t, &m)
	return m
}

func ok(t *testing.T, r *testenv.Response, want int) {
	t.Helper()
	if r.StatusCode != want {
		t.Fatalf("want %d, got %d: %s", want, r.StatusCode, r.Body)
	}
}

func TestEachProfileKeepsItsOwnHistoryWatchlistRatingsAndSettings(t *testing.T) {
	f := newFamily(t)
	c := f.browser
	owner := me(t, c)
	if !owner.Profile.Owner || owner.Count != 1 || !owner.IsAdmin {
		t.Fatalf("before any profile: %+v", owner)
	}
	// Watching a film takes it off the watchlist, so the watchlist's is
	// another one.
	ok(t, c.Do(t, "POST", "/api/v1/title/movie/605/watchlist", nil), 200)
	ok(t, c.Do(t, "POST", "/api/v1/title/movie/603/rating", `{"rating":9}`), 200)
	ok(t, c.Do(t, "POST", "/api/v1/title/movie/603/watched", `{}`), 200)
	ok(t, c.Do(t, "PUT", "/api/v1/me/subtitles", `{"subtitle_language":"de"}`), 200)
	before := me(t, c).Stats
	if before.Ratings != 1 || before.Watchlist != 1 || before.Movies != 1 {
		t.Fatalf("the owner's marks: %+v", before)
	}

	sam := f.add(t, c, `{"name":"Sam","colour":"teal","avatar":"fox"}`)
	mustPick(t, c, sam.ID, "")
	m := me(t, c)
	if m.Profile.ID != sam.ID || m.Profile.Name != "Sam" || m.Count != 2 {
		t.Fatalf("on Sam: %+v", m)
	}
	// A grown-up profile of an admin's account is an admin too.
	if !m.IsAdmin {
		t.Fatal("Sam (not a kid) of the owner's account is not an admin")
	}
	if m.Stats.Ratings != 0 || m.Stats.Watchlist != 0 || m.Stats.Movies != 0 {
		t.Fatalf("Sam sees the owner's data: %+v", m.Stats)
	}
	var subs struct {
		SubtitleLanguage *string `json:"subtitle_language"`
	}
	c.Do(t, "GET", "/api/v1/me/subtitles", nil).JSON(t, &subs)
	if subs.SubtitleLanguage != nil && *subs.SubtitleLanguage == "de" {
		t.Fatal("Sam has the owner's subtitle language")
	}
	var title struct {
		State struct {
			Watchlist bool `json:"watchlist"`
			Rating    *int `json:"rating"`
			Watched   int  `json:"watched"`
		} `json:"state"`
	}
	c.Do(t, "GET", "/api/v1/title/movie/603", nil).JSON(t, &title)
	if title.State.Rating != nil || title.State.Watched != 0 {
		t.Fatalf("Sam's title state shows the owner's marks: %+v", title.State)
	}
	// Sam's own marks, then back to the owner: each has their own.
	ok(t, c.Do(t, "POST", "/api/v1/title/movie/604/rating", `{"rating":3}`), 200)
	mustPick(t, c, owner.Profile.ID, "")
	if m = me(t, c); m.Stats != before {
		t.Fatalf("the owner's data changed: %+v, was %+v", m.Stats, before)
	}
	c.Do(t, "GET", "/api/v1/me/subtitles", nil).JSON(t, &subs)
	if subs.SubtitleLanguage == nil || *subs.SubtitleLanguage != "de" {
		t.Fatal("the owner's subtitle language is gone")
	}
	var rated struct {
		State struct {
			Rating *int `json:"rating"`
		} `json:"state"`
	}
	c.Do(t, "GET", "/api/v1/title/movie/604", nil).JSON(t, &rated)
	if rated.State.Rating != nil {
		t.Fatal("the owner sees Sam's rating")
	}
}

func TestTheActiveProfileTravelsWithTheDeviceToken(t *testing.T) {
	f := newFamily(t)
	sam := f.add(t, f.browser, `{"name":"Sam","colour":"blue"}`)
	r := f.s.Client("", true).Do(t, "POST", "/api/v1/auth/password", `{"username":"owner","password":"`+pw+`"}`)
	var tok struct{ Token string }
	r.JSON(t, &tok)
	phone := bearer(f.s, tok.Token, true)
	if me(t, phone).Profile.Owner != true {
		t.Fatal("a new phone sign-in starts on the account's own profile")
	}
	mustPick(t, phone, sam.ID, "")
	if got := me(t, phone).Profile.ID; got != sam.ID {
		t.Fatalf("the phone is on %d", got)
	}
	// Another request with the same token, no header naming a profile:
	// still Sam. The browser was not moved.
	ok(t, phone.Do(t, "POST", "/api/v1/title/movie/603/watchlist", nil), 200)
	if m := me(t, phone); m.Profile.ID != sam.ID || m.Stats.Watchlist != 1 {
		t.Fatalf("%+v", m)
	}
	if m := me(t, f.browser); !m.Profile.Owner || m.Stats.Watchlist != 0 {
		t.Fatalf("the browser moved with the phone: %+v", m)
	}
	// The device list is the account's, from either profile.
	var list []device
	phone.Do(t, "GET", "/api/v1/me/devices", nil).JSON(t, &list)
	if len(list) != 1 {
		t.Fatalf("devices from Sam: %v", list)
	}
}

func TestNoSignInLeadsStraightToAProfile(t *testing.T) {
	f := newFamily(t)
	sam := f.add(t, f.browser, `{"name":"Sam","colour":"blue"}`)
	var username string
	if err := f.s.Pool.QueryRow(context.Background(), `SELECT username FROM users WHERE id = $1`, sam.ID).Scan(&username); err != nil {
		t.Fatal(err)
	}
	// Even with a password hash on the row (set behind Movie Night's back),
	// a profile is never signed in to.
	f.s.Exec(t, `UPDATE users SET password_hash = (SELECT password_hash FROM users WHERE username = 'owner') WHERE id = $1`, sam.ID)
	if r := signIn(t, f.s.Client("", false), username, pw, "/"); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed in to a profile: %d", r.StatusCode)
	}
	// Another account cannot pick this account's profile.
	makeUser(t, f.s, "stranger", pw)
	other := f.s.Client("", true)
	signIn(t, other, "stranger", pw, "/")
	if r := pick(t, other, sam.ID, ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("a stranger picked Sam: %d %s", r.StatusCode, r.Body)
	}
}

// kid adds a kid's profile and puts the browser on it.
func (f *family) kid(t *testing.T, maxAge int, requests string) profileOut {
	t.Helper()
	k := f.add(t, f.browser, fmt.Sprintf(`{"name":"Kid","colour":"pink","avatar":"cat","kid":true,"max_age":%d,"requests":%q}`, maxAge, requests))
	if !k.Kid || k.MaxAge == nil || *k.MaxAge != maxAge {
		t.Fatalf("%+v", k)
	}
	mustPick(t, f.browser, k.ID, "")
	return k
}

func cardIDs(t *testing.T, r *testenv.Response) []int {
	t.Helper()
	var out struct {
		Items []struct {
			TMDBID int `json:"tmdb_id"`
		} `json:"items"`
	}
	if r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	r.JSON(t, &out)
	ids := make([]int, len(out.Items))
	for i, x := range out.Items {
		ids[i] = x.TMDBID
	}
	return ids
}

// searchIDs is every title a search finds, in the library and on TMDB.
func searchIDs(t *testing.T, c *testenv.Client) []int {
	t.Helper()
	var out struct {
		Library, TMDB []struct {
			TMDBID int `json:"tmdb_id"`
		}
	}
	r := c.Do(t, "GET", "/api/v1/search?q=some+film", nil)
	if r.StatusCode != 200 {
		t.Fatalf("search: %d %s", r.StatusCode, r.Body)
	}
	r.JSON(t, &out)
	var ids []int
	for _, x := range append(out.Library, out.TMDB...) {
		ids = append(ids, x.TMDBID)
	}
	return ids
}

func TestAKidsAgeLimitHoldsOnEveryPath(t *testing.T) {
	f := newFamily(t)
	f.s.SeedLibrary(t) // movie 603 (rated R by the fake TMDB) is in the library
	f.kid(t, 10, profiles.RequestsOff)
	c := f.browser
	m := me(t, c)
	if !m.Profile.Kid || m.IsAdmin {
		t.Fatalf("a kid's profile of the owner's account: %+v", m)
	}

	// Cards: Discover's fake page is ids 120 to 139. With a limit of 10 only
	// the G and PG ones (even ids) are left.
	ids := cardIDs(t, c.Do(t, "GET", "/api/v1/discover?media=movie", nil))
	if len(ids) == 0 {
		t.Fatal("a kid's Discover is empty")
	}
	for _, id := range ids {
		if fakes.Cert("movie", id) == "R" {
			t.Fatalf("an R-rated card (%d) on a kid's Discover: %v", id, ids)
		}
	}
	// Search: the fake TMDB finds movie 777 (R) for any words.
	if found := searchIDs(t, c); len(found) != 0 {
		t.Fatalf("a kid's search shows %v", found)
	}

	// A title page, its parts, Play, Play here and its subtitles, by address.
	for _, p := range []struct{ method, path, body string }{
		{"GET", "/api/v1/title/movie/603", ""},
		{"GET", "/api/v1/title/movie/603/related", ""},
		{"GET", "/api/v1/title/movie/603/play", ""},
		{"POST", "/api/v1/title/movie/603/watch", `{"caps":{}}`},
		{"GET", "/api/v1/title/movie/603/subtitles", ""},
		{"POST", "/api/v1/title/movie/603/watchlist", ""},
		{"GET", "/api/v1/title/tv/1399/season/1", ""},
	} {
		var body any
		if p.body != "" {
			body = p.body
		}
		r := c.Do(t, p.method, p.path, body)
		if r.StatusCode != http.StatusForbidden || !strings.Contains(r.Body, profiles.MsgNotForProfile) {
			t.Errorf("%s %s on a kid's profile: %d %s", p.method, p.path, r.StatusCode, r.Body)
		}
	}
	// A PG title (8) is within 10.
	ok(t, c.Do(t, "GET", "/api/v1/title/movie/122", nil), 200)
	// A title TMDB gives no rating is hidden too.
	f.s.Exec(t, `UPDATE titles SET min_age = NULL WHERE key = 'movie:122'`)
	if r := c.Do(t, "GET", "/api/v1/title/movie/122", nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("an unrated title opened on a kid's profile: %d", r.StatusCode)
	}

	// The same account's grown-up profile sees all of it.
	owner := int32(0)
	_ = f.s.Pool.QueryRow(context.Background(), `SELECT id FROM users WHERE username = 'owner'`).Scan(&owner)
	mustPick(t, c, owner, "")
	ok(t, c.Do(t, "GET", "/api/v1/title/movie/603", nil), 200)
	if found := searchIDs(t, c); len(found) == 0 {
		t.Fatal("the owner's search lost movie 777")
	}
	for _, id := range cardIDs(t, c.Do(t, "GET", "/api/v1/discover?media=movie", nil)) {
		if fakes.Cert("movie", id) == "R" {
			return // the grown-up's Discover has the R ones
		}
	}
	t.Fatal("the owner's Discover lost the R-rated titles")
}

func TestAnAllAgesKidSeesOnlyAllAgesTitles(t *testing.T) {
	f := newFamily(t)
	f.kid(t, 0, profiles.RequestsOff)
	ids := cardIDs(t, f.browser.Do(t, "GET", "/api/v1/discover?media=tv", nil))
	if len(ids) == 0 {
		t.Fatal("nothing for everyone on a kid's Discover")
	}
	for _, id := range ids {
		if fakes.Cert("tv", id) != "TV-Y" {
			t.Fatalf("%d (%s) on an all-ages profile", id, fakes.Cert("tv", id))
		}
	}
}

func TestAKidsUpNextKeepsToItsAgeLimit(t *testing.T) {
	f := newFamily(t)
	k := f.kid(t, 10, profiles.RequestsOff)
	// Films part way through on the kid's own profile: 4 is for everyone,
	// 5 is rated R by the fake TMDB.
	for _, id := range []int{4, 5} {
		f.s.Exec(t, `INSERT INTO watch_progress (user_id, key, media_type, tmdb_id, title, position_s, duration_s, state, updated_at)
			VALUES ($1, $2, 'movie', $3, 'Film', 600, 6000, 'stopped', now())`, k.ID, fmt.Sprintf("movie:%d", id), id)
	}
	var out struct {
		Rows []struct {
			Items []struct {
				Key string `json:"key"`
			} `json:"items"`
		} `json:"rows"`
	}
	r := f.browser.Do(t, "GET", "/api/v1/rows/continue", nil)
	if r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	r.JSON(t, &out)
	if len(out.Rows) != 1 || len(out.Rows[0].Items) != 1 || out.Rows[0].Items[0].Key != "movie:4" {
		t.Fatalf("a kid's Up next: %+v", out)
	}
}

func TestKidsRequestsAreOffOrWaitForAParent(t *testing.T) {
	env := passwordEnv(t)
	env["DRY_RUN"] = "false" // an approval reaches Radarr
	f := newFamilyWith(t, env)
	c := f.browser
	owner := me(t, c).Profile.ID
	off := f.kid(t, 13, profiles.RequestsOff)
	r := c.Do(t, "POST", "/api/v1/title/movie/122/request", `{}`)
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("a kid with requests off requested: %d %s", r.StatusCode, r.Body)
	}
	mustPick(t, c, owner, "")
	ok(t, c.Do(t, "PATCH", fmt.Sprintf("/api/v1/profiles/%d", off.ID),
		`{"name":"Kid","colour":"pink","kid":true,"max_age":13,"requests":"approval"}`), 200)
	mustPick(t, c, off.ID, "")
	r = c.Do(t, "POST", "/api/v1/title/movie/122/request", `{}`)
	var asked struct {
		State struct {
			Request *string `json:"request"`
		} `json:"state"`
	}
	r.JSON(t, &asked)
	if r.StatusCode != 200 || asked.State.Request == nil || *asked.State.Request != "approval" {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	// Nothing went to Radarr; the kid can't see the parents' list.
	var n int
	_ = f.s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM requests`).Scan(&n)
	if n != 0 || f.fakes.Radarr.Movie(122) != nil {
		t.Fatal("a kid's request went to Radarr before a parent approved it")
	}
	ok(t, c.Do(t, "GET", "/api/v1/approvals", nil), http.StatusForbidden)

	mustPick(t, c, owner, "")
	var waiting struct {
		Items []struct {
			ID          int32  `json:"id"`
			ProfileName string `json:"profile_name"`
			Card        *struct {
				TMDBID int `json:"tmdb_id"`
			} `json:"card"`
		} `json:"items"`
	}
	c.Do(t, "GET", "/api/v1/approvals", nil).JSON(t, &waiting)
	if len(waiting.Items) != 1 || waiting.Items[0].ProfileName != "Kid" || waiting.Items[0].Card == nil || waiting.Items[0].Card.TMDBID != 122 {
		t.Fatalf("%+v", waiting)
	}
	r = c.Do(t, "POST", fmt.Sprintf("/api/v1/approvals/%d", waiting.Items[0].ID), `{"approve":true}`)
	ok(t, r, 200)
	// Approved: Radarr has it, and the request is kept as the kid's, with
	// the parent who approved it.
	_ = f.s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM requests
		WHERE tmdb_id = 122 AND user_id = $1 AND approved_by = $2 AND status = 'requested'`, off.ID, owner).Scan(&n)
	if n != 1 || f.fakes.Radarr.Movie(122) == nil || f.fakes.Radarr.Movie(122)["monitored"] != true {
		t.Fatal("the approved request was not sent, or not kept as the kid's", n)
	}
	// Answered: gone from the list, and answering twice is a 404.
	c.Do(t, "GET", "/api/v1/approvals", nil).JSON(t, &waiting)
	if len(waiting.Items) != 0 {
		t.Fatal("still waiting after the answer")
	}
	ok(t, c.Do(t, "POST", fmt.Sprintf("/api/v1/approvals/%d", 1), `{"approve":false}`), http.StatusNotFound)
}

func TestAKidsEpisodeRequestWaitsAndGoesToSonarrWhenApproved(t *testing.T) {
	env := passwordEnv(t)
	env["DRY_RUN"] = "false" // an approval reaches Sonarr
	f := newFamilyWith(t, env)
	c := f.browser
	owner := me(t, c).Profile.ID
	// Show 1400 is TV-Y in the fake TMDB: for every age.
	kid := f.kid(t, 16, profiles.RequestsApproval)
	type episodeOut struct {
		Season, Episode int
		Request         *string
	}
	var res struct {
		State struct {
			Request *string `json:"request"`
		} `json:"state"`
		Episodes []episodeOut `json:"episodes"`
	}
	r := c.Do(t, "POST", "/api/v1/title/tv/1400/request", `{"episodes": [{"season": 1, "episode": 3}]}`)
	ok(t, r, 200)
	r.JSON(t, &res)
	if res.State.Request == nil || *res.State.Request != "approval" || len(res.Episodes) != 1 ||
		res.Episodes[0].Request == nil || *res.Episodes[0].Request != "approval" {
		t.Fatalf("%s", r.Body)
	}
	// Asked again for another episode: one waiting request with both.
	ok(t, c.Do(t, "POST", "/api/v1/title/tv/1400/request", `{"episodes": [{"season": 1, "episode": 4}]}`), 200)
	var season struct {
		CanRequest bool `json:"can_request"`
		Episodes   []struct {
			Number  int     `json:"number"`
			Request *string `json:"request"`
		} `json:"episodes"`
	}
	c.Do(t, "GET", "/api/v1/title/tv/1400/season/1", nil).JSON(t, &season)
	for _, e := range season.Episodes {
		want := e.Number == 3 || e.Number == 4
		if got := e.Request != nil && *e.Request == "approval"; got != want {
			t.Fatalf("episode %d: approval %t", e.Number, got)
		}
	}
	if !season.CanRequest || f.fakes.Sonarr.Show(1400) != nil {
		t.Fatal("nothing goes to Sonarr before a grown-up approves")
	}

	mustPick(t, c, owner, "")
	var waiting struct {
		Items []struct {
			ID       int32 `json:"id"`
			Seasons  []int `json:"seasons"`
			Episodes []struct {
				Season, Episode int
			} `json:"episodes"`
		} `json:"items"`
	}
	c.Do(t, "GET", "/api/v1/approvals", nil).JSON(t, &waiting)
	if len(waiting.Items) != 1 || len(waiting.Items[0].Seasons) != 0 || len(waiting.Items[0].Episodes) != 2 ||
		waiting.Items[0].Episodes[1].Episode != 4 {
		t.Fatalf("%+v", waiting)
	}
	ok(t, c.Do(t, "POST", fmt.Sprintf("/api/v1/approvals/%d", waiting.Items[0].ID), `{"approve":true}`), 200)
	// Approved: those two episodes, and only they, are wanted in Sonarr,
	// and the request is the kid's, with who approved it.
	for e := 1; e <= 10; e++ {
		on, _ := f.fakes.Sonarr.Episode(1400, 1, e)
		if on != (e == 3 || e == 4) {
			t.Fatalf("1x%d monitored %t", e, on)
		}
	}
	var eps string
	if err := f.s.Pool.QueryRow(context.Background(), `SELECT episodes::text FROM requests
		WHERE tmdb_id = 1400 AND user_id = $1 AND approved_by = $2 AND status = 'requested'`, kid.ID, owner).Scan(&eps); err != nil || eps != "[[1, 3], [1, 4]]" {
		t.Fatal("the approved request was not kept as the kid's", eps, err)
	}
}

func TestAKidsAsksMergeIntoOneWaitingRequest(t *testing.T) {
	f := newFamily(t)
	c := f.browser
	f.kid(t, 16, profiles.RequestsApproval)
	read := func() (string, string) {
		var seasons, eps string
		if err := f.s.Pool.QueryRow(context.Background(),
			`SELECT seasons::text, episodes::text FROM request_approvals WHERE tmdb_id = 1400`).Scan(&seasons, &eps); err != nil {
			t.Fatal(err)
		}
		return seasons, eps
	}
	ask := func(body string) { ok(t, c.Do(t, "POST", "/api/v1/title/tv/1400/request", body), 200) }
	ask(`{"episodes": [{"season": 2, "episode": 5}]}`)
	ask(`{"seasons": [3]}`)
	ask(`{"episodes": [{"season": 1, "episode": 2}, {"season": 2, "episode": 5}]}`)
	if s, e := read(); s != "{3}" || e != "[[1, 2], [2, 5]]" {
		t.Fatal(s, e)
	}
	// The whole show asked: that is what waits.
	ask(`{}`)
	if s, e := read(); s != "{}" || e != "[]" {
		t.Fatal(s, e)
	}
	// And stays the whole show.
	ask(`{"episodes": [{"season": 1, "episode": 1}]}`)
	if s, e := read(); s != "{}" || e != "[]" {
		t.Fatal(s, e)
	}
}

func TestPINsAreAskedAndWrongGuessesAreLimited(t *testing.T) {
	f := newFamily(t)
	c := f.browser
	owner := me(t, c).Profile.ID
	ok(t, c.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/pin", owner), `{"pin":"4321"}`), 200)
	ok(t, c.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/pin", owner), `{"pin":"12a4"}`), http.StatusUnprocessableEntity)
	kid := f.kid(t, 10, profiles.RequestsOff) // onto a kid's profile without a PIN: none asked

	// Out of the kid's profile into the parent's: the parent's PIN.
	if r := pick(t, c, owner, ""); r.StatusCode != http.StatusForbidden {
		t.Fatalf("no PIN: %d", r.StatusCode)
	}
	if me(t, c).Profile.ID != kid.ID {
		t.Fatal("a refused switch moved the browser")
	}
	mustPick(t, c, owner, "4321")
	mustPick(t, c, owner, "") // already on it: nothing asked

	// Four wrong guesses are free; the fifth earns a minute's wait (said
	// at once), and then even the right PIN waits (lockout.PIN).
	mustPick(t, c, kid.ID, "")
	for i := 0; i < 4; i++ {
		if r := pick(t, c, owner, "0000"); r.StatusCode != http.StatusForbidden {
			t.Fatalf("guess %d: %d", i, r.StatusCode)
		}
	}
	if r := pick(t, c, owner, "0000"); r.StatusCode != http.StatusTooManyRequests || !strings.Contains(r.Body, "Wait 1 minute") {
		t.Fatalf("fifth wrong PIN: %d %s", r.StatusCode, r.Body)
	}
	if r := pick(t, c, owner, "4321"); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after 5 wrong PINs: %d %s", r.StatusCode, r.Body)
	}
	// From another browser of the same account too: the limit is the
	// profile's, not the browser's.
	other := f.s.Client("", true)
	signIn(t, other, "owner", pw, "/")
	mustPick(t, other, kid.ID, "")
	if r := pick(t, other, owner, "4321"); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("another browser: %d", r.StatusCode)
	}
	// The PIN itself is stored hashed.
	var hash string
	_ = f.s.Pool.QueryRow(context.Background(), `SELECT pin_hash FROM users WHERE id = $1`, owner).Scan(&hash)
	if hash == "" || strings.Contains(hash, "4321") {
		t.Fatalf("pin_hash %q", hash)
	}
}

func TestAKidsProfileCannotManageOrChangeSettings(t *testing.T) {
	f := newFamily(t)
	c := f.browser
	owner := me(t, c).Profile.ID
	kid := f.kid(t, 10, profiles.RequestsApproval)
	for _, p := range []struct{ method, path, body string }{
		{"POST", "/api/v1/profiles", `{"name":"X","colour":"red"}`},
		{"PATCH", fmt.Sprintf("/api/v1/profiles/%d", kid.ID), `{"name":"Kid","colour":"red","kid":true,"max_age":16}`},
		{"PUT", fmt.Sprintf("/api/v1/profiles/%d/pin", owner), `{"pin":"1111"}`},
		{"DELETE", fmt.Sprintf("/api/v1/profiles/%d/pin", owner), ""},
		{"DELETE", fmt.Sprintf("/api/v1/profiles/%d", owner), ""},
		{"GET", "/api/v1/approvals", ""},
		{"PUT", "/api/v1/me/subtitles", `{"subtitle_language":"fr"}`},
		{"PUT", "/api/v1/home/config", `{"rows":[]}`},
		{"POST", "/api/v1/me/scrobble-token", ""},
		{"GET", "/api/v1/me/devices", ""},
		{"POST", "/api/v1/me/devices/pair", `{"code":"ABCD-2345"}`},
		{"GET", "/api/v1/libraries", ""},
		{"POST", "/api/v1/sync/library", ""},
		{"GET", "/api/v1/export", ""},
	} {
		var body any
		if p.body != "" {
			body = p.body
		}
		if r := c.Do(t, p.method, p.path, body); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s from a kid's profile: %d %s", p.method, p.path, r.StatusCode, r.Body)
		}
	}
	// The picker itself works, and the account page sends the kid Home.
	var list struct {
		Items     []profileOut `json:"items"`
		CanManage bool         `json:"can_manage"`
	}
	c.Do(t, "GET", "/api/v1/profiles", nil).JSON(t, &list)
	if len(list.Items) != 2 || list.CanManage {
		t.Fatalf("%+v", list)
	}
	if r := c.Do(t, "GET", "/account", nil, "Accept", "text/html"); r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/" {
		t.Fatalf("/account on a kid's profile: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	// The kid's own time zone report is not a setting: it goes through.
	ok(t, c.Do(t, "PUT", "/api/v1/me/time-zone", `{"time_zone":"Europe/Berlin"}`), 200)
	// Its own row is unchanged.
	var maxAge int
	_ = f.s.Pool.QueryRow(context.Background(), `SELECT max_age FROM users WHERE id = $1`, kid.ID).Scan(&maxAge)
	if maxAge != 10 {
		t.Fatal(maxAge)
	}
}

func TestDeletingAProfileDeletesItsDataAndSignsItsDevicesOut(t *testing.T) {
	f := newFamily(t)
	c := f.browser
	owner := me(t, c).Profile.ID
	sam := f.add(t, c, `{"name":"Sam","colour":"green"}`)
	// Sam's own browser and data.
	samBrowser := f.s.Client("", true)
	signIn(t, samBrowser, "owner", pw, "/")
	mustPick(t, samBrowser, sam.ID, "")
	ok(t, samBrowser.Do(t, "POST", "/api/v1/title/movie/603/watchlist", nil), 200)
	ok(t, samBrowser.Do(t, "POST", "/api/v1/title/movie/603/watched", `{}`), 200)
	ok(t, samBrowser.Do(t, "POST", "/api/v1/title/movie/604/rating", `{"rating":7}`), 200)
	ok(t, samBrowser.Do(t, "PUT", "/api/v1/me/subtitles", `{"subtitle_language":"fr"}`), 200)
	f.s.Exec(t, `INSERT INTO subtitle_choices (user_id, media_type, tmdb_id, file, track) VALUES ($1, 'movie', 603, 'lib-1', '2')`, sam.ID)

	// The profile in use can't be deleted, nor the account's own.
	mustPick(t, c, sam.ID, "")
	ok(t, c.Do(t, "DELETE", fmt.Sprintf("/api/v1/profiles/%d", sam.ID), nil), http.StatusBadRequest)
	ok(t, c.Do(t, "DELETE", fmt.Sprintf("/api/v1/profiles/%d", owner), nil), http.StatusBadRequest)
	mustPick(t, c, owner, "")
	ok(t, c.Do(t, "DELETE", fmt.Sprintf("/api/v1/profiles/%d", sam.ID), nil), 200)

	ctx := context.Background()
	for _, table := range []string{"watchlist", "history", "user_ratings", "user_settings", "subtitle_choices"} {
		var n int
		if err := f.s.Pool.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE user_id = $1`, sam.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s still has %d rows of the deleted profile", table, n)
		}
	}
	// The browser that was on Sam is signed out (never moved onto the
	// owner's profile), the owner's is not.
	if r := samBrowser.Do(t, "GET", "/api/v1/me", nil); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Sam's browser after the delete: %d %s", r.StatusCode, r.Body)
	}
	if m := me(t, c); m.Count != 1 || !m.Profile.Owner {
		t.Fatalf("%+v", m)
	}
}

func TestProfilesListAndChoices(t *testing.T) {
	f := newFamily(t)
	f.add(t, f.browser, `{"name":"Sam","colour":"teal","avatar":"robot"}`)
	ok(t, f.browser.Do(t, "POST", "/api/v1/profiles", `{"name":"X","colour":"chartreuse"}`), http.StatusUnprocessableEntity)
	ok(t, f.browser.Do(t, "POST", "/api/v1/profiles", `{"name":"X","colour":"red","kid":true,"max_age":12}`), http.StatusUnprocessableEntity)
	var out map[string]json.RawMessage
	f.browser.Do(t, "GET", "/api/v1/profiles", nil).JSON(t, &out)
	for _, k := range []string{"items", "active", "can_manage", "avatars", "colours", "age_limits"} {
		if _, ok := out[k]; !ok {
			t.Errorf("no %s in %s", k, out)
		}
	}
}

// The TV app signed in with a code starts on the profile of whoever entered
// it (a Kodi does the same), and can then pick another at its own
// "Who's watching?", the PIN asked where one is set.
func TestATVSignedInByCodeStartsOnTheProfileThatEnteredIt(t *testing.T) {
	f := newFamily(t)
	mum := f.add(t, f.browser, `{"name":"Mum","colour":"red"}`)
	dad := f.add(t, f.browser, `{"name":"Dad","colour":"blue"}`)
	ok(t, f.browser.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/pin", dad.ID), `{"pin":"4321"}`), 200)
	mustPick(t, f.browser, mum.ID, "")

	tv := f.s.Client("", true)
	r := tv.Do(t, "POST", "/api/v1/app/pair", `{"device":"Living room TV"}`)
	var start struct{ Code, Poll string }
	r.JSON(t, &start)
	ok(t, f.browser.Do(t, "POST", "/api/v1/me/devices/pair", `{"code":"`+start.Code+`"}`), 200)
	var got struct{ Token, User string }
	tv.Do(t, "POST", "/api/v1/app/pair/poll", `{"poll":"`+start.Poll+`"}`).JSON(t, &got)
	if got.User != "owner" {
		t.Fatalf("signed in as %q, want the account's username", got.User)
	}
	app := f.s.Client("", true)
	app.Headers.Set("Authorization", "Bearer "+got.Token)
	if m := me(t, app); m.Profile.Name != "Mum" || m.Count != 3 {
		t.Fatalf("%+v", m)
	}
	ok(t, pick(t, app, dad.ID, ""), http.StatusForbidden)
	mustPick(t, app, dad.ID, "4321")
	if m := me(t, app); m.Profile.Name != "Dad" {
		t.Fatalf("%+v", m)
	}
}

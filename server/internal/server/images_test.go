package server_test

import (
	"strings"
	"testing"

	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
)

// TMDB's pictures through the whole app: public (a signed-out browser and
// a mail client get them, with sign-in required for everything else),
// fetched from TMDB once, and the site's policy loads pictures from this
// site alone.
func TestPicturesAreServedByTheAppItself(t *testing.T) {
	env := testbase.BaseEnv(t)
	env["PASSWORD_SIGNIN"] = "true" // so a signed-out page view is sent to sign in
	s, f := testenv.StartFaked(t, env)
	anon := s.Client("", false)

	if r := anon.Do(t, "GET", "/", nil); r.StatusCode != 302 {
		t.Fatalf("the app shell signed out: %d", r.StatusCode)
	}
	for i := 0; i < 2; i++ {
		r := anon.Do(t, "GET", "/img/w342/p603.jpg", nil)
		if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/jpeg" ||
			!strings.Contains(r.Header.Get("Cache-Control"), "immutable") || len(r.Body) < 100 {
			t.Fatalf("ask %d: %d %v", i, r.StatusCode, r.Header)
		}
	}
	if n := f.TMDB.Count("GET /t/p/w342/p603.jpg"); n != 1 {
		t.Fatalf("%d fetches from TMDB", n)
	}
	if r := anon.Do(t, "GET", "/img/original/p603.jpg", nil); r.StatusCode != 404 || f.TMDB.Count("GET /t/p/") != 1 {
		t.Fatalf("original: %d", r.StatusCode)
	}

	alice := s.Client("alice", true)
	csp := alice.Do(t, "GET", "/", nil).Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "img-src 'self' data:;") || strings.Contains(csp, "image.tmdb.org") {
		t.Fatalf("CSP: %s", csp)
	}
}

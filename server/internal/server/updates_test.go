package server_test

import (
	"testing"

	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
)

// The update routes through the whole app: reachable signed out (a phone
// asks before anyone signs in), never sent to sign in, and answering in
// the protocol's own terms. internal/updates tests the protocol itself.
func TestUpdateRoutesNeedNoSignIn(t *testing.T) {
	env := testbase.BaseEnv(t)
	env["PASSWORD_SIGNIN"] = "true" // so a signed-out page view would be sent to sign in
	s, _ := testenv.StartFaked(t, env)
	anon := s.Client("", false)

	// No expo-protocol-version: the spec's 406, not a sign-in redirect.
	if r := anon.Do(t, "GET", "/updates/manifest", nil); r.StatusCode != 406 || r.Header.Get("expo-protocol-version") != "1" {
		t.Fatalf("manifest signed out: %d %v", r.StatusCode, r.Header)
	}
	if r := anon.Do(t, "GET", "/updates/assets/"+"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", nil); r.StatusCode != 404 {
		t.Fatalf("asset signed out: %d", r.StatusCode)
	}
}

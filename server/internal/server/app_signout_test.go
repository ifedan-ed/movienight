package server_test

// POST /api/v1/app/sign-out: a device (the TV app's "Sign out of this TV")
// signs its own token out on the server, kids' profiles included.

import (
	"net/http"
	"testing"

	"movienight/server/internal/profiles"
	"movienight/server/internal/testenv"
)

// tvSignIn signs a TV app in by code, the code entered from f's browser,
// and returns a client with the TV's token and its device id.
func tvSignIn(t *testing.T, f *family, name string) (*testenv.Client, int) {
	t.Helper()
	tv := f.s.Client("", true)
	start := startAppPair(t, tv, name)
	ok(t, f.browser.Do(t, "POST", "/api/v1/me/devices/pair", `{"code":"`+start.Code+`"}`), 200)
	_, got := appPollOnce(t, tv, start.Poll)
	if got.Token == "" || got.DeviceID == 0 {
		t.Fatalf("no token: %+v", got)
	}
	return bearer(f.s, got.Token, true), got.DeviceID
}

func TestATVSignsItselfOutOnTheServer(t *testing.T) {
	f := newFamily(t)
	tv, deviceID := tvSignIn(t, f, "Living room TV")
	other, _ := tvSignIn(t, f, "Bedroom TV")
	ok(t, tv.Do(t, "GET", "/api/v1/me", nil), 200)

	ok(t, tv.Do(t, "POST", "/api/v1/app/sign-out", nil), 200)
	// The token is dead at once and the TV has left Signed-in devices.
	ok(t, tv.Do(t, "GET", "/api/v1/me", nil), http.StatusUnauthorized)
	for _, d := range listDevices(t, f.browser) {
		if d.ID == deviceID {
			t.Fatalf("the signed-out TV is still listed: %+v", d)
		}
	}
	// Only itself: the account's other TV stays signed in.
	ok(t, other.Do(t, "GET", "/api/v1/me", nil), 200)
	// Twice is a 401: there is nothing left to sign out.
	ok(t, tv.Do(t, "POST", "/api/v1/app/sign-out", nil), http.StatusUnauthorized)
}

// A kid's profile can't manage devices (/me/devices), but its TV can still
// sign itself out.
func TestAKidsTVCanSignItselfOut(t *testing.T) {
	f := newFamily(t)
	// Signed in by a grown-up, then put on the kid's profile (f.kid moves
	// the browser there too).
	tv, _ := tvSignIn(t, f, "Kids' TV")
	kid := f.kid(t, 10, profiles.RequestsApproval)
	mustPick(t, tv, kid.ID, "")
	ok(t, tv.Do(t, "GET", "/api/v1/me/devices", nil), http.StatusForbidden)
	ok(t, tv.Do(t, "POST", "/api/v1/app/sign-out", nil), 200)
	ok(t, tv.Do(t, "GET", "/api/v1/me", nil), http.StatusUnauthorized)
}

func TestOnlyADeviceTokenSignsOutThere(t *testing.T) {
	f := newFamily(t)
	// A browser's sign-in has its own way out (/signout) and stays in.
	ok(t, f.browser.Do(t, "POST", "/api/v1/app/sign-out", nil), http.StatusBadRequest)
	ok(t, f.browser.Do(t, "GET", "/api/v1/me", nil), 200)
	// No sign-in, or a made-up token: 401.
	ok(t, f.s.Client("", true).Do(t, "POST", "/api/v1/app/sign-out", nil), http.StatusUnauthorized)
	ok(t, bearer(f.s, "mn_app_madeup", true).Do(t, "POST", "/api/v1/app/sign-out", nil), http.StatusUnauthorized)
}

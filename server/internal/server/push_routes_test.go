package server_test

// The notification routes of the Movie Night app (PUT/DELETE /api/v1/me/push
// and /api/v1/me/push/settings): only a device token keeps an APNs token,
// each profile has its own settings, all on until changed, and a kid's
// profile may switch its own off (the phone's own, like its time zone).

import (
	"net/http"
	"strings"
	"testing"

	"movienight/server/internal/profiles"
)

// apnsToken is a made-up APNs device token of the right shape (hex).
var apnsToken = strings.Repeat("ab", 32)

func TestOnlyTheAppKeepsAnAPNsToken(t *testing.T) {
	f := newFamily(t)
	phone, _ := tvSignIn(t, f, "Phone")
	in := `{"token":"` + apnsToken + `","platform":"ios"}`
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push", in), 200)
	// Again (a new launch): the same token, kept once.
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push", in), 200)
	// Not hex, or another platform: refused.
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push", `{"token":"not-a-token","platform":"ios"}`), http.StatusUnprocessableEntity)
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push", `{"token":"`+apnsToken+`","platform":"android"}`), http.StatusUnprocessableEntity)
	// A browser's sign-in gets no notifications.
	ok(t, f.browser.Do(t, "PUT", "/api/v1/me/push", in), http.StatusBadRequest)
	ok(t, phone.Do(t, "DELETE", "/api/v1/me/push", nil), 200)
}

func TestEachProfileSwitchesItsOwnNotifications(t *testing.T) {
	f := newFamily(t)
	phone, _ := tvSignIn(t, f, "Phone")
	all := map[string]any{"ready": true, "asked": true, "episodes": true, "tv": true}
	prefs := func(want map[string]any) {
		t.Helper()
		r := phone.Do(t, "GET", "/api/v1/me/push/settings", nil)
		ok(t, r, 200)
		got := r.Map(t)
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("%s: got %v, want %v (%v)", k, got[k], v, got)
			}
		}
	}
	// Nothing set: every kind.
	prefs(all)
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push/settings", `{"ready":false,"asked":true,"episodes":false,"tv":true}`), 200)
	prefs(map[string]any{"ready": false, "asked": true, "episodes": false, "tv": true})

	// The kid's profile on the same phone: its own settings, all on, and
	// it may switch them itself.
	kid := f.kid(t, 10, profiles.RequestsApproval)
	mustPick(t, phone, kid.ID, "")
	prefs(all)
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push/settings", `{"ready":true,"asked":true,"episodes":false,"tv":true}`), 200)
	prefs(map[string]any{"episodes": false, "ready": true})
	// The kid may keep its phone's token too, but not manage devices.
	ok(t, phone.Do(t, "PUT", "/api/v1/me/push", `{"token":"`+apnsToken+`","platform":"ios"}`), 200)
	ok(t, phone.Do(t, "GET", "/api/v1/me/devices", nil), http.StatusForbidden)
}

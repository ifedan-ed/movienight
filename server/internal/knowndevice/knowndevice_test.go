package knowndevice_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/crypto"
	"movienight/server/internal/knowndevice"
)

func jar(t *testing.T, secret string) *knowndevice.Jar {
	k, err := crypto.NewKeys(secret)
	if err != nil {
		t.Fatal(err)
	}
	return knowndevice.New(k.KnownDeviceMAC, true)
}

func TestACardKnowsOnlyItsAccounts(t *testing.T) {
	j := jar(t, "s")
	card := j.Read(j.Remember(nil, 7))
	if card == nil || !j.Knows(card, 7) {
		t.Fatal("a fresh card does not know its account")
	}
	if j.Knows(card, 8) {
		t.Fatal("a card knows an account it never signed in to")
	}
	if j.Knows(nil, 7) {
		t.Fatal("no card knew an account")
	}
	// Signing in to another account keeps the device id (its buckets stay
	// its own) and both accounts.
	both := j.Read(j.Remember(card, 8))
	if both.Device() != card.Device() || !j.Knows(both, 7) || !j.Knows(both, 8) {
		t.Fatal("a second account lost the first, or the device id changed")
	}
	if j.Read(j.Remember(nil, 7)).Device() == card.Device() {
		t.Fatal("two fresh cards share a device id")
	}
}

func TestForgedTamperedAndOtherKeysCardsAreNoProof(t *testing.T) {
	j := jar(t, "s")
	good := j.Remember(nil, 7)
	parts := strings.Split(good, ".")
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	body[len(body)-5] ^= 1 // one bit of the account's tag
	for name, raw := range map[string]string{
		"tampered":     parts[0] + "." + base64.RawURLEncoding.EncodeToString(body) + "." + parts[2],
		"other key":    jar(t, "other").Remember(nil, 7),
		"no signature": parts[0] + "." + parts[1] + ".",
		"version":      "2." + parts[1] + "." + parts[2],
		"garbage":      "1.!!.!!",
		"too long":     strings.Repeat("a", knowndevice.MaxLength+1),
	} {
		if c := j.Read(raw); c != nil && j.Knows(c, 7) {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestEntriesRunOutAndAreCapped(t *testing.T) {
	j := jar(t, "s")
	now := time.Now()
	j.SetClock(func() time.Time { return now })
	raw := j.Remember(nil, 1)
	now = now.Add(knowndevice.Life + 48*time.Hour)
	if j.Knows(j.Read(raw), 1) {
		t.Fatal("an entry older than Life still counts")
	}
	// Six accounts on one browser: the oldest is dropped, the newest kept.
	var c *knowndevice.Card
	for id := int32(1); id <= knowndevice.MaxAccounts+1; id++ {
		c = j.Read(j.Remember(c, id))
	}
	if j.Knows(c, 1) || !j.Knows(c, knowndevice.MaxAccounts+1) || !j.Knows(c, 2) {
		t.Fatal("the cap kept the wrong entries")
	}
}

func TestTheCookieHoldsNoIdentity(t *testing.T) {
	j := jar(t, "s")
	rec := httptest.NewRecorder()
	j.SetCookie(rec, j.Remember(nil, 4242))
	ck := rec.Result().Cookies()[0]
	if ck.Name != knowndevice.CookieName || !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.MaxAge < 399*86400 {
		t.Fatalf("%+v", ck)
	}
	body, _ := base64.RawURLEncoding.DecodeString(strings.Split(ck.Value, ".")[1])
	if strings.Contains(string(body), "4242") {
		t.Fatal("the account id is in the cookie")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(ck)
	if !j.Knows(j.FromRequest(req), 4242) {
		t.Fatal("the cookie does not read back")
	}
}

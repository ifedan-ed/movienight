package ticket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/quality"
)

func testMAC(key string) func([]byte) []byte {
	return func(b []byte) []byte {
		m := hmac.New(sha256.New, []byte(key))
		m.Write(b)
		return m.Sum(nil)
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func claims() Claims {
	return Claims{Member: 7, Item: strings.Repeat("a", 32), Source: "src1", PlaySession: "ps1", Device: "movienight-7",
		Play: "play1", Runtime: 6000, Credits: 5700}
}

func TestTicketRoundTrip(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s := NewSigner(Keys{API: testMAC("k")}, c.now)
	tk := s.Sign(claims())
	if strings.ContainsAny(tk, "/?#+= ") {
		t.Fatalf("ticket is not path-safe: %q", tk)
	}
	got, err := s.Verify(tk)
	if err != nil {
		t.Fatal(err)
	}
	want := claims()
	want.Expires = c.t.Add(Life).Unix()
	if got != want {
		t.Fatalf("claims %+v, want %+v", got, want)
	}
}

func TestTicketExpiry(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	s := NewSigner(Keys{API: testMAC("k")}, c.now)
	tk := s.Sign(claims())
	c.t = c.t.Add(Life - time.Second)
	if _, err := s.Verify(tk); err != nil {
		t.Fatalf("a second before expiry: %v", err)
	}
	c.t = c.t.Add(time.Second)
	if _, err := s.Verify(tk); !errors.Is(err, ErrExpired) {
		t.Fatalf("at expiry: %v, want ErrExpired", err)
	}
	// The person's own reports still name their play for a while...
	if _, err := s.Owned(tk, 7); err != nil {
		t.Fatalf("Owned within the grace: %v", err)
	}
	// ...but not for ever.
	c.t = c.t.Add(ReportGrace)
	if _, err := s.Owned(tk, 7); !errors.Is(err, ErrExpired) {
		t.Fatalf("Owned after the grace: %v, want ErrExpired", err)
	}
}

func TestTicketTamper(t *testing.T) {
	s := NewSigner(Keys{API: testMAC("k")}, nil)
	tk := s.Sign(claims())
	payload, sig, _ := strings.Cut(tk, ".")

	// Another item in the claims, the old signature.
	raw, _ := b64.DecodeString(payload)
	var c Claims
	_ = json.Unmarshal(raw, &c)
	c.Item = strings.Repeat("b", 32)
	forged, _ := json.Marshal(c)
	cases := map[string]string{
		"changed claims":  b64.EncodeToString(forged) + "." + sig,
		"flipped sig":     payload + "." + flip(sig),
		"no signature":    payload + ".",
		"no dot":          payload,
		"empty":           "",
		"other key":       NewSigner(Keys{API: testMAC("other")}, nil).Sign(claims()),
		"garbage payload": "!!!." + sig,
	}
	for name, bad := range cases {
		if _, err := s.Verify(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func flip(s string) string {
	b := []byte(s)
	if b[0] == 'A' {
		b[0] = 'B'
	} else {
		b[0] = 'A'
	}
	return string(b)
}

func TestTicketWrongMember(t *testing.T) {
	s := NewSigner(Keys{API: testMAC("k")}, nil)
	tk := s.Sign(claims())
	if _, err := s.Owned(tk, 8); !errors.Is(err, ErrMember) {
		t.Fatalf("someone else's ticket: %v, want ErrMember", err)
	}
	if _, err := s.Owned(tk, 7); err != nil {
		t.Fatalf("own ticket: %v", err)
	}
}

func libClaims() Claims {
	return Claims{Member: 7, Item: "lib-3", Source: "lib-3", Play: "play1", File: "/media/Films/A.mkv", Plan: "m=remux&a=1&ac=1"}
}

// With MEDIA_PUBLIC_URL set the API signs library tickets with the media
// key, and both the API and the media service check them; Jellyfin
// tickets keep the API's key.
func TestTicketMediaKey(t *testing.T) {
	const secret = "0123456789abcdef-shared"
	api := NewSigner(Keys{API: testMAC("k"), Media: MediaMAC(secret), SignLibraryWithMedia: true}, nil)
	media := NewSigner(Keys{Media: MediaMAC(secret)}, nil)

	lib := api.Sign(libClaims())
	if !strings.HasPrefix(lib, mediaMark) || strings.ContainsAny(lib, "/?#+= ") {
		t.Fatalf("library ticket %q", lib)
	}
	for name, s := range map[string]*Signer{"api": api, "media": media} {
		if c, err := s.Verify(lib); err != nil || c.File != "/media/Films/A.mkv" {
			t.Fatalf("%s: %+v %v", name, c, err)
		}
	}
	jf := api.Sign(claims())
	if strings.HasPrefix(jf, mediaMark) {
		t.Fatalf("a Jellyfin ticket was signed with the media key: %q", jf)
	}
	if _, err := api.Verify(jf); err != nil {
		t.Fatal(err)
	}
	// The media service holds no API key: a Jellyfin ticket, or a library
	// ticket the API signed with its own key (proxy mode), is refused.
	if _, err := media.Verify(jf); !errors.Is(err, ErrInvalid) {
		t.Fatalf("media service took a Jellyfin ticket: %v", err)
	}
	proxyMode := NewSigner(Keys{API: testMAC("k"), Media: MediaMAC(secret)}, nil)
	own := proxyMode.Sign(libClaims())
	if strings.HasPrefix(own, mediaMark) {
		t.Fatalf("proxy mode signed with the media key: %q", own)
	}
	if _, err := media.Verify(own); !errors.Is(err, ErrInvalid) {
		t.Fatalf("media service took a ticket signed with the API's key: %v", err)
	}
	if _, err := media.Verify(mediaMark + own); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a mark added to the API's ticket: %v", err)
	}
	// The API in proxy mode still checks media tickets (a play started
	// before the setting changed).
	if _, err := proxyMode.Verify(lib); err != nil {
		t.Fatalf("proxy mode refused a media ticket: %v", err)
	}
	// The media key can't make a Jellyfin ticket the API accepts, even
	// signed properly.
	body, _ := json.Marshal(claims())
	payload := b64.EncodeToString(body)
	forged := mediaMark + payload + "." + b64.EncodeToString(MediaMAC(secret)([]byte(payload)))
	if _, err := api.Verify(forged); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a media-signed Jellyfin ticket: %v", err)
	}
	// Another secret, or the bare secret as the key (no label), fails.
	for name, s := range map[string]*Signer{
		"other secret": NewSigner(Keys{Media: MediaMAC("another-secret-0123")}, nil),
		"unlabelled":   NewSigner(Keys{Media: testMAC(secret)}, nil),
	} {
		if _, err := s.Verify(lib); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A stripped mark sends the ticket to the API key, which fails.
	if _, err := api.Verify(strings.TrimPrefix(lib, mediaMark)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("stripped mark: %v", err)
	}
}

func TestTicketMediaExpiry(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	api := NewSigner(Keys{API: testMAC("k"), Media: MediaMAC("0123456789abcdef"), SignLibraryWithMedia: true}, c.now)
	media := NewSigner(Keys{Media: MediaMAC("0123456789abcdef")}, c.now)
	tk := api.Sign(libClaims())
	c.t = c.t.Add(Life)
	if _, err := media.Verify(tk); !errors.Is(err, ErrExpired) {
		t.Fatalf("at expiry: %v", err)
	}
	if _, err := api.Owned(tk, 7); err != nil {
		t.Fatalf("Owned within the grace: %v", err)
	}
}

// A library ticket carries the play's Quality preset inside its plan: the
// media service, holding only the media key, reads the cap back from a
// ticket it checked, and a ticket edited to another quality fails its
// signature.
func TestTicketCarriesTheQuality(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	api := NewSigner(Keys{API: testMAC("k"), Media: MediaMAC("media secret"), SignLibraryWithMedia: true}, c.now)
	media := NewSigner(Keys{Media: MediaMAC("media secret")}, c.now)
	cl := libClaims()
	cl.Plan = plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "480p"}.String()
	tk := api.Sign(cl)
	got, err := media.Verify(tk)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := plan.Parse(got.Plan)
	if err != nil || pl.Quality != "480p" || pl.Mode != plan.Transcode {
		t.Fatalf("plan %+v %v", pl, err)
	}
	if q, ok := quality.Lookup(pl.Quality); !ok || q.Height != 480 {
		t.Fatalf("the cap is %+v", q)
	}
	// The same claims at another quality are another ticket; neither can
	// be turned into the other without the key.
	cl.Plan = plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "1080p"}.String()
	other := api.Sign(cl)
	payload := func(tk string) string { return strings.Split(strings.TrimPrefix(tk, mediaMark), ".")[0] }
	sig := func(tk string) string { return strings.Split(strings.TrimPrefix(tk, mediaMark), ".")[1] }
	if _, err := media.Verify(mediaMark + payload(other) + "." + sig(tk)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a swapped quality was taken: %v", err)
	}
}

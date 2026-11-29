// Package knowndevice is the proof that a browser or a phone has signed in
// to an account before, so its wrong passwords count in its own lenient
// bucket (package lockout) and a stranger elsewhere can never shut the
// owner out of their own sofa.
//
// The proof is a card: a random device id and up to MaxAccounts account
// entries, HMAC-signed with a key derived from SECRET_KEY. A browser keeps
// it in one long-lived cookie (CookieName); the phone app gets the same
// string back from a password sign-in and sends it with the next one, since
// the app has no device id of its own that the server could recognise.
//
// Nothing personal is in it: an entry is a tag (a truncated HMAC of the
// account's id, unreadable and unforgeable without the key) and the day it
// was written. The device id is random and used only to name the device's
// bucket. Nothing is stored on the server, so there is no table to clean
// and no lookup on the sign-in path: checking a card is one HMAC.
//
// A card that does not verify, has run out, or lacks the account's tag is
// simply no proof (the try counts as unknown), never an error: a stale
// cookie must not stop a sign-in.
package knowndevice

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// CookieName is the browser's card.
	CookieName = "mn_kd"
	// MaxAccounts is how many accounts one card remembers, newest first: a
	// family's shared browser, without letting the cookie grow.
	MaxAccounts = 5
	// Life is how long an entry is good after the sign-in that wrote it:
	// 400 days, the most a browser keeps a cookie. Each sign-in renews it.
	Life = 400 * 24 * time.Hour
	// MaxLength bounds what is parsed (a cookie or a request field).
	MaxLength = 512

	version  = "1"
	idLen    = 16
	tagLen   = 16
	entryLen = tagLen + 4 // tag, then the day written (days since 1970, uint32)
	macLen   = 32
)

var b64 = base64.RawURLEncoding

// Signer is the MAC under the derived key (crypto.Keys.KnownDeviceMAC); the
// key never leaves package crypto.
type Signer func(msg []byte) []byte

// Jar reads and writes cards.
type Jar struct {
	mac    Signer
	secure bool
	now    func() time.Time
}

// New makes a jar. secure marks the cookie Secure (an https PUBLIC_URL).
func New(mac Signer, secure bool) *Jar { return &Jar{mac: mac, secure: secure, now: time.Now} }

// SetClock replaces the clock (tests).
func (j *Jar) SetClock(now func() time.Time) { j.now = now }

type entry struct {
	tag []byte
	day uint32
}

// Card is a verified card. The zero of *Card (nil) is "no proof".
type Card struct {
	id      []byte
	entries []entry
}

// Device is the card's device id in hex: the name of its bucket.
func (c *Card) Device() string {
	if c == nil {
		return ""
	}
	return hex.EncodeToString(c.id)
}

// tag is the account's entry tag. Domain-separated from the card's own MAC
// ("account|" against "card v1|"), so a tag can never pass for a signature.
func (j *Jar) tag(accountID int32) []byte {
	return j.mac([]byte("account|" + strconv.FormatInt(int64(accountID), 10)))[:tagLen]
}

func (j *Jar) today() uint32 { return uint32(j.now().Unix() / 86400) }

// Knows reports whether card proves a past sign-in to accountID that has
// not run out.
func (j *Jar) Knows(c *Card, accountID int32) bool {
	if c == nil {
		return false
	}
	want := j.tag(accountID)
	oldest := j.today() - uint32(Life/(24*time.Hour))
	for _, e := range c.entries {
		if hmac.Equal(e.tag, want) && e.day >= oldest {
			return true
		}
	}
	return false
}

// Read verifies raw (a cookie value or the app's field) and returns the
// card, or nil for anything that is not a good card.
func (j *Jar) Read(raw string) *Card {
	if raw == "" || len(raw) > MaxLength {
		return nil
	}
	v, rest, ok := strings.Cut(raw, ".")
	if !ok || v != version {
		return nil
	}
	body64, sig64, ok := strings.Cut(rest, ".")
	if !ok {
		return nil
	}
	body, err1 := b64.DecodeString(body64)
	sig, err2 := b64.DecodeString(sig64)
	if err1 != nil || err2 != nil || len(sig) != macLen {
		return nil
	}
	if !hmac.Equal(sig, j.sign(body)) {
		return nil
	}
	if len(body) < idLen || (len(body)-idLen)%entryLen != 0 || (len(body)-idLen)/entryLen > MaxAccounts {
		return nil
	}
	c := &Card{id: body[:idLen]}
	for p := body[idLen:]; len(p) > 0; p = p[entryLen:] {
		c.entries = append(c.entries, entry{tag: p[:tagLen], day: binary.BigEndian.Uint32(p[tagLen:entryLen])})
	}
	return c
}

func (j *Jar) sign(body []byte) []byte { return j.mac(append([]byte("card v1|"), body...)) }

// Remember is the card after a right sign-in to accountID on this device:
// the same device id when there was a card (so its bucket stays its own),
// a fresh one when not; this account's entry first and renewed; entries
// that ran out dropped; at most MaxAccounts kept.
func (j *Jar) Remember(c *Card, accountID int32) string {
	id := make([]byte, idLen)
	if c != nil {
		copy(id, c.id)
	} else {
		_, _ = rand.Read(id)
	}
	want := j.tag(accountID)
	oldest := j.today() - uint32(Life/(24*time.Hour))
	kept := []entry{{tag: want, day: j.today()}}
	if c != nil {
		for _, e := range c.entries {
			if len(kept) == MaxAccounts {
				break
			}
			if !hmac.Equal(e.tag, want) && e.day >= oldest {
				kept = append(kept, e)
			}
		}
	}
	body := append([]byte{}, id...)
	for _, e := range kept {
		body = append(body, e.tag...)
		body = binary.BigEndian.AppendUint32(body, e.day)
	}
	return version + "." + b64.EncodeToString(body) + "." + b64.EncodeToString(j.sign(body))
}

// FromRequest is the browser's card, or nil.
func (j *Jar) FromRequest(r *http.Request) *Card {
	ck, err := r.Cookie(CookieName)
	if err != nil {
		return nil
	}
	return j.Read(ck.Value)
}

// SetCookie stores value as the browser's card. HttpOnly (no script reads
// it), SameSite Lax, the whole site, for Life. It is no sign-in: holding
// it only earns gentler waits on that account's password.
func (j *Jar) SetCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: value, Path: "/", MaxAge: int(Life.Seconds()),
		Expires: j.now().Add(Life), HttpOnly: true, Secure: j.secure, SameSite: http.SameSiteLaxMode,
	})
}

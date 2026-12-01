// Package ticket is the in-browser player's stream tickets: signed,
// short-lived links to one play's media, checked without a database read.
//
// A ticket is a signed set of claims (Claims): whose play it is, which item
// and media source, Jellyfin's play session, or for a library file its path
// and plan. Whoever serves the bytes checks the signature and the expiry and
// nothing else: no session cookie, no database read, so a segment costs one
// HMAC and one file read or upstream request. The routes that change state
// (reporting progress) are signed-in API calls that also check the ticket
// belongs to the person calling (Signer.Owned).
//
// Two keys sign tickets, and a ticket says which in its first characters,
// so checking one stays a single HMAC:
//
//   - the API's key, derived from SECRET_KEY (crypto.Keys.StreamMAC): every
//     Jellyfin ticket, and library tickets while their bytes pass through
//     the API's stream proxy (MEDIA_PUBLIC_URL empty);
//   - the media key, derived from MEDIA_SECRET (MediaMAC): library tickets
//     when the browser fetches them straight from the media service
//     (MEDIA_PUBLIC_URL set). The media service checks these itself, so it
//     holds this key, never SECRET_KEY, and a ticket it can check can only
//     ever be a library ticket: a media machine that leaks its key cannot
//     make a Jellyfin ticket the API would accept.
//
// The API verifies both kinds whenever libraries are on, so plays started
// before MEDIA_PUBLIC_URL was set or cleared still report and refresh.
package ticket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Life is how long a ticket opens its stream: long enough for a long film
// with pauses, short enough that a copied link soon stops working. The
// player asks for a fresh one when a ticket runs out mid-film.
const Life = 6 * time.Hour

// Claims are what a ticket says. The short JSON names keep the URL short:
// every segment request carries the whole ticket.
type Claims struct {
	Member      int32  `json:"u"`           // the Movie Night person the play belongs to
	Item        string `json:"i"`           // Jellyfin item id
	Source      string `json:"m"`           // Jellyfin media source id
	PlaySession string `json:"p"`           // Jellyfin's PlaySessionId (its transcode job)
	Device      string `json:"d"`           // the Jellyfin device id the play runs under
	Play        string `json:"s"`           // Movie Night's play session (play_sessions.id)
	Runtime     int    `json:"r,omitempty"` // seconds; for the watched-at-the-end rule
	Credits     int    `json:"c,omitempty"` // seconds where the credits start; 0 when unknown
	// A play from Movie Night's own library (no Jellyfin): the file's path
	// on the media service and how it is sent (plan.Plan). Item and Source
	// are then both "lib-<media_files.id>" (what online subtitles are
	// stored under), and PlaySession and Device are empty.
	File string `json:"f,omitempty"`
	Plan string `json:"x,omitempty"`
	// At is where the player is expected to start, in whole seconds (the
	// resume point; 0 for the beginning): the media service starts making
	// segments there when the player first asks for the init segment, so a
	// resumed play does not first start converting at 0:00 and then again
	// at the resume point. Only a hint: the segment the player asks for
	// always wins.
	At      int   `json:"a,omitempty"`
	Expires int64 `json:"e"` // Unix seconds
}

// Library reports whether the ticket is for a library file (the media
// service) rather than a Jellyfin item.
func (c Claims) Library() bool { return c.File != "" }

// Errors a ticket can fail with. ErrInvalid and ErrExpired both mean "ask
// for a new one": a stream answers 403 either way.
var (
	ErrInvalid = errors.New("stream ticket is not valid")
	ErrExpired = errors.New("stream ticket has expired")
	ErrMember  = errors.New("stream ticket belongs to someone else")
)

// mediaMark starts a ticket signed with the media key. A plain ticket's
// payload is base64 of a JSON object, so it always starts "ey": the mark
// can never be mistaken for one. The mark itself is not signed and needs
// not be: it only picks the key, and a moved or removed mark makes the
// signature fail under the other key.
const mediaMark = "m."

// mediaLabel separates the ticket key from MEDIA_SECRET's other use (the
// bearer token every API call to the media service carries), so the key
// signing tickets never travels in a header.
const mediaLabel = "movienight:media-stream-ticket:v1"

// MediaMAC is the MAC of tickets signed with the media key: HMAC-SHA256
// under a key derived from MEDIA_SECRET with a fixed label. Both the API
// and the media service build it from their shared MEDIA_SECRET.
func MediaMAC(secret string) func([]byte) []byte {
	d := hmac.New(sha256.New, []byte(secret))
	d.Write([]byte(mediaLabel))
	key := d.Sum(nil)
	return func(msg []byte) []byte {
		m := hmac.New(sha256.New, key)
		m.Write(msg)
		return m.Sum(nil)
	}
}

// Keys are the MACs a Signer holds; the keys themselves stay with whoever
// made the functions.
type Keys struct {
	// API is crypto.Keys.StreamMAC. Nil on the media service, which must
	// never hold SECRET_KEY: it then refuses every ticket but the media
	// key's.
	API func([]byte) []byte
	// Media is MediaMAC(MEDIA_SECRET); nil when there are no libraries.
	Media func([]byte) []byte
	// SignLibraryWithMedia signs library tickets with Media rather than
	// API: MEDIA_PUBLIC_URL is set, and the browser takes such tickets
	// straight to the media service. It needs Media.
	SignLibraryWithMedia bool
}

// Signer makes and checks tickets.
type Signer struct {
	keys Keys
	now  func() time.Time
}

// NewSigner makes a signer. now is time.Now outside tests. It panics when
// SignLibraryWithMedia has no Media key: config refuses MEDIA_PUBLIC_URL
// without MEDIA_SECRET, so only a wiring mistake gets here.
func NewSigner(keys Keys, now func() time.Time) *Signer {
	if keys.SignLibraryWithMedia && keys.Media == nil {
		panic("ticket: SignLibraryWithMedia without a media key")
	}
	if now == nil {
		now = time.Now
	}
	return &Signer{keys: keys, now: now}
}

var b64 = base64.RawURLEncoding

// Sign makes a ticket for c, valid for Life from now (c.Expires is set
// here, whatever it held). Only the API signs, so the API key is there
// for any ticket not signed with the media key.
func (s *Signer) Sign(c Claims) string {
	c.Expires = s.now().Add(Life).Unix()
	body, _ := json.Marshal(c) // plain strings and numbers: cannot fail
	payload := b64.EncodeToString(body)
	if c.Library() && s.keys.SignLibraryWithMedia {
		return mediaMark + payload + "." + b64.EncodeToString(s.keys.Media([]byte(payload)))
	}
	return payload + "." + b64.EncodeToString(s.keys.API([]byte(payload)))
}

// Verify checks a ticket's signature and expiry and returns its claims.
func (s *Signer) Verify(ticket string) (Claims, error) { return s.verify(ticket, 0) }

func (s *Signer) verify(ticket string, grace time.Duration) (Claims, error) {
	mac := s.keys.API
	rest, media := strings.CutPrefix(ticket, mediaMark)
	if media {
		mac = s.keys.Media
	}
	if mac == nil {
		return Claims{}, ErrInvalid
	}
	payload, sig, ok := strings.Cut(rest, ".")
	if !ok || payload == "" || sig == "" {
		return Claims{}, ErrInvalid
	}
	got, err := b64.DecodeString(sig)
	// The MAC is over the encoded payload, so it is checked before the
	// payload is decoded at all: nothing unsigned is ever parsed.
	if err != nil || !hmac.Equal(got, mac([]byte(payload))) {
		return Claims{}, ErrInvalid
	}
	body, err := b64.DecodeString(payload)
	if err != nil {
		return Claims{}, ErrInvalid
	}
	var c Claims
	if err := json.Unmarshal(body, &c); err != nil || c.Item == "" || c.Member == 0 {
		return Claims{}, ErrInvalid
	}
	// The media key signs library tickets only (see the package comment).
	if media && !c.Library() {
		return Claims{}, ErrInvalid
	}
	if s.now().Add(-grace).Unix() >= c.Expires {
		return Claims{}, ErrExpired
	}
	return c, nil
}

// ReportGrace is how long after its expiry a ticket still identifies its
// play to the signed-in person's own reports: a film paused overnight is
// still reported (and recorded) when it is stopped in the morning.
const ReportGrace = 48 * time.Hour

// Owned checks a ticket for the signed-in person's own calls (reports,
// switching tracks): the signature, the person, and an expiry stretched by
// ReportGrace. It opens no stream: only Verify does that.
func (s *Signer) Owned(ticket string, member int32) (Claims, error) {
	c, err := s.verify(ticket, ReportGrace)
	if err != nil {
		return Claims{}, err
	}
	if c.Member != member {
		return Claims{}, ErrMember
	}
	return c, nil
}

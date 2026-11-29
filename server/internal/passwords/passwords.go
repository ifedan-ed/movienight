// Package passwords is sign-in with a username and password (PASSWORD_SIGNIN):
// hashing on a bounded pool, checking, and the
// lockout against guessing.
package passwords

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/crypto"
	"movienight/server/internal/knowndevice"
	"movienight/server/internal/lockout"
	"movienight/server/internal/ratelimit"
	"movienight/server/internal/store"
	"movienight/server/internal/users"
)

// MaxLength: a longer password is refused (setting) or never checked
// (signing in), so a huge one cannot be used to load the server.
const MaxLength = 200

// Wrong passwords are counted per account by package lockout (growing
// waits, a day at most, a gentler count for the account's own known
// devices: package knowndevice). The caller's network meets only a flood
// ceiling, SIGNIN_CHECKS_PER_MINUTE password checks a minute from one IPv4
// address or IPv6 /64 (config.go): far above a household or a hall, so one
// person guessing behind a shared address shuts nobody else out, while a
// script hammering from one place is still slowed. The account's count is
// the real guard.
//
// (Before 2026-11-28 the lockout was 5 wrong per username and caller
// address in 15 minutes, counted after the hash: a guesser with many
// addresses, or a fresh address in one IPv6 /64 per try, was unbounded, a
// burst ran past 5, and one guesser on a household's address locked the
// whole household out.)

// Workers bounds how many scrypt computations run at once in one process.
// Each takes ~0.1 s of CPU and 32 MiB of memory, so unbounded goroutines
// under a burst of sign-in attempts would mean unbounded memory: 4 at once
// caps it at 128 MiB and still clears 40 checks a second. Callers wait their
// turn (bounded by their request's context).
const Workers = 4

// Hasher runs scrypt on a fixed pool of slots.
type Hasher struct {
	slots chan struct{}
	dummy func() string
}

// NewHasher makes a pool of Workers slots.
func NewHasher() *Hasher {
	h := &Hasher{slots: make(chan struct{}, Workers)}
	// Checked against when a username does not exist or has no password, so
	// a wrong username takes as long as a wrong password (no telling which
	// usernames exist from the timing). Made once, on first use.
	h.dummy = sync.OnceValue(func() string {
		v, _ := crypto.HashPassword(crypto.NewToken(16))
		return v
	})
	return h
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.slots }

// Hash hashes a new password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	return crypto.HashPassword(password)
}

// Check reports whether password matches stored (nil: compare against the
// dummy, and report false).
func (h *Hasher) Check(ctx context.Context, password string, stored *string) (bool, error) {
	target := ""
	if stored != nil {
		target = *stored
	} else {
		target = h.dummy()
	}
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()
	return crypto.CheckPassword(password, target) && stored != nil, nil
}

// Error is a password that cannot be set, in words a person can act on.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// ErrNetworkBusy: the caller's network is past the flood ceiling.
var ErrNetworkBusy = errors.New("too many password checks from this network")

// Service checks and sets passwords.
type Service struct {
	hasher    *Hasher
	users     *users.Service
	tries     *lockout.Counter
	jar       *knowndevice.Jar
	network   *ratelimit.Window
	minLength int
}

// NewService wires the hasher, the people store, the per-account counts,
// the known-device cards and the per-network flood ceiling.
func NewService(h *Hasher, u *users.Service, tries *lockout.Counter, jar *knowndevice.Jar, network *ratelimit.Window, minLength int) *Service {
	return &Service{hasher: h, users: u, tries: tries, jar: jar, network: network, minLength: minLength}
}

// Jar is the known-device cards (the web and the API hand them out).
func (s *Service) Jar() *knowndevice.Jar { return s.jar }

// Validate refuses a password too short or too long to set.
func (s *Service) Validate(password string) error {
	n := len([]rune(password))
	if n < s.minLength {
		return &Error{fmt.Sprintf("Use at least %d characters.", s.minLength)}
	}
	if n > MaxLength {
		return &Error{fmt.Sprintf("Use at most %d characters.", MaxLength)}
	}
	return nil
}

// Attempt is where a sign-in comes from: the caller's network as limits
// count it (httpx.Callers.Bucket: an IPv4 address, an IPv6 /64) and the
// device's known-device card, if it brought a good one (nil otherwise).
type Attempt struct {
	Network string
	Card    *knowndevice.Card
}

// bucket is which count a try on username goes to: the device's own when
// its card proves an earlier sign-in to this very account, the account's
// shared unknown one otherwise. The unknown key is the cleaned username
// whether or not such an account exists, so a name nobody has is counted
// and answered exactly like a real one (no telling which exist).
func (s *Service) bucket(username string, u *store.User, card *knowndevice.Card) (lockout.Rule, string) {
	if u != nil && s.jar.Knows(card, u.ID) {
		return lockout.PasswordKnown, username + "\x00d:" + card.Device()
	}
	return lockout.PasswordUnknown, username
}

// Authenticate returns the person whose username and password these are,
// or (nil, nil) for a wrong pair. *lockout.TooMany while the bucket waits
// (or when this wrong try earned a wait), ErrNetworkBusy past the flood
// ceiling. Any other error (Valkey or Postgres down) is returned as is:
// sign-in then fails closed rather than skipping the count.
//
// The order matters: the account is looked up (cheap) to pick its bucket,
// the try is counted (atomic, before the hash: a burst is held to the
// cap), and only then is the 0.1 s hash run. A hash that could not run is
// taken back, since it was no guess.
func (s *Service) Authenticate(ctx context.Context, rawUsername, password string, at Attempt) (*store.User, error) {
	ok, err := s.network.Take(ctx, at.Network)
	if err != nil {
		return nil, fmt.Errorf("network ceiling: %w", err)
	}
	if !ok {
		return nil, ErrNetworkBusy
	}
	username := users.CleanUsername(rawUsername)
	var u *store.User
	if username != "" {
		found, err := s.users.ByUsername(ctx, username)
		switch {
		case err == nil:
			u = &found
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}
	rule, key := s.bucket(username, u, at.Card)
	try, err := s.tries.Begin(ctx, rule, key)
	if err != nil {
		return nil, err
	}
	var stored *string
	if u != nil && u.AccountID == nil {
		// A profile (account_id set) is never signed in to: it is chosen
		// after the account's sign-in. Checked against the dummy, so it
		// takes as long as any wrong password.
		stored = u.PasswordHash
	}
	right := false
	if len([]rune(password)) <= MaxLength {
		if right, err = s.hasher.Check(ctx, password, stored); err != nil {
			try.Void(ctx)
			return nil, err
		}
	}
	if !right {
		return nil, try.Wrong(ctx)
	}
	if err := try.Right(ctx); err != nil {
		return nil, fmt.Errorf("lockout reset: %w", err)
	}
	return u, nil
}

// Matches reports whether password is the person's current one (the
// account page asks before a change).
//
// Counted too, in its own lenient bucket: a browser left signed in must not
// be a way to guess the password without limit and then change it. Its
// own bucket, so it never costs the owner a sign-in. *lockout.TooMany past
// it.
func (s *Service) Matches(ctx context.Context, u store.User, password string) (bool, error) {
	if len([]rune(password)) > MaxLength {
		return false, nil
	}
	try, err := s.tries.Begin(ctx, lockout.PasswordKnown, users.CleanUsername(u.Username)+"\x00current")
	if err != nil {
		return false, err
	}
	ok, err := s.hasher.Check(ctx, password, u.PasswordHash)
	switch {
	case err != nil:
		try.Void(ctx)
		return false, err
	case !ok:
		return false, try.Wrong(ctx)
	}
	return true, try.Right(ctx)
}

// Set validates and stores a new password, raising the session epoch (every
// browser session made before is signed out; the caller re-stamps the one
// that made the change).
func (s *Service) Set(ctx context.Context, u store.User, password string) (store.User, error) {
	if err := s.Validate(password); err != nil {
		return u, err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return u, err
	}
	saved, err := s.users.SetPassword(ctx, u.ID, &hash)
	if err != nil {
		return saved, err
	}
	// A new password ends a stranger's run of guesses at the old one: the
	// unknown count starts afresh (as Zitadel's does at a reset). Not
	// clearing it would only be a nuisance, so a failure here is ignored.
	_ = s.tries.Clear(ctx, lockout.PasswordUnknown, users.CleanUsername(saved.Username))
	return saved, nil
}

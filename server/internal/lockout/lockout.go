// Package lockout counts wrong passwords, PINs and codes per account, with
// waits that grow and never become a permanent lock (the "smart lockout"
// every example app shares; NIST SP 800-63B rate limiting: growing delays,
// far fewer than 100 wrong tries in a row, and no way for a stranger to
// lock the owner out for good).
//
// Why it replaced the old lockout: Movie Night counted 5 wrong passwords per
// (username, caller address) in 15 minutes, and only after the hash compare.
// That had three holes:
//
//   - a guesser with many addresses (or one IPv6 /64, where each try could
//     come from a new address) got 5 tries per address, so a botnet's tries
//     on one account were unbounded;
//   - tries sent all at once each passed the "blocked?" check before any of
//     them was counted, so a burst ran far past 5;
//   - one person guessing behind a household's shared address locked the
//     whole household out of that username.
//
// Here the count belongs to the account (the username, hashed), and it is
// taken before the hash compare, atomically: a Lua script checks a wait
// still running, increments and refuses past the cap in one Valkey round
// trip, so 50 tries sent together are held to exactly the cap. The caller's
// network only meets a separate flood ceiling (package passwords).
//
// Two kinds of bucket keep the owner in (package knowndevice): tries from a
// device that has signed in to this account before count in that device's
// own bucket, with more lenient numbers; every other try counts in the
// account's shared "unknown" bucket. A stranger can fill only the unknown
// bucket, so the owner's own phone or browser keeps working.
//
// Keys are sha256-hashed (no username in Valkey in the clear) and each count
// lives Life from its last try: the longest wait is a day, then it is gone.
package lockout

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Life is how long a count lives after its last try, and so the wait once
// a rule's cap is reached: a day, then the account starts afresh. Long
// enough that guessing is hopeless (5 wrong passwords a day from strangers
// is under 2,000 a year), short enough that nobody is ever locked out for
// good.
const Life = 24 * time.Hour

// Rule is one kind of check in one bucket: the wait after each wrong try
// short of the cap (Waits[n-1] after the n-th; 0 for none) and the cap,
// whose wrong try closes the kind for Life.
type Rule struct {
	Kind  string
	Waits []time.Duration
	Max   int64
}

// The rules, the same numbers in every example app so their documents
// agree (Movie Night and its sister apps).
var (
	// PasswordUnknown: tries on an account from anywhere but its own known
	// devices. 2 free, 1 minute after the 3rd, 5 minutes after the 4th,
	// closed for a day at the 5th.
	PasswordUnknown = Rule{Kind: "password", Max: 5,
		Waits: []time.Duration{0, 0, time.Minute, 5 * time.Minute}}
	// PasswordKnown: tries from one device that has signed in to this
	// account before. 4 free (a mistyped password on the sofa), then 1, 5
	// and 15 minutes, an hour, 4 hours, closed for a day at the 10th.
	PasswordKnown = Rule{Kind: "password-known", Max: 10, Waits: lenient}
	// PIN: a profile's 4-digit PIN. Whoever guesses one is already signed in
	// to the account, on the household's own devices, so there is no known
	// and unknown here: one lenient count per profile. At most 10 wrong a
	// day, a 10,000-value PIN takes years to guess, and a child typing wrong
	// PINs shuts the grown-up out of nothing worse than a wait (signing in
	// again lands on the account's own profile).
	PIN = Rule{Kind: "pin", Max: 10, Waits: lenient}
	// TVCode: wrong TV sign-in codes typed by one signed-in account (the
	// /link page, the phone app). See package devices for why the code
	// space makes guessing hopeless even without this; this bounds it.
	TVCode = Rule{Kind: "tv-code", Max: 10, Waits: lenient}
)

var lenient = []time.Duration{0, 0, 0, 0, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour}

// Wait is the wait after the n-th wrong try: the whole Life at the cap.
func (r Rule) Wait(n int64) time.Duration {
	if n >= r.Max {
		return Life
	}
	if n < 1 || int(n) > len(r.Waits) {
		return 0
	}
	return r.Waits[n-1]
}

// TooMany is the refusal: a wait running, or the cap reached. Every caller
// says it the same way for every account, whether or not it exists.
type TooMany struct{ For time.Duration }

func (e *TooMany) Error() string { return e.Text() }

// Text is the sentence a person reads: "Too many tries. Wait 5 minutes."
func (e *TooMany) Text() string { return "Too many tries. Wait " + WaitText(e.For) + "." }

// WaitText is a wait said plainly: minutes, rounded up, under two hours;
// hours, rounded up, beyond.
func WaitText(d time.Duration) string {
	m := int64((d + time.Minute - 1) / time.Minute)
	if m < 1 {
		m = 1
	}
	switch {
	case m == 1:
		return "1 minute"
	case m < 120:
		return fmt.Sprintf("%d minutes", m)
	}
	return fmt.Sprintf("%d hours", (m+59)/60)
}

// Counter keeps the counts in the shared Valkey (every API replica sees
// the same ones).
type Counter struct {
	kv  valkey.Client
	now func() time.Time
}

// New makes a counter on kv.
func New(kv valkey.Client) *Counter { return &Counter{kv: kv, now: time.Now} }

// SetClock replaces the clock (tests).
func (c *Counter) SetClock(now func() time.Time) { c.now = now }

func hashed(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}

func countKey(kind, key string) string { return "lock:" + kind + ":" + hashed(key) }
func waitKey(kind, key string) string  { return "lock-wait:" + kind + ":" + hashed(key) }

// beginScript is the whole check before a try, atomic in one round trip:
// a wait still running refuses (-1 and the ms left); past the cap the
// increment is taken back and refused (-2); else the count's life is
// renewed and its number returned.
var beginScript = valkey.NewLuaScript(`
local untilMs = tonumber(redis.call('GET', KEYS[2]) or '0')
local now = tonumber(ARGV[1])
if untilMs > now then return {-1, untilMs - now} end
local n = redis.call('INCR', KEYS[1])
if n > tonumber(ARGV[2]) then
  redis.call('DECR', KEYS[1])
  return {-2, 0}
end
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return {n, 0}`)

// voidScript takes one try back, never below zero (a count that expired
// meanwhile is not turned negative).
var voidScript = valkey.NewLuaScript(`
if tonumber(redis.call('GET', KEYS[1]) or '0') > 0 then return redis.call('DECR', KEYS[1]) end
return 0`)

// Try is one counted check in progress.
type Try struct {
	c    *Counter
	rule Rule
	key  string
	n    int64
}

// N is the try's number in its bucket (tests and logs).
func (t *Try) N() int64 { return t.n }

// Begin is called before the password, PIN or code is compared: it refuses
// with *TooMany while a wait runs or past the cap, and otherwise counts
// the try. key names the bucket (an account, or an account and one known
// device). Valkey away: an error, which callers refuse as "not working
// right now", never let through uncounted.
func (c *Counter) Begin(ctx context.Context, r Rule, key string) (*Try, error) {
	res, err := beginScript.Exec(ctx, c.kv, []string{countKey(r.Kind, key), waitKey(r.Kind, key)}, []string{
		strconv.FormatInt(c.now().UnixMilli(), 10), strconv.FormatInt(r.Max, 10), strconv.FormatInt(Life.Milliseconds(), 10),
	}).AsIntSlice()
	if err != nil {
		return nil, fmt.Errorf("lockout count: %w", err)
	}
	if len(res) != 2 {
		return nil, errors.New("lockout count: unexpected answer")
	}
	switch res[0] {
	case -1:
		return nil, &TooMany{For: time.Duration(res[1]) * time.Millisecond}
	case -2:
		// Only tries sent together get here (the cap's own wrong try sets
		// the day's wait): the full Life is the honest answer.
		return nil, &TooMany{For: Life}
	}
	return &Try{c: c, rule: r, key: key, n: res[0]}, nil
}

// Wrong records the answer as wrong. It returns *TooMany when this try
// earned a wait, so the person learns of it now rather than at the next
// try; nil while tries are still free. Valkey failing here loses only the
// shorter wait: the count, already taken, still holds the cap.
func (t *Try) Wrong(ctx context.Context) error {
	d := t.rule.Wait(t.n)
	if d <= 0 {
		return nil
	}
	until := t.c.now().Add(d).UnixMilli()
	_ = t.c.kv.Do(ctx, t.c.kv.B().Set().Key(waitKey(t.rule.Kind, t.key)).Value(strconv.FormatInt(until, 10)).
		Px(d).Build()).Error()
	return &TooMany{For: d}
}

// Right clears this bucket's count and wait (only this bucket: the owner
// signing in on a known device leaves a stranger's unknown count as it is).
func (t *Try) Right(ctx context.Context) error { return t.c.Clear(ctx, t.rule, t.key) }

// Void takes the try back: the answer was no guess (the hash could not run,
// the request was cancelled), so it must not cost the person a try.
func (t *Try) Void(ctx context.Context) {
	_ = voidScript.Exec(context.WithoutCancel(ctx), t.c.kv, []string{countKey(t.rule.Kind, t.key)}, nil).Error()
}

// Clear forgets a bucket (a right answer; a new password set).
func (c *Counter) Clear(ctx context.Context, r Rule, key string) error {
	return c.kv.Do(ctx, c.kv.B().Del().Key(countKey(r.Kind, key), waitKey(r.Kind, key)).Build()).Error()
}

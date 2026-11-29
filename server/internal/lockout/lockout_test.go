package lockout_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"movienight/server/internal/crypto"
	"movienight/server/internal/lockout"
	"movienight/server/internal/testbase"
)

// clock is a settable clock: the waits are checked against it, while the
// counts' life in Valkey runs on Valkey's own clock.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func counter(t *testing.T) (*lockout.Counter, *clock) {
	_, kv := testbase.Conns(t)
	c := lockout.New(kv)
	ck := &clock{t: time.Now()}
	c.SetClock(ck.now)
	return c, ck
}

// wrong runs one wrong try and returns the wait it earned (0 for none),
// or the refusal before it.
func wrong(t *testing.T, c *lockout.Counter, r lockout.Rule, key string) (earned time.Duration, refused bool) {
	t.Helper()
	ctx := context.Background()
	try, err := c.Begin(ctx, r, key)
	var many *lockout.TooMany
	if errors.As(err, &many) {
		return many.For, true
	}
	if err != nil {
		t.Fatal(err)
	}
	if errors.As(try.Wrong(ctx), &many) {
		return many.For, false
	}
	return 0, false
}

func TestTheRulesNumbers(t *testing.T) {
	cases := []struct {
		r     lockout.Rule
		waits []time.Duration // after the 1st, 2nd, ... wrong try
	}{
		{lockout.PasswordUnknown, []time.Duration{0, 0, time.Minute, 5 * time.Minute, lockout.Life}},
		{lockout.PasswordKnown, []time.Duration{0, 0, 0, 0, time.Minute, 5 * time.Minute, 15 * time.Minute,
			time.Hour, 4 * time.Hour, lockout.Life}},
		{lockout.PIN, []time.Duration{0, 0, 0, 0, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour, lockout.Life}},
	}
	for _, c := range cases {
		for i, want := range c.waits {
			if got := c.r.Wait(int64(i + 1)); got != want {
				t.Errorf("%s: after wrong try %d: %v, want %v", c.r.Kind, i+1, got, want)
			}
		}
		if c.r.Max > 100 {
			t.Errorf("%s: NIST allows at most 100 wrong in a row", c.r.Kind)
		}
	}
}

func TestWaitText(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Second: "1 minute", time.Minute: "1 minute", 61 * time.Second: "2 minutes",
		5 * time.Minute: "5 minutes", 4 * time.Hour: "4 hours", lockout.Life: "24 hours",
	} {
		if got := lockout.WaitText(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
	if got := (&lockout.TooMany{For: 5 * time.Minute}).Text(); got != "Too many tries. Wait 5 minutes." {
		t.Fatal(got)
	}
}

func TestWaitsGrowThenTheDayCloses(t *testing.T) {
	c, ck := counter(t)
	key := "acct-" + crypto.NewToken(6)
	r := lockout.PasswordUnknown
	for i, want := range []time.Duration{0, 0, time.Minute} {
		if got, refused := wrong(t, c, r, key); refused || got != want {
			t.Fatalf("wrong try %d: %v refused=%v", i+1, got, refused)
		}
	}
	// During the wait every try is refused, uncounted, with what is left.
	ck.t = ck.t.Add(30 * time.Second)
	if got, refused := wrong(t, c, r, key); !refused || got <= 0 || got > 30*time.Second {
		t.Fatalf("during the wait: %v refused=%v", got, refused)
	}
	ck.t = ck.t.Add(31 * time.Second)
	if got, _ := wrong(t, c, r, key); got != 5*time.Minute {
		t.Fatalf("4th: %v", got)
	}
	ck.t = ck.t.Add(5*time.Minute + time.Second)
	if got, _ := wrong(t, c, r, key); got != lockout.Life {
		t.Fatalf("5th: %v", got)
	}
	ck.t = ck.t.Add(23 * time.Hour)
	if _, refused := wrong(t, c, r, key); !refused {
		t.Fatal("open again within the day")
	}
}

func TestTheDayIsTemporary(t *testing.T) {
	// The day's close is a wait key with a life, never a flag that stays:
	// once both keys are gone (Valkey's expiry; here, as after the day,
	// the clock past the wait and the count cleared as its TTL would) the
	// account starts afresh.
	c, ck := counter(t)
	key := "acct-" + crypto.NewToken(6)
	for i := 0; i < 5; i++ {
		ck.t = ck.t.Add(lockout.Life) // past any wait
		wrong(t, c, lockout.PasswordUnknown, key)
	}
	ck.t = ck.t.Add(lockout.Life + time.Second)
	_ = c.Clear(context.Background(), lockout.PasswordUnknown, key) // what the count's 24 h TTL does
	if got, refused := wrong(t, c, lockout.PasswordUnknown, key); refused || got != 0 {
		t.Fatalf("after the day: %v refused=%v", got, refused)
	}
}

func TestATryIsCountedBeforeItIsAnsweredSoABurstHoldsToTheCap(t *testing.T) {
	// 50 tries at once on one account: exactly Max get through to the hash
	// (what an attacker gains from a burst is nothing), the rest refused.
	c, _ := counter(t)
	key := "acct-" + crypto.NewToken(6)
	r := lockout.PasswordUnknown
	var started atomic.Int64
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			try, err := c.Begin(context.Background(), r, key)
			if err != nil {
				var many *lockout.TooMany
				if !errors.As(err, &many) {
					t.Error(err)
				}
				return
			}
			started.Add(1)
			_ = try // answered later: all are in flight together
		}()
	}
	close(gate)
	wg.Wait()
	if got := started.Load(); got != r.Max {
		t.Fatalf("%d tries reached the hash, want %d", got, r.Max)
	}
}

func TestVoidGivesTheTryBackAndRightClearsOnlyItsBucket(t *testing.T) {
	c, _ := counter(t)
	ctx := context.Background()
	key := "acct-" + crypto.NewToken(6)
	// Max tries that could not be answered (the hash failed) cost nothing.
	for i := 0; i < int(lockout.PasswordUnknown.Max)+3; i++ {
		try, err := c.Begin(ctx, lockout.PasswordUnknown, key)
		if err != nil {
			t.Fatal(i, err)
		}
		try.Void(ctx)
	}
	// Two strangers' wrong tries, then the owner's right one in another
	// bucket: the strangers' count stays.
	wrong(t, c, lockout.PasswordUnknown, key)
	wrong(t, c, lockout.PasswordUnknown, key)
	own, err := c.Begin(ctx, lockout.PasswordKnown, key+"/device")
	if err != nil {
		t.Fatal(err)
	}
	_ = own.Right(ctx)
	if got, _ := wrong(t, c, lockout.PasswordUnknown, key); got != time.Minute {
		t.Fatalf("the owner's right answer cleared the strangers' count: %v", got)
	}
	// A right answer in the bucket itself clears it (and its wait).
	_ = c.Clear(ctx, lockout.PasswordUnknown, key)
	try, err := c.Begin(ctx, lockout.PasswordUnknown, key)
	if err != nil || try.N() != 1 {
		t.Fatal(err, try)
	}
}

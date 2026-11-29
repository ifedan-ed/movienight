package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/valkey-io/valkey-go"

	"movienight/server/internal/store"
)

// The kinds, as push_prefs names them.
const (
	KindReady    = "ready"
	KindAsked    = "asked"
	KindEpisodes = "episodes"
	KindTV       = "tv"
)

// tvEvery is how often one account can be told a TV wants in: a TV asking
// for a new code every five minutes is fine; anyone hammering the pairing
// route with someone's name is not news worth more than one ping a minute.
const tvEvery = time.Minute

// Notifier tells the news (see the package comment).
type Notifier struct {
	q    *store.Queries
	send Sender
	kv   valkey.Client // for the TV ping's limit; nil in the worker
	log  *slog.Logger
}

// NewNotifier makes the notifier. kv may be nil where TVWantsIn isn't used.
func NewNotifier(q *store.Queries, send Sender, kv valkey.Client, log *slog.Logger) *Notifier {
	return &Notifier{q: q, send: send, kv: kv, log: log}
}

// Summary is what one run told.
type Summary struct {
	Approvals, Arrivals, Episodes, Sent, Gone int
}

// Run tells everything untold of the first three kinds. A news item whose
// every phone failed for a passing reason (Apple out of reach) stays
// untold and goes next run; one with no phones at all is marked told, so a
// phone registered later is not sent old news.
func (n *Notifier) Run(ctx context.Context) (Summary, error) {
	var sum Summary
	var errs []error

	approvals, err := n.q.UntoldApprovals(ctx)
	if err != nil {
		return sum, err
	}
	for _, a := range approvals {
		devices, err := n.q.PushDevicesOfGrownUps(ctx, store.PushDevicesOfGrownUpsParams{AccountID: a.AccountID, Kind: KindAsked})
		if err != nil {
			return sum, err
		}
		m := Message{Title: a.KidName + " asked for", Body: name(a.Title, "a title"), Link: "movienight://approvals",
			Thread: "requests", Category: "MN_APPROVAL", Data: map[string]any{"approval_id": a.ID}}
		if n.tell(ctx, grownUps(devices), m, &sum, &errs) {
			if err := n.q.MarkApprovalTold(ctx, a.ID); err != nil {
				return sum, err
			}
			sum.Approvals++
		}
	}

	arrived, err := n.q.ArrivedRequests(ctx)
	if err != nil {
		return sum, err
	}
	for _, r := range arrived {
		devices, err := n.q.PushDevicesOfProfile(ctx, store.PushDevicesOfProfileParams{ProfileID: r.UserID, Kind: KindReady})
		if err != nil {
			return sum, err
		}
		m := Message{Title: "Ready to watch", Body: name(r.Title, "Your request"),
			Link: fmt.Sprintf("movienight://title/%s/%d", r.MediaType, r.TmdbID), Thread: "requests"}
		if n.tell(ctx, profile(devices), m, &sum, &errs) {
			if err := n.q.MarkRequestTold(ctx, r.ID); err != nil {
				return sum, err
			}
			sum.Arrivals++
		}
	}

	episodes, err := n.q.UntoldEpisodes(ctx)
	if err != nil {
		return sum, err
	}
	for _, e := range episodes {
		devices, err := n.q.PushDevicesOfProfile(ctx, store.PushDevicesOfProfileParams{ProfileID: e.UserID, Kind: KindEpisodes})
		if err != nil {
			return sum, err
		}
		body := fmt.Sprintf("S%d · E%d", e.Season, e.Episode)
		if e.Name != "" {
			body += " · " + e.Name
		}
		m := Message{Title: name(e.Show, "New episode"), Body: body,
			Link: fmt.Sprintf("movienight://season/%d/%d?episode=%d", e.TmdbID, e.Season, e.Episode), Thread: fmt.Sprintf("show-%d", e.TmdbID)}
		if n.tell(ctx, profile(devices), m, &sum, &errs) {
			if err := n.q.MarkEpisodeTold(ctx, store.MarkEpisodeToldParams{UserID: e.UserID, TmdbID: e.TmdbID, Season: e.Season, Episode: e.Episode}); err != nil {
				return sum, err
			}
			sum.Episodes++
		}
	}
	return sum, errors.Join(errs...)
}

// TVWantsIn tells an account's grown-ups that a TV asks to sign in to it,
// with the code it shows: Sign it in on the notification enters the code
// (POST /api/v1/me/devices/pair), exactly as typing it in would. Nothing
// is said when the name is no account (the TV learns nothing either way),
// and at most once a minute per account. Errors are logged, never the TV's
// problem.
func (n *Notifier) TVWantsIn(ctx context.Context, username, device, code string) {
	acct, err := n.q.AccountByUsername(ctx, username)
	if err != nil {
		return // no such account (or the database said no): nothing to tell
	}
	if n.kv != nil {
		key := fmt.Sprintf("push:tv:%d", acct)
		// SET NX answers nil when the key is there: told within the minute.
		err := n.kv.Do(ctx, n.kv.B().Set().Key(key).Value("1").Nx().Ex(tvEvery).Build()).Error()
		if valkey.IsValkeyNil(err) {
			return
		}
		if err != nil {
			n.log.WarnContext(ctx, "push: the TV ping's limit couldn't be read", "err", err)
			return
		}
	}
	devices, err := n.q.PushDevicesOfGrownUps(ctx, store.PushDevicesOfGrownUpsParams{AccountID: acct, Kind: KindTV})
	if err != nil {
		n.log.ErrorContext(ctx, "push: reading the phones", "err", err)
		return
	}
	shown := code
	if len(code) == 8 {
		shown = code[:4] + "-" + code[4:]
	}
	m := Message{Title: "A TV wants to sign in", Body: device + " · " + shown,
		Link: "movienight://link?code=" + code, Category: "MN_TV", Data: map[string]any{"code": code}}
	var sum Summary
	var errs []error
	n.tell(ctx, grownUps(devices), m, &sum, &errs)
	if err := errors.Join(errs...); err != nil {
		n.log.WarnContext(ctx, "push: a TV's sign-in", "err", err)
	}
}

type device struct {
	token   string
	sandbox bool
}

func grownUps(rows []store.PushDevicesOfGrownUpsRow) []device {
	out := make([]device, len(rows))
	for i, d := range rows {
		out[i] = device{d.Token, d.Sandbox}
	}
	return out
}

func profile(rows []store.PushDevicesOfProfileRow) []device {
	out := make([]device, len(rows))
	for i, d := range rows {
		out[i] = device{d.Token, d.Sandbox}
	}
	return out
}

// tell sends m to every phone and says whether the news counts as told:
// at least one phone got it, or none could (no phones, or every token
// dead).
func (n *Notifier) tell(ctx context.Context, devices []device, m Message, sum *Summary, errs *[]error) bool {
	delivered, passing := 0, 0
	for _, d := range devices {
		err := n.send.Send(ctx, d.token, d.sandbox, m)
		switch {
		case err == nil:
			delivered++
			sum.Sent++
		case errors.Is(err, ErrGone):
			sum.Gone++
			if err := n.q.DeletePushToken(ctx, d.token); err != nil {
				*errs = append(*errs, err)
			}
		default:
			passing++
			*errs = append(*errs, err)
		}
	}
	return delivered > 0 || passing == 0
}

func name(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}

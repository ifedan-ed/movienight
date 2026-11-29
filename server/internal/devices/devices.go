// Package devices signs in the phone app and TV apps.
//
// Phones: the app cannot use the browser's session, so it opens /app/connect
// in a browser; the person confirms; the page hands the app a one-time code
// (5 minutes, one use) on its own address (movienight://auth?code=...); the
// app swaps the code for its own token, proving with its PKCE verifier that
// it is the app that asked. Where PASSWORD_SIGNIN is on, the app may instead
// send a username and password (POST /api/v1/auth/password) and get the same
// token (Issue). The token ("mn_app_...") opens the whole API.
//
// TVs: the TV shows a short code (ABCD-2345) and polls with its own secret;
// a signed-in person types the code on the web or in the phone app; the
// TV's next poll collects its token. Two kinds of TV use this, told apart
// by the code's scope (migration 0031):
//
//   - Kodi (scope "scrobble", 10 minutes): its token ("mn_kodi_...") may
//     only report what was watched;
//   - the Android TV app (scope "app", 5 minutes), as Jellyfin's Quick
//     Connect: its token ("mn_app_...") is a phone's, opening the whole API,
//     so nobody has to type a password with a remote.
//
// Every token and code is stored as its sha256 only. A device token stops
// working after DEVICE_IDLE_DAYS unused or DEVICE_MAX_DAYS after it signed
// in, whichever comes first: the sign-in provider never sees these tokens,
// so a lost phone, or someone removed there, must not keep access for good.
package devices

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"movienight/server/internal/apierr"
	"movienight/server/internal/config"
	"movienight/server/internal/crypto"
	"movienight/server/internal/lockout"
	"movienight/server/internal/store"
)

// Token prefixes: a phone's token opens the whole API; a TV's only reports.
const (
	AppPrefix      = "mn_app_"
	ScrobblePrefix = "mn_kodi_"
	ScopeApp       = "app"
	ScopeScrobble  = "scrobble"
	// MaxTokenLength: a longer "token" is refused before any lookup.
	MaxTokenLength = 200
)

// Lifetimes (docs/limits.md, "Sign-in, phones and TVs").
const (
	CodeTTL = 5 * time.Minute  // a phone's one-time code
	FormTTL = 10 * time.Minute // a connect page stays valid
	PairTTL = 10 * time.Minute // a Kodi's code
	// AppPairTTL is shorter than Kodi's: the code hands over a token that
	// opens the whole API, so it should not lie about for long. The TV app
	// asks for a fresh code by itself when one runs out, so nobody waits on
	// it.
	AppPairTTL = 5 * time.Minute
	// PollInterval is how often a TV polls (seconds), sent to it.
	PollInterval = 3
	// touchEvery: "last used" is written at most this often, so a busy
	// device does not cost a database write per request.
	touchEvery = 10 * time.Minute
)

// PairAlphabet leaves out 0/O and 1/I/L, which people misread on a TV.
const PairAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

var (
	// ChallengeRe: a PKCE S256 challenge (43 chars) or a plain verifier-length value.
	ChallengeRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
	appRedirect  = regexp.MustCompile(`^movienight://[A-Za-z0-9/_-]*$`)
	expoRedirect = regexp.MustCompile(`^exp://[A-Za-z0-9.:_-]+(/--)?/[A-Za-z0-9/_-]*$`)
	notCodeChar  = regexp.MustCompile(`[^A-Z0-9]`)
)

// Service is the device sign-in store.
type Service struct {
	pool *pgxpool.Pool
	q    *store.Queries
	cfg  *config.Config
	keys *crypto.Keys
	// tries counts wrong TV codes per account (ConfirmPair).
	tries *lockout.Counter
	now   func() time.Time
}

// New makes the service.
func New(pool *pgxpool.Pool, cfg *config.Config, keys *crypto.Keys, tries *lockout.Counter) *Service {
	return &Service{pool: pool, q: store.New(pool), cfg: cfg, keys: keys, tries: tries, now: time.Now}
}

// RedirectOK: the app's sign-in may only return to the app itself (and Expo
// Go while developing, APP_DEV_REDIRECTS).
func (s *Service) RedirectOK(url string) bool {
	if appRedirect.MatchString(url) {
		return true
	}
	return s.cfg.AppDevRedirects && expoRedirect.MatchString(url)
}

// Expiry is when a device's sign-in runs out, and why then: "unused" (that
// many days without use) or "age" (that many days after it signed in).
func (s *Service) Expiry(t store.AppToken) (time.Time, string) {
	used := t.CreatedAt
	if t.LastUsedAt != nil {
		used = *t.LastUsedAt
	}
	idleEnd := used.Add(days(s.cfg.DeviceIdleDays))
	ageEnd := t.CreatedAt.Add(days(s.cfg.DeviceMaxDays))
	if !idleEnd.After(ageEnd) {
		return idleEnd, "unused"
	}
	return ageEnd, "age"
}

func (s *Service) expiredMessage(t store.AppToken) string {
	what := "This phone"
	if t.Scope == ScopeScrobble {
		what = "This TV"
	}
	if _, why := s.Expiry(t); why == "unused" {
		return fmt.Sprintf("%s's sign-in ran out: it wasn't used for %d days. Sign in again.", what, s.cfg.DeviceIdleDays)
	}
	return fmt.Sprintf("%s's sign-in ran out: it signed in %d days ago. Sign in again.", what, s.cfg.DeviceMaxDays)
}

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

// ---------------------------------------------------------------------------
// Phones
// ---------------------------------------------------------------------------

// FormSig signs what the connect page shows, so its POST can carry nothing
// else (and only within FormTTL).
func (s *Service) FormSig(username, challenge, redirect, device string, ts int64) string {
	return s.keys.ConnectSig(username, challenge, redirect, device, ts)
}

// CheckForm verifies a connect form's POST.
func (s *Service) CheckForm(username, challenge, redirect, device string, ts int64, sig string) *apierr.Error {
	if !ChallengeRe.MatchString(challenge) || !s.RedirectOK(redirect) {
		return apierr.New(http.StatusBadRequest, "This sign-in link isn't valid")
	}
	age := s.now().Unix() - ts
	if age < 0 {
		age = -age
	}
	if age > int64(FormTTL.Seconds()) || !crypto.SameHex(sig, s.FormSig(username, challenge, redirect, device, ts)) {
		return apierr.New(http.StatusBadRequest, "This sign-in page has expired; start again from the app")
	}
	return nil
}

// MakeCode creates the one-time code the connect page hands the app.
// profileID is the profile the browser is on (nil: the account's own): the
// phone starts on it, so a kid connecting a phone gets a kid's phone.
func (s *Service) MakeCode(ctx context.Context, userID int32, profileID *int32, challenge, device string) (string, error) {
	if err := s.q.DeleteExpiredAppCodes(ctx); err != nil {
		return "", err
	}
	if strings.TrimSpace(device) == "" {
		device = "Movie Night app"
	}
	code := crypto.NewToken(32)
	err := s.q.CreateAppCode(ctx, store.CreateAppCodeParams{
		CodeHash: crypto.TokenHash(code), UserID: userID, Challenge: challenge, Device: device,
		ExpiresAt: s.now().Add(CodeTTL), ProfileID: profileID,
	})
	return code, err
}

// Redeemed is a phone's new sign-in.
type Redeemed struct {
	Token    string
	Username string
	DeviceID int32
}

// Redeem swaps a code and its PKCE verifier for a device token. The code is
// consumed and the token made in one transaction.
func (s *Service) Redeem(ctx context.Context, code, verifier string) (*Redeemed, error) {
	codeHash := crypto.TokenHash(code)
	challenge := crypto.PKCEChallenge(verifier)
	var out *Redeemed
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.TakeAppCode(ctx, store.TakeAppCodeParams{CodeHash: codeHash, Challenge: challenge})
		if errors.Is(err, pgx.ErrNoRows) {
			// Why not: gone or expired, or the wrong app's verifier.
			kept, err := q.GetAppCode(ctx, codeHash)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && !kept.ExpiresAt.After(s.now())) {
				return apierr.New(http.StatusBadRequest, "That sign-in code expired; sign in again")
			}
			if err != nil {
				return err
			}
			return apierr.New(http.StatusBadRequest, "That sign-in code was meant for another app")
		}
		if err != nil {
			return err
		}
		token, dev, err := createAppToken(ctx, q, row.UserID, row.ProfileID, row.Device)
		if err != nil {
			return err
		}
		u, err := q.GetUserByID(ctx, row.UserID)
		if err != nil {
			return err
		}
		out = &Redeemed{Token: token, Username: u.Username, DeviceID: dev.ID}
		return nil
	})
	return out, err
}

// Issue gives a phone that proved who it is some other way (its username and
// password, checked by the caller: POST /api/v1/auth/password) the same kind
// of device token the connect flow ends with, so everything after sign-in
// (expiry, Signed-in devices, signing out) is one path for both.
//
// The phone starts on the account's own profile: whoever typed the password
// is the account's owner.
func (s *Service) Issue(ctx context.Context, u store.User, device string) (*Redeemed, error) {
	token, dev, err := createAppToken(ctx, s.q, u.ID, nil, device)
	if err != nil {
		return nil, err
	}
	return &Redeemed{Token: token, Username: u.Username, DeviceID: dev.ID}, nil
}

// createAppToken makes a phone's token; only its sha256 is stored.
func createAppToken(ctx context.Context, q *store.Queries, userID int32, profileID *int32, device string) (string, store.AppToken, error) {
	token := AppPrefix + crypto.NewToken(32)
	dev, err := q.CreateAppToken(ctx, store.CreateAppTokenParams{
		UserID: userID, Name: device, TokenHash: crypto.TokenHash(token), Scope: ScopeApp, ProfileID: profileID,
	})
	return token, dev, err
}

// Bound is a device token's sign-in: the token, the profile it is on
// (User: the account's own row unless a profile was picked on it) and the
// account's username, which admin rights follow (users.Service.Visit).
type Bound struct {
	Token           store.AppToken
	User            store.User
	AccountUsername string
}

// UserForToken returns the sign-in behind a device token of one of scopes,
// or (nil, nil) when it is not one (unknown, wrong scope, not a device
// token at all). An expired token is deleted and answers 401 saying why.
// One query (AppTokenUser) reads the token and its profile together.
func (s *Service) UserForToken(ctx context.Context, token string, scopes ...string) (*Bound, error) {
	if !(strings.HasPrefix(token, AppPrefix) || strings.HasPrefix(token, ScrobblePrefix)) || len(token) > MaxTokenLength {
		return nil, nil
	}
	row, err := s.q.AppTokenUser(ctx, crypto.TokenHash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dev := row.AppToken
	allowed := false
	for _, sc := range scopes {
		allowed = allowed || dev.Scope == sc
	}
	if !allowed {
		return nil, nil
	}
	now := s.now()
	if end, _ := s.Expiry(dev); !now.Before(end) {
		msg := s.expiredMessage(dev)
		if err := s.q.DeleteAppToken(ctx, dev.ID); err != nil {
			return nil, err
		}
		return nil, apierr.Unauthorized(msg)
	}
	if dev.LastUsedAt == nil || now.Sub(*dev.LastUsedAt) > touchEvery {
		if err := s.q.TouchAppToken(ctx, dev.ID); err != nil {
			return nil, err
		}
	}
	return &Bound{Token: dev, User: row.User, AccountUsername: row.AccountUsername}, nil
}

// SetProfile puts a device on a profile (nil: the account's own). The
// caller (internal/profiles) has checked the profile and its PIN.
func (s *Service) SetProfile(ctx context.Context, deviceID int32, profileID *int32) error {
	return s.q.SetAppTokenProfile(ctx, store.SetAppTokenProfileParams{ID: deviceID, ProfileID: profileID})
}

// List returns a person's live devices, newest first, forgetting expired
// ones first.
func (s *Service) List(ctx context.Context, userID int32) ([]store.AppToken, error) {
	now := s.now()
	err := s.q.DropExpiredAppTokens(ctx, store.DropExpiredAppTokensParams{
		UserID: userID, CreatedBefore: now.Add(-days(s.cfg.DeviceMaxDays)), UsedBefore: now.Add(-days(s.cfg.DeviceIdleDays)),
	})
	if err != nil {
		return nil, err
	}
	return s.q.ListUserAppTokens(ctx, userID)
}

// SetPush keeps the APNs token of the phone signed in with deviceID, for
// the iPhone app's notifications (internal/push). A token Apple gives one
// install moves with it: the same token under an older sign-in goes.
func (s *Service) SetPush(ctx context.Context, deviceID int32, token string, sandbox bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit
	q := s.q.WithTx(tx)
	if err := q.DeletePushTokenElsewhere(ctx, store.DeletePushTokenElsewhereParams{Token: token, AppTokenID: deviceID}); err != nil {
		return err
	}
	if err := q.SetPushDevice(ctx, store.SetPushDeviceParams{AppTokenID: deviceID, Platform: "ios", Token: token, Sandbox: sandbox}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DropPush stops notifications to the phone signed in with deviceID.
func (s *Service) DropPush(ctx context.Context, deviceID int32) error {
	_, err := s.q.DeletePushDevice(ctx, deviceID)
	return err
}

// PushPrefs is which kinds of notification a profile wants; every kind
// while it has chosen nothing.
func (s *Service) PushPrefs(ctx context.Context, profileID int32) (store.GetPushPrefsRow, error) {
	p, err := s.q.GetPushPrefs(ctx, profileID)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.GetPushPrefsRow{Ready: true, Asked: true, Episodes: true, Tv: true}, nil
	}
	return p, err
}

// SetPushPrefs keeps a profile's choice of notifications.
func (s *Service) SetPushPrefs(ctx context.Context, profileID int32, ready, asked, episodes, tv bool) error {
	return s.q.SetPushPrefs(ctx, store.SetPushPrefsParams{UserID: profileID, Ready: ready, Asked: asked, Episodes: episodes, Tv: tv})
}

// SignOut signs one of the person's own devices out; false when there is no
// such device of theirs.
func (s *Service) SignOut(ctx context.Context, userID, deviceID int32) (bool, error) {
	n, err := s.q.DeleteUserAppToken(ctx, store.DeleteUserAppTokenParams{ID: deviceID, UserID: userID})
	return n > 0, err
}

// SignOutEverywhere is an admin's action: every phone and TV of one person.
func (s *Service) SignOutEverywhere(ctx context.Context, userID int32) (int64, error) {
	return s.q.DeleteAllUserAppTokens(ctx, userID)
}

// ---------------------------------------------------------------------------
// TVs
// ---------------------------------------------------------------------------

// NormalizeCode keeps only letters and digits, upper-cased: people type
// "abcd 2345" or "ABCD-2345" for the same code.
func NormalizeCode(code string) string {
	return notCodeChar.ReplaceAllString(strings.ToUpper(code), "")
}

// NewPairCode returns a fresh code as shown on the TV ("ABCD-2345").
func NewPairCode() string {
	var b [8]byte
	max := big.NewInt(int64(len(PairAlphabet)))
	for i := range b {
		n, _ := rand.Int(rand.Reader, max)
		b[i] = PairAlphabet[n.Int64()]
	}
	return string(b[:4]) + "-" + string(b[4:])
}

// PairTTLFor is how long a code of scope stays valid.
func PairTTLFor(scope string) time.Duration {
	if scope == ScopeApp {
		return AppPairTTL
	}
	return PairTTL
}

// StartPair makes a new code for a TV and the secret it polls with; scope
// is ScopeScrobble for Kodi or ScopeApp for the TV app, chosen by the route
// the TV called. The per-address limit is the caller's (internal/api), one
// limit for both routes; here is the install-wide cap on codes waiting at
// once (PAIR_CODES_WAITING), also shared. Count and insert are not one
// statement, so two replicas can each let one more through at the very
// edge: a soft cap, which is all it needs to be.
func (s *Service) StartPair(ctx context.Context, scope, device string) (code, poll string, err error) {
	if scope != ScopeScrobble && scope != ScopeApp {
		return "", "", fmt.Errorf("devices: unknown pair scope %q", scope)
	}
	if err := s.q.DeleteExpiredPairCodes(ctx); err != nil {
		return "", "", err
	}
	n, err := s.q.CountPairCodes(ctx)
	if err != nil {
		return "", "", err
	}
	if n >= int64(s.cfg.PairCodesWaiting) {
		return "", "", apierr.New(http.StatusTooManyRequests, "Too many sign-ins are waiting; try again in a few minutes")
	}
	device = strings.TrimSpace(device)
	if device == "" {
		device = "Kodi"
		if scope == ScopeApp {
			device = "Movie Night on a TV"
		}
	}
	code, poll = NewPairCode(), crypto.NewToken(32)
	err = s.q.CreatePairCode(ctx, store.CreatePairCodeParams{
		CodeHash: crypto.TokenHash(NormalizeCode(code)), PollHash: crypto.TokenHash(poll),
		Device: device, ExpiresAt: s.now().Add(PairTTLFor(scope)), Scope: scope,
	})
	return code, poll, err
}

// Confirmed is the TV a typed code belonged to: its name and the kind of
// sign-in it gets (ScopeScrobble or ScopeApp), so the page that took the
// code can say which.
type Confirmed struct {
	Device string
	Scope  string
}

// ConfirmPair: the person typed the TV's code.
//
// Changed from the Python: the token is no longer made here and kept
// (Fernet-encrypted) in pair_codes.token_enc until the TV collects it. It is
// made when the TV collects (CollectPair), so a code confirmed but never
// collected leaves no phantom "signed-in" TV behind, and no token ever sits
// in the database in any form but its hash. token_enc stays in the schema,
// unused, until a later migration drops it.
//
// profileID is the profile the person confirming is on (nil: the account's
// own): a Kodi reports that profile's watches, and the TV app starts on it
// (and then shows "Who's watching?" when the account has more than one).
// One route takes both kinds of code, so a person never has to know which
// kind of TV shows it.
//
// Guessing: a code is 8 characters of a 31-letter alphabet (31^8, about
// 8.5e11 values), at most PAIR_CODES_WAITING (200) wait at once, and each
// lives 5 or 10 minutes, so one guess finds some waiting code with odds
// of about 1 in 4 billion. Only a signed-in person can type one, and the
// wrong ones each account types are counted (lockout.TVCode: a few free,
// growing waits, at most 10 a day), counted before the database is asked
// so a burst is held to the count too. A code is not "killed" after wrong
// tries: a wrong guess names no code (it matches none), so there is no
// code to count against, and killing every waiting code after so many
// wrong tries install-wide would let one person stop every TV signing in.
func (s *Service) ConfirmPair(ctx context.Context, userID int32, profileID *int32, code string) (*Confirmed, error) {
	try, err := s.tries.Begin(ctx, lockout.TVCode, fmt.Sprintf("account:%d", userID))
	var many *lockout.TooMany
	if errors.As(err, &many) {
		return nil, apierr.New(http.StatusTooManyRequests, many.Text())
	}
	if err != nil {
		return nil, err
	}
	codeHash := crypto.TokenHash(NormalizeCode(code))
	row, err := s.q.ConfirmPairCode(ctx, store.ConfirmPairCodeParams{CodeHash: codeHash, UserID: &userID, ProfileID: profileID})
	if err == nil {
		_ = try.Right(ctx)
		return &Confirmed{Device: row.Device, Scope: row.Scope}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		try.Void(ctx)
		return nil, err
	}
	kept, err := s.q.GetPairCode(ctx, codeHash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !kept.ExpiresAt.After(s.now())) {
		// A wrong code, or one that ran out: the same answer either way
		// (a guesser learns nothing), and the same count.
		if errors.As(try.Wrong(ctx), &many) {
			return nil, apierr.New(http.StatusTooManyRequests, many.Text())
		}
		return nil, apierr.New(http.StatusNotFound, "That code isn't right or has run out; check the TV")
	}
	// A real code, typed twice or the database away: no guess, taken back.
	try.Void(ctx)
	if err != nil {
		return nil, err
	}
	return nil, apierr.New(http.StatusConflict, "That code was already used")
}

// Collected is what a TV gets once its code is confirmed.
type Collected struct {
	Token       string
	Username    string
	DisplayName string
	// AccountUsername is the account's username (Username is the profile's).
	AccountUsername string
	DeviceID        int32 // its entry in Signed-in devices (the TV app signs itself out with it)
}

// CollectPair is the TV polling, for codes of scope only (the poll route's
// own): (nil, nil) while waiting; the token once confirmed, handed over
// exactly once (the row goes in the same transaction that makes the token);
// 410 when the code is gone or expired.
func (s *Service) CollectPair(ctx context.Context, scope, poll string) (*Collected, error) {
	pollHash := crypto.TokenHash(poll)
	var out *Collected
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.CollectPairCode(ctx, store.CollectPairCodeParams{PollHash: pollHash, Scope: scope})
		if errors.Is(err, pgx.ErrNoRows) {
			waiting, err := q.GetPairCodeByPoll(ctx, store.GetPairCodeByPollParams{PollHash: pollHash, Scope: scope})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && !waiting.ExpiresAt.After(s.now())) {
				return apierr.New(http.StatusGone, "This code ran out; start again on the TV")
			}
			return err // nil: still waiting
		}
		if err != nil {
			return err
		}
		if row.UserID == nil { // excluded by the query; a guard, not a path
			return apierr.New(http.StatusGone, "This code ran out; start again on the TV")
		}
		// The TV names the profile it reports for (the account's own row
		// unless it was paired from a profile).
		shown := *row.UserID
		if row.ProfileID != nil {
			shown = *row.ProfileID
		}
		u, err := q.GetUserByID(ctx, shown)
		if err != nil {
			return err
		}
		// The token's kind follows the code's scope, never the caller.
		prefix := ScrobblePrefix
		if scope == ScopeApp {
			prefix = AppPrefix
		}
		token := prefix + crypto.NewToken(32)
		dev, err := q.CreateAppToken(ctx, store.CreateAppTokenParams{
			UserID: *row.UserID, Name: row.Device, TokenHash: crypto.TokenHash(token), Scope: scope,
			ProfileID: row.ProfileID,
		})
		if err != nil {
			return err
		}
		name := u.Username
		if u.DisplayName != nil && *u.DisplayName != "" {
			name = *u.DisplayName
		}
		// AccountUsername: the account's own username, which the TV app
		// keeps as "signed in as" (as a phone's sign-in answers); Username
		// and DisplayName stay the profile's, which Kodi has always shown.
		acct := u.Username
		if row.ProfileID != nil {
			owner, err := q.GetUserByID(ctx, *row.UserID)
			if err != nil {
				return err
			}
			acct = owner.Username
		}
		out = &Collected{Token: token, Username: u.Username, DisplayName: name, AccountUsername: acct, DeviceID: dev.ID}
		return nil
	})
	return out, err
}

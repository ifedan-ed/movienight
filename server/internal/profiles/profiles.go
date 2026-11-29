// Package profiles is the people who watch under one sign-in: an account's
// profiles, the "Who's watching?" picker's switch with its PIN check, kid
// profiles, and managing them.
//
// A profile is a users row with account_id set (migration 0026 says why),
// and the account's own row is its first profile. The active profile is
// kept on the sign-in itself, the browser session (web_sessions.profile_id)
// or the device token (app_tokens.profile_id), so package auth resolves it
// in the same one query as the sign-in, and no client can name a profile in
// a header to skip its PIN. Select is the only way onto another profile.
//
// What a kid profile may not do, and which titles it may not open, is
// Guard's (guard.go): one place, in front of every API route.
package profiles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/agerating"
	"movienight/server/internal/apierr"
	"movienight/server/internal/asked"
	"movienight/server/internal/auth"
	"movienight/server/internal/devices"
	"movienight/server/internal/lockout"
	"movienight/server/internal/passwords"
	"movienight/server/internal/sessions"
	"movienight/server/internal/store"
)

// Wrong PINs are counted per profile by package lockout (lockout.PIN: 4
// free, then waits of 1, 5 and 15 minutes, an hour and 4 hours, closed for
// a day at the 10th), from anywhere: the guesser is usually on the very
// device the profile is used on, so known devices earn nothing here. The
// count is taken before the PIN is compared, so tries sent together are
// held to it too. (Until 2026-11-28: 5 per 15 minutes, which allowed 480
// a day, and a burst ran past it.)

// Colours and Avatars are what a profile can look like: the website draws
// each (web/static/js/avatars.js) and the apps are to draw the same. An
// avatar of "" is the profile name's first letter.
var (
	Colours = []string{"red", "orange", "amber", "green", "teal", "blue", "violet", "pink"}
	Avatars = []string{"", "smile", "cat", "bear", "fox", "robot", "rocket", "star", "ghost"}
)

// Kid request modes (users.kid_requests): off, or each request waits for a
// parent to approve it.
const (
	RequestsOff      = "off"
	RequestsApproval = "approval"
)

// MaxNameLength bounds a profile's name.
const MaxNameLength = 40

// Messages people read on the picker and the manage page.
const (
	msgWrongPIN     = "Wrong PIN"
	msgNoSuch       = "No such profile"
	msgKidNoManage  = "Profiles are managed from a grown-up's profile"
	msgDevNoSwitch  = "Sign in with a password or OIDC to switch profiles"
	msgOwnRow       = "The account's own profile can't be a kid's or be deleted"
	msgDeleteActive = "Switch to another profile before deleting this one"
	msgPINShape     = "A PIN is 4 digits"
)

// Service keeps profiles.
type Service struct {
	q        *store.Queries
	hasher   *passwords.Hasher
	sessions *sessions.Store
	devices  *devices.Service
	tries    *lockout.Counter
}

// New wires the service. hasher is the password hasher (PINs are hashed as
// passwords are, on the same bounded pool).
func New(q *store.Queries, tries *lockout.Counter, hasher *passwords.Hasher, s *sessions.Store, d *devices.Service) *Service {
	return &Service{q: q, hasher: hasher, sessions: s, devices: d, tries: tries}
}

// List is the account's profiles, its own row first.
func (s *Service) List(ctx context.Context, accountID int32) ([]store.User, error) {
	return s.q.ListProfiles(ctx, accountID)
}

// get is one profile of the account, or a 404.
func (s *Service) get(ctx context.Context, accountID, id int32) (store.User, error) {
	p, err := s.q.GetProfile(ctx, store.GetProfileParams{ID: id, AccountID: accountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apierr.New(http.StatusNotFound, msgNoSuch)
	}
	return p, err
}

// Select puts the signed-in browser or device on one of its account's
// profiles. A profile with a PIN asks for it (unless it is already the
// active one); that includes leaving a kid's profile for a grown-up's that
// has one. Wrong PINs are counted (lockout.PIN).
func (s *Service) Select(ctx context.Context, id *auth.Identity, target int32, pin string) (store.User, error) {
	p, err := s.get(ctx, id.AccountID, target)
	if err != nil {
		return p, err
	}
	if p.ID == id.User.ID {
		return p, nil
	}
	if id.Via == auth.ViaDev {
		return p, apierr.New(http.StatusBadRequest, msgDevNoSwitch)
	}
	if err := s.CheckPIN(ctx, p, pin); err != nil {
		return p, err
	}
	var pid *int32
	if p.AccountID != nil {
		pid = &p.ID
	}
	switch id.Via {
	case auth.ViaSession:
		err = s.sessions.SetProfile(ctx, id.SessionHash, pid)
	case auth.ViaApp:
		err = s.devices.SetProfile(ctx, id.DeviceID, pid)
	}
	return p, err
}

// CheckPIN checks a profile's PIN: nil when it has none or pin is right; a
// 403 when wrong; a 429 while too many wrong ones were tried. Fails closed
// when Valkey (the counter) is down.
func (s *Service) CheckPIN(ctx context.Context, p store.User, pin string) error {
	if p.PinHash == nil {
		return nil
	}
	try, err := s.tries.Begin(ctx, lockout.PIN, strconv.Itoa(int(p.ID)))
	var many *lockout.TooMany
	if errors.As(err, &many) {
		return apierr.New(http.StatusTooManyRequests, many.Text())
	}
	if err != nil {
		return err
	}
	ok := false
	if validPIN(pin) {
		if ok, err = s.hasher.Check(ctx, pin, p.PinHash); err != nil {
			try.Void(ctx)
			return err
		}
	}
	if !ok {
		if errors.As(try.Wrong(ctx), &many) {
			return apierr.New(http.StatusTooManyRequests, many.Text())
		}
		return apierr.New(http.StatusForbidden, msgWrongPIN)
	}
	return try.Right(ctx)
}

func validPIN(pin string) bool {
	if len(pin) != 4 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// CanManage is the rule for adding, changing and deleting profiles and
// answering kids' requests: any of the account's profiles but a kid's.
func CanManage(id *auth.Identity) error {
	if id.User.IsKid {
		return apierr.New(http.StatusForbidden, msgKidNoManage)
	}
	return nil
}

// Spec is a profile as the manage page sets it.
type Spec struct {
	Name     string
	Avatar   string
	Colour   string
	Kid      bool
	MaxAge   int    // kid only: one of agerating.Limits
	Requests string // kid only: RequestsOff or RequestsApproval
}

// check validates a spec and returns its stored form.
func (sp Spec) check() (name string, maxAge *int16, requests string, err error) {
	name = strings.TrimSpace(sp.Name)
	if name == "" || len([]rune(name)) > MaxNameLength {
		return "", nil, "", apierr.New(http.StatusUnprocessableEntity, "A name of 1 to 40 characters")
	}
	if !oneOf(Avatars, sp.Avatar) || !oneOf(Colours, sp.Colour) {
		return "", nil, "", apierr.New(http.StatusUnprocessableEntity, "Unknown avatar or colour")
	}
	requests = RequestsOff
	if sp.Kid {
		if !agerating.ValidLimit(sp.MaxAge) {
			return "", nil, "", apierr.New(http.StatusUnprocessableEntity, "Unknown age limit")
		}
		a := int16(sp.MaxAge)
		maxAge = &a
		switch sp.Requests {
		case RequestsOff, RequestsApproval:
			requests = sp.Requests
		default:
			return "", nil, "", apierr.New(http.StatusUnprocessableEntity, "Requests are off or approval")
		}
	}
	return name, maxAge, requests, nil
}

func oneOf(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Create adds a profile to the signed-in account. It starts in the
// account's time zone.
func (s *Service) Create(ctx context.Context, id *auth.Identity, account store.User, sp Spec) (store.User, error) {
	if err := CanManage(id); err != nil {
		return store.User{}, err
	}
	name, maxAge, requests, err := sp.check()
	if err != nil {
		return store.User{}, err
	}
	return s.q.CreateProfile(ctx, store.CreateProfileParams{
		Username: profileUsername(account.Username), DisplayName: &name, AccountID: &account.ID,
		Avatar: sp.Avatar, Colour: sp.Colour, IsKid: sp.Kid, MaxAge: maxAge, KidRequests: requests,
		TimeZone: account.TimeZone, TimeZoneManual: account.TimeZoneManual,
	})
}

// profileUsername makes a profile's username: no one signs in with it
// (sign-in refuses profile rows), but users.username is unique and NOT
// NULL. The account's name keeps it readable in the admin command's list.
func profileUsername(account string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	if r := []rune(account); len(r) > 180 {
		account = string(r[:180])
	}
	return account + "~" + hex.EncodeToString(b[:])
}

// Update changes one of the account's profiles. The account's own row
// cannot become a kid's: it is the one that manages the rest.
func (s *Service) Update(ctx context.Context, id *auth.Identity, target int32, sp Spec) (store.User, error) {
	if err := CanManage(id); err != nil {
		return store.User{}, err
	}
	name, maxAge, requests, err := sp.check()
	if err != nil {
		return store.User{}, err
	}
	if target == id.AccountID && sp.Kid {
		return store.User{}, apierr.New(http.StatusBadRequest, msgOwnRow)
	}
	p, err := s.q.UpdateProfile(ctx, store.UpdateProfileParams{ID: target, AccountID: id.AccountID,
		DisplayName: &name, Avatar: sp.Avatar, Colour: sp.Colour, IsKid: sp.Kid, MaxAge: maxAge, KidRequests: requests})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apierr.New(http.StatusNotFound, msgNoSuch)
	}
	return p, err
}

// SetPIN sets a profile's PIN (pin "" removes it).
func (s *Service) SetPIN(ctx context.Context, id *auth.Identity, target int32, pin string) error {
	if err := CanManage(id); err != nil {
		return err
	}
	var hash *string
	if pin != "" {
		if !validPIN(pin) {
			return apierr.New(http.StatusUnprocessableEntity, msgPINShape)
		}
		h, err := s.hasher.Hash(ctx, pin)
		if err != nil {
			return err
		}
		hash = &h
	}
	n, err := s.q.SetProfilePin(ctx, store.SetProfilePinParams{ID: target, AccountID: id.AccountID, PinHash: hash})
	if err != nil {
		return err
	}
	if n == 0 {
		return apierr.New(http.StatusNotFound, msgNoSuch)
	}
	// A new PIN starts with a clean count of wrong ones.
	return s.tries.Clear(ctx, lockout.PIN, strconv.Itoa(int(target)))
}

// Delete deletes a profile and everything it did (the cascades from
// users), and signs out the browsers and devices on it. Never the
// account's own row, nor the profile in use.
func (s *Service) Delete(ctx context.Context, id *auth.Identity, target int32) error {
	if err := CanManage(id); err != nil {
		return err
	}
	if target == id.AccountID {
		return apierr.New(http.StatusBadRequest, msgOwnRow)
	}
	if target == id.User.ID {
		return apierr.New(http.StatusBadRequest, msgDeleteActive)
	}
	n, err := s.q.DeleteProfile(ctx, store.DeleteProfileParams{ID: target, AccountID: id.AccountID})
	if err != nil {
		return err
	}
	if n == 0 {
		return apierr.New(http.StatusNotFound, msgNoSuch)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Kids' requests waiting for a parent
// ---------------------------------------------------------------------------

// Ask keeps a kid's request for a parent. Asking again for the same title
// adds to the one waiting request (AddApproval says how the two merge). A
// kid whose requests are off gets a 403.
func (s *Service) Ask(ctx context.Context, kid store.User, media string, tmdbID int, ask asked.Ask) error {
	if kid.KidRequests != RequestsApproval {
		return apierr.New(http.StatusForbidden, "Requests are off on this profile")
	}
	ss := make([]int32, len(ask.Seasons))
	for i, n := range ask.Seasons {
		ss[i] = int32(n)
	}
	return s.q.AddApproval(ctx, store.AddApprovalParams{ProfileID: kid.ID, MediaType: media, TmdbID: int32(tmdbID),
		Seasons: ss, Episodes: asked.Encode(ask.Episodes)})
}

// Asked is what a kid asked for of a title and a parent hasn't answered
// yet; ok false when nothing is waiting.
func (s *Service) Asked(ctx context.Context, kid store.User, media string, tmdbID int) (a asked.Ask, ok bool, err error) {
	row, err := s.q.ApprovalFor(ctx, store.ApprovalForParams{ProfileID: kid.ID, MediaType: media, TmdbID: int32(tmdbID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	for _, n := range row.Seasons {
		a.Seasons = append(a.Seasons, int(n))
	}
	a.Episodes = asked.Decode(row.Episodes)
	return a, true, nil
}

// Waiting is every kid request of the account a parent has not answered.
func (s *Service) Waiting(ctx context.Context, id *auth.Identity) ([]store.ListApprovalsRow, error) {
	if err := CanManage(id); err != nil {
		return nil, err
	}
	return s.q.ListApprovals(ctx, id.AccountID)
}

// Answer takes one waiting request off the list and returns it, for the
// caller to send to Radarr or Sonarr when approved. 404 when it is not the account's
// or was answered already.
func (s *Service) Answer(ctx context.Context, id *auth.Identity, approvalID int32) (store.TakeApprovalRow, error) {
	if err := CanManage(id); err != nil {
		return store.TakeApprovalRow{}, err
	}
	row, err := s.q.TakeApproval(ctx, store.TakeApprovalParams{ID: approvalID, AccountID: id.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, apierr.New(http.StatusNotFound, "That request was answered already")
	}
	return row, err
}

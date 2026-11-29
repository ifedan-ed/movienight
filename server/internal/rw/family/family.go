// Package family is the routes of an account's profiles (internal/profiles):
// the "Who's watching?" picker (list, select with the PIN), managing the
// profiles (add, change, PIN, delete), and kids' requests waiting for a
// parent. The website, the phone app and the TV app share them.
//
// The active profile is kept with the sign-in, so after a select every
// other route simply runs as that profile; no header or claim travels with
// later requests.
package family

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"movienight/server/internal/agerating"
	"movienight/server/internal/asked"
	"movienight/server/internal/auth"
	"movienight/server/internal/profiles"
	"movienight/server/internal/rw"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
	"movienight/server/internal/users"
)

const tag = "profiles"

// ProfilePath is a profile in the path.
type ProfilePath struct {
	ProfileID int32 `path:"profile_id" exclusiveMinimum:"0"`
}

// Register adds the routes.
func Register(d *rw.Deps) {
	f := &family{d: d, p: d.Profiles}
	h := d.Huma()

	huma.Register(h, rw.Op("profiles_api_v1_profiles_get", http.MethodGet, "/api/v1/profiles", "Profiles", tag,
		"The account's profiles, its own first, for the \"Who's watching?\" picker and the manage page,\n"+
			"with the avatars, colours and kids' age limits a profile can take."), f.list)
	huma.Register(h, rw.Op("profile_select_api_v1_profiles__profile_id__select_post", http.MethodPost,
		"/api/v1/profiles/{profile_id}/select", "Select Profile", tag,
		"Put this browser or device on a profile: every later request runs as it. A profile with a PIN\n"+
			"needs it (403 when wrong, 429 after 5 wrong ones in 15 minutes)."), f.selectProfile)
	huma.Register(h, huma.Operation{OperationID: "profile_create_api_v1_profiles_post", Method: http.MethodPost,
		Path: "/api/v1/profiles", Summary: "Create Profile", Tags: []string{tag}, DefaultStatus: http.StatusCreated,
		Description: "Add a profile to the account (not from a kid's profile)."}, f.create)
	huma.Register(h, rw.Op("profile_update_api_v1_profiles__profile_id__patch", http.MethodPatch,
		"/api/v1/profiles/{profile_id}", "Update Profile", tag, "Rename, change the look, or make it a kid's (not from a kid's profile)."), f.update)
	huma.Register(h, rw.Op("profile_delete_api_v1_profiles__profile_id__delete", http.MethodDelete,
		"/api/v1/profiles/{profile_id}", "Delete Profile", tag,
		"Delete a profile with everything it did, and sign out the devices on it. Not the account's own\n"+
			"profile, nor the one in use."), f.remove)
	huma.Register(h, rw.Op("profile_pin_api_v1_profiles__profile_id__pin_put", http.MethodPut,
		"/api/v1/profiles/{profile_id}/pin", "Set Profile Pin", tag), f.setPIN)
	huma.Register(h, rw.Op("profile_pin_api_v1_profiles__profile_id__pin_delete", http.MethodDelete,
		"/api/v1/profiles/{profile_id}/pin", "Clear Profile Pin", tag), f.clearPIN)
	huma.Register(h, rw.Op("approvals_api_v1_approvals_get", http.MethodGet, "/api/v1/approvals", "Approvals", tag,
		"Kids' requests waiting for a parent (not from a kid's profile)."), f.approvals)
	huma.Register(h, rw.Op("approval_answer_api_v1_approvals__approval_id__post", http.MethodPost,
		"/api/v1/approvals/{approval_id}", "Answer Approval", tag,
		"Approve (the request goes to Radarr or Sonarr, kept as the kid's and approved by you) or\ndecline a kid's request."), f.answer)
}

type family struct {
	d *rw.Deps
	p *profiles.Service
}

// out is a profile as the API shows it.
func out(u store.User, active int32) schema.Profile {
	p := schema.Profile{ID: u.ID, Name: users.DisplayName(u), Avatar: u.Avatar, Colour: u.Colour, Kid: u.IsKid,
		Requests: u.KidRequests, PIN: u.PinHash != nil, Owner: u.AccountID == nil, Active: u.ID == active}
	if u.IsKid && u.MaxAge != nil {
		a := int(*u.MaxAge)
		p.MaxAge = &a
	}
	return p
}

// Out is the active profile as /me shows it.
func Out(u store.User) schema.Profile { return out(u, u.ID) }

func (f *family) list(ctx context.Context, _ *struct{}) (*rw.Body[schema.ProfilesOut], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	all, err := f.p.List(ctx, id.AccountID)
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	res := schema.ProfilesOut{Items: make([]schema.Profile, 0, len(all)), Active: id.User.ID,
		CanManage: profiles.CanManage(id) == nil, Avatars: profiles.Avatars, Colours: profiles.Colours,
		AgeLimits: agerating.Limits}
	for _, u := range all {
		res.Items = append(res.Items, out(u, id.User.ID))
	}
	return rw.Out(res), nil
}

func (f *family) selectProfile(ctx context.Context, in *struct {
	ProfilePath
	Body schema.ProfileSelectIn
}) (*rw.Body[schema.ProfileSelectOut], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	p, err := f.p.Select(ctx, id, in.ProfileID, in.Body.PIN)
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	return rw.Out(schema.ProfileSelectOut{Ok: true, Profile: out(p, p.ID)}), nil
}

func spec(in schema.ProfileIn) profiles.Spec {
	return profiles.Spec{Name: in.Name, Avatar: in.Avatar, Colour: in.Colour, Kid: in.Kid, MaxAge: in.MaxAge, Requests: in.Requests}
}

func (f *family) create(ctx context.Context, in *struct{ Body schema.ProfileIn }) (*rw.Body[schema.Profile], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	acct, err := f.account(ctx, id)
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	p, err := f.p.Create(ctx, id, acct, spec(in.Body))
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	return rw.Out(out(p, id.User.ID)), nil
}

// account is the account's own row (for its username and time zone).
func (f *family) account(ctx context.Context, id *auth.Identity) (store.User, error) {
	if !id.OnProfile() {
		return id.User, nil
	}
	return f.d.Q.GetUserByID(ctx, id.AccountID)
}

func (f *family) update(ctx context.Context, in *struct {
	ProfilePath
	Body schema.ProfileIn
}) (*rw.Body[schema.Profile], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	p, err := f.p.Update(ctx, id, in.ProfileID, spec(in.Body))
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	return rw.Out(out(p, id.User.ID)), nil
}

func (f *family) remove(ctx context.Context, in *ProfilePath) (*rw.Body[schema.Ok], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	if err := f.p.Delete(ctx, id, in.ProfileID); err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	return rw.Out(schema.Ok{Ok: true}), nil
}

func (f *family) setPIN(ctx context.Context, in *struct {
	ProfilePath
	Body schema.ProfilePINIn
}) (*rw.Body[schema.Ok], error) {
	return f.pin(ctx, in.ProfileID, in.Body.PIN)
}

func (f *family) clearPIN(ctx context.Context, in *ProfilePath) (*rw.Body[schema.Ok], error) {
	return f.pin(ctx, in.ProfileID, "")
}

func (f *family) pin(ctx context.Context, profileID int32, pin string) (*rw.Body[schema.Ok], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	if err := f.p.SetPIN(ctx, id, profileID, pin); err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	return rw.Out(schema.Ok{Ok: true}), nil
}

func (f *family) approvals(ctx context.Context, _ *struct{}) (*rw.Body[schema.ApprovalsOut], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := f.p.Waiting(ctx, id)
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = titles.Key(r.MediaType, int(r.TmdbID))
	}
	metas, err := f.d.Titles.Ensure(ctx, keys, len(keys))
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	// The parent's own state: what the card's buttons show is theirs.
	st, err := f.d.State.Load(ctx, id.User, keys)
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	res := schema.ApprovalsOut{Items: make([]schema.Approval, 0, len(rows))}
	for i, r := range rows {
		a := schema.Approval{ID: r.ID, ProfileID: r.ProfileID, ProfileName: r.ProfileName,
			Seasons: make([]int, len(r.Seasons)), Episodes: []schema.EpisodeMark{}, CreatedAt: rw.ISOTime(r.CreatedAt)}
		for j, n := range r.Seasons {
			a.Seasons[j] = int(n)
		}
		for _, e := range asked.Decode(r.Episodes) {
			a.Episodes = append(a.Episodes, schema.EpisodeMark{Season: e[0], Episode: e[1]})
		}
		if m := metas[keys[i]]; m != nil {
			c := st.Card(m)
			a.Card = &c
		}
		res.Items = append(res.Items, a)
	}
	return rw.Out(res), nil
}

func (f *family) answer(ctx context.Context, in *struct {
	ApprovalID int32 `path:"approval_id" exclusiveMinimum:"0"`
	Body       schema.ApprovalAnswerIn
}) (*rw.Body[schema.ApprovalAnswerOut], error) {
	id, err := f.d.User(ctx)
	if err != nil {
		return nil, err
	}
	row, err := f.p.Answer(ctx, id, in.ApprovalID)
	if err != nil {
		return nil, f.d.Fail(ctx, err)
	}
	if !in.Body.Approve {
		return rw.Out(schema.ApprovalAnswerOut{Ok: true}), nil
	}
	ask := asked.Ask{Episodes: asked.Decode(row.Episodes)}
	for _, n := range row.Seasons {
		ask.Seasons = append(ask.Seasons, int(n))
	}
	// The kid asked; the grown-up approved: the request is kept as the
	// kid's, with who approved it, and goes to Sonarr as asked (seasons,
	// single episodes, or the whole show).
	approver := id.User.ID
	res, err := f.d.Request(ctx, row.ProfileID, &approver, row.MediaType, int(row.TmdbID), ask)
	if err != nil {
		// Radarr or Sonarr refused or is down: the kid's request waits again, so the
		// parent can approve it later rather than it being lost.
		kid := store.User{ID: row.ProfileID, KidRequests: profiles.RequestsApproval}
		if again := f.p.Ask(ctx, kid, row.MediaType, int(row.TmdbID), ask); again != nil {
			f.d.Log.ErrorContext(ctx, "putting a kid's request back failed", "err", again)
		}
		return nil, f.d.Fail(ctx, err)
	}
	return rw.Out(schema.ApprovalAnswerOut{Ok: true, Already: res.Already, DryRun: res.DryRun}), nil
}

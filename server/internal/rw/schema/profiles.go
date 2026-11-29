package schema

// Profiles (internal/profiles): the "Who's watching?" picker, managing an
// account's profiles, and kids' requests waiting for a parent.

// Profile is one profile of the signed-in account.
type Profile struct {
	ID     int32  `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar" doc:"One of ProfilesOut.avatars; \"\" draws the name's first letter"`
	Colour string `json:"colour" doc:"One of ProfilesOut.colours"`
	Kid    bool   `json:"kid"`
	// A kid's age limit: titles rated above it, or with no known rating,
	// are not shown or played. null for a grown-up's profile.
	MaxAge   *int   `json:"max_age" required:"false" nullable:"true"`
	Requests string `json:"requests" enum:"off,approval" doc:"A kid's requests: off, or each waits for a parent"`
	PIN      bool   `json:"pin" doc:"Switching to it asks for its 4-digit PIN"`
	Owner    bool   `json:"owner" doc:"The account's own profile (cannot be deleted or made a kid's)"`
	Active   bool   `json:"active" doc:"The profile this sign-in is on"`
}

// ProfilesOut is the account's profiles, for the picker and the manage
// page, and the choices a profile can take.
type ProfilesOut struct {
	Items []Profile `json:"items"`
	// The profile this browser or device is on.
	Active    int32    `json:"active"`
	CanManage bool     `json:"can_manage" doc:"False on a kid's profile: add, change and delete are refused"`
	Avatars   []string `json:"avatars"`
	Colours   []string `json:"colours"`
	AgeLimits []int    `json:"age_limits" doc:"The ages a kid's max_age can be"`
}

// ProfileIn is a new or changed profile.
type ProfileIn struct {
	_      struct{} `additionalProperties:"true"`
	Name   string   `json:"name" minLength:"1" maxLength:"40"`
	Avatar string   `json:"avatar" required:"false" default:"" maxLength:"16"`
	Colour string   `json:"colour" maxLength:"16"`
	Kid    bool     `json:"kid" required:"false" default:"false"`
	// No default: Huma would put it in place of a 0 sent on purpose (all
	// ages). Left out, a kid's limit is 0, the strictest.
	MaxAge   int    `json:"max_age" required:"false" minimum:"0" maximum:"18" doc:"A kid's only: one of age_limits"`
	Requests string `json:"requests" required:"false" default:"off" enum:"off,approval" doc:"A kid's only"`
}

// ProfileSelectIn picks a profile; pin is needed when it has one.
type ProfileSelectIn struct {
	_   struct{} `additionalProperties:"true"`
	PIN string   `json:"pin" required:"false" default:"" maxLength:"4"`
}

// ProfileSelectOut is the profile now active.
type ProfileSelectOut struct {
	Ok      bool    `json:"ok" default:"true" required:"false"`
	Profile Profile `json:"profile"`
}

// ProfilePINIn is a profile's new PIN.
type ProfilePINIn struct {
	_   struct{} `additionalProperties:"true"`
	PIN string   `json:"pin" pattern:"^[0-9]{4}$" doc:"4 digits"`
}

// Approval is a kid's request waiting for a parent.
type Approval struct {
	ID          int32  `json:"id"`
	ProfileID   int32  `json:"profile_id"`
	ProfileName string `json:"profile_name"`
	// The title's card; null when TMDB doesn't know it any more.
	Card    *Card `json:"card" required:"false"`
	Seasons []int `json:"seasons"`
	// Single episodes asked for. Neither seasons nor episodes: the whole
	// show (or a film).
	Episodes  []EpisodeMark `json:"episodes" required:"false" default:"[]"`
	CreatedAt string        `json:"created_at"`
}

// ApprovalsOut is every waiting request of the account's kids.
type ApprovalsOut struct {
	Items []Approval `json:"items"`
}

// ApprovalAnswerIn approves (the request goes to Radarr or Sonarr) or declines.
type ApprovalAnswerIn struct {
	_       struct{} `additionalProperties:"true"`
	Approve bool     `json:"approve"`
}

// ApprovalAnswerOut says what happened to an approved request.
type ApprovalAnswerOut struct {
	Ok      bool `json:"ok" default:"true" required:"false"`
	Already bool `json:"already" required:"false" default:"false" doc:"Radarr or Sonarr wanted it already"`
	DryRun  bool `json:"dry_run" required:"false" default:"false"`
}

-- 0035: notifications sent by Movie Night straight to Apple (APNs), for the
-- native iPhone app (ios/). No push service in between: the server signs
-- each request with the team's APNs key (APNS_* settings, internal/push).
--
-- A phone registers the token Apple gave it (PUT /api/v1/me/push) under
-- its own device token, so:
--   * signing that phone out (here, on the website or by an admin) deletes
--     its app_tokens row, and the cascade takes the push token with it:
--     nothing is sent to a phone that is signed out;
--   * what it is sent follows the profile the phone is on (app_tokens.
--     profile_id), read at sending time, so switching profile switches
--     whose news it gets.
-- Apple's token is unique per app install: registering it again from a new
-- sign-in on the same phone moves it (ON CONFLICT in the query).
CREATE TABLE push_devices (
    app_token_id integer PRIMARY KEY REFERENCES app_tokens (id) ON DELETE CASCADE,
    platform     varchar(10) NOT NULL CHECK (platform IN ('ios')),
    token        text NOT NULL UNIQUE,
    -- A development build's token belongs to Apple's sandbox gateway.
    sandbox      boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Which kinds of news a profile wants (Settings → Notifications in the
-- app). No row: every kind. A kind switched off is never sent to the
-- phones on that profile.
CREATE TABLE push_prefs (
    user_id  integer PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    ready    boolean NOT NULL DEFAULT true, -- a request arrived
    asked    boolean NOT NULL DEFAULT true, -- a kid asked for a title (grown-ups)
    episodes boolean NOT NULL DEFAULT true, -- a new episode of a show being watched
    tv       boolean NOT NULL DEFAULT true  -- a TV asks to sign in to the account
);

-- New episodes told, one row per profile and episode (the digest's rule:
-- the next episode of a show the profile watches, out since it last
-- watched it: up_next_episodes.is_new).
CREATE TABLE push_told_episodes (
    user_id  integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    tmdb_id  integer NOT NULL,
    season   integer NOT NULL,
    episode  integer NOT NULL,
    told_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, tmdb_id, season, episode)
);
-- Every new episode already known counts as told (no burst at turn-on).
INSERT INTO push_told_episodes (user_id, tmdb_id, season, episode)
SELECT user_id, tmdb_id, season, episode FROM up_next_episodes WHERE is_new
ON CONFLICT DO NOTHING;

-- What has been told already, so each news goes out once:
--   requests.notified_at           the requester was told the title arrived;
--   request_approvals.notified_at  the grown-ups were told a kid asked.
-- Everything that exists now counts as told: turning notifications on must
-- not send a burst about requests that arrived long ago.
ALTER TABLE requests ADD COLUMN notified_at timestamptz;
UPDATE requests SET notified_at = now();
ALTER TABLE request_approvals ADD COLUMN notified_at timestamptz;
UPDATE request_approvals SET notified_at = now();

-- The push job reads only what is still to tell.
CREATE INDEX ix_requests_untold ON requests (created_at) WHERE notified_at IS NULL;
CREATE INDEX ix_request_approvals_untold ON request_approvals (created_at) WHERE notified_at IS NULL;

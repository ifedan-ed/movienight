-- 0026: profiles. One sign-in (an account) can hold several people who
-- watch under it, each with their own history, resume points, watchlist,
-- ratings, lists, recommendations, player and subtitle settings, and,
-- optionally, their own Jellyfin user. A "Who's watching?" picker follows
-- the sign-in (internal/profiles, docs/profiles.md).
--
-- Why a profile is a users row, not a profile_id column on every table:
-- everything a person does is already keyed on users.id, in some twenty
-- tables and every query that reads them (history, watch_progress,
-- watchlist, user_ratings, favorites, lists, user_settings,
-- subtitle_choices, ai_row_cache, digests, requests, ...), each with
-- ON DELETE CASCADE from users. Giving each profile its own users row keeps
-- all of that exactly as it is: a request simply runs as the active
-- profile's row. A profile_id column would have meant a second key on each
-- of those tables, a change to every query, and a new way for one to forget
-- it and mix two people's data. Deleting a profile is deleting its row, and
-- the cascades remove its data, as they already do for an account.
--
-- account_id: NULL for an account (a row people sign in to: password, OIDC
-- or the admin command), else the account the profile belongs to. The
-- account's own row is its first profile. Profiles never own profiles
-- (checked in Go when one is made; the CHECK only stops a row owning
-- itself). A profile has no password, OIDC subject or email: no sign-in
-- leads to it directly (internal/users refuses to link one).
ALTER TABLE users
    ADD COLUMN account_id integer REFERENCES users (id) ON DELETE CASCADE,
    -- How the picker draws it: one of a few drawn faces ('' is the name's
    -- first letter) on one of a few colours (internal/profiles lists both).
    ADD COLUMN avatar varchar(16) NOT NULL DEFAULT '',
    ADD COLUMN colour varchar(16) NOT NULL DEFAULT '',
    -- A kid profile: titles above max_age (an age, from the title's
    -- certification: internal/agerating) or with no known rating are never
    -- shown or played, and requests are off or wait for a parent.
    ADD COLUMN is_kid boolean NOT NULL DEFAULT false,
    ADD COLUMN max_age smallint,
    ADD COLUMN kid_requests varchar(10) NOT NULL DEFAULT 'off',
    -- An optional 4-digit PIN, hashed as passwords are (scrypt).
    ADD COLUMN pin_hash text,
    ADD CONSTRAINT users_profile_not_self CHECK (account_id IS NULL OR account_id <> id),
    ADD CONSTRAINT users_kid_is_profile CHECK (NOT is_kid OR account_id IS NOT NULL),
    ADD CONSTRAINT users_kid_age CHECK (NOT is_kid OR max_age BETWEEN 0 AND 18),
    ADD CONSTRAINT users_kid_requests CHECK (kid_requests IN ('off', 'approval'));

-- An account's profiles, for the picker and the session check.
CREATE INDEX users_account_id_idx ON users (account_id) WHERE account_id IS NOT NULL;

-- The active profile travels with the sign-in, never with the request: a
-- header the client sets could name any profile and skip its PIN. Each
-- browser session and each device token keeps the profile picked on it
-- (POST /api/v1/profiles/{id}/select checks the PIN), NULL meaning the
-- account's own row. user_id stays the account on all four tables, so
-- signing out, the device list and the session epoch are the account's.
--
-- ON DELETE CASCADE: deleting a profile also signs out every browser and
-- device that was on it. SET NULL would put them on the account's own
-- profile, which is the parent's: a kid's browser must never fall into it.
ALTER TABLE web_sessions ADD COLUMN profile_id integer REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE app_tokens ADD COLUMN profile_id integer REFERENCES users (id) ON DELETE CASCADE;
-- A phone connected or a TV paired from a profile starts on that profile.
ALTER TABLE app_codes ADD COLUMN profile_id integer REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE pair_codes ADD COLUMN profile_id integer REFERENCES users (id) ON DELETE CASCADE;

-- A title's age rating, read from TMDB's certifications for WATCH_REGION
-- (else the US) when its details are fetched. ages_read false: not read
-- yet (rows from before this migration, or from list pages, which carry no
-- certification); read on demand the first time a kid profile meets the
-- title. ages_read true with min_age NULL: TMDB has no rating for it.
ALTER TABLE titles
    ADD COLUMN min_age smallint,
    ADD COLUMN ages_read boolean NOT NULL DEFAULT false;

-- A kid's request waiting for a parent (kid_requests 'approval'). Approved,
-- it goes to Seerr as the approving parent and the row goes; declined, the
-- row goes.
CREATE TABLE request_approvals (
    id         serial PRIMARY KEY,
    profile_id integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    media_type varchar(10) NOT NULL CHECK (media_type IN ('movie', 'tv')),
    tmdb_id    integer NOT NULL,
    seasons    integer[] NOT NULL DEFAULT '{}',
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    UNIQUE (profile_id, media_type, tmdb_id)
);

-- Profiles (migration 0026): users rows with account_id set, plus the
-- account's own row, which is its first profile. Every statement that names
-- a profile also names the account, so one account can never read or change
-- another's profiles, whatever id a client sends.

-- ListProfiles is an account's profiles, its own row first, then in the
-- order they were made.
-- name: ListProfiles :many
SELECT * FROM users
WHERE id = @account_id OR account_id = @account_id
ORDER BY (account_id IS NOT NULL), id;

-- GetProfile is one profile of the account (its own row included), or
-- pgx.ErrNoRows.
-- name: GetProfile :one
SELECT * FROM users
WHERE id = @id AND (id = @account_id OR account_id = @account_id);

-- CreateProfile makes a profile. The username is made in Go (the account's
-- username, "~" and random letters): no one signs in with it, but the column
-- is unique and NOT NULL. Never admin here: users.Service.SeenProfile sets
-- that from the account on the profile's first request.
-- name: CreateProfile :one
INSERT INTO users (username, display_name, is_admin, created_at, account_id, avatar, colour,
                   is_kid, max_age, kid_requests, time_zone, time_zone_manual)
VALUES (@username, @display_name, false, now(), @account_id, @avatar, @colour,
        @is_kid, sqlc.narg(max_age), @kid_requests, sqlc.narg(time_zone), @time_zone_manual)
RETURNING *;

-- UpdateProfile changes how a profile looks and, for a profile that is not
-- the account's own row, whether it is a kid's (the CHECKs refuse a kid
-- account row anyway).
-- name: UpdateProfile :one
UPDATE users
SET display_name = @display_name, avatar = @avatar, colour = @colour,
    is_kid = @is_kid, max_age = sqlc.narg(max_age), kid_requests = @kid_requests
WHERE id = @id AND (id = @account_id OR account_id = @account_id)
RETURNING *;

-- SetProfilePin stores a PIN's hash, or NULL to remove it.
-- name: SetProfilePin :execrows
UPDATE users SET pin_hash = sqlc.narg(pin_hash)
WHERE id = @id AND (id = @account_id OR account_id = @account_id);

-- DeleteProfile deletes a profile and, by the cascades from users, all of
-- its data, and signs out the browsers and devices that were on it
-- (web_sessions.profile_id, app_tokens.profile_id). Never the account's own
-- row: account_id must be set.
-- name: DeleteProfile :execrows
DELETE FROM users WHERE id = @id AND account_id = @account_id::integer;

-- AddApproval keeps a kid's request for a parent to approve. Asking again
-- for the same title keeps one waiting request (and the first date) that
-- covers both asks: the whole show when either was the whole show (no
-- seasons and no episodes), else the seasons and the episodes of both
-- together. episodes is a JSON array of [season, episode] pairs
-- (migration 0034); the union is sorted, so the row reads the same however
-- the asks came.
-- name: AddApproval :exec
INSERT INTO request_approvals AS a (profile_id, media_type, tmdb_id, seasons, episodes)
VALUES (@profile_id, @media_type, @tmdb_id, @seasons::integer[], @episodes::jsonb)
ON CONFLICT (profile_id, media_type, tmdb_id) DO UPDATE SET
    seasons = CASE
        WHEN (cardinality(a.seasons) = 0 AND a.episodes = '[]'::jsonb)
          OR (cardinality(EXCLUDED.seasons) = 0 AND EXCLUDED.episodes = '[]'::jsonb) THEN '{}'::integer[]
        ELSE ARRAY(SELECT DISTINCT n FROM unnest(a.seasons || EXCLUDED.seasons) n ORDER BY n) END,
    episodes = CASE
        WHEN (cardinality(a.seasons) = 0 AND a.episodes = '[]'::jsonb)
          OR (cardinality(EXCLUDED.seasons) = 0 AND EXCLUDED.episodes = '[]'::jsonb) THEN '[]'::jsonb
        ELSE (SELECT coalesce(jsonb_agg(e ORDER BY (e->>0)::int, (e->>1)::int), '[]'::jsonb)
              FROM (SELECT DISTINCT e FROM jsonb_array_elements(a.episodes || EXCLUDED.episodes) e) u) END;

-- ApprovalFor is what a kid asked for of one title and a parent hasn't
-- answered yet (no row: nothing). The title page reads "approval" from it,
-- the season page each asked episode's.
-- name: ApprovalFor :one
SELECT seasons, episodes FROM request_approvals
WHERE profile_id = @profile_id AND media_type = @media_type AND tmdb_id = @tmdb_id;

-- ListApprovals is every kid request of an account waiting for a parent,
-- oldest first, with the kid's name.
-- name: ListApprovals :many
SELECT a.id, a.profile_id, a.media_type, a.tmdb_id, a.seasons, a.episodes, a.created_at,
       coalesce(u.display_name, u.username)::text AS profile_name
FROM request_approvals a
JOIN users u ON u.id = a.profile_id
WHERE u.account_id = @account_id::integer
ORDER BY a.created_at, a.id;

-- TakeApproval removes one waiting request of the account and returns it
-- (approved or declined, it is done either way; taking it in one statement
-- means two parents answering at once cannot both send it to Radarr or
-- Sonarr).
-- name: TakeApproval :one
DELETE FROM request_approvals a
USING users u
WHERE a.id = @id AND u.id = a.profile_id AND u.account_id = @account_id::integer
RETURNING a.id, a.profile_id, a.media_type, a.tmdb_id, a.seasons, a.episodes;

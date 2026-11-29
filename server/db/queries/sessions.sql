-- Browser sessions (migration 0017). id_hash is the sha256 of the cookie.

-- A new session always starts on the account's own profile: whoever signed
-- in knows the account's password (or its OIDC sign-in).
-- name: CreateWebSession :exec
INSERT INTO web_sessions (id_hash, user_id, epoch, created_at, last_seen_at, expires_at)
VALUES ($1, $2, $3, now(), now(), $4);

-- SessionUser is the one query a signed-in browser request costs: the session
-- (unexpired), the profile it is on (users: the account's own row while
-- profile_id is NULL) and the two things of the account that profile rows do
-- not carry: its session_epoch (compared in Go, so an outdated session can be
-- deleted and reported as signed out) and its username (admin rights follow
-- the account's username: users.Service.SeenProfile). The join re-checks that
-- the profile belongs to the session's account, so a stray profile_id can
-- never open someone else's profile.
-- name: SessionUser :one
SELECT sqlc.embed(web_sessions), sqlc.embed(users),
       acct.session_epoch AS account_epoch, acct.username AS account_username
FROM web_sessions
JOIN users acct ON acct.id = web_sessions.user_id
JOIN users ON users.id = COALESCE(web_sessions.profile_id, web_sessions.user_id)
          AND (web_sessions.profile_id IS NULL OR users.account_id = web_sessions.user_id)
WHERE web_sessions.id_hash = $1 AND web_sessions.expires_at > now();

-- SetWebSessionProfile puts a browser on a profile (NULL: the account's own
-- row). internal/profiles checks the profile and its PIN first.
-- name: SetWebSessionProfile :exec
UPDATE web_sessions SET profile_id = sqlc.narg(profile_id) WHERE id_hash = @id_hash;

-- name: TouchWebSession :exec
UPDATE web_sessions SET last_seen_at = now() WHERE id_hash = $1;

-- name: SetWebSessionEpoch :exec
UPDATE web_sessions SET epoch = $2 WHERE id_hash = $1;

-- name: DeleteWebSession :exec
DELETE FROM web_sessions WHERE id_hash = $1;

-- DeleteOtherWebSessions signs every other browser of a person out (after a
-- password change, the browser that changed it stays signed in).
-- name: DeleteOtherWebSessions :exec
DELETE FROM web_sessions WHERE user_id = $1 AND id_hash <> $2;

-- name: DeleteExpiredWebSessions :execrows
DELETE FROM web_sessions WHERE expires_at <= now();

-- DeleteUserWebSessions signs every browser of a person out (an admin's
-- password reset; the epoch rise alone would also end them, this also
-- removes the rows).
-- name: DeleteUserWebSessions :execrows
DELETE FROM web_sessions WHERE user_id = $1;

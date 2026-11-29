-- Notifications to the native iPhone app (migration 0035, internal/push).

-- SetPushDevice keeps the APNs token of one signed-in phone. The same
-- token from another sign-in (the app signed out and in again) moves to it.
-- name: SetPushDevice :exec
INSERT INTO push_devices (app_token_id, platform, token, sandbox)
VALUES (@app_token_id, @platform, @token, @sandbox)
ON CONFLICT (app_token_id) DO UPDATE SET platform = EXCLUDED.platform, token = EXCLUDED.token,
    sandbox = EXCLUDED.sandbox, updated_at = now();

-- name: DeletePushTokenElsewhere :exec
DELETE FROM push_devices WHERE token = @token AND app_token_id <> @app_token_id;

-- name: DeletePushDevice :execrows
DELETE FROM push_devices WHERE app_token_id = $1;

-- Apple said the token is no longer valid (the app was deleted).
-- name: DeletePushToken :exec
DELETE FROM push_devices WHERE token = $1;

-- PushDevicesOfProfile: the phones on one profile, now (a profile's row;
-- the account's own row is a phone with no profile picked), that want
-- @kind (push_prefs; no row is every kind).
-- name: PushDevicesOfProfile :many
SELECT p.token, p.sandbox
FROM push_devices p
JOIN app_tokens t ON t.id = p.app_token_id
LEFT JOIN push_prefs f ON f.user_id = COALESCE(t.profile_id, t.user_id)
WHERE COALESCE(t.profile_id, t.user_id) = @profile_id::int
  AND (f.user_id IS NULL OR CASE @kind::text WHEN 'ready' THEN f.ready WHEN 'episodes' THEN f.episodes ELSE false END);

-- PushDevicesOfGrownUps: an account's phones that are on a grown-up's
-- profile (or the account's own), never a kid's, that want @kind.
-- name: PushDevicesOfGrownUps :many
SELECT p.token, p.sandbox
FROM push_devices p
JOIN app_tokens t ON t.id = p.app_token_id
JOIN users u ON u.id = COALESCE(t.profile_id, t.user_id)
LEFT JOIN push_prefs f ON f.user_id = u.id
WHERE t.user_id = @account_id AND NOT u.is_kid
  AND (f.user_id IS NULL OR CASE @kind::text WHEN 'asked' THEN f.asked WHEN 'tv' THEN f.tv ELSE false END);

-- name: GetPushPrefs :one
SELECT ready, asked, episodes, tv FROM push_prefs WHERE user_id = $1;

-- name: SetPushPrefs :exec
INSERT INTO push_prefs (user_id, ready, asked, episodes, tv) VALUES (@user_id, @ready, @asked, @episodes, @tv)
ON CONFLICT (user_id) DO UPDATE SET ready = EXCLUDED.ready, asked = EXCLUDED.asked,
    episodes = EXCLUDED.episodes, tv = EXCLUDED.tv;

-- AccountByUsername: the account a TV names when it asks for a code (the
-- account it was signed in to before).
-- name: AccountByUsername :one
SELECT id FROM users WHERE username = $1 AND account_id IS NULL;

-- UntoldEpisodes: new episodes (the digest's rule: the next episode of a
-- show the profile watches, out since it last watched it) aired in the
-- last two days and not told yet, with the show's name.
-- name: UntoldEpisodes :many
SELECT e.user_id, e.tmdb_id, e.season, e.episode, e.name, coalesce(t.title, '')::text AS show
FROM up_next_episodes e
LEFT JOIN titles t ON t.media_type = 'tv' AND t.tmdb_id = e.tmdb_id
WHERE e.is_new AND e.air_date <= current_date AND e.air_date >= current_date - 2
  AND NOT EXISTS (SELECT 1 FROM push_told_episodes x
                  WHERE x.user_id = e.user_id AND x.tmdb_id = e.tmdb_id AND x.season = e.season AND x.episode = e.episode)
ORDER BY e.air_date
LIMIT 200;

-- name: MarkEpisodeTold :exec
INSERT INTO push_told_episodes (user_id, tmdb_id, season, episode) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- UntoldApprovals: kids' requests waiting for a grown-up that nobody was
-- told about, with the kid's name, the account and the title's name.
-- name: UntoldApprovals :many
SELECT a.id, a.media_type::text AS media_type, a.tmdb_id, a.seasons,
       coalesce(k.display_name, k.username)::text AS kid_name, k.account_id::int AS account_id,
       coalesce(t.title, '')::text AS title
FROM request_approvals a
JOIN users k ON k.id = a.profile_id
LEFT JOIN titles t ON t.media_type = a.media_type AND t.tmdb_id = a.tmdb_id
WHERE a.notified_at IS NULL AND k.account_id IS NOT NULL
ORDER BY a.created_at
LIMIT 100;

-- name: MarkApprovalTold :exec
UPDATE request_approvals SET notified_at = now() WHERE id = $1;

-- ArrivedRequests: requests whose requester was not told yet and that
-- arrived:
--   * an episode request (requests.episodes, migration 0034) once every
--     asked episode can be played (done_at, set by the worker's check);
--   * a film, a season or the whole show once it (one of the asked
--     seasons, or any episode for the whole show) reached a library after
--     the request was made.
-- An episode request has no seasons, so it must never be read as the
-- whole show: one other episode landing is not its news.
-- Requests older than 60 days are left alone: a file that turns up after
-- two months is no longer news.
-- name: ArrivedRequests :many
SELECT r.id, r.user_id, r.media_type::text AS media_type, r.tmdb_id, coalesce(t.title, '')::text AS title
FROM requests r
LEFT JOIN titles t ON t.media_type = r.media_type AND t.tmdb_id = r.tmdb_id
WHERE r.notified_at IS NULL AND r.status = 'requested' AND r.created_at > now() - interval '60 days'
  AND (
    (r.episodes <> '[]'::jsonb AND r.done_at IS NOT NULL)
    OR (r.episodes = '[]'::jsonb AND (
    EXISTS (SELECT 1 FROM media_files f
            WHERE f.media_type = r.media_type AND f.tmdb_id = r.tmdb_id AND f.probe IS NOT NULL
              AND f.added_at > r.created_at
              AND (r.media_type = 'movie' OR cardinality(r.seasons) = 0 OR f.season = ANY(r.seasons)))
    OR EXISTS (SELECT 1 FROM library_items i
               WHERE i.media_type = r.media_type AND i.tmdb_id = r.tmdb_id AND i.date_added > r.created_at
                 AND (r.media_type = 'movie' OR cardinality(r.seasons) = 0))
    ))
  )
ORDER BY r.created_at
LIMIT 100;

-- name: MarkRequestTold :exec
UPDATE requests SET notified_at = now() WHERE id = $1;

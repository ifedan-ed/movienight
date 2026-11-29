-- Requests (migration 0028): Movie Night's own history of who asked for
-- what. The Radarr/Sonarr side of a request (has it, downloading) is not
-- kept here but read from them (internal/arr).

-- RequestsPage is one page of requests, newest first: everyone's, or one
-- profile's (@mine). requested_by is the asking profile's name.
-- name: RequestsPage :many
SELECT r.id, r.media_type, r.tmdb_id, r.seasons, r.episodes, r.done_at, r.status, r.created_at,
       coalesce(u.display_name, u.username)::text AS requested_by
FROM requests r
JOIN users u ON u.id = r.user_id
WHERE NOT @mine::boolean OR r.user_id = @user_id::integer
ORDER BY r.created_at DESC, r.id DESC
LIMIT @lim::integer OFFSET @off::integer;

-- name: RequestsCount :one
SELECT count(*)::integer FROM requests
WHERE NOT @mine::boolean OR user_id = @user_id::integer;

-- LatestRequestAt is when a title was last asked for here, by anyone (the
-- title page's "requested on"); no row when never.
-- name: LatestRequestAt :one
SELECT created_at FROM requests
WHERE media_type = @media_type AND tmdb_id = @tmdb_id AND status <> 'dry_run'
ORDER BY created_at DESC LIMIT 1;

-- OpenEpisodeRequests is every episode request (migration 0034) not yet
-- playable in full, made in the last 60 days, for the arr-imports job to
-- check after an import's scan and sync. Older ones are left: an episode
-- that turns up after two months is no longer what the request was for.
-- name: OpenEpisodeRequests :many
SELECT id, tmdb_id, episodes FROM requests
WHERE done_at IS NULL AND episodes <> '[]'::jsonb AND status = 'requested'
  AND media_type = 'tv' AND created_at > now() - interval '60 days'
ORDER BY created_at
LIMIT 500;

-- name: MarkRequestsDone :exec
UPDATE requests SET done_at = now() WHERE id = ANY(@ids::integer[]) AND done_at IS NULL;

-- ---- The one-time import of Seerr's history (internal/seerrimport) ----

-- name: SeerrUserMap :many
SELECT seerr_user_id, user_id FROM seerr_user_map;

-- ImportSeerrRequest adds one of Seerr's requests. One Seerr made from here
-- already has its row (seerr_request_id): that row keeps its profile, and
-- takes Seerr's seasons, status and time. inserted is false then.
-- name: ImportSeerrRequest :one
INSERT INTO requests (user_id, media_type, tmdb_id, seasons, status, seerr_request_id, created_at)
VALUES (@user_id, @media_type, @tmdb_id, @seasons::integer[], @status, @seerr_request_id, @created_at)
ON CONFLICT (seerr_request_id) DO UPDATE
    SET seasons = EXCLUDED.seasons, status = EXCLUDED.status, created_at = EXCLUDED.created_at
RETURNING (xmax = 0)::boolean AS inserted;

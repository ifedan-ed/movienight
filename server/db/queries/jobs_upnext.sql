-- The worker's Up next job (internal/upnext): which shows each profile is
-- watching, and the next episode of each, kept in up_next_episodes for Home.

-- UpNextWatching is every show a profile watched an episode of since
-- @since, with the furthest regular episode watched (season, episode;
-- specials left out: 0 when only specials were watched) and the newest
-- watch. @users limits it to those profiles and @shows to those shows
-- (each empty: no limit). The recent shows are found first, so only their
-- history is read in full.
-- name: UpNextWatching :many
WITH recent AS (
    SELECT DISTINCT h.user_id, h.tmdb_id
    FROM history h
    WHERE h.media_type = 'episode' AND h.tmdb_id IS NOT NULL AND h.watched_at >= @since::timestamptz
      AND (cardinality(@users::integer[]) = 0 OR h.user_id = ANY(@users::integer[]))
      AND (cardinality(@shows::integer[]) = 0 OR h.tmdb_id = ANY(@shows::integer[]))
)
SELECT r.user_id, u.time_zone, r.tmdb_id::integer AS tmdb_id, max(h.watched_at)::timestamptz AS last_at,
       coalesce((max(ARRAY[h.season, h.episode]) FILTER (WHERE h.season >= 1 AND h.episode IS NOT NULL))[1], 0)::integer AS top_season,
       coalesce((max(ARRAY[h.season, h.episode]) FILTER (WHERE h.season >= 1 AND h.episode IS NOT NULL))[2], 0)::integer AS top_episode
FROM recent r
JOIN users u ON u.id = r.user_id
JOIN history h ON h.user_id = r.user_id AND h.tmdb_id = r.tmdb_id AND h.media_type = 'episode'
GROUP BY r.user_id, u.time_zone, r.tmdb_id
ORDER BY r.user_id, r.tmdb_id;

-- UpNextStale is what is marked stale (migration 0029): profiles whose
-- episode history changed ('p', id a profile) and shows whose episodes in
-- Jellyfin's library changed ('s', id a TMDB show), each with the seq of
-- its mark, in one round trip (both tables are a handful of rows at most:
-- the job empties them every few minutes).
-- name: UpNextStale :many
SELECT 'p'::text AS kind, user_id AS id, seq FROM up_next_stale_profiles
UNION ALL
SELECT 's'::text, tmdb_id, seq FROM up_next_stale_shows;

-- UpNextClearStale deletes the marks a run took: only those still holding
-- the seq the run read. A mark made again since has a new seq and stays,
-- for the next run. The pairs are zipped arrays (as SaveUpNextEpisodes').
-- name: UpNextClearStale :exec
WITH p AS (
    DELETE FROM up_next_stale_profiles s
    USING (SELECT unnest(@users::integer[]) AS id, unnest(@user_seqs::bigint[]) AS seq) d
    WHERE s.user_id = d.id AND s.seq = d.seq
)
DELETE FROM up_next_stale_shows s
USING (SELECT unnest(@shows::integer[]) AS id, unnest(@show_seqs::bigint[]) AS seq) d
WHERE s.tmdb_id = d.id AND s.seq = d.seq;

-- UpNextSeries is the Jellyfin series of each show in Jellyfin's library
-- (one per show when Jellyfin holds two).
-- name: UpNextSeries :many
SELECT DISTINCT ON (tmdb_id) tmdb_id::integer AS tmdb_id, jellyfin_id
FROM library_items
WHERE media_type = 'tv' AND tmdb_id = ANY(@shows::integer[])
ORDER BY tmdb_id, date_added DESC NULLS LAST, jellyfin_id;

-- SaveUpNextEpisodes writes one profile's next episodes in one statement:
-- the shows given are written (the arrays are one entry per show; '' for no
-- still or no Jellyfin item), and every other row of the profile goes,
-- except the shows in @keep (TMDB could not be read for them this time:
-- their row stays as it was rather than vanishing for a run). @only_shows, when
-- not empty, is the shows this write is about (a run for shows whose
-- library episodes changed): the profile's rows of other shows are left
-- alone.
-- name: SaveUpNextEpisodes :exec
WITH gone AS (
    DELETE FROM up_next_episodes e
    WHERE e.user_id = @user_id::integer
      AND NOT (e.tmdb_id = ANY(@shows::integer[])) AND NOT (e.tmdb_id = ANY(@keep::integer[]))
      AND (cardinality(@only_shows::integer[]) = 0 OR e.tmdb_id = ANY(@only_shows::integer[]))
)
INSERT INTO up_next_episodes (user_id, tmdb_id, season, episode, name, air_date, still_path, is_new, jellyfin_id, computed_at)
SELECT @user_id::integer, n.tmdb_id, n.season, n.episode, n.name, n.air_date::date, nullif(n.still, ''), n.is_new, nullif(n.jf, ''), now()
-- The arrays zipped (sqlc's parser does not know the many-argument unnest;
-- set-returning calls in one select list zip).
FROM (SELECT unnest(@shows::integer[]) AS tmdb_id, unnest(@seasons::integer[]) AS season,
             unnest(@episodes::integer[]) AS episode, unnest(@names::text[]) AS name,
             unnest(@air_dates::text[]) AS air_date, unnest(@stills::text[]) AS still,
             unnest(@news::boolean[]) AS is_new, unnest(@jellyfin_ids::text[]) AS jf) n
ON CONFLICT (user_id, tmdb_id) DO UPDATE
SET season = excluded.season, episode = excluded.episode, name = excluded.name, air_date = excluded.air_date,
    still_path = excluded.still_path, is_new = excluded.is_new, jellyfin_id = excluded.jellyfin_id,
    computed_at = excluded.computed_at;

-- UpNextNewEpisodes is the new episodes (out since the person last watched
-- the show) that came out in [@from, @until), for the digest's "New
-- episodes", oldest first.
-- name: UpNextNewEpisodes :many
SELECT tmdb_id, season, episode, name, air_date::text AS air_date
FROM up_next_episodes
WHERE user_id = @user_id AND is_new AND air_date >= CAST(@from_date::text AS date) AND air_date < CAST(@until_date::text AS date)
ORDER BY air_date, tmdb_id;

-- UpNextProfilesWithRows is every profile that has next episodes kept (the
-- full run clears those of profiles no longer watching anything).
-- name: UpNextProfilesWithRows :many
SELECT DISTINCT user_id FROM up_next_episodes;

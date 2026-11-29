-- Home rows and the "See all" grids behind them (package rows): the
-- person's own collections and the library, one page at a time, with how
-- many there are in all. The Python read every key of a collection and then
-- sliced out the page; here the page is cut in SQL. media '' is both.

-- name: WatchlistPage :many
SELECT media_type::text AS media_type, tmdb_id, count(*) OVER ()::integer AS total
FROM watchlist
WHERE user_id = @user_id AND removed_at IS NULL AND (@media::text = '' OR media_type = @media::text)
ORDER BY added_at DESC, id DESC
LIMIT @lim OFFSET @off;

-- name: FavoritesPage :many
SELECT media_type::text AS media_type, tmdb_id, count(*) OVER ()::integer AS total
FROM favorites
WHERE user_id = @user_id AND removed_at IS NULL AND (@media::text = '' OR media_type = @media::text)
ORDER BY added_at DESC, id DESC
LIMIT @lim OFFSET @off;

-- RatingsPage: every rating newest first, or (top) the 7s and up, best
-- first ("Your top rated").
-- name: RatingsPage :many
SELECT media_type::text AS media_type, tmdb_id, count(*) OVER ()::integer AS total
FROM user_ratings
WHERE user_id = @user_id AND (@media::text = '' OR media_type = @media::text)
  AND (NOT @top::boolean OR rating >= 7)
ORDER BY CASE WHEN @top::boolean THEN rating END DESC, rated_at DESC, id DESC
LIMIT @lim OFFSET @off;

-- RecentLibraryPage: the library (Jellyfin's and Movie Night's own,
-- library_titles), newest additions first, one row per title (both may
-- hold a copy of one film, Jellyfin two).
-- name: RecentLibraryPage :many
SELECT media_type, tmdb_id, count(*) OVER ()::integer AS total FROM (
    SELECT media_type::text AS media_type, tmdb_id::integer AS tmdb_id, max(added_at) AS added
    FROM library_titles
    WHERE (@media::text = '' OR media_type = @media::text)
    GROUP BY media_type, tmdb_id
) lib
ORDER BY added DESC NULLS LAST, media_type, tmdb_id
LIMIT @lim OFFSET @off;

-- UnwatchedLibraryPage: library titles the person has never watched, in an
-- order that is shuffled per person and per day (@day: the person's own
-- date, in their zone) and stable within the day, so the row shows a different
-- slice each day and paging through it never repeats a title. The Python
-- loaded the whole library and the person's whole history to do this, and
-- used the server's date, not the person's.
-- name: UnwatchedLibraryPage :many
SELECT media_type, tmdb_id, count(*) OVER ()::integer AS total FROM (
    SELECT DISTINCT li.media_type::text AS media_type, li.tmdb_id::integer AS tmdb_id
    FROM library_titles li
    WHERE (@media::text = '' OR li.media_type = @media::text)
      AND NOT EXISTS (
        SELECT 1 FROM history h
        WHERE h.user_id = @user_id AND h.tmdb_id = li.tmdb_id
          AND h.media_type = CASE WHEN li.media_type = 'tv' THEN 'episode' ELSE 'movie' END)
) lib
ORDER BY md5(media_type || ':' || tmdb_id::text || ':' || @day::text || ':' || @user_id::text), media_type, tmdb_id
LIMIT @lim OFFSET @off;

-- SeriesTMDBIDs maps Jellyfin series ids to TMDB ids (the Up next row).
-- name: SeriesTMDBIDs :many
SELECT jellyfin_id, tmdb_id::integer AS tmdb_id FROM library_items
WHERE media_type = 'tv' AND tmdb_id IS NOT NULL AND jellyfin_id = ANY(@ids::text[]);

-- UpNextOwn is Movie Night's own half of the Up next row, in one query
-- (package rw/home merges it with Jellyfin's). Three kinds of row:
--
--   'p' a film or episode started and not finished (watch_progress: Play
--       here, the Jellyfin plugin, Kodi), at least min_s seconds in (or
--       min_share of its length, when that is less: a short clip) and
--       short of the share of its length that counts as finished
--       (done_share), and not watched since (a watch recorded after the
--       position was saved, such as "Finished it?" or a tick by hand, wins
--       over the position: it is not cleared in every path);
--   'n' a show the person watches: when its newest watch is no older than
--       since, the first episode in Movie Night's own libraries after the
--       furthest one they watched (season and episode, specials left out),
--       or none; a show named in shows (Jellyfin's Next up) comes back
--       even without one, for the time of its newest watch;
--   'u' the show's next episode as the worker worked it out from TMDB
--       (up_next_episodes, internal/upnext), in a library or not: out by
--       today (the person's date, so a card appears on the day it airs)
--       and still after the furthest episode watched (a watch since the
--       last run already makes it stale; it is left out until the worker
--       catches up). playable: Movie Night's own files hold it, or the
--       worker found it in Jellyfin.
--
-- "at" is the activity the row is ordered by: the position's time, or the
-- show's newest watch. A library file of several episodes (S01E01-E02)
-- counts as each of them, so after E01 the next one is E02, not E03.
-- The parameters are written sqlc.arg(...): sqlc 1.27 rewrites the @ form
-- of this query into invalid SQL.
-- name: UpNextOwn :many
WITH shows AS (
    SELECT h.tmdb_id::integer AS tmdb_id, max(h.watched_at)::timestamptz AS last_at,
           (array_agg(h.title ORDER BY h.watched_at DESC))[1]::text AS title,
           max(ARRAY[h.season, h.episode]) FILTER (WHERE h.season >= 1 AND h.episode IS NOT NULL) AS top
    FROM history h
    WHERE h.user_id = sqlc.arg(user_id) AND h.media_type = 'episode' AND h.tmdb_id IS NOT NULL
      AND sqlc.arg(media)::text <> 'movie'
    GROUP BY h.tmdb_id
    HAVING max(h.watched_at) >= sqlc.arg(since)::timestamptz OR h.tmdb_id = ANY(sqlc.arg(shows)::integer[])
)
SELECT 'p'::text AS kind, p.media_type::text AS media_type, p.tmdb_id, p.season, p.episode, p.title,
       p.episode_title, p.position_s, p.duration_s, p.updated_at AS at,
       NULL::text AS still_path, NULL::text AS air_date, false AS is_new, true AS playable, NULL::text AS jellyfin_id
FROM watch_progress p
WHERE p.user_id = sqlc.arg(user_id)
  AND (sqlc.arg(media)::text = '' OR p.media_type = CASE WHEN sqlc.arg(media)::text = 'tv' THEN 'episode' ELSE 'movie' END)
  AND p.position_s >= CASE WHEN p.duration_s > 0 THEN least(sqlc.arg(min_s)::integer, sqlc.arg(min_share)::float8 * p.duration_s)
                            ELSE sqlc.arg(min_s)::integer END
  AND (p.duration_s IS NULL OR p.duration_s <= 0 OR p.position_s < sqlc.arg(done_share)::float8 * p.duration_s)
  AND NOT EXISTS (
      SELECT 1 FROM history h
      WHERE h.user_id = p.user_id AND h.media_type = p.media_type AND h.tmdb_id = p.tmdb_id
        AND h.season IS NOT DISTINCT FROM p.season AND h.episode IS NOT DISTINCT FROM p.episode
        AND h.watched_at >= p.updated_at)
UNION ALL
SELECT 'n', 'episode', s.tmdb_id, nx.season, nx.episode, s.title, NULL, 0, NULL, s.last_at,
       NULL, NULL, false, true, NULL
FROM shows s
LEFT JOIN LATERAL (
    SELECT f.season,
           CASE WHEN f.season = s.top[1] AND f.episode <= s.top[2] THEN s.top[2] + 1 ELSE f.episode END AS episode
    FROM media_files f
    WHERE f.media_type = 'tv' AND f.tmdb_id = s.tmdb_id AND f.probe IS NOT NULL
      AND f.season >= 1 AND f.episode IS NOT NULL
      AND s.top IS NOT NULL AND s.last_at >= sqlc.arg(since)::timestamptz
      AND (f.season, coalesce(f.episode_end, f.episode)) > (s.top[1], s.top[2])
    ORDER BY f.season, f.episode
    LIMIT 1
) nx ON true
WHERE nx.season IS NOT NULL OR s.tmdb_id = ANY(sqlc.arg(shows)::integer[])
UNION ALL
SELECT 'u', 'episode', s.tmdb_id, u.season, u.episode, s.title, nullif(u.name, ''), 0, NULL, s.last_at,
       u.still_path, u.air_date::text, u.is_new,
       u.jellyfin_id IS NOT NULL OR EXISTS (
           SELECT 1 FROM media_files f
           WHERE f.media_type = 'tv' AND f.tmdb_id = u.tmdb_id AND f.probe IS NOT NULL AND f.season = u.season
             AND u.episode BETWEEN f.episode AND coalesce(f.episode_end, f.episode)),
       u.jellyfin_id
FROM up_next_episodes u
JOIN shows s ON s.tmdb_id = u.tmdb_id
WHERE u.user_id = sqlc.arg(user_id) AND u.air_date <= CAST(sqlc.arg(today)::text AS date)
  AND s.last_at >= sqlc.arg(since)::timestamptz
  AND (u.season, u.episode) > (s.top[1], s.top[2]);

-- RecentSeeds: the person's last @lim distinct titles watched, newest
-- first, for "Because you watched": a title's newest watch dates it, and
-- one they rated 5/10 or lower is left out. One query over their history
-- (the Python read it 600 rows at a time until it had found 15 titles).
-- Two titles last watched at the same moment (marked by hand for one day,
-- both at midnight) are ordered by which watch was recorded last
-- (last_id), as the Python's "watched_at DESC, id DESC" read them.
-- name: RecentSeeds :many
SELECT s.media, s.tmdb_id, s.title, s.last FROM (
    SELECT CASE WHEN h.media_type = 'episode' THEN 'tv' ELSE 'movie' END::text AS media,
           h.tmdb_id::integer AS tmdb_id,
           (array_agg(h.title ORDER BY h.watched_at DESC, h.id DESC))[1]::text AS title,
           max(h.watched_at)::timestamptz AS last,
           (array_agg(h.id ORDER BY h.watched_at DESC, h.id DESC))[1] AS last_id
    FROM history h
    WHERE h.user_id = @user_id AND h.tmdb_id IS NOT NULL
      AND (@media::text = '' OR h.media_type = CASE WHEN @media::text = 'tv' THEN 'episode' ELSE 'movie' END)
    GROUP BY 1, 2
) s
WHERE NOT EXISTS (SELECT 1 FROM user_ratings r WHERE r.user_id = @user_id AND r.media_type = s.media
                                                AND r.tmdb_id = s.tmdb_id AND r.rating <= 5)
ORDER BY s.last DESC, s.last_id DESC
LIMIT @lim;

-- name: LatestAIRows :one
SELECT * FROM ai_row_cache WHERE user_id = $1 ORDER BY generated_at DESC, id DESC LIMIT 1;

-- WatchesSince counts the person's watches after the AI rows were made (up
-- to now), capped at @cap: only "at least AI_REFRESH_AFTER_WATCHES" matters.
-- name: WatchesSince :one
SELECT count(*)::integer FROM (
    SELECT 1 FROM history WHERE user_id = @user_id AND watched_at > @since AND watched_at <= now() LIMIT @cap
) w;

-- The background fill of outside scores (internal/scores).

-- ScoresDue is the titles of one phase of the fill whose MDBList scores are
-- due: never asked, asked longer than @fresh_before ago, or, for a title
-- MDBList had no entry for, longer than @unknown_before ago. One query for
-- every phase, so the "due" rule is written once; the branches of the other
-- phases are cut by Postgres before they run (their WHERE is false for the
-- whole statement).
--
--   library  Jellyfin's and Movie Night's own (library_titles), newest
--            additions first;
--   viewed   everything anyone watched or started (history, watch
--            progress), most recent first;
--   known    every title Movie Night keeps (titles), the most voted on at
--            TMDB first, so the titles people are likeliest to open come
--            before the obscure ones;
--   catalog  the search catalog's titles, @keys ("movie:603", read from
--            Meilisearch by the caller), in the order given.
--
-- Within a phase, never asked comes first, then the longest since asked,
-- then the phase's own order.
-- name: ScoresDue :many
WITH wanted AS (
    SELECT lt.media_type::text AS media_type, lt.tmdb_id::integer AS tmdb_id, max(lt.added_at)::timestamptz AS at, 0::bigint AS n
    FROM library_titles lt
    WHERE @phase::text = 'library'
    GROUP BY lt.media_type, lt.tmdb_id
    UNION ALL
    SELECT v.media_type, v.tmdb_id, max(v.at), 0
    FROM (SELECT CASE WHEN h.media_type = 'episode' THEN 'tv' ELSE 'movie' END AS media_type, h.tmdb_id, h.watched_at AS at
          FROM history h
          WHERE @phase::text = 'viewed' AND h.tmdb_id IS NOT NULL
          UNION ALL
          SELECT CASE WHEN w.media_type = 'movie' THEN 'movie' ELSE 'tv' END, w.tmdb_id, w.updated_at
          FROM watch_progress w
          WHERE @phase::text = 'viewed') v
    GROUP BY v.media_type, v.tmdb_id
    UNION ALL
    SELECT t.media_type::text, t.tmdb_id, NULL::timestamptz, -COALESCE(t.vote_count, 0)::bigint
    FROM titles t
    WHERE @phase::text = 'known'
    UNION ALL
    SELECT split_part(c.k, ':', 1), split_part(c.k, ':', 2)::integer, NULL::timestamptz, c.n
    FROM unnest(@keys::text[]) WITH ORDINALITY AS c(k, n)
    WHERE @phase::text = 'catalog'
)
SELECT w.media_type::text AS media_type, w.tmdb_id::integer AS tmdb_id
FROM wanted w
LEFT JOIN title_extras e ON e.key = w.media_type || ':' || w.tmdb_id
WHERE e.key IS NULL
   OR e.fetched_at < CASE WHEN e.mdblist_unknown THEN @unknown_before::timestamptz ELSE @fresh_before::timestamptz END
ORDER BY e.fetched_at NULLS FIRST, w.at DESC NULLS LAST, w.n, w.media_type, w.tmdb_id;

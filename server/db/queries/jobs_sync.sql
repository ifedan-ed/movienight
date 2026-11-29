-- The Jellyfin library and plays syncs (package jfsync).

-- name: SyncLibraryCount :one
SELECT count(*) FROM library_items;

-- SyncLibraryUpsert writes one title of a complete library read (a batch:
-- one round trip for the whole library, inside the sync's transaction).
-- name: SyncLibraryUpsert :batchexec
INSERT INTO library_items (jellyfin_id, media_type, tmdb_id, title, year, date_added, synced_at, episodes_sig)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (jellyfin_id) DO UPDATE SET
    media_type = EXCLUDED.media_type, tmdb_id = EXCLUDED.tmdb_id, title = EXCLUDED.title,
    year = EXCLUDED.year, date_added = EXCLUDED.date_added, synced_at = EXCLUDED.synced_at,
    episodes_sig = EXCLUDED.episodes_sig;

-- SyncLibraryMarkShows marks stale, for Up next (up_next_stale_shows,
-- migration 0029), every show whose episodes in the library changed in a
-- complete read: run in the sync's transaction before the read is written,
-- so the rows still hold the last read to compare with. A show is marked
-- when its series is new to the library, its episodes_sig differs (one
-- never recorded, NULL, is not a change: the first read after the
-- migration only records them), it is matched to another show, or it is
-- gone. The read's series are zipped arrays, @tmdb_ids 0 for a series with
-- no TMDB id (nothing to mark) and @sigs '' for one Jellyfin gave neither
-- field for.
-- name: SyncLibraryMarkShows :exec
WITH listed AS (
    SELECT z.jellyfin_id, nullif(z.tmdb_id, 0) AS tmdb_id, nullif(z.sig, '') AS sig
    FROM (SELECT unnest(@ids::text[]) AS jellyfin_id, unnest(@tmdb_ids::integer[]) AS tmdb_id,
                 unnest(@sigs::text[]) AS sig) z
), changed AS (
    SELECT l.tmdb_id FROM listed l
    LEFT JOIN library_items li ON li.jellyfin_id = l.jellyfin_id
    WHERE li.jellyfin_id IS NULL OR li.tmdb_id IS DISTINCT FROM l.tmdb_id
       OR (li.episodes_sig IS NOT NULL AND li.episodes_sig IS DISTINCT FROM l.sig)
    UNION
    SELECT li.tmdb_id FROM library_items li
    LEFT JOIN listed l ON l.jellyfin_id = li.jellyfin_id
    WHERE li.media_type = 'tv' AND (l.jellyfin_id IS NULL OR l.tmdb_id IS DISTINCT FROM li.tmdb_id)
)
INSERT INTO up_next_stale_shows (tmdb_id, seq)
SELECT c.tmdb_id, nextval('up_next_stale_seq')
FROM (SELECT DISTINCT tmdb_id FROM changed WHERE tmdb_id IS NOT NULL) c
ON CONFLICT (tmdb_id) DO UPDATE SET seq = excluded.seq;

-- SyncLibraryDeleteMissing removes what a complete read no longer lists.
-- name: SyncLibraryDeleteMissing :execrows
DELETE FROM library_items WHERE NOT (jellyfin_id = ANY(@keep::text[]));

-- name: SyncSeriesTMDB :many
SELECT jellyfin_id, tmdb_id FROM library_items WHERE media_type = 'tv' AND tmdb_id IS NOT NULL;

-- name: SyncLibraryTMDBForItem :one
SELECT tmdb_id FROM library_items WHERE jellyfin_id = $1 AND tmdb_id IS NOT NULL;

-- name: SyncPlayRefs :many
SELECT source_ref::text FROM history WHERE user_id = $1 AND source = 'jellyfin' AND source_ref IS NOT NULL;

-- SyncUnclaimed: watches marked here (by hand, or "Finished it?") within the
-- claim horizon that a Jellyfin play may now report too.
-- name: SyncUnclaimed :many
SELECT id, media_type, tmdb_id, season, episode, watched_at FROM history
WHERE user_id = $1 AND source IN ('manual', 'player') AND source_ref IS NULL AND watched_at >= $2
ORDER BY watched_at, id;

-- SyncClaimWatch folds a Jellyfin play into the watch marked here, unless
-- that reference is recorded already (the unique index would refuse it and
-- fail the whole sync).
-- name: SyncClaimWatch :batchexec
UPDATE history SET source = 'jellyfin', source_ref = @ref
WHERE history.id = @id AND history.source_ref IS NULL
  AND NOT EXISTS (SELECT 1 FROM history h WHERE h.user_id = @user_id AND h.source = 'jellyfin' AND h.source_ref = @ref);

-- SyncAddPlay records one Jellyfin play; a reference recorded already (the
-- plugin's "played" event and the sync can race) is left alone.
-- name: SyncAddPlay :batchexec
INSERT INTO history (user_id, media_type, tmdb_id, season, episode, episode_title, title, watched_at, source, source_ref)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'jellyfin', $9)
ON CONFLICT (user_id, source, source_ref) DO NOTHING;

-- name: SyncLinkedUsers :many
SELECT id, jellyfin_user_id::text FROM users WHERE jellyfin_user_id IS NOT NULL ORDER BY id;

-- SyncUserByJellyfinID: the person linked to a Jellyfin account (ids are
-- kept without dashes, lower case). Lowest id first, deterministic.
-- name: SyncUserByJellyfinID :one
SELECT * FROM users WHERE jellyfin_user_id = $1 ORDER BY id LIMIT 1;

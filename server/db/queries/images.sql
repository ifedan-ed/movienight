-- The picture store's fill-in (internal/images): which TMDB pictures to
-- keep ahead of time, in the order they are most likely to be looked at.

-- name: ImageLibraryPictures :many
-- Every title in a library (Jellyfin's or Movie Night's own). DISTINCT: a
-- show's episodes are a row each in library_titles.
SELECT DISTINCT t.poster_path, t.backdrop_path
FROM library_titles l
JOIN titles t ON t.key = l.media_type || ':' || l.tmdb_id
WHERE t.poster_path IS NOT NULL OR t.backdrop_path IS NOT NULL;

-- name: ImageKnownPictures :many
-- Every title Movie Night keeps (the ones its pages have shown: rows,
-- lists, watchlists, history), the most recently fetched first.
SELECT poster_path, backdrop_path
FROM titles
WHERE poster_path IS NOT NULL OR backdrop_path IS NOT NULL
ORDER BY fetched_at DESC;

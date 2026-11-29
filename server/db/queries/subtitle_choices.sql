-- The subtitle a person last picked for a title (internal/playback/subpick.go).

-- name: SubtitleChoiceGet :one
SELECT file, track, language, forced, hearing_impaired
FROM subtitle_choices
WHERE user_id = @user_id AND media_type = @media_type AND tmdb_id = @tmdb_id;

-- name: SubtitleChoiceSet :exec
INSERT INTO subtitle_choices (user_id, media_type, tmdb_id, file, track, language, forced, hearing_impaired)
VALUES (@user_id, @media_type, @tmdb_id, @file, @track, @language, @forced, @hearing_impaired)
ON CONFLICT (user_id, media_type, tmdb_id) DO UPDATE
SET file = EXCLUDED.file, track = EXCLUDED.track, language = EXCLUDED.language, forced = EXCLUDED.forced,
    hearing_impaired = EXCLUDED.hearing_impaired, chosen_at = now();

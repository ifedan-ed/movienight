-- 0025: the subtitle each person last picked for a title, so the next play
-- starts with it (internal/playback/subpick.go).
--
-- One row per person and title: a show's row is the show's, so a choice
-- made on one episode carries to the next. It names the exact track (track:
-- the file's stream index, or "o<id>" for a subtitle found online; '' for
-- off) on the file it was made on (file: Jellyfin's media source id, or
-- "lib-<id>" for a library file), and what that track was (language, forced,
-- hearing impaired), so another file or episode gets the track most like it.
--
-- The automatic choice (the person's language and subtitle mode, Profile →
-- Players) writes nothing here: only a pick does.
CREATE TABLE subtitle_choices (
    user_id integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    media_type varchar(10) NOT NULL CHECK (media_type IN ('movie', 'tv')),
    tmdb_id integer NOT NULL,
    file varchar(80) NOT NULL,
    track varchar(24) NOT NULL,
    language varchar(10) NOT NULL DEFAULT '',
    forced boolean NOT NULL DEFAULT false,
    hearing_impaired boolean NOT NULL DEFAULT false,
    chosen_at timestamp with time zone NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, media_type, tmdb_id)
);

-- "None (off)" as the subtitle language meant no subtitles: it is the Off
-- subtitle mode now, and the language list no longer offers it.
INSERT INTO user_settings (user_id, key, value)
SELECT user_id, 'subtitle_mode', '"off"' FROM user_settings
WHERE key = 'subtitle_language' AND value = '""'
ON CONFLICT (user_id, key) DO NOTHING;

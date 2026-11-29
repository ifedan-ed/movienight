-- 0027: the next episode of every show a person is watching, whether or not
-- it is in a library here (internal/upnext).
--
-- Up next used to know a show's next episode only from a library: Movie
-- Night's own files, or Jellyfin's Next up. A show in neither had no card,
-- so nobody saw that a new episode was out and could be requested. The
-- worker now works the next episode out from TMDB for every show a profile
-- watched in the last year, and keeps it here; Home reads it in the same
-- query as the rest of Up next and never asks TMDB while it renders.
--
-- One row per profile (a users row, migration 0026) and show: the first
-- episode after the furthest one watched, with what TMDB says of it. An
-- episode not out yet is kept too, with its date: Home shows the card from
-- that date on (in the person's time zone), so it appears on the day
-- without waiting for the next run. A show the person is caught up with and
-- TMDB knows nothing further of has no row.
--
-- is_new: it came out after the person last watched the show, the "new
-- episode" Up next marks. jellyfin_id: the episode's item in Jellyfin's
-- library, when it is there (Movie Night's own files are looked up live).
CREATE TABLE up_next_episodes (
    user_id     integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    tmdb_id     integer NOT NULL,
    season      integer NOT NULL CHECK (season >= 1),
    episode     integer NOT NULL CHECK (episode >= 1),
    name        text NOT NULL DEFAULT '',
    air_date    date NOT NULL,
    still_path  text,
    is_new      boolean NOT NULL DEFAULT false,
    jellyfin_id varchar(64),
    computed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, tmdb_id)
);

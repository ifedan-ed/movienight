-- 0028: requests go straight to Radarr and Sonarr, and Movie Night keeps
-- its own record of who asked for what (internal/arr, rw/request.go).
--
-- Until now Seerr held the request history and Movie Night only wrote a
-- row it never read. The rows become the history the Requests page,
-- "Yours" and the title page's "requested on" read, so they gain what
-- those need:
--
--   seasons      a show's asked seasons ('{}': every season; films: '{}');
--   approved_by  the grown-up who approved a kid's request (the row's
--                user_id is the kid's profile: the one who asked);
--   status       requested, dry_run (DRY_RUN: nothing was sent), or, for
--                history imported from Seerr, declined or failed. The
--                dry_run boolean said the same as the status and goes.
--
-- seerr_request_id stays: it is Seerr's id of a request made before this
-- change, and `admin import seerr-requests` matches on it, so the import
-- can run twice without adding anything twice and keeps the profile a row
-- made here already names (more exact than Seerr's user, which was the
-- account's for a profile with no Jellyfin of its own).
ALTER TABLE requests
    ADD COLUMN seasons integer[] NOT NULL DEFAULT '{}',
    ADD COLUMN approved_by integer REFERENCES users (id) ON DELETE SET NULL;

UPDATE requests SET status = 'dry_run' WHERE dry_run;
-- Anything else an older version wrote ("already" and the like) was a
-- request that reached Seerr.
UPDATE requests SET status = 'requested' WHERE status NOT IN ('requested', 'dry_run');
ALTER TABLE requests DROP COLUMN dry_run;
ALTER TABLE requests
    ADD CONSTRAINT requests_status CHECK (status IN ('requested', 'dry_run', 'declined', 'failed')),
    ADD CONSTRAINT requests_media_type CHECK (media_type IN ('movie', 'tv'));
ALTER TABLE requests ALTER COLUMN created_at SET DEFAULT now();

-- One row per Seerr request: a repeat an older version wrote goes.
DELETE FROM requests a USING requests b
WHERE a.seerr_request_id = b.seerr_request_id AND a.id > b.id;
CREATE UNIQUE INDEX requests_seerr_request_id ON requests (seerr_request_id);

-- The Requests page reads newest first, everyone's or one profile's; the
-- title page reads a title's latest.
DROP INDEX ix_requests_user_id;
DROP INDEX ix_requests_tmdb_id;
CREATE INDEX ix_requests_created ON requests (created_at DESC, id DESC);
CREATE INDEX ix_requests_user_created ON requests (user_id, created_at DESC, id DESC);
CREATE INDEX ix_requests_title ON requests (media_type, tmdb_id, created_at DESC);

-- Each person's Seerr user, kept only for the one-time import of Seerr's
-- history (`admin import seerr-requests`, internal/seerrimport): nothing
-- else reads it, and the users row no longer carries it. A later migration
-- drops this table once the import has run.
CREATE TABLE seerr_user_map (
    seerr_user_id integer PRIMARY KEY,
    user_id       integer NOT NULL REFERENCES users (id) ON DELETE CASCADE
);
-- Two rows may name the same Seerr user (an account and its profile with
-- the same Jellyfin user before the link moved): the lowest id, the
-- account, is the one.
INSERT INTO seerr_user_map (seerr_user_id, user_id)
SELECT DISTINCT ON (seerr_user_id) seerr_user_id, id
FROM users WHERE seerr_user_id IS NOT NULL
ORDER BY seerr_user_id, id;
ALTER TABLE users DROP COLUMN seerr_user_id;

-- 0029: Up next is worked out again within minutes after anything that
-- changes a profile's next episode, not only after a new watch
-- (internal/upnext).
--
-- The worker's up-next-changes job (every 5 minutes) used to find its work
-- by the newest history id it had seen: a profile with a newer watch row was
-- worked out again. Two changes were left to the 3-hourly full run:
--
--   - an episode reaching Jellyfin's library (a requested download landing):
--     the kept row still had no Jellyfin item, so the card offered Request
--     or said Available instead of Play;
--   - a watch removed (an episode unticked, a history entry deleted): the
--     kept next episode stayed one past the episode now furthest watched.
--
-- The id mark had a flaw of its own too: ids are handed out when a row is
-- written, not when it commits, so a sync that wrote id 100 and committed
-- after another wrote and committed id 105 was never seen by the job.
--
-- Now two small tables say what is stale, and the job takes what they hold:
--
--   up_next_stale_profiles  a profile whose episode history changed (rows
--                           added or removed). Written by the triggers below,
--                           in the same transaction as the history change,
--                           so every writer is covered (plays here, the
--                           Jellyfin plays sync, Kodi, ticks, imports, the
--                           history page's remove) and a mark can never be
--                           seen before, or lost after, the change itself.
--   up_next_stale_shows     a show whose episodes in Jellyfin's library
--                           changed (or that came into it or left it).
--                           Written by the library sync (internal/jfsync),
--                           its one writer, from episodes_sig below.
--
-- seq: every mark takes the next number of up_next_stale_seq, and a mark
-- made again replaces the number. The job deletes only the (row, seq) pairs
-- it read, so a mark made again while it ran stays for the next run. A
-- timestamp could not do this: a mark's transaction may commit after the
-- job read the table, with a time before the job's.
--
-- No foreign keys: deleting a profile removes its history in the same
-- statement, and the trigger then marks a profile that is going. The job
-- works out nothing for it (it has no history) and deletes the mark.
CREATE SEQUENCE up_next_stale_seq;

CREATE TABLE up_next_stale_profiles (
    user_id integer PRIMARY KEY,
    seq     bigint NOT NULL
);

CREATE TABLE up_next_stale_shows (
    tmdb_id integer PRIMARY KEY,
    seq     bigint NOT NULL
);

-- One statement-level trigger for inserts and one for deletes, with the
-- rows the statement changed as "changed": a batch of a thousand plays is
-- one upsert of one row per profile, not a thousand. Only episode rows
-- count (a film's watch changes no next episode). Updates are left out on
-- purpose: nothing changes a history row's profile, show or episode after
-- it is written (the plays sync's claim only changes its source).
CREATE FUNCTION up_next_mark_profiles() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO up_next_stale_profiles (user_id, seq)
    SELECT c.user_id, nextval('up_next_stale_seq')
    FROM (SELECT DISTINCT user_id FROM changed WHERE media_type = 'episode') c
    ON CONFLICT (user_id) DO UPDATE SET seq = excluded.seq;
    RETURN NULL;
END
$$;

CREATE TRIGGER history_up_next_inserted AFTER INSERT ON history
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION up_next_mark_profiles();
CREATE TRIGGER history_up_next_deleted AFTER DELETE ON history
    REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION up_next_mark_profiles();

-- A series' episodes as Jellyfin's library last listed them: when episodes
-- were last added (DateLastMediaAdded) and how many there are
-- (RecursiveItemCount). Both, because a download adds an episode (both
-- change), a deleted file removes one (the count changes) and an upgraded
-- file replaces one with a new item (the date changes). NULL for films, and
-- for a series not listed since this migration: the first sync after it
-- fills them without marking every series in the library stale.
ALTER TABLE library_items ADD COLUMN episodes_sig text;

-- Watches recorded after the last changes run of the old version would be
-- missed by the new job (it no longer reads the id mark): they are marked
-- here, and the mark goes. No mark (the job never ran) marks nothing: the
-- full run at the worker's start fills Up next for everyone.
INSERT INTO up_next_stale_profiles (user_id, seq)
SELECT h.user_id, nextval('up_next_stale_seq')
FROM (SELECT DISTINCT user_id FROM history
      WHERE media_type = 'episode'
        AND id > (SELECT value::integer FROM app_settings WHERE key = 'up_next_history_mark')) h;
DELETE FROM app_settings WHERE key = 'up_next_history_mark';

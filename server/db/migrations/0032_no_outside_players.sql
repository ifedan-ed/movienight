-- 0032: the outside players are gone (VLC, Infuse, Outplayer, the Jellyfin
-- apps opened from Movie Night's Play sheet, and players of one's own).
-- Movie Night plays everything in its own players now; Jellyfin, Infuse
-- and Kodi still play by themselves and their plays come in as before
-- (the Jellyfin plugin and webhook, Kodi's add-on).
--
-- What they left behind:
--
--   - play_sessions rows of outside plays (player other than Movie Night's
--     own, 'in-browser'). They only ever served "Finished it?", which is
--     gone with them. The watches they recorded are in history and stay.
--   - the per-person player settings: the players of one's own, the ticked
--     ones, the default one and "Ask if I finished it". The subtitle
--     language and mode stay (subtitle_language, subtitle_mode): every
--     player of Movie Night's reads them.
--
-- play_sessions.player now has a default, so the code no longer names it.
-- The column itself and asked_at stay for now: the version before this one
-- still writes and reads them, and a rollback to it must keep playing.
-- A later migration drops them once this version has run for a while.
DELETE FROM play_sessions WHERE player <> 'in-browser';
ALTER TABLE play_sessions ALTER COLUMN player SET DEFAULT 'in-browser';
DELETE FROM user_settings WHERE key IN ('players', 'enabled_players', 'default_player', 'ask_finished');

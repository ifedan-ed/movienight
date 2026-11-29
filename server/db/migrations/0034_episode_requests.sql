-- 0034: requests for single episodes, not only whole shows or seasons
-- (internal/arr, rw/request.go; public/docs/requests.md).
--
-- A request row (and a kid's request waiting for a grown-up) names what of
-- a show was asked for:
--
--   seasons '{}' and episodes '[]'   the whole show (every season but the
--                                    specials), as before;
--   seasons {2, 3}                   those seasons;
--   episodes [[1, 3], [1, 4]]        those episodes, as [season, episode]
--                                    pairs in TMDB's numbering, sorted.
--
-- A row may carry seasons and episodes together (a kid asked for season 2,
-- then for an episode of season 1: one waiting request with both). Films
-- carry neither. The pairs are a JSON array rather than a child table: a
-- request is written and read whole, never queried by episode, and a kid's
-- repeated asks are merged into one row in one statement (AddApproval).
--
-- done_at is when every asked episode of an episode request could be
-- played here (Movie Night's own files or Jellyfin's library). The
-- arr-imports job sets it after the scan and sync an import starts
-- (internal/arrimports); the Requests page shows such a request as
-- available. Films and seasons are followed by their title's status in
-- Radarr and Sonarr, as before, and leave it null.
ALTER TABLE requests
    ADD COLUMN episodes jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(episodes) = 'array'),
    ADD COLUMN done_at timestamptz;

ALTER TABLE request_approvals
    ADD COLUMN episodes jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(episodes) = 'array');

-- The arr-imports job reads only the episode requests still open.
CREATE INDEX ix_requests_episodes_open ON requests (created_at)
    WHERE done_at IS NULL AND episodes <> '[]'::jsonb AND status = 'requested';

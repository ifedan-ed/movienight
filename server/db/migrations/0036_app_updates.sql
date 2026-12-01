-- 0036: over-the-air updates for the phone app (mobile/), served by Movie
-- Night itself under /updates/ with the Expo Updates protocol, version 1
-- (internal/updates). Builds made from then on ask this server instead of
-- Expo's; the builds already on phones keep asking Expo (mobile/RELEASING.md).
--
-- Everything lives in Postgres on purpose: every api replica sees the same
-- updates without a shared volume, the nightly database backup has them,
-- and a publish is one transaction (the assets and the manifest land
-- together or not at all). An update is a few MB, and phones fetch each
-- asset once in their life, so the database is never the hot path.

-- One file of an update (the JavaScript bundle, a picture, a font), stored
-- once however many updates use it. The key is the file's SHA-256 in
-- base64url, which is also what the manifest's "hash" says, so a phone
-- that checks the hash checks the key. Stored three ways, compressed at
-- publish so a request never compresses anything.
CREATE TABLE app_update_assets (
    hash         text PRIMARY KEY CHECK (hash ~ '^[A-Za-z0-9_-]{43}$'),
    content_type text NOT NULL,
    size         bigint NOT NULL,
    body         bytea NOT NULL,
    body_gzip    bytea NOT NULL,
    body_br      bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- What a phone is told: an update (a manifest) or a directive (today only
-- rollBackToEmbedded), for one channel, platform and runtime. The newest
-- row wins. body is the exact JSON bytes that were signed, and signature
-- the expo-signature header that goes with them: both are made by
-- `admin updates publish` / `rollback` with the private key, which the
-- server itself never holds.
CREATE TABLE app_updates (
    id              uuid PRIMARY KEY,
    channel         text NOT NULL CHECK (channel ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    platform        text NOT NULL CHECK (platform IN ('ios', 'android')),
    runtime_version text NOT NULL CHECK (length(runtime_version) BETWEEN 1 AND 255),
    kind            text NOT NULL CHECK (kind IN ('update', 'rollback')),
    body            bytea NOT NULL,
    signature       text NOT NULL,
    message         text NOT NULL DEFAULT '',
    git_commit      text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ix_app_updates_latest ON app_updates (channel, platform, runtime_version, created_at DESC);

-- Which files an update uses: for `admin updates prune`, which removes old
-- updates and then the files no update uses any more.
CREATE TABLE app_update_files (
    update_id uuid NOT NULL REFERENCES app_updates (id) ON DELETE CASCADE,
    hash      text NOT NULL REFERENCES app_update_assets (hash),
    PRIMARY KEY (update_id, hash)
);
CREATE INDEX ix_app_update_files_hash ON app_update_files (hash);

-- The runtimes phones have asked about, per channel and platform, and when
-- last. Nothing about the phone or its owner: it is what lets a publish
-- refuse a runtime no installed build has (an update nobody would ever
-- get), and `admin updates list` show which builds are out there.
CREATE TABLE app_update_runtimes (
    channel         text NOT NULL,
    platform        text NOT NULL,
    runtime_version text NOT NULL,
    first_seen      timestamptz NOT NULL DEFAULT now(),
    last_seen       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel, platform, runtime_version)
);

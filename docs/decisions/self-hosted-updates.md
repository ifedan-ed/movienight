# Over-the-air updates from Movie Night's own server

Decided 2026-11-29.

## What

The phone app (`mobile/`) gets its over-the-air JavaScript updates from
Movie Night's own server instead of Expo's hosted service (EAS Update).
The server speaks the Expo Updates protocol, version 1, the protocol
`expo-updates` in the app already uses, and every manifest is signed with
a key of our own (expo-updates code signing, RSA-SHA256). Builds made from
then on carry the certificate and ask our server; builds made before keep
asking EAS until they are replaced.

## Where the server lives: inside the Go server

The update routes are a package of the existing server
(`server/internal/updates`), served by `api` at `/updates/manifest` and
`/updates/assets/{hash}`, with the publish and rollback commands in
`admin`. A separate service was the other choice. It lost because:

- The protocol is small: one manifest route, one asset route, and a
  publish step. A service of its own would need its own image, compose
  entry, health check, deploy role, backup and TLS route for two GET
  routes.
- Everything it needs is already there: `PUBLIC_URL` for the asset
  addresses, Postgres for storage, the Caddy site that passes every path
  to `api`, and the deploy that builds, checks and rolls back the image.
- `api` runs as replicas. Updates in Postgres are seen by every replica
  without a shared volume, and the nightly database backup keeps them.

## Storage: Postgres

Manifests, directives and files are rows (migration 0036). A publish is
one transaction, so a phone can never be handed a manifest whose files
are not stored yet. Files are kept once by their SHA-256, which is also
their address and the hash the manifest names, and are stored as they
are, gzip'd and Brotli'd at publish, so serving one is a single indexed
read with no compression work. An update is a few MB and each phone
fetches each file once, so the database is not the hot path.
`admin updates prune -keep N` keeps the store small.

## Signing at publish, not at serve time

The manifest and each directive are signed by the publish command, on
this server, with the private key in
`/path/to/secrets/movienight-updates-signing/` (kept by the nightly
secrets-save in ops-ansible's SOPS file). The signed bytes and their
`expo-signature` header are stored as they are and served unchanged. The
api process, its database and its backups never hold the key, so a
compromise of the running server cannot sign an update the phones would
take. Before storing anything, the command checks the key against the
app's certificate and verifies its own signature with the certificate
alone, as a phone will.

The cost: asset addresses are fixed in the signed manifest, so moving the
server to another domain means publishing again. That is rare and cheap.

## No defaults

A phone must send its channel (`expo-channel-name`, which our release
lane puts in the build); the server has no default channel. A publish must
name its channel, platform, stack and key. It refuses an app config that
does not point at this server, and a runtime no phone has asked about
unless `-unseen-ok` says the builds are not installed yet.

## The builds already installed

The builds made on EAS before 2026-12-01 ask EAS Update; their
`updates.url` is built in, so nothing on our server can reach them. From
2026-12-01 nothing is published there any more (the move off Expo's
services): those phones keep the JavaScript they have until they install a
build that asks this server. `mobile/RELEASING.md` lists which builds get
which updates.

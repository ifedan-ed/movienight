#!/usr/bin/env bash
# Publishes an over-the-air update to Movie Night's own update server
# (server/internal/updates, served at <PUBLIC_URL>/updates/manifest), for the
# builds whose app.json points updates.url there: every phone build made
# since 2026-12-01. RELEASING.md, "Which builds get which updates", says
# which builds those are.
#
#   scripts/publish-update.sh --stack /home/youruser/docker/movienight \
#     --key /path/to/secrets/movienight-updates-signing/private-key.pem \
#     --channel production --platform android --message "what changed" [--dry-run] [--unseen-ok]
#
#   scripts/publish-update.sh --rollback --stack DIR --key KEY \
#     --channel production --platform android --runtime RUNTIME --message "why"
#
# For each platform it:
#   1. refuses a checkout with uncommitted changes under mobile/ (the update
#      must be a commit you can name and check out again);
#   2. reads the full app config (`npx expo config --json`) for the code
#      signing key id, algorithm and certificate, and refuses one without
#      them: builds made from it would take any update unchecked;
#   3. computes the runtime (`expo-updates fingerprint:generate`), as EAS
#      Build and the fastlane phone lane compute theirs before prebuild and
#      hand to the build (EXPO_UPDATES_FINGERPRINT_OVERRIDE). The channel is
#      not part of it: both write the expo-channel-name header into the
#      native config after the runtime is fixed, so one runtime serves
#      every channel and the channel only picks the line;
#   4. exports the JavaScript (`npx expo export`) through loadwait, so it
#      starts only when the server has room (it is the one heavy step);
#   5. hands the export, the public app config, the key and the certificate,
#      read-only, to `admin updates publish` in a one-off container of the
#      running stack's image. That command checks the key against the
#      certificate, refuses a runtime no phone has asked about (unless
#      --unseen-ok), signs the manifest, verifies the signature with the
#      certificate alone, and stores the update in one transaction;
#   6. deletes the export.
#
# The private key never leaves this machine and is never stored by the
# server: the manifest is signed here, before it is stored.
set -euo pipefail
cd "$(dirname "$0")/.."

die() { echo "publish-update: $*" >&2; exit 2; }

stack="" key="" channel="" platform="" message="" runtime="" dry=0 unseen=0 rollback=0
while [ $# -gt 0 ]; do
  case "$1" in
    --stack) stack="${2:?}"; shift 2 ;;
    --key) key="${2:?}"; shift 2 ;;
    --channel) channel="${2:?}"; shift 2 ;;
    --platform) platform="${2:?}"; shift 2 ;;
    --message) message="${2:?}"; shift 2 ;;
    --runtime) runtime="${2:?}"; shift 2 ;;
    --dry-run) dry=1; shift ;;
    --unseen-ok) unseen=1; shift ;;
    --rollback) rollback=1; shift ;;
    *) die "unknown argument $1 (see the top of this file)" ;;
  esac
done
# Every value is explicit: no default stack, key, channel or platform, so a
# publish never lands somewhere nobody named.
[ -n "$stack" ] && [ -f "$stack/docker-compose.yml" ] && [ -f "$stack/.env" ] || die "--stack must be the running Movie Night's folder (with docker-compose.yml and .env)"
[ -n "$key" ] && [ -r "$key" ] || die "--key must be the private key file, readable here"
[ -n "$channel" ] || die "--channel is required (production, preview, ...)"
[ -n "$message" ] || die "--message is required"
case "$platform" in
  ios|android) platforms=("$platform") ;;
  all) platforms=(ios android) ;;
  *) die "--platform must be ios, android or all" ;;
esac

# The phone app's build ran with no EXPO_TV (which would make it the old
# Expo TV build, another runtime), whatever this shell has.
unset EXPO_TV

# The full config has the code signing settings; the public one leaves
# them out by design.
full="$(npx expo config --json 2>/dev/null)" || die "npx expo config failed (npm ci?)"
keyid="$(jq -r '.updates.codeSigningMetadata.keyid // empty' <<<"$full")"
alg="$(jq -r '.updates.codeSigningMetadata.alg // empty' <<<"$full")"
cert_rel="$(jq -r '.updates.codeSigningCertificate // empty' <<<"$full")"
[ -n "$keyid" ] && [ "$alg" = "rsa-v1_5-sha256" ] && [ -n "$cert_rel" ] ||
  die "app.json has no updates.codeSigningCertificate / codeSigningMetadata (keyid, alg rsa-v1_5-sha256): builds from it would not check signatures"
cert="$(cd "$(dirname "$cert_rel")" && pwd)/$(basename "$cert_rel")"
[ -r "$cert" ] || die "the certificate $cert_rel is missing"

# admin runs in a one-off container of the running stack (its image, its
# .env, its network to Postgres), as root so it can read the 0600 key, with
# only these files mounted, read-only.
admin() {
  docker compose --project-directory "$stack" -f "$stack/docker-compose.yml" run --rm --no-deps -T \
    --user 0:0 --entrypoint /usr/local/bin/admin "$@"
}

if [ "$rollback" = 1 ]; then
  [ -n "$runtime" ] || die "--rollback needs --runtime (admin updates list shows the runtimes)"
  for p in "${platforms[@]}"; do
    admin -v "$key:/run/mn/key.pem:ro" -v "$cert:/run/mn/cert.pem:ro" api \
      updates rollback -platform "$p" -channel "$channel" -runtime "$runtime" -keyid "$keyid" \
      -key /run/mn/key.pem -certificate /run/mn/cert.pem -message "$message"
  done
  exit 0
fi
[ -z "$runtime" ] || die "--runtime is only for --rollback; a publish computes it"

[ -z "$(git status --porcelain -- .)" ] || die "mobile/ has uncommitted changes: commit them first, so the update is a commit"

# A node_modules that is a symlink, or that holds a nested node_modules,
# here or in any folder above (Node and Metro look there too), puts two
# copies of React and the router into the bundle (seen 2026-10-08 in a
# sister app). Checked before the slow export, for mobile/ and each parent.
dir="$(pwd)"
while :; do
  nm="$dir/node_modules"
  if [ -L "$nm" ] || [ -e "$nm/node_modules" ] || [ -L "$nm/node_modules" ]; then
    die "$nm is a symlink or holds a nested node_modules: rm -rf it and run npm ci in mobile/"
  fi
  [ "$dir" = / ] && break
  dir="$(dirname "$dir")"
done
commit="$(git rev-parse HEAD)"

work="$(pwd)/dist/ota-$(date +%Y%m%d-%H%M%S)-$$"
trap 'rm -rf "$work"' EXIT

for p in "${platforms[@]}"; do
  echo "== $p, channel $channel"
  rt="$(npx expo-updates fingerprint:generate --platform "$p" 2>/dev/null | jq -r .hash)"
  [ -n "$rt" ] && [ "$rt" != null ] || die "could not compute the $p runtime"
  echo "runtime $rt"
  out="$work/$p"
  loadwait npx expo export --platform "$p" --output-dir "$out" >/dev/null
  npx expo config --type public --json >"$out/app-config.json" 2>/dev/null
  flags=(-dir /run/mn/export -config /run/mn/export/app-config.json -platform "$p" -channel "$channel"
    -runtime "$rt" -keyid "$keyid" -key /run/mn/key.pem -certificate /run/mn/cert.pem
    -message "$message" -commit "$commit")
  [ "$dry" = 1 ] && flags+=(-dry)
  [ "$unseen" = 1 ] && flags+=(-unseen-ok)
  admin -v "$out:/run/mn/export:ro" -v "$key:/run/mn/key.pem:ro" -v "$cert:/run/mn/cert.pem:ro" api \
    updates publish "${flags[@]}"
done

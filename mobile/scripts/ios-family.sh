#!/usr/bin/env bash
# A temporary household for the iPhone walkthrough's profiles flow
# (.maestro/ios/profiles.yaml) and the Apple TV walkthrough
# (scripts/tv-walk.sh): the account "ios-walk-family", or FAMILY_USER (never
# a real person's), with two profiles besides its own, "Grown-up" (PIN 1234) and
# "Kid" (a kid's profile whose requests wait for a grown-up). Prints a device
# token for the account, to keep in a private file; --end deletes the
# account, its profiles and everything of theirs (every per-person table
# cascades from users). Run from anywhere on the server; from a worktree,
# point COMPOSE_DIR at the live checkout.
#   T=$(mktemp); mobile/scripts/ios-family.sh > "$T"
#   mobile/scripts/ios-family.sh --end; rm "$T"
set -euo pipefail
cd "$(dirname "$0")/../.."
SERVER="${SERVER:-https://movienight.example.com}"
FAMILY="${FAMILY_USER:-ios-walk-family}"
# The name goes into SQL below: nothing but a plain name gets there.
case "$FAMILY" in *[!a-z0-9-]*|"") echo "FAMILY_USER: lower-case letters, digits and dashes only" >&2; exit 2 ;; esac
# The install's compose folder (COMPOSE_DIR; this checkout by default).
psql() { docker compose --project-directory "${COMPOSE_DIR:-.}" exec -T postgres psql -U movienight -d movienight -v ON_ERROR_STOP=1 -qAt "$@"; }
if [ "${1:-}" = "--end" ]; then
  psql -c "DELETE FROM users WHERE account_id = (SELECT id FROM users WHERE username = '$FAMILY')" >/dev/null
  psql -c "DELETE FROM users WHERE username = '$FAMILY'" >/dev/null
  exit 0
fi
token="mn_app_$(head -c 32 /dev/urandom | base64 -w0 | tr '+/' '-_' | tr -d '=')"
hash=$(printf '%s' "$token" | sha256sum | cut -d' ' -f1)
psql >/dev/null <<SQL
INSERT INTO users (username, display_name, is_admin, created_at)
  VALUES ('$FAMILY', 'Walk family', false, now()) ON CONFLICT (username) DO NOTHING;
INSERT INTO app_tokens (user_id, name, token_hash, created_at, scope)
  SELECT id, 'iPhone walkthrough', '$hash', now(), 'app' FROM users WHERE username = '$FAMILY';
SQL
api() { curl -sS -f -X "$1" "$SERVER$2" -H "Authorization: Bearer $token" -H "X-Requested-With: movienight" -H "Content-Type: application/json" ${3:+-d "$3"}; }
if [ "$(api GET /api/v1/profiles | python3 -c 'import json,sys; print(len(json.load(sys.stdin)["items"]))')" -lt 3 ]; then
  grown=$(api POST /api/v1/profiles '{"name":"Grown-up","avatar":"bear","colour":"blue"}' | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("id") or d["profile"]["id"])')
  api PUT "/api/v1/profiles/$grown/pin" '{"pin":"1234"}' >/dev/null
  api POST /api/v1/profiles '{"name":"Kid","avatar":"rocket","colour":"green","kid":true,"max_age":10,"requests":"approval"}' >/dev/null
fi
echo "$token"

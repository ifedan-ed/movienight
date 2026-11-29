#!/usr/bin/env bash
# A device token for a test user, written straight into the install's
# database in the same form a real phone sign-in makes: "mn_app_" plus 32
# random bytes (URL-safe base64, unpadded), stored only as its sha256 in
# app_tokens. Nothing secret is printed except the token itself, to stdout,
# for the caller to keep in a private file. Run from anywhere on the server;
# it uses the compose project's Postgres container (COMPOSE_DIR, this
# checkout by default: from a worktree, point it at the live checkout).
#
# The user is the App Store screenshot user ("store-screenshots"; never a
# real person's account) unless TEST_USER names another. A TEST_USER is a
# temporary user of the caller's own: --end deletes it and everything of
# its (every per-person table cascades from users), so two test runs never
# end each other's sessions. --end on the screenshot user signs all of its
# devices out: only for a session nobody else is using.
#   TOKEN=$(scripts/test-session.sh)
#   scripts/test-session.sh --end                         # the screenshot user's devices out
#   TOKEN=$(TEST_USER=ios-walk-me scripts/test-session.sh)
#   TEST_USER=ios-walk-me scripts/test-session.sh --end   # that user deleted
set -euo pipefail
cd "$(dirname "$0")/../.."
USERNAME="${TEST_USER:-store-screenshots}"
# The name goes into SQL below: nothing but a plain name gets there.
case "$USERNAME" in *[!a-z0-9-]*) echo "TEST_USER: lower-case letters, digits and dashes only" >&2; exit 2 ;; esac
psql() { docker compose --project-directory "${COMPOSE_DIR:-.}" exec -T postgres psql -U movienight -d movienight -v ON_ERROR_STOP=1 -qAt "$@"; }
if [ "${1:-}" = "--end" ]; then
  if [ "$USERNAME" = "store-screenshots" ]; then
    psql -c "DELETE FROM app_tokens WHERE user_id = (SELECT id FROM users WHERE username = 'store-screenshots')" >/dev/null
  else
    psql -c "DELETE FROM users WHERE username = '$USERNAME'" >/dev/null
  fi
  exit 0
fi
# The screenshot user is "Sam Rivera" on screen; a temporary user, its name.
display="Sam Rivera" device="App Store screenshots"
if [ "$USERNAME" != "store-screenshots" ]; then display="$USERNAME" device="Test session"; fi
token="mn_app_$(head -c 32 /dev/urandom | base64 -w0 | tr '+/' '-_' | tr -d '=')"
hash=$(printf '%s' "$token" | sha256sum | cut -d' ' -f1)
psql >/dev/null <<SQL
INSERT INTO users (username, display_name, is_admin, created_at)
  VALUES ('$USERNAME', '$display', false, now())
  ON CONFLICT (username) DO NOTHING;
INSERT INTO app_tokens (user_id, name, token_hash, created_at, scope)
  SELECT id, '$device', '$hash', now(), 'app' FROM users WHERE username = '$USERNAME';
SQL
echo "$token"

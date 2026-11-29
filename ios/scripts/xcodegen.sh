#!/usr/bin/env bash
# Makes ios/MovieNight.xcodeproj from ios/project.yml with a pinned XcodeGen
# release (its macOS binary, checked against the SHA-256 below), so every
# build makes the same project. Used by the EAS builds and on a Mac:
#   ios/scripts/xcodegen.sh
set -euo pipefail
VERSION=2.45.4
SHA256=090ec29491aad50aec10631bf6e62253fed733c50f3aab0f5ffc86bc170bdbef
here="$(cd "$(dirname "$0")/.." && pwd)"
tool="${TMPDIR:-/tmp}/xcodegen-$VERSION"
if [ ! -x "$tool/xcodegen/bin/xcodegen" ]; then
  mkdir -p "$tool"
  curl -fsSL -o "$tool/xcodegen.zip" "https://github.com/yonaskolb/XcodeGen/releases/download/$VERSION/xcodegen.zip"
  echo "$SHA256  $tool/xcodegen.zip" | shasum -a 256 -c -
  unzip -q -o "$tool/xcodegen.zip" -d "$tool"
fi
cd "$here"
"$tool/xcodegen/bin/xcodegen" generate --spec project.yml

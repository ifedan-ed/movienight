#!/bin/bash
# tv-android/scripts/walk.sh APK OUT FLOW...
#
# The Android TV walkthrough's steps on the emulator, for the workflow
# .github/workflows/android-tv-walk.yml (the emulator action runs each line
# of its script on its own, so the steps live here): installs the test APK
# and runs each named flow of mobile/.maestro/tv in turn. Every flow runs,
# even after one failed. OUT gets:
#
#   result.txt     one line per flow, "<flow> exit=<code>"
#   <flow>.log     Maestro's output
#   maestro/<flow> Maestro's own results (report.xml, the screen at each
#                  failed step, the screen hierarchy)
#   shots/         every takeScreenshot picture, by its name
#   logcat.txt     the emulator's log (the player's mn-sync and mn-play
#                  lines, the search's mn-search lines)
#
# MAESTRO_E2E_ACCESS (a test account's device token) and MAESTRO_SERVER
# (the server's address, URL-encoded) are handed to the flows.
#
# An emulator that has just booted can still drop off adb for a moment, so
# this waits until Android says it has booted, and runs a flow a second
# time only when the first try lost the device, never when the app failed.
set -uo pipefail
apk="${1:?the APK}" out="${2:?the output folder}"
shift 2
[ "$#" -gt 0 ] || { echo "name at least one flow" >&2; exit 2; }
: "${MAESTRO_E2E_ACCESS:?MAESTRO_E2E_ACCESS must be set}" "${MAESTRO_SERVER:?MAESTRO_SERVER must be set}"
flows="$(cd "$(dirname "$0")/../../mobile/.maestro/tv" && pwd)"
mkdir -p "$out/shots" "$out/maestro"
out="$(cd "$out" && pwd)"

booted() {
  adb wait-for-device
  for _ in $(seq 1 90); do
    [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && return 0
    sleep 2
  done
  echo "the emulator did not finish booting" >&2; return 1
}

booted || { echo "boot exit=1" > "$out/result.txt"; exit 0; }
adb install -r "$apk" || { booted && adb install -r "$apk"; } || { echo "install exit=1" > "$out/result.txt"; exit 0; }
adb logcat -c || true
: > "$out/result.txt"

for flow in "$@"; do
  case "$flow" in *[!a-z0-9-]*) echo "$flow: flow names are lower-case letters, digits and dashes" >&2; echo "$flow exit=2" >> "$out/result.txt"; continue ;; esac
  [ -f "$flows/$flow.yaml" ] || { echo "$flow exit=2 (no such flow)" >> "$out/result.txt"; continue; }
  code=1
  for try in 1 2; do
    dir="$out/maestro/$flow"
    rm -rf "$dir"; mkdir -p "$dir"
    # takeScreenshot writes into the folder Maestro runs from: the flow's
    # own folder for each run, so the pictures are found and moved below.
    (cd "$dir" && maestro test -e MAESTRO_E2E_ACCESS="$MAESTRO_E2E_ACCESS" -e MAESTRO_SERVER="$MAESTRO_SERVER" \
      "$flows/$flow.yaml" --test-output-dir "$dir" --format junit --output "$dir/report.xml") > "$out/$flow.log" 2>&1
    code=$?
    [ "$code" = 0 ] && break
    grep -qs "device offline\|device not found\|closed" "$out/$flow.log" || break
    echo "$flow: try $try lost the device; once more" >&2
    booted || break
  done
  echo "$flow exit=$code" >> "$out/result.txt"
  # Maestro keeps each takeScreenshot picture under its results
  # (<run>/<flow>/takeScreenshot/<name>.png); its own step pictures (the
  # screen at a failed step) stay there too.
  find "$out/maestro/$flow" -path '*/takeScreenshot/*' -name '*.png' -exec cp -f {} "$out/shots/" \; 2>/dev/null || true
done

adb logcat -d -v time > "$out/logcat.txt" 2>/dev/null || true
cat "$out/result.txt"
exit 0

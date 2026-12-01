#!/bin/bash
# mobile/release/smoke.sh APK FLOW OUT
#
# The release workflow's smoke test on a GitHub emulator
# (.github/workflows/release.yml): installs the signed APK and runs one
# Maestro flow, its report in OUT/maestro/report.xml. The emulator action
# runs each line of its script on its own, so the steps live here.
#
# An emulator that has just booted can still drop off adb for a moment (a
# TV image did, "device offline", right after the install on 2026-12-01),
# so this waits until Android says it has finished booting, and runs the
# flow a second time only when the first try failed on the device rather
# than on the app: a flow that fails twice fails the job.
set -uo pipefail
apk="${1:?the APK}" flow="${2:?the Maestro flow}" out="${3:?the output folder}"
: "${MN_APP_ID:?MN_APP_ID must be set}"

booted() {
  adb wait-for-device
  for _ in $(seq 1 90); do
    [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && return 0
    sleep 2
  done
  echo "the emulator did not finish booting" >&2; return 1
}

booted || exit 1
adb install -r "$apk" || { booted && adb install -r "$apk"; } || exit 1
for try in 1 2; do
  rm -rf "$out/maestro"
  maestro test -e MN_APP_ID="$MN_APP_ID" "$flow" --test-output-dir "$out/maestro" \
    --format junit --output "$out/maestro/report.xml" && exit 0
  # Only a lost device earns a second try; the app's own failure stands.
  grep -rqs "device offline\|device not found\|closed" "$out/maestro" || exit 1
  echo "try $try lost the device; once more" >&2
  booted || exit 1
done
exit 1

#!/usr/bin/env bash
# Prints the id of an Apple TV simulator to test on: the newest tvOS
# runtime's "Apple TV" (1920 x 1080, so the walkthrough's screenshots are a
# TV's size), else its "Apple TV 4K" of any generation, else a new "Apple TV"
# made on that runtime. Xcode images differ in which devices they come with,
# so the tests never name one.
set -euo pipefail
xcrun simctl list -j | python3 -c '
import json, subprocess, sys
d = json.load(sys.stdin)
runtimes = [r for r in d["runtimes"] if r.get("platform") == "tvOS" and r.get("isAvailable")]
if not runtimes:
    sys.exit("no tvOS simulator runtime")
runtime = max(runtimes, key=lambda r: [int(x) for x in r["version"].split(".")])
tvs = [x for x in d["devices"].get(runtime["identifier"], []) if x.get("isAvailable")]
pick = next((x for x in tvs if x["name"] == "Apple TV"), None) or next((x for x in tvs if x["name"].startswith("Apple TV 4K")), None)
if pick:
    print(pick["udid"])
else:
    types = [t["identifier"] for t in d["devicetypes"] if t["name"] == "Apple TV"]
    if not types:
        sys.exit("no Apple TV device type")
    out = subprocess.run(["xcrun", "simctl", "create", "Apple TV", types[0], runtime["identifier"]], check=True, capture_output=True, text=True)
    print(out.stdout.strip())
'

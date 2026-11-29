#!/usr/bin/env bash
# Prints the id of an iPhone simulator to test on: the newest iOS runtime's
# "iPhone 16" if there is one, else its first iPhone. Xcode images differ in
# which devices they come with, so the tests never name one.
set -euo pipefail
xcrun simctl list devices available -j | python3 -c '
import json, sys
d = json.load(sys.stdin)["devices"]
runtimes = sorted((r for r in d if "iOS" in r), key=lambda r: [int(x) for x in r.split("iOS-")[-1].split("-") if x.isdigit()])
for r in reversed(runtimes):
    phones = [x for x in d[r] if x["name"].startswith("iPhone")]
    if not phones:
        continue
    pick = next((x for x in phones if x["name"] == "iPhone 16"), phones[0])
    print(pick["udid"])
    break
else:
    sys.exit("no iPhone simulator")
'

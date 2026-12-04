"""Names the walkthrough's screenshots after their steps.

    python3 ios/scripts/walk-shots.py RAW OUT

RAW is what `xcrun xcresulttool export attachments` wrote from the
walkthrough's result bundle: the files under made-up names and a
manifest.json saying which test and step each came from. OUT gets each
screenshot as <step>.png ("tv-14-title.png", the name the test gave it),
or, for a picture Xcode took itself at a failure, <test>-failure-N.png.
"""
from __future__ import annotations

import json
import re
import shutil
import sys
from pathlib import Path


def main(raw: Path, out: Path) -> None:
    out.mkdir(parents=True, exist_ok=True)
    manifest = json.loads((raw / "manifest.json").read_text())
    failures = 0
    for test in manifest:
        name = str(test.get("testIdentifier", "test")).split("/")[-1].strip("()")
        for a in test.get("attachments", []):
            src = raw / a["exportedFileName"]
            if not src.exists():
                continue
            human = a.get("suggestedHumanReadableName") or src.name
            # Xcode adds "_<n>_<UUID>" before the extension.
            step = re.sub(r"_\d+_[0-9A-Fa-f-]{36}(?=\.\w+$)", "", human)
            # A tree dump named by the test keeps its name (".txt").
            if step.startswith("tv-") and "." not in step:
                step += src.suffix or ".txt"
            if not step.startswith("tv-"):
                failures += 1
                step = f"{name}-failure-{failures}{src.suffix}"
            shutil.copy(src, out / step)


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))

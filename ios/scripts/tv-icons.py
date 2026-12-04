"""Draws the Apple TV app's icons and top shelf images.

    python3 -I ios/scripts/tv-icons.py [FONT.ttf]

A TV app's icon is layered: tvOS moves the layers against each other as
the focus tilts it (the parallax of the TV's home screen), so the iPhone
icon's flat picture can't be used as it is. The same ticket is drawn here
in two layers, the dark background and the gold ticket, from the iPhone
icon's own shapes (ios/MovieNight/Assets.xcassets/AppIcon, 1024 x 1024:
the ticket from (188, 320) to (836, 704), notches of radius 68 at the
middle of each side, the play triangle and the tear line). The top shelf
images (shown above the app's row on the home screen) put the ticket
beside the app's name, Reelwise, in a heavy sans (Noto Sans Black here; any
heavy font works, given as the argument).

Writes into ios/MovieNightTV/Assets.xcassets/App Icon & Top Shelf
Image.brandassets/, whose Contents.json files are kept in git beside the
pictures. Needs Pillow. Run again after the iPhone icon changes.
"""
from __future__ import annotations

import sys
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parents[1]
BRAND = ROOT / "MovieNightTV/Assets.xcassets/App Icon & Top Shelf Image.brandassets"
FONT = sys.argv[1] if len(sys.argv) > 1 else "/usr/share/fonts/truetype/noto/NotoSans-Black.ttf"
# Drawn this many times larger, then scaled down: smooth edges without
# Pillow's own antialiasing (it has none for polygons).
SS = 4

# The iPhone icon's colours: the background's radial gradient (lighter at
# the top left), the ticket's gold gradient, the triangle and the tear line.
BG_LIGHT = (42, 46, 60)
BG_DARK = (14, 15, 20)
GOLD_LIGHT = (254, 216, 138)
GOLD_DARK = (239, 159, 30)
INK = (23, 19, 13)
TEAR = (128, 90, 34)


def gradient_bg(w: int, h: int) -> Image.Image:
    """The background: a radial glow at a quarter from the top left, dark at the far corner."""
    img = Image.new("RGB", (w, h))
    px = img.load()
    cx, cy = w * 0.28, h * 0.2
    far = ((w - cx) ** 2 + (h - cy) ** 2) ** 0.5
    for y in range(h):
        for x in range(w):
            t = min(1.0, ((x - cx) ** 2 + (y - cy) ** 2) ** 0.5 / far)
            px[x, y] = tuple(round(a + (b - a) * t) for a, b in zip(BG_LIGHT, BG_DARK))
    return img


def ticket(height: int) -> Image.Image:
    """The gold ticket on transparency, `height` pixels tall (its width follows, 648:384)."""
    k = height / 384 * SS
    w, h = round(648 * k), round(384 * k)
    # The gold gradient, top left to bottom right.
    gold = Image.new("RGB", (w, h))
    gp = gold.load()
    for y in range(h):
        for x in range(w):
            t = (x / w + y / h) / 2
            gp[x, y] = tuple(round(a + (b - a) * t) for a, b in zip(GOLD_LIGHT, GOLD_DARK))
    mask = Image.new("L", (w, h), 0)
    m = ImageDraw.Draw(mask)
    m.rounded_rectangle((0, 0, w - 1, h - 1), radius=round(44 * k), fill=255)
    r = 68 * k
    for cx in (0, w):
        m.ellipse((cx - r, h / 2 - r, cx + r, h / 2 + r), fill=0)
    out = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    out.paste(gold, (0, 0), mask)
    d = ImageDraw.Draw(out)
    # The play triangle: (380,416) (540,512) (380,608) in the icon, less the ticket's corner (188,320).
    d.polygon([(192 * k, 96 * k), (352 * k, 192 * k), (192 * k, 288 * k)], fill=INK)
    # The tear line: dashes 12 wide, 28 long, every 52, at x 470..482.
    y = 32
    while y < 352:
        d.rectangle((470 * k, y * k, 482 * k, min(y + 28, 352) * k), fill=TEAR)
        y += 52
    return out.resize((round(w / SS), round(h / SS)), Image.LANCZOS)


def save(img: Image.Image, path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    img.save(path, optimize=True)
    print(path.relative_to(ROOT), img.size)


def icon(stack: str, w: int, h: int, scale: int) -> None:
    """One layered icon: the background, and the ticket centred on transparency."""
    W, H = w * scale, h * scale
    name = f"{stack}-{scale}x.png" if stack == "small" else f"{stack}.png"
    folder = BRAND / ("App Icon.imagestack" if stack == "small" else "App Icon - App Store.imagestack")
    save(gradient_bg(W, H), folder / "Back.imagestacklayer/Content.imageset" / name)
    front = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    t = ticket(round(H * 0.46))
    front.alpha_composite(t, ((W - t.width) // 2, (H - t.height) // 2))
    save(front, folder / "Front.imagestacklayer/Content.imageset" / name)


def shelf(folder: str, w: int, h: int, scale: int) -> None:
    """A top shelf image: the ticket and the name, centred, on the background."""
    W, H = w * scale, h * scale
    img = gradient_bg(W, H).convert("RGBA")
    t = ticket(round(H * 0.34))
    font = ImageFont.truetype(FONT, round(H * 0.2))
    text = "Reelwise"
    box = ImageDraw.Draw(img).textbbox((0, 0), text, font=font)
    tw, th = box[2] - box[0], box[3] - box[1]
    gap = round(H * 0.08)
    x = (W - (t.width + gap + tw)) // 2
    img.alpha_composite(t, (x, (H - t.height) // 2))
    ImageDraw.Draw(img).text((x + t.width + gap - box[0], (H - th) // 2 - box[1]), text, font=font, fill=(245, 245, 247))
    save(img.convert("RGB"), BRAND / folder / f"shelf-{scale}x.png")


if __name__ == "__main__":
    for s in (1, 2):
        icon("small", 400, 240, s)
    icon("store", 1280, 768, 1)
    for s in (1, 2):
        shelf("Top Shelf Image.imageset", 1920, 720, s)
        shelf("Top Shelf Image Wide.imageset", 2320, 720, s)

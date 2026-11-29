"""Original poster and backdrop art for the made-up catalog.

Each picture is an SVG scene drawn from simple shapes (sky, sun, ridges, sea,
skyline...), chosen by the title's `motif` and coloured by its `palette`
[sky top, sky bottom, accent, dark, light], with the title set in an
open-licence Google font. Headless Chrome renders it to PNG; Pillow saves a
JPEG. Nothing is traced or taken from any real poster.
"""
import html
import math
import random
import subprocess
import tempfile
from pathlib import Path

from PIL import Image

CHROME = "google-chrome"
FONTS = "family=" + "&family=".join(
    f.replace(" ", "+") for f in [
        "Playfair Display:wght@700", "Space Grotesk:wght@700", "Abril Fatface", "Oswald:wght@600",
        "Cinzel:wght@700", "Righteous", "Bebas Neue", "DM Serif Display", "Fredoka:wght@600",
        "Archivo Black", "Rye", "Inter:wght@500;700"])


def _mix(a, b, t):
    a, b = a.lstrip("#"), b.lstrip("#")
    ca = [int(a[i:i + 2], 16) for i in (0, 2, 4)]
    cb = [int(b[i:i + 2], 16) for i in (0, 2, 4)]
    return "#" + "".join(f"{round(x + (y - x) * t):02x}" for x, y in zip(ca, cb))


def _ridge(rng, w, y, rough, color, steps=9):
    pts = [(0, y)]
    for i in range(1, steps + 1):
        pts.append((w * i / steps, y + rng.uniform(-rough, rough)))
    d = "M " + " L ".join(f"{x:.0f},{yy:.0f}" for x, yy in pts) + f" L {w},{99999} L 0,{99999} Z"
    return f'<path d="{d}" fill="{color}"/>'


def _stars(rng, w, h, n, color="#ffffff"):
    return "".join(
        f'<circle cx="{rng.uniform(0, w):.0f}" cy="{rng.uniform(0, h):.0f}" r="{rng.choice([0.8, 1.2, 1.6, 2.2]) * w / 600:.1f}" fill="{color}" opacity="{rng.uniform(.35, .95):.2f}"/>'
        for _ in range(n))


def _sun(cx, cy, r, color, glow=True):
    g = f'<circle cx="{cx}" cy="{cy}" r="{r * 2.2}" fill="{color}" opacity=".18" filter="url(#blur)"/>' if glow else ""
    return g + f'<circle cx="{cx}" cy="{cy}" r="{r}" fill="{color}"/>'


def scene(motif, p, w, h, rng):
    """The SVG body for one scene, `w`×`h`, palette `p`."""
    top, bottom, acc, dark, light = p
    s = [f'<rect width="{w}" height="{h}" fill="url(#sky)"/>']
    u = min(w, h * 2 / 3) / 600  # scale unit: 1 on a 600x900 poster and a 1600x900 backdrop
    hz = h * rng.uniform(.55, .66)  # horizon
    if motif in ("ocean", "lighthouse"):
        s.append(_stars(rng, w, hz * .6, 40, light))
        s.append(_sun(w * rng.uniform(.3, .7), hz - 70 * u, 46 * u, acc))
        for i in range(7):
            y = hz + i * (h - hz) / 7
            amp, col = 6 * u + i * 2 * u, _mix(bottom, dark, .25 + i * .1)
            d = f"M0,{y:.0f} " + " ".join(f"Q{x + 25 * u:.0f},{y - amp:.0f} {x + 50 * u:.0f},{y:.0f} T{x + 100 * u:.0f},{y:.0f}" for x in [k * 100 * u for k in range(int(w / (100 * u)) + 2)])
            s.append(f'<path d="{d} L{w},{h} L0,{h} Z" fill="{col}"/>')
        s.append(f'<rect x="{w * .45:.0f}" y="{hz:.0f}" width="{w * .1:.0f}" height="{h - hz:.0f}" fill="{acc}" opacity=".18" filter="url(#blur)"/>')
        if motif == "lighthouse":
            lx = w * .72
            s.append(f'<path d="M{lx - 110 * u},{hz + 10 * u} Q{lx},{hz - 60 * u} {lx + 140 * u},{hz + 10 * u} Z" fill="{dark}"/>')
            s.append(f'<polygon points="{lx - 16 * u},{hz - 30 * u} {lx + 16 * u},{hz - 30 * u} {lx + 10 * u},{hz - 190 * u} {lx - 10 * u},{hz - 190 * u}" fill="{light}"/>')
            for k in range(3):
                yy = hz - 60 * u - k * 45 * u
                s.append(f'<rect x="{lx - 15 * u:.0f}" y="{yy:.0f}" width="{30 * u:.0f}" height="{14 * u:.0f}" fill="{acc}" opacity=".8"/>')
            s.append(f'<rect x="{lx - 14 * u}" y="{hz - 215 * u}" width="{28 * u}" height="{25 * u}" fill="{acc}"/>')
            s.append(f'<polygon points="{lx},{hz - 205 * u} {0},{hz - 280 * u} {0},{hz - 150 * u}" fill="{acc}" opacity=".22"/>')
    elif motif in ("mountains", "ice"):
        s.append(_sun(w * rng.uniform(.25, .75), hz - 140 * u, 60 * u, acc if motif == "mountains" else light))
        for i in range(5):
            col = _mix(_mix(bottom, top, .3), dark, (i + 1) / 5)
            s.append(_ridge(rng, w, hz - 120 * u + i * 70 * u, 90 * u - i * 10 * u, col, steps=6 + i))
        if motif == "ice":
            s.append(_stars(rng, w, h, 120, "#ffffff"))
    elif motif in ("planet", "space"):
        s.append(_stars(rng, w, h, 260, light))
        cx, cy, r = w * rng.uniform(.35, .65), h * rng.uniform(.3, .45), 150 * u
        s.append(f'<circle cx="{cx}" cy="{cy}" r="{r * 1.6}" fill="{acc}" opacity=".12" filter="url(#blur)"/>')
        s.append(f'<circle cx="{cx}" cy="{cy}" r="{r}" fill="url(#planet)"/>')
        if motif == "planet":
            s.append(f'<ellipse cx="{cx}" cy="{cy}" rx="{r * 1.75}" ry="{r * .32}" fill="none" stroke="{light}" stroke-width="{6 * u}" opacity=".55" transform="rotate(-14 {cx} {cy})"/>')
            s.append(f'<circle cx="{cx + r * 1.7}" cy="{cy + r * 1.2}" r="{r * .16}" fill="{_mix(acc, light, .4)}"/>')
        else:
            # a small astronaut-ish figure drifting with its tether
            ax, ay = w * .3, h * .62
            s.append(f'<path d="M{cx},{cy + r} C{cx},{ay} {ax + 80 * u},{ay + 60 * u} {ax},{ay}" stroke="{light}" stroke-width="{2.5 * u}" fill="none" opacity=".7"/>')
            s.append(f'<g transform="translate({ax},{ay}) rotate(-20)"><rect x="{-22 * u}" y="{-10 * u}" width="{44 * u}" height="{56 * u}" rx="{14 * u}" fill="{light}"/><circle cx="0" cy="{-26 * u}" r="{22 * u}" fill="{light}"/><circle cx="{4 * u}" cy="{-26 * u}" r="{13 * u}" fill="{dark}"/><rect x="{-34 * u}" y="{-4 * u}" width="{14 * u}" height="{36 * u}" rx="{7 * u}" fill="{light}"/><rect x="{20 * u}" y="{-4 * u}" width="{14 * u}" height="{36 * u}" rx="{7 * u}" fill="{light}"/></g>')
    elif motif in ("city", "tram"):
        s.append(_stars(rng, w, hz * .5, 30, light))
        s.append(_sun(w * .7, hz - 200 * u, 34 * u, light, glow=False))
        x = 0
        while x < w:
            bw, bh = rng.uniform(40, 90) * u, rng.uniform(120, 360) * u
            col = _mix(dark, bottom, rng.uniform(0, .25))
            s.append(f'<rect x="{x:.0f}" y="{hz - bh + 80 * u:.0f}" width="{bw:.0f}" height="{h:.0f}" fill="{col}"/>')
            for wy in range(int(hz - bh + 95 * u), int(h), int(22 * u)):
                for wx in range(int(x + 8 * u), int(x + bw - 10 * u), int(16 * u)):
                    if rng.random() < .33:
                        s.append(f'<rect x="{wx}" y="{wy}" width="{7 * u:.0f}" height="{10 * u:.0f}" fill="{acc}" opacity="{rng.uniform(.5, 1):.2f}"/>')
            x += bw + rng.uniform(2, 10) * u
        if motif == "tram":
            ty = h * .74
            s.append(f'<rect x="0" y="{ty + 70 * u}" width="{w}" height="{h}" fill="{dark}"/>')
            s.append(f'<line x1="0" y1="{ty - 40 * u}" x2="{w}" y2="{ty - 52 * u}" stroke="{light}" stroke-width="{2 * u}" opacity=".5"/>')
            s.append(f'<rect x="{w * .12}" y="{ty}" width="{w * .76}" height="{70 * u}" rx="{14 * u}" fill="{_mix(acc, dark, .35)}"/>')
            for k in range(7):
                s.append(f'<rect x="{w * .15 + k * w * .1:.0f}" y="{ty + 12 * u}" width="{w * .07:.0f}" height="{26 * u}" rx="{4 * u}" fill="{acc}"/>')
            s.append(f'<line x1="{w * .5}" y1="{ty}" x2="{w * .55}" y2="{ty - 46 * u}" stroke="{light}" stroke-width="{3 * u}"/>')
        else:
            s.append(f'<rect x="0" y="{hz + 80 * u}" width="{w}" height="{h}" fill="{dark}"/>')
    elif motif == "forest":
        s.append(_sun(w * .5, hz - 330 * u, 56 * u, light))
        for row in range(5):
            col = _mix(_mix(top, bottom, .6), dark, (row + 1) / 5)
            base = hz - 80 * u + row * 70 * u
            x = -20 * u
            while x < w + 20 * u:
                th = rng.uniform(140, 260) * u * (1 - row * .08)
                tw = th * .38
                s.append(f'<polygon points="{x:.0f},{base:.0f} {x + tw / 2:.0f},{base - th:.0f} {x + tw:.0f},{base:.0f}" fill="{col}"/>')
                x += tw * rng.uniform(.45, .8)
            s.append(f'<rect x="0" y="{base - 1:.0f}" width="{w}" height="{h}" fill="{col}"/>')
            s.append(f'<rect x="0" y="{base - 40 * u:.0f}" width="{w}" height="{50 * u:.0f}" fill="{light}" opacity=".08" filter="url(#blur)"/>')
    elif motif == "fox":
        s.append(_stars(rng, w, hz, 50, light))
        s.append(_sun(w * .75, h * .2, 46 * u, light))
        for i in range(3):
            s.append(_ridge(rng, w, hz + i * 60 * u, 40 * u, _mix(bottom, dark, .3 + i * .25), 5))
        for _ in range(26):
            s.append(f'<circle cx="{rng.uniform(0, w):.0f}" cy="{rng.uniform(hz * .6, h):.0f}" r="{3 * u:.1f}" fill="{acc}" opacity=".9"/><circle cx="{rng.uniform(0, w):.0f}" cy="{rng.uniform(hz * .6, h):.0f}" r="{10 * u:.1f}" fill="{_mix(acc, light, .5)}" opacity=".25" filter="url(#blur)"/>')
        fx, fy, k = w * .5, h * .68, 1.25 * u
        s.append(f'<g transform="translate({fx},{fy}) scale({k})">'
                 f'<path d="M-70,40 Q-120,-10 -150,40 Q-110,30 -70,60 Z" fill="{acc}"/><path d="M-150,40 Q-130,22 -118,40 Z" fill="{light}"/>'
                 f'<ellipse cx="0" cy="40" rx="75" ry="60" fill="{acc}"/>'
                 f'<polygon points="-62,-40 -42,-110 -12,-58" fill="{acc}"/><polygon points="62,-40 42,-110 12,-58" fill="{acc}"/>'
                 f'<polygon points="-50,-52 -42,-90 -24,-60" fill="{dark}"/><polygon points="50,-52 42,-90 24,-60" fill="{dark}"/>'
                 f'<path d="M-70,-40 Q0,-80 70,-40 L0,40 Z" fill="{acc}"/><path d="M-70,-40 L0,40 L-20,0 Z" fill="{light}"/><path d="M70,-40 L0,40 L20,0 Z" fill="{light}"/>'
                 f'<circle cx="-24" cy="-22" r="7" fill="{dark}"/><circle cx="24" cy="-22" r="7" fill="{dark}"/><circle cx="0" cy="34" r="8" fill="{dark}"/></g>')
    elif motif in ("desert", "road"):
        s.append(_sun(w * .5, hz - 70 * u, 90 * u, acc))
        for i in range(4):
            y = hz + i * 50 * u
            s.append(f'<path d="M0,{y + 30 * u:.0f} Q{w * rng.uniform(.2, .45):.0f},{y - 40 * u:.0f} {w * .6:.0f},{y + 10 * u:.0f} T{w},{y - 10 * u:.0f} L{w},{h} L0,{h} Z" fill="{_mix(_mix(bottom, acc, .4), dark, .25 + i * .2)}"/>')
        if motif == "road":
            s.append(f'<polygon points="{w * .48},{hz + 30 * u} {w * .52},{hz + 30 * u} {w * 1.1},{h} {-w * .1},{h}" fill="{_mix(dark, top, .15)}"/>')
            for k in range(8):
                t0, t1 = (k / 8) ** 1.6, ((k + .45) / 8) ** 1.6
                y0, y1 = hz + 30 * u + (h - hz) * t0, hz + 30 * u + (h - hz) * t1
                s.append(f'<polygon points="{w * .5 - 1 - 9 * u * t0},{y0} {w * .5 + 1 + 9 * u * t0},{y0} {w * .5 + 1 + 9 * u * t1},{y1} {w * .5 - 1 - 9 * u * t1},{y1}" fill="{light}"/>')
        else:
            for cx in (w * .18, w * .82):
                s.append(f'<g fill="{dark}"><rect x="{cx - 10 * u}" y="{hz - 60 * u}" width="{20 * u}" height="{140 * u}" rx="{10 * u}"/><rect x="{cx - 44 * u}" y="{hz - 30 * u}" width="{16 * u}" height="{50 * u}" rx="{8 * u}"/><rect x="{cx - 44 * u}" y="{hz + 8 * u}" width="{40 * u}" height="{14 * u}" rx="{7 * u}"/><rect x="{cx + 28 * u}" y="{hz - 44 * u}" width="{16 * u}" height="{44 * u}" rx="{8 * u}"/><rect x="{cx + 4 * u}" y="{hz - 10 * u}" width="{40 * u}" height="{14 * u}" rx="{7 * u}"/></g>')
    elif motif == "rain":
        for _ in range(40):
            r = rng.uniform(14, 60) * u
            s.append(f'<circle cx="{rng.uniform(0, w):.0f}" cy="{rng.uniform(h * .2, h):.0f}" r="{r:.0f}" fill="{rng.choice([acc, light, _mix(acc, light, .5)])}" opacity="{rng.uniform(.08, .3):.2f}" filter="url(#blur)"/>')
        for _ in range(160):
            x, y, ln = rng.uniform(-50, w), rng.uniform(-40, h), rng.uniform(20, 60) * u
            s.append(f'<line x1="{x:.0f}" y1="{y:.0f}" x2="{x + ln * .25:.0f}" y2="{y + ln:.0f}" stroke="{light}" stroke-width="{1.2 * u:.1f}" opacity="{rng.uniform(.15, .45):.2f}"/>')
        s.append(f'<rect x="{w * .3}" y="{h * .32}" width="{w * .4}" height="{h * .36}" fill="none" stroke="{light}" stroke-width="{3 * u}" opacity=".25"/>')
        s.append(f'<path d="M{w * .42},{h * .68} a{w * .08},{w * .08} 0 1 1 {w * .16},0 Z" fill="{dark}"/>')
        s.append(f'<circle cx="{w * .5}" cy="{h * .55}" r="{w * .05}" fill="{dark}"/>')
    elif motif == "neon":
        s.append(_stars(rng, w, hz, 60, light))
        cx, cy, r = w * .5, hz - 20 * u, 150 * u
        s.append(f'<circle cx="{cx}" cy="{cy}" r="{r}" fill="url(#neonsun)"/>')
        for k in range(6):
            s.append(f'<rect x="{cx - r}" y="{cy - 10 * u + k * 22 * u}" width="{2 * r}" height="{4 + k * 2.2 * u}" fill="{top}"/>')
        s.append(f'<rect x="0" y="{hz}" width="{w}" height="{h - hz}" fill="{dark}"/>')
        for k in range(-12, 13):
            s.append(f'<line x1="{cx + k * 20 * u}" y1="{hz}" x2="{cx + k * 140 * u}" y2="{h}" stroke="{acc}" stroke-width="{1.6 * u}" opacity=".7"/>')
        for k in range(1, 12):
            y = hz + (h - hz) * (k / 12) ** 1.8
            s.append(f'<line x1="0" y1="{y:.0f}" x2="{w}" y2="{y:.0f}" stroke="{acc}" stroke-width="{1.6 * u}" opacity=".7"/>')
    elif motif == "house":
        s.append(_stars(rng, w, hz, 70, light))
        s.append(_sun(w * .25, h * .2, 40 * u, light))
        s.append(f'<path d="M0,{hz + 40 * u} Q{w * .55},{hz - 90 * u} {w},{hz + 20 * u} L{w},{h} L0,{h} Z" fill="{_mix(bottom, dark, .6)}"/>')
        hx, hy = w * .55, hz - 40 * u
        s.append(f'<g fill="{dark}"><rect x="{hx - 70 * u}" y="{hy - 60 * u}" width="{140 * u}" height="{70 * u}"/><polygon points="{hx - 85 * u},{hy - 58 * u} {hx},{hy - 125 * u} {hx + 85 * u},{hy - 58 * u}"/><rect x="{hx + 34 * u}" y="{hy - 120 * u}" width="{18 * u}" height="{40 * u}"/></g>')
        for dx in (-45, 15):
            s.append(f'<rect x="{hx + dx * u}" y="{hy - 44 * u}" width="{28 * u}" height="{24 * u}" fill="{acc}"/>')
        s.append(f'<rect x="{hx - 45 * u}" y="{hy - 44 * u}" width="{90 * u}" height="{40 * u}" fill="{acc}" opacity=".25" filter="url(#blur)"/>')
        tx = w * .2
        s.append(f'<rect x="{tx - 5 * u}" y="{hz - 40 * u}" width="{10 * u}" height="{70 * u}" fill="{dark}"/><circle cx="{tx}" cy="{hz - 70 * u}" r="{46 * u}" fill="{dark}"/>')
    elif motif == "kites":
        for _ in range(5):
            cx, cy = rng.uniform(w * .1, w * .9), rng.uniform(h * .1, h * .5)
            s.append(f'<ellipse cx="{cx:.0f}" cy="{cy:.0f}" rx="{rng.uniform(50, 110) * u:.0f}" ry="{rng.uniform(18, 30) * u:.0f}" fill="#ffffff" opacity=".8"/>')
        cols = [acc, "#ffd166", "#06d6a0", "#118ab2", "#ef476f"]
        for i in range(5):
            cx, cy, k = w * (.15 + i * .18), h * rng.uniform(.18, .45), rng.uniform(.7, 1.2) * u
            c = cols[i % len(cols)]
            s.append(f'<path d="M{cx},{cy + 52 * k} C{cx - 30 * k},{cy + 160 * k} {cx + 40 * k},{cy + 220 * k} {w * .5},{h * .78}" stroke="{dark}" stroke-width="{1.4 * u}" fill="none" opacity=".6"/>')
            s.append(f'<polygon points="{cx},{cy - 40 * k} {cx + 30 * k},{cy} {cx},{cy + 52 * k} {cx - 30 * k},{cy}" fill="{c}"/>')
            s.append(f'<line x1="{cx}" y1="{cy - 40 * k}" x2="{cx}" y2="{cy + 52 * k}" stroke="#ffffff" stroke-width="{1.5 * u}" opacity=".6"/>')
        x = 0
        while x < w:
            bw, bh = rng.uniform(60, 110) * u, rng.uniform(120, 260) * u
            s.append(f'<rect x="{x:.0f}" y="{h * .78 - bh + 60 * u:.0f}" width="{bw:.0f}" height="{h:.0f}" fill="{_mix(dark, bottom, rng.uniform(.1, .4))}"/>')
            x += bw
    elif motif == "pool":
        s.append(f'<rect x="0" y="{h * .45}" width="{w}" height="{h * .55}" fill="{_mix(top, bottom, .2)}"/>')
        for k in range(1, 6):
            s.append(f'<rect x="{w * k / 6 - 2 * u}" y="{h * .45}" width="{4 * u}" height="{h * .55}" fill="#ffffff" opacity=".5"/>')
        for _ in range(30):
            x, y = rng.uniform(0, w), rng.uniform(h * .47, h)
            s.append(f'<path d="M{x:.0f},{y:.0f} q{12 * u},{-8 * u} {24 * u},0 t{24 * u},0" stroke="#ffffff" stroke-width="{2.5 * u}" fill="none" opacity=".6"/>')
        s.append(_sun(w * .8, h * .15, 60 * u, "#fff3b0"))
        s.append(f'<rect x="0" y="{h * .4}" width="{w}" height="{h * .05}" fill="{light}"/>')
        s.append(f'<circle cx="{w * .3}" cy="{h * .65}" r="{40 * u}" fill="none" stroke="{acc}" stroke-width="{16 * u}"/>')
        s.append(f'<circle cx="{w * .3}" cy="{h * .65}" r="{40 * u}" fill="none" stroke="#ffffff" stroke-width="{16 * u}" stroke-dasharray="{31 * u} {31 * u}"/>')
    elif motif == "dish":
        s.append(_stars(rng, w, hz, 220, light))
        for k in range(4):
            s.append(f'<circle cx="{w * .62}" cy="{h * .3}" r="{(30 + k * 40) * u}" fill="none" stroke="{acc}" stroke-width="{2 * u}" opacity="{.6 - k * .12:.2f}"/>')
        s.append(_ridge(rng, w, hz + 40 * u, 30 * u, dark, 5))
        dx, dy = w * .42, hz - 10 * u
        s.append(f'<g fill="{_mix(light, dark, .35)}"><path d="M{dx - 120 * u},{dy - 40 * u} A{130 * u},{70 * u} -30 0 0 {dx + 90 * u},{dy - 150 * u} Z"/><rect x="{dx - 12 * u}" y="{dy - 60 * u}" width="{24 * u}" height="{110 * u}"/><polygon points="{dx - 60 * u},{dy + 50 * u} {dx + 60 * u},{dy + 50 * u} {dx},{dy}"/></g>')
        s.append(f'<line x1="{dx - 15 * u}" y1="{dy - 95 * u}" x2="{dx + 40 * u}" y2="{dy - 150 * u}" stroke="{light}" stroke-width="{3 * u}"/><circle cx="{dx + 40 * u}" cy="{dy - 150 * u}" r="{6 * u}" fill="{acc}"/>')
    elif motif == "storm":
        for _ in range(9):
            cx, cy = rng.uniform(0, w), rng.uniform(h * .05, h * .35)
            s.append(f'<ellipse cx="{cx:.0f}" cy="{cy:.0f}" rx="{rng.uniform(90, 180) * u:.0f}" ry="{rng.uniform(40, 70) * u:.0f}" fill="{_mix(top, dark, rng.uniform(.1, .5))}"/>')
        bx = w * .55
        s.append(f'<polygon points="{bx},{h * .3} {bx - 40 * u},{h * .48} {bx - 5 * u},{h * .48} {bx - 50 * u},{h * .68} {bx + 40 * u},{h * .42} {bx + 5 * u},{h * .42} {bx + 30 * u},{h * .3}" fill="{acc}"/>')
        s.append(f'<circle cx="{bx}" cy="{h * .48}" r="{110 * u}" fill="{acc}" opacity=".15" filter="url(#blur)"/>')
        s.append(_ridge(rng, w, hz + 80 * u, 20 * u, dark, 4))
    elif motif == "portrait":
        s.append(_sun(w * .5, h * .42, 190 * u, acc))
        for side in (-1, 1):
            cx = w * .5 + side * 95 * u
            s.append(f'<g fill="{dark}" transform="translate({cx},{h * .5}) scale({-side},1)">'
                     f'<path d="M-20,-150 C-80,-150 -90,-60 -60,-30 C-55,-10 -70,10 -60,20 L-30,30 L-40,60 C-120,80 -170,140 -180,320 L140,320 C130,160 80,90 30,70 L40,20 C70,0 75,-40 70,-80 C60,-140 20,-150 -20,-150 Z" transform="scale({u})"/></g>')
    s.append(f'<rect width="{w}" height="{h}" fill="url(#vig)"/>')
    s.append(f'<rect width="{w}" height="{h}" filter="url(#grain)" opacity=".10"/>')
    return "".join(s)


def _defs(p, w, h):
    top, bottom, acc, dark, light = p
    return f"""<defs>
<linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{top}"/><stop offset="1" stop-color="{bottom}"/></linearGradient>
<radialGradient id="planet" cx=".35" cy=".3" r=".8"><stop offset="0" stop-color="{_mix(acc, light, .35)}"/><stop offset=".6" stop-color="{acc}"/><stop offset="1" stop-color="{_mix(acc, dark, .7)}"/></radialGradient>
<linearGradient id="neonsun" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{light}"/><stop offset=".5" stop-color="{acc}"/><stop offset="1" stop-color="{_mix(acc, top, .4)}"/></linearGradient>
<radialGradient id="vig" cx=".5" cy=".5" r=".75"><stop offset=".55" stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".55"/></radialGradient>
<filter id="blur" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="{w / 60:.0f}"/></filter>
<filter id="grain"><feTurbulence type="fractalNoise" baseFrequency=".9" numOctaves="2" stitchTiles="stitch"/><feColorMatrix type="saturate" values="0"/></filter>
</defs>"""


def _type(t, w, h, rng):
    """Poster typography: title, tagline, a made-up credit line."""
    p, font = t["palette"], t["font"]
    light = p[4]
    title = html.escape(t["title"].upper() if font in ("Bebas Neue", "Oswald", "Cinzel", "Archivo Black") else t["title"])
    size = 64 if len(t["title"]) < 14 else 52 if len(t["title"]) < 22 else 44
    top = t["motif"] in ("ocean", "lighthouse", "pool", "road", "desert", "tram", "kites", "fox")
    who = t["people"][0].upper()
    kind = "A FILM BY" if t.get("runtime") else "A SERIES BY"
    title_block = (f'<div class="tt" style="font-family:\'{font}\';font-size:{size}px">{title}</div>'
                   f'<div class="tg">{html.escape(t["tagline"])}</div>')
    credit = f'<div class="cr">{kind} {html.escape(who)} · {html.escape(t["studio"].upper())} · {t["year"]}</div>'
    return f"""<div class="ty {'top' if top else 'bot'}" style="color:{light}">{title_block}</div><div class="crw" style="color:{light}">{credit}</div>"""


PAGE = """<!doctype html><html><head><meta charset="utf-8">
<link href="https://fonts.googleapis.com/css2?{fonts}&display=block" rel="stylesheet">
<style>html,body{{margin:0;width:{w}px;height:{h}px;overflow:hidden;background:#000}}
svg{{position:absolute;inset:0}}
.ty{{position:absolute;left:36px;right:36px;text-align:center;text-shadow:0 2px 18px rgba(0,0,0,.55)}}
.ty.top{{top:54px}} .ty.bot{{bottom:110px}}
.tt{{line-height:1.02;letter-spacing:.01em}}
.tg{{font:500 17px Inter;margin-top:14px;opacity:.9;letter-spacing:.02em}}
.crw{{position:absolute;left:30px;right:30px;bottom:34px;text-align:center}}
.cr{{font:500 11px Inter;letter-spacing:.18em;opacity:.75}}
</style></head><body>
<svg width="{w}" height="{h}" viewBox="0 0 {w} {h}" xmlns="http://www.w3.org/2000/svg">{defs}{body}</svg>{text}
</body></html>"""


def render(t, kind, out: Path):
    """Draws `kind` ("poster" 600×900 with title, or "backdrop" 1600×900
    without) for title `t` to `out` (JPEG)."""
    w, h = (600, 900) if kind == "poster" else (1600, 900)
    rng = random.Random(f'{t["id"]}-{kind}')
    body = scene(t["motif"], t["palette"], w, h, rng)
    text = _type(t, w, h, rng) if kind == "poster" else ""
    page = PAGE.format(fonts=FONTS, w=w, h=h, defs=_defs(t["palette"], w, h), body=body, text=text)
    with tempfile.TemporaryDirectory() as tmp:
        src, png = Path(tmp, "p.html"), Path(tmp, "p.png")
        src.write_text(page)
        subprocess.run([CHROME, "--headless=new", "--no-sandbox", "--disable-gpu", "--hide-scrollbars",
                        "--virtual-time-budget=6000", f"--window-size={w},{h}", f"--screenshot={png}", src.as_uri()],
                       check=True, capture_output=True, timeout=120)
        Image.open(png).convert("RGB").save(out, "JPEG", quality=86, optimize=True, progressive=True)

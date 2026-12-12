#!/usr/bin/env python3
"""Generate minimal abstract geometric Vane icons (SVG, 1024 PNG, macOS .icns, Windows .ico, retina tray)."""

import math
import shutil
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


def superellipse_path(cx: float, cy: float, rx: float, ry: float, n: float = 5.0, steps: int = 360) -> str:
    pts = []
    for i in range(steps):
        t = (2.0 * math.pi * i) / steps
        ct, st = math.cos(t), math.sin(t)
        x = cx + math.copysign(abs(ct) ** (2.0 / n), ct) * rx
        y = cy + math.copysign(abs(st) ** (2.0 / n), st) * ry
        pts.append(f"{'M' if i == 0 else 'L'}{x:.2f} {y:.2f}")
    return "".join(pts) + "Z"


def rounded_polygon(pts: list[tuple[float, float]], radius: float) -> str:
    """Convert a closed polygon into a smooth SVG path with exact rounded corners."""
    n = len(pts)
    cmds: list[str] = []
    for i in range(n):
        p_prev = pts[(i - 1) % n]
        p_curr = pts[i]
        p_next = pts[(i + 1) % n]

        v1x, v1y = p_prev[0] - p_curr[0], p_prev[1] - p_curr[1]
        v2x, v2y = p_next[0] - p_curr[0], p_next[1] - p_curr[1]
        len1 = math.hypot(v1x, v1y)
        len2 = math.hypot(v2x, v2y)
        r = min(radius, len1 * 0.42, len2 * 0.42)

        s1x, s1y = p_curr[0] + (v1x / len1) * r, p_curr[1] + (v1y / len1) * r
        s2x, s2y = p_curr[0] + (v2x / len2) * r, p_curr[1] + (v2y / len2) * r

        if i == 0:
            cmds.append(f"M {s1x:.2f} {s1y:.2f}")
        else:
            cmds.append(f"L {s1x:.2f} {s1y:.2f}")
        cmds.append(f"Q {p_curr[0]:.2f} {p_curr[1]:.2f} {s2x:.2f} {s2y:.2f}")
    cmds.append("Z")
    return " ".join(cmds)


def build_app_icon_svg() -> str:
    """Minimal abstract Vane emblem: three non-overlapping faceted planes forming a sculptural V & slipstream."""
    plate = superellipse_path(512, 512, 412, 412, n=5.0, steps=360)

    # Exact 60-degree slope vectors: dx/dy = 1 / sqrt(3) ≈ 0.57735
    # Plane A (Left descending anchor wing)
    # Top edge y=336, bottom slanted cleanly parallel to the hero blade's left edge with a 30px negative-space gap.
    k = 1.0 / math.sqrt(3.0)

    # Hero Wing (Right ascending primary blade) — exact 60° axis
    # Left edge passes through (458, 742) going up-right: x(y) = 458 + (742 - y) * k
    # Width measured horizontally = 136px (perpendicular thickness = 117.8px)
    hero_y_top = 266.0
    hero_y_bot = 742.0
    hero_x_bot_l = 452.0
    hero_w = 134.0
    hero_pts = [
        (hero_x_bot_l + (hero_y_bot - hero_y_top) * k, hero_y_top),
        (hero_x_bot_l + hero_w + (hero_y_bot - hero_y_top) * k, hero_y_top),
        (hero_x_bot_l + hero_w, hero_y_bot),
        (hero_x_bot_l, hero_y_bot),
    ]

    # Left Wing (Descending secondary blade) — mirrors at -60° and terminates cleanly
    # along a line parallel to the Hero Wing's left edge separated by gap_h = 34px (perp gap ≈ 29.4px)
    gap_h = 34.0
    left_y_top = 344.0
    left_w = 128.0
    # Left edge of hero shifted left by gap_h: x_cut(y) = (hero_x_bot_l - gap_h) + (hero_y_bot - y) * k
    # Left wing right edge: x_r(y) = x_start_r + (y - left_y_top) * k
    # Left wing left edge:  x_l(y) = x_start_l + (y - left_y_top) * k
    # Place left wing so its bottom-left corner reaches y=706 cleanly at the cut line:
    y_cut_l = 706.0
    x_cut_l = (hero_x_bot_l - gap_h) + (hero_y_bot - y_cut_l) * k
    x_start_l = x_cut_l - (y_cut_l - left_y_top) * k
    x_start_r = x_start_l + left_w
    # Intersection of right edge x_start_r + (y - left_y_top)*k with cut line (hero_x_bot_l - gap_h) + (hero_y_bot - y)*k:
    # 2*k*y = (hero_x_bot_l - gap_h) + hero_y_bot*k - x_start_r + left_y_top*k
    y_cut_r = ((hero_x_bot_l - gap_h) + (hero_y_bot + left_y_top) * k - x_start_r) / (2.0 * k)
    x_cut_r = x_start_r + (y_cut_r - left_y_top) * k
    left_pts = [
        (x_start_l, left_y_top),
        (x_start_r, left_y_top),
        (x_cut_r, y_cut_r),
        (x_cut_l, y_cut_l),
    ]

    # Trailing Vane / Slipstream Fin (Lower-right parallel plane)
    # Separated from Hero Wing's right edge by the exact same horizontal gap_h = 34px!
    echo_y_top = 468.0
    echo_y_bot = 742.0
    echo_x_bot_l = hero_x_bot_l + hero_w + gap_h
    echo_w = 104.0
    echo_pts = [
        (echo_x_bot_l + (echo_y_bot - echo_y_top) * k, echo_y_top),
        (echo_x_bot_l + echo_w + (echo_y_bot - echo_y_top) * k, echo_y_top),
        (echo_x_bot_l + echo_w, echo_y_bot),
        (echo_x_bot_l, echo_y_bot),
    ]

    # Recenter and give luxury macOS icon breathing room (scale 0.87 around optical center)
    all_pts = hero_pts + left_pts + echo_pts
    min_x = min(p[0] for p in all_pts)
    max_x = max(p[0] for p in all_pts)
    min_y = min(p[1] for p in all_pts)
    max_y = max(p[1] for p in all_pts)
    cx = (min_x + max_x) / 2.0
    cy = (min_y + max_y) / 2.0
    scale = 0.87

    def transform(pts: list[tuple[float, float]]) -> list[tuple[float, float]]:
        return [(512.0 + (x - cx) * scale, 506.0 + (y - cy) * scale) for x, y in pts]

    hero_d = rounded_polygon(transform(hero_pts), 16.0)
    left_d = rounded_polygon(transform(left_pts), 16.0)
    echo_d = rounded_polygon(transform(echo_pts), 14.0)

    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs>
    <radialGradient id="bg" cx="0.32" cy="0.14" r="0.96">
      <stop offset="0%" stop-color="#22252C"/>
      <stop offset="50%" stop-color="#13151A"/>
      <stop offset="100%" stop-color="#090A0D"/>
    </radialGradient>

    <linearGradient id="rim" x1="0.18" y1="0" x2="0.82" y2="1">
      <stop offset="0%" stop-color="#FFFFFF" stop-opacity="0.22"/>
      <stop offset="48%" stop-color="#FFFFFF" stop-opacity="0.05"/>
      <stop offset="100%" stop-color="#FFFFFF" stop-opacity="0.11"/>
    </linearGradient>

    <linearGradient id="hero-fill" x1="0.2" y1="0" x2="0.8" y2="1">
      <stop offset="0%" stop-color="#FFFFFF"/>
      <stop offset="65%" stop-color="#ECEEF3"/>
      <stop offset="100%" stop-color="#D4D8E2"/>
    </linearGradient>

    <linearGradient id="left-fill" x1="0.15" y1="0" x2="0.85" y2="1">
      <stop offset="0%" stop-color="#B5BCC9"/>
      <stop offset="100%" stop-color="#767D8D"/>
    </linearGradient>

    <linearGradient id="echo-fill" x1="0.2" y1="0" x2="0.8" y2="1">
      <stop offset="0%" stop-color="#697080"/>
      <stop offset="100%" stop-color="#434855"/>
    </linearGradient>

    <filter id="shadow" x="-20%" y="-20%" width="140%" height="150%">
      <feDropShadow dx="0" dy="18" stdDeviation="20" flood-color="#000000" flood-opacity="0.52"/>
    </filter>

    <clipPath id="plate-clip">
      <path d="{plate}"/>
    </clipPath>
  </defs>

  <!-- Deep obsidian macOS squircle -->
  <path d="{plate}" fill="url(#bg)"/>
  <path d="{plate}" fill="none" stroke="url(#rim)" stroke-width="3.5" clip-path="url(#plate-clip)"/>

  <!-- Three precision non-overlapping abstract planes -->
  <g filter="url(#shadow)">
    <path d="{left_d}" fill="url(#left-fill)"/>
    <path d="{hero_d}" fill="url(#hero-fill)"/>
    <path d="{echo_d}" fill="url(#echo-fill)"/>
  </g>
</svg>
'''


def build_tray_svg() -> str:
    """Crisp 44x44 (@2x for 22pt macOS menu bar template) matching the 3-plane abstract Vane geometry."""
    k = 1.0 / math.sqrt(3.0)
    # Scaled cleanly from 1024 -> 44 with slightly bolder spacing for crisp 22pt retina legibility
    hero_pts = [
        (18.8 + (35.5 - 8.5) * k, 8.5),
        (18.8 + 6.4 + (35.5 - 8.5) * k, 8.5),
        (18.8 + 6.4, 35.5),
        (18.8, 35.5),
    ]
    gap = 2.4
    y_top_l = 13.0
    w_l = 6.1
    y_cut_l = 33.4
    x_cut_l = (18.8 - gap) + (35.5 - y_cut_l) * k
    x_start_l = x_cut_l - (y_cut_l - y_top_l) * k
    x_start_r = x_start_l + w_l
    y_cut_r = ((18.8 - gap) + (35.5 + y_top_l) * k - x_start_r) / (2.0 * k)
    x_cut_r = x_start_r + (y_cut_r - y_top_l) * k
    left_pts = [
        (x_start_l, y_top_l),
        (x_start_r, y_top_l),
        (x_cut_r, y_cut_r),
        (x_cut_l, y_cut_l),
    ]
    echo_x = 18.8 + 6.4 + gap
    echo_pts = [
        (echo_x + (35.5 - 20.5) * k, 20.5),
        (echo_x + 5.2 + (35.5 - 20.5) * k, 20.5),
        (echo_x + 5.2, 35.5),
        (echo_x, 35.5),
    ]

    all_pts = hero_pts + left_pts + echo_pts
    dx = 22.0 - (min(p[0] for p in all_pts) + max(p[0] for p in all_pts)) / 2.0
    dy = 22.0 - (min(p[1] for p in all_pts) + max(p[1] for p in all_pts)) / 2.0
    shift = lambda pts: [(x + dx, y + dy) for x, y in pts]

    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44" viewBox="0 0 44 44">
  <path d="{rounded_polygon(shift(left_pts), 1.1)}" fill="#000000" opacity="0.65"/>
  <path d="{rounded_polygon(shift(hero_pts), 1.1)}" fill="#000000"/>
  <path d="{rounded_polygon(shift(echo_pts), 1.0)}" fill="#000000" opacity="0.42"/>
</svg>
'''


def run(cmd: list[str]) -> None:
    subprocess.run(cmd, check=True)


def main() -> None:
    build_dir = ROOT / "build"
    darwin_dir = build_dir / "darwin"
    win_dir = build_dir / "windows"
    tray_dir = ROOT / "cmd" / "desktop" / "assets"
    pub_dir = ROOT / "frontend" / "public"

    for d in (build_dir, darwin_dir, win_dir, tray_dir, pub_dir):
        d.mkdir(parents=True, exist_ok=True)

    app_svg = build_dir / "appicon.svg"
    app_svg.write_text(build_app_icon_svg(), encoding="utf-8")
    shutil.copy2(app_svg, pub_dir / "appicon.svg")

    app_png = build_dir / "appicon.png"
    run(["rsvg-convert", "-w", "1024", "-h", "1024", str(app_svg), "-o", str(app_png)])

    iconset = build_dir / "appicon.iconset"
    if iconset.exists():
        shutil.rmtree(iconset)
    iconset.mkdir()
    sizes = [
        ("icon_16x16.png", 16),
        ("icon_16x16@2x.png", 32),
        ("icon_32x32.png", 32),
        ("icon_32x32@2x.png", 64),
        ("icon_128x128.png", 128),
        ("icon_128x128@2x.png", 256),
        ("icon_256x256.png", 256),
        ("icon_256x256@2x.png", 512),
        ("icon_512x512.png", 512),
        ("icon_512x512@2x.png", 1024),
    ]
    for name, sz in sizes:
        run(["rsvg-convert", "-w", str(sz), "-h", str(sz), str(app_svg), "-o", str(iconset / name)])
    run(["iconutil", "-c", "icns", str(iconset), "-o", str(darwin_dir / "icon.icns")])
    shutil.rmtree(iconset)

    run([
        "magick", str(app_png),
        "-define", "icon:auto-resize=256,128,64,48,32,16",
        str(win_dir / "icon.ico"),
    ])

    tray_svg = tray_dir / "tray-template.svg"
    tray_svg.write_text(build_tray_svg(), encoding="utf-8")
    run(["rsvg-convert", "-w", "22", "-h", "22", str(tray_svg), "-o", str(tray_dir / "tray-template.png")])
    run(["rsvg-convert", "-w", "44", "-h", "44", str(tray_svg), "-o", str(tray_dir / "tray-template@2x.png")])
    run(["rsvg-convert", "-w", "64", "-h", "64", str(app_svg), "-o", str(tray_dir / "tray-color.png")])

    print("Minimal abstract geometric Vane icons generated successfully.")


if __name__ == "__main__":
    main()

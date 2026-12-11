#!/usr/bin/env python3
"""Generate Vane app icon (SVG, 1024 PNG, macOS .icns, Windows .ico) and retina tray icons."""

import math
import os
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


def build_app_icon_svg() -> str:
    plate = superellipse_path(512, 512, 412, 412, n=5.0, steps=360)

    # 36 engraved precision dial ticks (cardinal every 90 deg, major every 30 deg)
    ticks = []
    for deg in range(0, 360, 10):
        rad = math.radians(deg)
        is_cardinal = deg % 90 == 0
        is_major = deg % 30 == 0
        r_outer = 328
        r_inner = 294 if is_cardinal else (308 if is_major else 316)
        sw = 6.5 if is_cardinal else (4.0 if is_major else 2.6)
        op = 0.42 if is_cardinal else (0.24 if is_major else 0.13)
        x1 = 512 + math.cos(rad) * r_inner
        y1 = 512 + math.sin(rad) * r_inner
        x2 = 512 + math.cos(rad) * r_outer
        y2 = 512 + math.sin(rad) * r_outer
        ticks.append(
            f'    <line x1="{x1:.2f}" y1="{y1:.2f}" x2="{x2:.2f}" y2="{y2:.2f}" '
            f'stroke="#E6ECF5" stroke-opacity="{op}" stroke-width="{sw}" stroke-linecap="round"/>'
        )
    ticks_svg = "\n".join(ticks)

    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs>
    <radialGradient id="bg-plate" cx="0.30" cy="0.16" r="0.96">
      <stop offset="0%" stop-color="#2B313B"/>
      <stop offset="48%" stop-color="#191D24"/>
      <stop offset="100%" stop-color="#0D0F13"/>
    </radialGradient>

    <radialGradient id="dial-well" cx="0.50" cy="0.44" r="0.55">
      <stop offset="0%" stop-color="#222730" stop-opacity="0.9"/>
      <stop offset="72%" stop-color="#14181E" stop-opacity="0.95"/>
      <stop offset="100%" stop-color="#0C0E12" stop-opacity="1"/>
    </radialGradient>

    <linearGradient id="rim-sheen" x1="0.2" y1="0" x2="0.8" y2="1">
      <stop offset="0%" stop-color="#FFFFFF" stop-opacity="0.24"/>
      <stop offset="45%" stop-color="#FFFFFF" stop-opacity="0.06"/>
      <stop offset="100%" stop-color="#FFFFFF" stop-opacity="0.12"/>
    </linearGradient>

    <linearGradient id="ne-arc" x1="0" y1="1" x2="1" y2="0">
      <stop offset="0%" stop-color="#34D399" stop-opacity="0.0"/>
      <stop offset="55%" stop-color="#34D399" stop-opacity="0.72"/>
      <stop offset="100%" stop-color="#6EE7B7" stop-opacity="0.95"/>
    </linearGradient>

    <linearGradient id="vane-lit" x1="0.1" y1="0.0" x2="0.9" y2="1.0">
      <stop offset="0%" stop-color="#FFFFFF"/>
      <stop offset="52%" stop-color="#EEECE5"/>
      <stop offset="100%" stop-color="#CAC5BA"/>
    </linearGradient>

    <linearGradient id="vane-shade" x1="0.0" y1="0.1" x2="1.0" y2="0.9">
      <stop offset="0%" stop-color="#ADB4C0"/>
      <stop offset="55%" stop-color="#7A8290"/>
      <stop offset="100%" stop-color="#4F5663"/>
    </linearGradient>

    <linearGradient id="tail-lit" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#D6D3CA"/>
      <stop offset="100%" stop-color="#9A9EA7"/>
    </linearGradient>

    <linearGradient id="tail-shade" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#767E8C"/>
      <stop offset="100%" stop-color="#424854"/>
    </linearGradient>

    <radialGradient id="hub-jewel" cx="0.35" cy="0.30" r="0.70">
      <stop offset="0%" stop-color="#A7F3D0"/>
      <stop offset="42%" stop-color="#34D399"/>
      <stop offset="100%" stop-color="#059669"/>
    </radialGradient>

    <filter id="vane-shadow" x="-30%" y="-30%" width="160%" height="170%">
      <feDropShadow dx="0" dy="22" stdDeviation="24" flood-color="#040507" flood-opacity="0.72"/>
      <feDropShadow dx="0" dy="6" stdDeviation="8" flood-color="#040507" flood-opacity="0.45"/>
    </filter>

    <filter id="jewel-glow" x="-60%" y="-60%" width="220%" height="220%">
      <feDropShadow dx="0" dy="0" stdDeviation="14" flood-color="#34D399" flood-opacity="0.55"/>
    </filter>

    <clipPath id="plate-clip">
      <path d="{plate}"/>
    </clipPath>
  </defs>

  <!-- Base macOS Squircle Plate -->
  <path d="{plate}" fill="url(#bg-plate)"/>

  <!-- Subtle architectural radial dial well -->
  <g clip-path="url(#plate-clip)">
    <circle cx="512" cy="512" r="348" fill="url(#dial-well)"/>
    <circle cx="512" cy="512" r="348" fill="none" stroke="#FFFFFF" stroke-opacity="0.07" stroke-width="3"/>
    <circle cx="512" cy="512" r="246" fill="none" stroke="#E2E8F0" stroke-opacity="0.09" stroke-width="2.5"/>
    <circle cx="512" cy="512" r="154" fill="none" stroke="#E2E8F0" stroke-opacity="0.07" stroke-width="2" stroke-dasharray="10 14"/>

    <!-- Fine crosshair meridians -->
    <line x1="210" y1="512" x2="814" y2="512" stroke="#E2E8F0" stroke-opacity="0.06" stroke-width="2"/>
    <line x1="512" y1="210" x2="512" y2="814" stroke="#E2E8F0" stroke-opacity="0.06" stroke-width="2"/>

    <!-- Engraved compass ticks -->
{ticks_svg}

    <!-- Active heading emerald telemetry arc (NE quadrant) -->
    <path d="M 512 266 A 246 246 0 0 1 758 512" fill="none" stroke="url(#ne-arc)" stroke-width="6.5" stroke-linecap="round"/>

    <!-- Secondary subtle routing orbital arc (SW quadrant) -->
    <path d="M 294 624 A 246 246 0 0 0 434 745" fill="none" stroke="#93C5FD" stroke-opacity="0.28" stroke-width="4" stroke-linecap="round"/>
  </g>

  <!-- Inner specular bezel rim -->
  <path d="{plate}" fill="none" stroke="url(#rim-sheen)" stroke-width="4" clip-path="url(#plate-clip)"/>

  <!-- Sculptural Multi-Faceted Precision Vane Blade (42° NE heading) -->
  <g filter="url(#vane-shadow)">
    <g transform="translate(512 512) rotate(42)">
      <!-- Machined tapered spine shaft unifying head, pivot hub, and tail -->
      <polygon points="0,12 -16,42 -11,168 0,152" fill="url(#tail-lit)"/>
      <polygon points="0,12 16,42 11,168 0,152" fill="url(#tail-shade)"/>

      <!-- Tail counterweight stabilizer fins -->
      <polygon points="-9,92 -66,188 -7,150" fill="url(#tail-lit)"/>
      <polygon points="9,92 66,188 7,150" fill="url(#tail-shade)"/>
      <polygon points="-7,150 -36,226 0,196" fill="#C4C9D2" opacity="0.92"/>
      <polygon points="7,150 36,226 0,196" fill="#5D6472" opacity="0.95"/>

      <!-- Main aerodynamic Vane spearhead (2 sculpted contrasting facets) -->
      <polygon points="0,-278 -116,56 0,18" fill="url(#vane-lit)"/>
      <polygon points="0,-278 116,56 0,18" fill="url(#vane-shade)"/>

      <!-- Machined chamfer ribs inside wings for metallic precision -->
      <polygon points="0,-210 -46,24 0,6" fill="#FFFFFF" opacity="0.34"/>
      <polygon points="0,-210 46,24 0,6" fill="#1E232B" opacity="0.22"/>

      <!-- Crisp center ridge specular line -->
      <line x1="0" y1="-276" x2="0" y2="194" stroke="#FFFFFF" stroke-opacity="0.46" stroke-width="3" stroke-linecap="round"/>
    </g>
  </g>

  <!-- Precision Center Pivot Assembly -->
  <circle cx="512" cy="512" r="56" fill="#171B22" stroke="#E5E9F0" stroke-opacity="0.22" stroke-width="4"/>
  <circle cx="512" cy="512" r="40" fill="#0E1116" stroke="#FFFFFF" stroke-opacity="0.12" stroke-width="2"/>
  <g filter="url(#jewel-glow)">
    <circle cx="512" cy="512" r="24" fill="url(#hub-jewel)"/>
  </g>
  <circle cx="504" cy="503" r="6.5" fill="#FFFFFF" opacity="0.72"/>
</svg>
'''


def build_tray_svg() -> str:
    """Monochrome 44x44 (@2x for 22pt macOS menu bar template icon) — bold sculpted vane + dial."""
    return '''<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44" viewBox="0 0 44 44">
  <!-- Outer subtle instrument dial ring with breaks for visual richness -->
  <path d="M 10 8.5 A 16.5 16.5 0 0 1 34 8.5" fill="none" stroke="#000000" stroke-width="2.2" stroke-linecap="round" opacity="0.38"/>
  <path d="M 35.5 14 A 16.5 16.5 0 0 1 34 35.5" fill="none" stroke="#000000" stroke-width="2.2" stroke-linecap="round" opacity="0.38"/>
  <path d="M 30 37.2 A 16.5 16.5 0 0 1 8.5 30" fill="none" stroke="#000000" stroke-width="2.2" stroke-linecap="round" opacity="0.38"/>
  <path d="M 6.8 24 A 16.5 16.5 0 0 1 8.5 14" fill="none" stroke="#000000" stroke-width="2.2" stroke-linecap="round" opacity="0.38"/>

  <!-- Bold sculpted Vane needle with tail notch & hollow precision pivot -->
  <g transform="translate(22 22) rotate(42)">
    <path fill="#000000" fill-rule="evenodd" d="
      M 0 -17.5
      L 8.5 4.2
      L 3.2 2.4
      L 5.4 13.5
      L 0 10.2
      L -5.4 13.5
      L -3.2 2.4
      L -8.5 4.2
      Z
      M 0 -3.2
      A 3.2 3.2 0 1 0 0 3.2
      A 3.2 3.2 0 1 0 0 -3.2
      Z
    "/>
  </g>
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

    # Generate macOS .icns via iconutil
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

    # Generate Windows .ico via ImageMagick
    run([
        "magick", str(app_png),
        "-define", "icon:auto-resize=256,128,64,48,32,16",
        str(win_dir / "icon.ico"),
    ])

    # Generate Tray template icons (@1x 22px, @2x 44px)
    tray_svg = tray_dir / "tray-template.svg"
    tray_svg.write_text(build_tray_svg(), encoding="utf-8")
    run(["rsvg-convert", "-w", "22", "-h", "22", str(tray_svg), "-o", str(tray_dir / "tray-template.png")])
    run(["rsvg-convert", "-w", "44", "-h", "44", str(tray_svg), "-o", str(tray_dir / "tray-template@2x.png")])
    # Also copy 64px PNG for Windows tray color icon
    run(["rsvg-convert", "-w", "64", "-h", "64", str(app_svg), "-o", str(tray_dir / "tray-color.png")])

    print("Icons generated successfully:")
    print(f"  {app_svg}")
    print(f"  {app_png}")
    print(f"  {darwin_dir / 'icon.icns'}")
    print(f"  {win_dir / 'icon.ico'}")
    print(f"  {tray_dir / 'tray-template@2x.png'}")


if __name__ == "__main__":
    main()

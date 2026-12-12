#!/usr/bin/env python3
"""Generate Vane app icons (.png, .icns, .ico) from build/appicon-master.jpg with exact
Apple HIG superellipse masking, plus a matching vector macOS menu bar template icon."""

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


def build_tray_svg() -> str:
    """Crisp 44x44 (@2x for 22pt macOS menu bar) sculpted tri-fin silhouette matching the #3 Titanium Fin."""
    # Optically centered inside 44x44 (spanning ~30px @2x = 15pt optical size for Apple HIG parity)
    return '''<svg xmlns="http://www.w3.org/2000/svg" width="44" height="44" viewBox="0 0 44 44">
  <path
    d="M 35.6 8.4
       C 36.7 9.5, 36.6 11.2, 35.4 13.0
       C 32.0 18.2, 29.0 22.8, 28.6 25.4
       C 28.2 28.0, 29.5 31.0, 31.2 34.0
       C 32.1 35.5, 31.1 37.2, 29.4 36.6
       C 26.2 35.4, 22.8 31.5, 19.6 29.8
       C 16.4 28.1, 11.8 29.2, 8.6 29.8
       C 6.9 30.1, 6.2 28.1, 7.6 26.8
       C 13.8 21.0, 23.8 14.2, 33.4 8.2
       C 34.3 7.6, 35.0 7.8, 35.6 8.4 Z"
    fill="#000000"
  />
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
    master_jpg = build_dir / "appicon-master.jpg"

    if not master_jpg.exists():
        raise FileNotFoundError(f"Missing master artwork: {master_jpg}")

    for d in (build_dir, darwin_dir, win_dir, tray_dir, pub_dir):
        d.mkdir(parents=True, exist_ok=True)

    # 1. Build crisp Apple HIG superellipse mask (824x824 centered in 1024x1024) + subtle porcelain bevel overlay
    plate = superellipse_path(512, 512, 412, 412, n=5.0, steps=360)
    mask_svg = build_dir / "_mask.svg"
    mask_png = build_dir / "_mask.png"
    rim_svg = build_dir / "_rim.svg"
    rim_png = build_dir / "_rim.png"
    clipped_png = build_dir / "_clipped.png"

    mask_svg.write_text(
        f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">'
        f'<path d="{plate}" fill="#FFFFFF"/></svg>',
        encoding="utf-8",
    )
    rim_svg.write_text(
        f'''<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  <defs>
    <linearGradient id="rim" x1="0.2" y1="0" x2="0.8" y2="1">
      <stop offset="0%" stop-color="#FFFFFF" stop-opacity="0.72"/>
      <stop offset="45%" stop-color="#FFFFFF" stop-opacity="0.06"/>
      <stop offset="100%" stop-color="#000000" stop-opacity="0.12"/>
    </linearGradient>
    <clipPath id="cp"><path d="{plate}"/></clipPath>
  </defs>
  <path d="{plate}" fill="none" stroke="url(#rim)" stroke-width="4.5" clip-path="url(#cp)"/>
</svg>''',
        encoding="utf-8",
    )
    run(["rsvg-convert", "-w", "1024", "-h", "1024", str(mask_svg), "-o", str(mask_png)])
    run(["rsvg-convert", "-w", "1024", "-h", "1024", str(rim_svg), "-o", str(rim_png)])

    # Resize master cleanly to 840x840 centered on 1024x1024 so the fin fills the squircle with balanced breathing room
    app_png = build_dir / "appicon.png"
    run([
        "magick",
        str(master_jpg),
        "-filter", "Lanczos",
        "-resize", "856x856^",
        "-gravity", "center",
        "-extent", "1024x1024",
        str(mask_png),
        "-alpha", "off",
        "-compose", "CopyOpacity",
        "-composite",
        str(rim_png),
        "-compose", "Over",
        "-composite",
        str(clipped_png),
    ])

    # Add subtle Apple HIG Dock drop shadow behind the masked squircle
    run([
        "magick",
        str(clipped_png),
        "(", "+clone", "-background", "rgba(0,0,0,0.22)", "-shadow", "34x16+0+14", ")",
        "+swap",
        "-background", "none",
        "-layers", "merge",
        "+repage",
        "-gravity", "center",
        "-extent", "1024x1024",
        str(app_png),
    ])

    for tmp in (mask_svg, mask_png, rim_svg, rim_png, clipped_png):
        tmp.unlink(missing_ok=True)

    # 2. Frontend UI crisp 256px PNG (cropped tightly to the squircle for clean sidebar/popover rendering)
    run([
        "magick",
        str(app_png),
        "-crop", "828x828+98+98",
        "+repage",
        "-filter", "Lanczos",
        "-resize", "256x256",
        str(pub_dir / "appicon.png"),
    ])

    # 3. macOS .icns (all 10 standard sizes via Lanczos downsampling)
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
        run([
            "magick", str(app_png),
            "-filter", "Lanczos",
            "-resize", f"{sz}x{sz}",
            str(iconset / name),
        ])
    run(["iconutil", "-c", "icns", str(iconset), "-o", str(darwin_dir / "icon.icns")])
    shutil.rmtree(iconset)

    # 4. Windows .ico
    run([
        "magick", str(app_png),
        "-define", "icon:auto-resize=256,128,64,48,32,16",
        str(win_dir / "icon.ico"),
    ])

    # 5. Matching macOS Menu Bar Template Icon (vector tri-fin silhouette)
    tray_svg = tray_dir / "tray-template.svg"
    tray_svg.write_text(build_tray_svg(), encoding="utf-8")
    run(["rsvg-convert", "-w", "22", "-h", "22", str(tray_svg), "-o", str(tray_dir / "tray-template.png")])
    run(["rsvg-convert", "-w", "44", "-h", "44", str(tray_svg), "-o", str(tray_dir / "tray-template@2x.png")])
    run(["magick", str(pub_dir / "appicon.png"), "-resize", "64x64", str(tray_dir / "tray-color.png")])

    # Remove stale legacy SVG appicon so everything references the new #3 Ceramic Fin icon cleanly
    (build_dir / "appicon.svg").unlink(missing_ok=True)
    (pub_dir / "appicon.svg").unlink(missing_ok=True)

    print("Ceramic Fin (#3) Vane icons and matching menu bar template generated successfully.")


if __name__ == "__main__":
    main()

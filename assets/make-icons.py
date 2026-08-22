#!/usr/bin/env python3
"""Draw the chromatrope mark, and everything cut from it.

A chromatrope is a magic-lantern slide of two painted glass discs turning against each other: light
goes through both, and where the paint overlaps the colours add rather than hide. That is the whole
of the mark — two rosettes of petals, offset by half a step, drawn in `screen` so overlaps brighten
the way projected light does.

The geometry is here rather than in a hand-drawn file because it is arithmetic: petal counts, radii
and hues are parameters, and an icon that has to work at 48 pixels and at 512 wants tuning rather
than redrawing. Run it to regenerate everything under assets/ and the two apps' copies.

    python3 assets/make-icons.py

Rasterising needs a browser, which is what renders the SVG faithfully — gradients, blend modes and
all. It looks for one and says so if there is none; the SVGs are still written.
"""

import math
import pathlib
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
ASSETS = ROOT / "assets"

# The two discs. Warm turns one way, cool the other; the counts are coprime with nothing in
# particular, they are simply what looked like a chromatrope rather than a compass rose.
PETALS = 12

WARM = ["#ffb45a", "#f4713a", "#e8b366", "#e05a3a"]
COOL = ["#3fa3c9", "#6fc6e0", "#5f6ede", "#9a5cc4"]

# The one colour shared with the running app: the accent the console and the player both use.
ACCENT = "#d7a25f"
INK = "#0d0c12"


def petal(cx, cy, r_at, rx, ry, angle, fill, opacity):
    """One painted petal: an ellipse pushed out from the centre and turned to face outward."""
    x = cx + r_at * math.cos(math.radians(angle))
    y = cy + r_at * math.sin(math.radians(angle))
    return (
        f'<ellipse cx="{x:.2f}" cy="{y:.2f}" rx="{rx:.2f}" ry="{ry:.2f}" '
        f'fill="{fill}" opacity="{opacity:.2f}" '
        f'transform="rotate({angle:.2f} {x:.2f} {y:.2f})"/>'
    )


def disc(cx, cy, r, colours, phase, r_at, rx, ry, opacity):
    """One glass disc's worth of paint."""
    out = []
    for i in range(PETALS):
        angle = phase + i * 360 / PETALS
        out.append(petal(cx, cy, r * r_at, r * rx, r * ry, angle,
                         colours[i % len(colours)], opacity))
    return "\n    ".join(out)


def mark(size, *, rim=True, bleed=1.0):
    """The mark on its own, as an SVG document `size` units square.

    bleed scales the artwork inside the viewport: an adaptive Android icon is cropped to whatever
    shape the launcher fancies, so it has to sit well inside its own canvas.
    """
    c = size / 2
    r = size / 2 * bleed

    rim_svg = ""
    if rim:
        # The brass mount the slide sits in — and, at small sizes, the thing that keeps the mark
        # reading as a disc rather than as a smudge.
        rim_svg = (
            f'<circle cx="{c:.2f}" cy="{c:.2f}" r="{r * 0.955:.2f}" fill="none" '
            f'stroke="{ACCENT}" stroke-opacity="0.8" stroke-width="{r * 0.045:.2f}"/>'
        )

    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {size} {size}"
     width="{size}" height="{size}" role="img" aria-label="chromatrope">
  <title>chromatrope</title>
  <defs>
    <radialGradient id="field" cx="50%" cy="50%" r="50%">
      <stop offset="0%" stop-color="#1a1725"/>
      <stop offset="70%" stop-color="{INK}"/>
      <stop offset="100%" stop-color="#050509"/>
    </radialGradient>
    <radialGradient id="core" cx="50%" cy="50%" r="50%">
      <stop offset="0%" stop-color="#fff6e6"/>
      <stop offset="45%" stop-color="{ACCENT}" stop-opacity="0.85"/>
      <stop offset="100%" stop-color="{ACCENT}" stop-opacity="0"/>
    </radialGradient>
  </defs>

  <circle cx="{c:.2f}" cy="{c:.2f}" r="{r:.2f}" fill="url(#field)"/>

  <!-- Two discs, half a step apart. Screen rather than normal: light through two painted glasses
       adds, and the overlaps are the entire point of the thing. -->
  <g style="mix-blend-mode: screen">
    {disc(c, c, r, WARM, 0, 0.46, 0.31, 0.108, 1.0)}
  </g>
  <g style="mix-blend-mode: screen">
    {disc(c, c, r, COOL, 360 / PETALS / 2, 0.60, 0.25, 0.075, 0.95)}
  </g>
  <g style="mix-blend-mode: screen">
    {disc(c, c, r, WARM, 360 / PETALS / 4, 0.30, 0.21, 0.065, 0.8)}
  </g>

  <circle cx="{c:.2f}" cy="{c:.2f}" r="{r * 0.20:.2f}" fill="url(#core)"/>
  {rim_svg}
</svg>
'''


def banner(w=320, h=180):
    """The Android TV launcher banner: the mark, and the name beside it.

    A banner is read across a room, from a row of other banners, so it is the name that has to
    survive — the mark is what makes it findable once somebody knows it.
    """
    # Sized from the text rather than the other way round: "chromatrope" is eleven characters, and a
    # banner that crops its own name to "chromatro" is worse than one with no mark on it at all.
    r = h * 0.285
    cx, cy = h * 0.37, h / 2
    text_x = h * 0.75
    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}"
     width="{w}" height="{h}" role="img" aria-label="chromatrope">
  <title>chromatrope</title>
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#17141f"/>
      <stop offset="100%" stop-color="#0b0a10"/>
    </linearGradient>
    <radialGradient id="field" cx="50%" cy="50%" r="50%">
      <stop offset="0%" stop-color="#1a1725"/>
      <stop offset="70%" stop-color="{INK}"/>
      <stop offset="100%" stop-color="#050509"/>
    </radialGradient>
    <radialGradient id="core" cx="50%" cy="50%" r="50%">
      <stop offset="0%" stop-color="#fff6e6"/>
      <stop offset="45%" stop-color="{ACCENT}" stop-opacity="0.85"/>
      <stop offset="100%" stop-color="{ACCENT}" stop-opacity="0"/>
    </radialGradient>
    <radialGradient id="throw" cx="18%" cy="50%" r="85%">
      <stop offset="0%" stop-color="{ACCENT}" stop-opacity="0.16"/>
      <stop offset="100%" stop-color="{ACCENT}" stop-opacity="0"/>
    </radialGradient>
  </defs>

  <rect width="{w}" height="{h}" fill="url(#bg)"/>
  <rect width="{w}" height="{h}" fill="url(#throw)"/>

  <circle cx="{cx:.2f}" cy="{cy:.2f}" r="{r:.2f}" fill="url(#field)"/>
  <g style="mix-blend-mode: screen">
    {disc(cx, cy, r, WARM, 0, 0.46, 0.31, 0.108, 1.0)}
  </g>
  <g style="mix-blend-mode: screen">
    {disc(cx, cy, r, COOL, 360 / PETALS / 2, 0.60, 0.25, 0.075, 0.95)}
  </g>
  <circle cx="{cx:.2f}" cy="{cy:.2f}" r="{r * 0.20:.2f}" fill="url(#core)"/>
  <circle cx="{cx:.2f}" cy="{cy:.2f}" r="{r * 0.955:.2f}" fill="none"
          stroke="{ACCENT}" stroke-opacity="0.5" stroke-width="{r * 0.045:.2f}"/>

  <text x="{text_x:.0f}" y="{h * 0.525:.0f}"
        font-family="ui-sans-serif, system-ui, 'Segoe UI', sans-serif"
        font-size="{h * 0.145:.0f}" font-weight="600" letter-spacing="0.2"
        fill="#efeaf7">chromatrope</text>
  <text x="{text_x:.0f}" y="{h * 0.665:.0f}"
        font-family="ui-sans-serif, system-ui, 'Segoe UI', sans-serif"
        font-size="{h * 0.078:.0f}" letter-spacing="1.4"
        fill="{ACCENT}" fill-opacity="0.8">PHOTO FRAME</text>
</svg>
'''


def find_browser():
    """Whatever can turn an SVG into pixels."""
    for name in ("chromium", "chromium-browser", "google-chrome", "google-chrome-stable"):
        if found := shutil.which(name):
            return [found]
    # Windows, seen from WSL: this is a development machine, not a build server.
    for path in (
        "/mnt/c/Program Files/Google/Chrome/Application/chrome.exe",
        "/mnt/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
    ):
        if pathlib.Path(path).exists():
            return [path]
    return None


def rasterise(svg_text, out_png, size):
    """Render an SVG to a PNG of exactly `size` (w, h), transparent where the SVG is."""
    browser = find_browser()
    if not browser:
        print(f"  ! no browser found; {out_png.name} not written", file=sys.stderr)
        return False

    w, h = size
    with tempfile.TemporaryDirectory() as tmp:
        page = pathlib.Path(tmp) / "page.html"
        page.write_text(
            "<!doctype html><meta charset='utf-8'>"
            "<style>html,body{margin:0;padding:0;background:transparent}"
            f"svg{{display:block;width:{w}px;height:{h}px}}</style>" + svg_text)
        shot = pathlib.Path(tmp) / "out.png"
        subprocess.run(
            browser + ["--headless", "--disable-gpu", "--default-background-color=00000000",
                       f"--window-size={w},{h}", f"--screenshot={shot}", str(page)],
            capture_output=True, check=False)
        if not shot.exists():
            # Windows browsers cannot see a WSL temp path; hand them one they can.
            win_tmp = pathlib.Path("/mnt/c/Windows/Temp/chromatrope-icons")
            win_tmp.mkdir(parents=True, exist_ok=True)
            page2 = win_tmp / "page.html"
            page2.write_text(page.read_text())
            shot2 = win_tmp / "out.png"
            shot2.unlink(missing_ok=True)
            win_page = "file:///C:/Windows/Temp/chromatrope-icons/page.html"
            subprocess.run(
                browser + ["--headless", "--disable-gpu",
                           "--default-background-color=00000000",
                           f"--window-size={w},{h}",
                           r"--screenshot=C:\Windows\Temp\chromatrope-icons\out.png", win_page],
                capture_output=True, check=False)
            if not shot2.exists():
                print(f"  ! rendering failed for {out_png.name}", file=sys.stderr)
                return False
            shot = shot2
        out_png.parent.mkdir(parents=True, exist_ok=True)
        out_png.write_bytes(shot.read_bytes())
    return True


def main():
    ASSETS.mkdir(exist_ok=True)

    icon = mark(512)
    (ASSETS / "icon.svg").write_text(icon)
    (ASSETS / "banner.svg").write_text(banner())
    print("assets/icon.svg, assets/banner.svg")

    for px in (512, 256, 128, 64):
        if rasterise(icon, ASSETS / f"icon-{px}.png", (px, px)):
            print(f"assets/icon-{px}.png")

    # The console and the player both wear it in the browser tab.
    web = ROOT / "brain/internal/httpapi/web"
    if web.is_dir():
        (web / "favicon.svg").write_text(mark(64))
        print("brain/…/web/favicon.svg")

    # Android. The launcher icon is cropped to whatever shape the device likes, so the mark is
    # drawn inside its own safe area rather than out to the edge.
    tv = ROOT / "tv/app/src/main/res"
    if tv.is_dir():
        if rasterise(banner(), tv / "drawable-xhdpi/banner.png", (320, 180)):
            print("tv/…/drawable-xhdpi/banner.png")

        # mdpi through xxxhdpi, at the 48dp launcher size.
        for bucket, scale in (("mdpi", 1), ("hdpi", 1.5), ("xhdpi", 2),
                              ("xxhdpi", 3), ("xxxhdpi", 4)):
            px = int(48 * scale)
            if rasterise(mark(px), tv / f"mipmap-{bucket}/ic_launcher.png", (px, px)):
                print(f"tv/…/mipmap-{bucket}/ic_launcher.png")
            # The adaptive foreground is 108dp with a 72dp safe zone, so the mark occupies two
            # thirds of it and the launcher may crop the rest to any shape it likes.
            fg = int(108 * scale)
            if rasterise(mark(fg, rim=True, bleed=0.66),
                         tv / f"mipmap-{bucket}/ic_launcher_foreground.png", (fg, fg)):
                print(f"tv/…/mipmap-{bucket}/ic_launcher_foreground.png")


if __name__ == "__main__":
    main()

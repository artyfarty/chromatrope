#!/usr/bin/env python3
"""The camera.

Points a headless browser at the demo brain and writes the stills and animations the README uses.

    python3 assets/demo/serve.py &
    python3 assets/demo/shoot.py

Every frame is a separate browser run with a **virtual time budget** rather than a wall-clock sleep,
which is the only reason this is reproducible: virtual time stops while the page is fetching and
advances instantly when it is not, so "eight seconds into the slot" means the same thing on a fast
machine and a slow one, and the pan is at exactly the same place every time. A slideshow shot with
`sleep` is a slideshow shot at whatever the network was doing.

Chrome here is the Windows binary — this repository is developed from WSL — so paths cross a
boundary. See BROWSER and WIN_TMP.
"""

import argparse
import os
import shutil
import subprocess
import sys
import time
from pathlib import Path

from PIL import Image

HERE = Path(__file__).resolve().parent
OUT = HERE.parent / "media"

BROWSER = os.environ.get(
    "CHROMA_BROWSER", "/mnt/c/Program Files/Google/Chrome/Application/chrome.exe")
# Chrome writes where Chrome can write. When it is the Windows binary that is a Windows path, and
# the same directory has to be readable from this side.
WIN_TMP = os.environ.get("CHROMA_WIN_TMP", r"C:\Users\artyfarty\AppData\Local\Temp\chroma-shots")
WSL_TMP = Path(os.environ.get(
    "CHROMA_WSL_TMP", "/mnt/c/Users/artyfarty/AppData/Local/Temp/chroma-shots"))

SIZE = (1920, 1080)


def shoot(url: str, at_ms: int, name: str) -> Image.Image:
    """One frame, `at_ms` virtual milliseconds after the page began.

    Retried when it comes back black. A browser that lost a race with the server produces a
    perfectly valid screenshot of nothing, and one of those in the middle of an animation reads as
    a bug in the product rather than a bug in the camera.
    """
    WSL_TMP.mkdir(parents=True, exist_ok=True)
    target = WSL_TMP / f"{name}.png"

    for attempt in range(3):
        target.unlink(missing_ok=True)
        subprocess.run([
            BROWSER,
            "--headless=new",
            "--disable-gpu",
            "--hide-scrollbars",
            "--force-device-scale-factor=1",
            f"--window-size={SIZE[0]},{SIZE[1]}",
            f"--screenshot={WIN_TMP}\\{name}.png",
            f"--virtual-time-budget={at_ms}",
            url,
        ], capture_output=True, timeout=180)

        for _ in range(40):
            if target.exists() and target.stat().st_size > 0:
                break
            time.sleep(0.25)
        if not target.exists():
            continue
        image = Image.open(target).convert("RGB")
        if not blank(image):
            return image
        print(f"  blank frame at t={at_ms}, retrying", flush=True)

    raise RuntimeError(f"no usable screenshot for {name}: is the demo brain running?")


def blank(image: Image.Image) -> bool:
    """Whether the photograph failed to arrive.

    Measured over the middle of the frame rather than the whole of it. The widgets live in the
    corners and are drawn from data that is already in hand, so a frame whose photograph never
    loaded is still a lit clock over a black rectangle — which the obvious test calls fine.
    """
    w, h = image.size
    middle = image.crop((w // 5, h // 5, w * 4 // 5, h * 4 // 5)).convert("L")
    # Darkness only. Testing for detail as well seemed obvious and was wrong: a portrait shown as a
    # column against a plain studio background is a perfectly good frame with almost nothing in the
    # middle of it, and the camera spent its retries re-taking pictures that were already right.
    return max(middle.resize((32, 32), Image.BILINEAR).getdata()) < 24


def still(url: str, at_ms: int, out: str, width: int = 1280, keep_rows: int = 0):
    image = shoot(url, at_ms, "still")
    if keep_rows:
        # The console is a page, not a screen: a demo library of fourteen photographs leaves the
        # bottom half of a 1080p window empty, and a screenshot mostly of background says less
        # about the product than a shorter one.
        image = image.crop((0, 0, image.width, keep_rows))
    image = image.resize((width, round(width * image.height / image.width)), Image.LANCZOS)
    OUT.mkdir(parents=True, exist_ok=True)
    image.save(OUT / out, quality=86)
    print(f"→ {out}  {image.width}×{image.height}  {(OUT / out).stat().st_size // 1024} kB")


def animate(url: str, frames, out: str, width: int = 800, ms_per_frame: int = 90):
    """An animated WebP.

    WebP rather than GIF because these are photographs: a GIF would have to quantise a sunset to
    256 colours and would still be several times the size. Every renderer that shows this README
    decodes WebP.
    """
    captured = []
    for i, at in enumerate(frames):
        image = shoot(url, at, f"frame-{i:03d}")
        captured.append(image.resize((width, round(width * image.height / image.width)),
                                     Image.LANCZOS))
        print(f"  {out}  {i + 1}/{len(frames)}  t={at / 1000:.1f}s", end="\r", flush=True)
    OUT.mkdir(parents=True, exist_ok=True)
    captured[0].save(OUT / out, save_all=True, append_images=captured[1:],
                     duration=ms_per_frame, loop=0, quality=62, method=4)
    print(f"→ {out}  {width}px  {len(captured)} frames  "
          f"{(OUT / out).stat().st_size // 1024} kB")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=8479)
    parser.add_argument("--only", default="", help="comma-separated shot names")
    args = parser.parse_args()

    base = f"http://localhost:{args.port}"
    wanted = {s for s in args.only.split(",") if s}

    def want(name):
        return not wanted or name in wanted

    if not Path(BROWSER).exists():
        sys.exit(f"no browser at {BROWSER} — set CHROMA_BROWSER")

    # The wall, as somebody walking past it sees it: a photograph, what it is, and the house.
    if want("frame"):
        still(f"{base}/frame?scene=hero", 9_000, "frame.jpg")

    # Filling means panning. Sampled across a whole forty-five-second slot, so what plays back in
    # four seconds is the real travel rather than a sped-up version of a shorter one.
    if want("pan"):
        animate(f"{base}/frame?scene=pan", range(2_000, 44_000, 1_400), "pan.webp")

    # Two portraits, side by side, travelling in opposite directions.
    if want("pair"):
        animate(f"{base}/frame?scene=pair", range(2_000, 44_000, 1_400), "pair.webp")

    # Down opens the source the photograph came from, and the arrows walk along it.
    #
    # Nothing is sampled before two seconds anywhere here. Under a virtual-time budget that small
    # the page has not finished arriving, and the picture is of a player that has not started.
    if want("strip"):
        presses = "3000:down,5000:right,7000:right,9000:right,11000:left"
        animate(f"{base}/frame?scene=strip&press={presses}",
                range(2_200, 14_000, 320), "strip.webp", ms_per_frame=110)

    # The centre key, on a photograph somebody has an opinion about.
    if want("menu"):
        still(f"{base}/frame?scene=menu&press=2000:ok", 4_000, "menu.jpg")

    # The console: the same plan, explained.
    if want("console"):
        still(f"{base}/?scene=hero", 6_000, "console.jpg", width=1280, keep_rows=660)


if __name__ == "__main__":
    main()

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

# How long to let a run go before photographing it. The page has to have started — under a budget
# below about two seconds it has not, and the picture is of a player that has not begun — and the
# shim applies its seek at two, so this is that plus room to draw.
SETTLE_MS = 3_000

# Animations are shown small and smooth rather than large and steppy. What they are of is motion —
# a pan, two portraits drifting apart — and at a given file size the eye takes twenty frames a
# second over more pixels every time. The stills stay large, because a still is about detail.
ANIM_WIDTH = 560
ANIM_MS = 50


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


def budget(moment: str) -> int:
    """How long the run has to be for that moment to arrive at all.

    A seek is applied as soon as the player has started, so those runs are all the same short
    length. A settle happens after a sequence of key presses, so the clock has to reach it.
    """
    kind, _, value = moment.partition("=")
    return SETTLE_MS if kind == "seek" else int(value) + 600


def animate(url: str, moments, out: str, width: int = ANIM_WIDTH, ms_per_frame: int = ANIM_MS):
    """An animated WebP.

    `moments` are query fragments — `seek=12000`, `settle=4700` — each one a separate short browser
    run. WebP rather than GIF because these are photographs: a GIF would have to quantise a sunset
    to 256 colours and would still be several times the size, and every renderer that shows this
    README decodes WebP.
    """
    moments = list(moments)
    captured = []
    for i, moment in enumerate(moments):
        joiner = "&" if "?" in url else "?"
        image = shoot(f"{url}{joiner}{moment}", budget(moment), f"frame-{i:03d}")
        captured.append(image.resize((width, round(width * image.height / image.width)),
                                     Image.LANCZOS))
        print(f"  {out}  {i + 1}/{len(moments)}  {moment}", end="\r", flush=True)

    # Frames the encoder cannot tell apart are dropped by the WebP muxer, silently and unevenly,
    # which is its own kind of stutter. Better to know.
    duplicates = sum(1 for a, b in zip(captured, captured[1:]) if a.tobytes() == b.tobytes())
    if duplicates:
        print(f"  {out}: {duplicates} identical consecutive frames", flush=True)

    # A clip of something moving half a pixel per frame is mostly re-encoded sensor noise, and the
    # encoder settings barely touch it — 929 kB down to 885 for the whole range of them. Length and
    # width are the only real levers, so these are set for quality and the clips are kept short.
    OUT.mkdir(parents=True, exist_ok=True)
    captured[0].save(OUT / out, save_all=True, append_images=captured[1:],
                     duration=ms_per_frame, loop=0, quality=55, method=6, minimize_size=True)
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
    #
    # Every frame is the same short browser run, seeked to a different point in the transition. The
    # obvious way round — one long run per frame, letting virtual time carry the pan there — was
    # what the first version did, and it stuttered: see the note beside `seek` in serve.py.
    # Sampled a frame's length apart, so it plays back at exactly the speed it happens — three
    # seconds out of the middle of a forty-five-second slot, rather than the whole journey.
    #
    # Compressing the lot into three seconds was the obvious thing and it lied about the one
    # property that matters: this is a photo frame, and the pan is meant to be slow enough that
    # nobody catches it moving. There is no reason to show all of a journey whose whole point is
    # that you cannot see it happening.
    if want("pan"):
        start = 18_000
        animate(f"{base}/frame?scene=pan",
                [f"seek={t}" for t in range(start, start + 60 * ANIM_MS, ANIM_MS)], "pan.webp")

    # The pair is the exception: what it is of is the two of them travelling *apart*, and five
    # seconds of that is two portraits standing still. So this one is the whole slot, and the
    # README says so.
    if want("pair"):
        animate(f"{base}/frame?scene=pair", [f"seek={t}" for t in range(0, 45_000, 750)],
                "pair.webp")

    # Down opens the source the photograph came from, and the arrows walk along it.
    #
    # One frame per state rather than a sampling of the motion between them: what the filmstrip is
    # for is stepping, and a picture of a rail caught mid-scroll says less than the step it landed
    # on. Each is settled, so nothing is half-way through anything.
    if want("strip"):
        # The first frame is of the plain slideshow, so nothing may have been pressed by the time
        # its run ends — see budget().
        keys = "down,right,right,right,right,right,left,left,left"
        presses = [3_600 + 1_200 * i for i in range(len(keys.split(",")))]
        script = ",".join(f"{at}:{k}" for at, k in zip(presses, keys.split(",")))
        animate(f"{base}/frame?scene=strip&hold=30000&press={script}",
                ["settle=2400"] + [f"settle={at + 500}" for at in presses],
                "strip.webp", ms_per_frame=450)

    # The centre key, on a photograph somebody has an opinion about.
    if want("menu"):
        still(f"{base}/frame?scene=menu&press=2000:ok", 4_000, "menu.jpg")

    # The console: the same plan, explained.
    if want("console"):
        still(f"{base}/?scene=hero", 6_000, "console.jpg", width=1280, keep_rows=660)


if __name__ == "__main__":
    main()

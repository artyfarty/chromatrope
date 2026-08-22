#!/usr/bin/env python3
"""A brain with nobody's photographs in it.

The screenshots and animations in the README are the real player — the same `player.js` and
`player.css` the television loads — driven by a plan this script invents from public-domain
photographs. Nothing personal goes near the repository, and the pictures in the documentation are
what the thing actually draws rather than a mock-up of it.

    python3 assets/demo/serve.py [--port 8479]

It serves the brain's embedded web assets straight off disk, so editing the player and re-shooting
are the same loop. See shoot.py for the camera.

It is also where the player gets held still. A fake brain that answers instantly, a coin that always
lands the same way and a way to press buttons is most of what a check needs, and none of it involves
a television, a Home Assistant or anybody's photographs. Query parameters, on either document:

    scene=<name>   which photographs the plan opens with — see SCENES
    lamp=whites    pose the light widget's scenes; see WHITE_SCENES for what that is for
    press=<ms:key,…>   virtual milliseconds, then a remote key
    tab=<name>     which console tab to open on
    signin         fill the login form and submit it
    seek/settle/hold   where in the slot to photograph — see DEMO_JS

Every widget command the player sends is written to `document.body.dataset.sent`, so a run under
`chrome --dump-dom` shows what a tile *said* and what it *sent* side by side. Those are two different
facts, and a check that reads only the screen cannot see them disagree.
"""

import argparse
import json
import os
import sys
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from PIL import Image

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
WEB = REPO / "brain" / "internal" / "httpapi" / "web"
CACHE = Path(os.environ.get("CHROMA_DEMO_CACHE", "/tmp/chroma-demo"))
UA = "chromatrope-docs/0.1 (local documentation build)"

PHOTOS = {p["id"]: p for p in json.loads((HERE / "photos.json").read_text())}

ALBUMS = {
    "coast":     "Aegean, in July",
    "portraits": "Portraits",
    "night":     "Cities after dark",
}

# The scenes the camera knows how to point at. Each names the photographs the plan opens with, so a
# shot is reproducible rather than a matter of catching the slideshow at the right moment.
SCENES = {
    "hero":  ["coast-1", "night-1", "night-3", "coast-2"],
    # A portrait on a landscape screen: covered, and revealed top to bottom. A photograph whose top
    # and bottom are different places, or there is nothing to see happening.
    "pan":   ["portrait-6", "coast-1", "night-3"],
    "pair":  [("portrait-1", "portrait-2"), "coast-1", "night-3"],
    # Opens on the earliest photograph in a source, so the arrows walk forward through it.
    "strip": ["portrait-5", "coast-1", "night-3"],
    "menu":  ["coast-1", "night-3", "night-1"],
}


# ---- the pictures ---------------------------------------------------------

def rendition(photo_id: str, size: str) -> bytes:
    """A preview or a thumbnail, fetched once and kept. Immich's own two sizes, near enough."""
    edge = 320 if size == "thumbnail" else 1600
    path = CACHE / f"{size}-{photo_id}.jpg"
    if not path.exists():
        original = CACHE / f"orig-{photo_id}"
        if not original.exists():
            CACHE.mkdir(parents=True, exist_ok=True)
            # Through the API's rendered thumbnail rather than the original, because Wikimedia asks
            # for exactly that and will rate-limit anyone who does not — and 1600 pixels is what
            # Immich's own preview is anyway. The manifest keeps the *original* dimensions, so the
            # plan says what a real library would say and the pan arithmetic is the real one.
            api = ("https://commons.wikimedia.org/w/api.php?action=query&format=json"
                   "&prop=imageinfo&iiprop=url&iiurlwidth=1600&titles="
                   + urllib.parse.quote(PHOTOS[photo_id]["file"]))
            request = urllib.request.Request(api, headers={"User-Agent": UA})
            with urllib.request.urlopen(request, timeout=60) as response:
                page = next(iter(json.load(response)["query"]["pages"].values()))
            source = page["imageinfo"][0].get("thumburl") or page["imageinfo"][0]["url"]
            request = urllib.request.Request(source, headers={"User-Agent": UA})
            with urllib.request.urlopen(request, timeout=240) as response:
                original.write_bytes(response.read())
        image = Image.open(original).convert("RGB")
        scale = edge / max(image.size)
        if scale < 1:
            image = image.resize((round(image.width * scale), round(image.height * scale)),
                                 Image.LANCZOS)
        image.save(path, quality=88)
    return path.read_bytes()


# ---- the plan -------------------------------------------------------------

def slot(entry):
    """One slot, in the shape docs/brain-api.md describes."""
    companion = None
    if isinstance(entry, tuple):
        entry, companion = entry
    photo = PHOTOS[entry]

    out = {
        "asset_id": photo["id"],
        "source": ALBUMS[photo["album"]],
        "source_key": photo["album"],
        "pool": "album",
        "burst": 1,
        "taken_at": photo["taken_at"],
        "city": photo["city"],
        "country": photo["country"],
        "width": photo["width"],
        "height": photo["height"],
        "portrait": photo["height"] > photo["width"],
        "faces": photo.get("faces", []),
        "media": {
            "preview": f"/media/{photo['id']}?size=preview",
            "thumbnail": f"/media/{photo['id']}?size=thumbnail",
        },
        "why": {"source_share": 0.31, "burst": 1, "passed": [
            {"source": "Cities after dark", "reason": "shown 4 hours ago"},
        ]},
    }
    if companion:
        other = PHOTOS[companion]
        out["companion"] = {
            "asset_id": other["id"],
            "taken_at": other["taken_at"],
            "width": other["width"],
            "height": other["height"],
            "faces": other.get("faces", []),
            "media": {
                "preview": f"/media/{other['id']}?size=preview",
                "thumbnail": f"/media/{other['id']}?size=thumbnail",
            },
        }
    return out


def plan(scene: str):
    opening = SCENES.get(scene, SCENES["hero"])
    rest = [p for p in PHOTOS if p not in {e[0] if isinstance(e, tuple) else e for e in opening}]
    return {
        "version": 1,
        "renderer": "demoo0demoo0",
        "frame": frame(scene),
        "slots": [slot(e) for e in opening] + [slot(p) for p in rest],
        "diagnostics": {
            "pool_assets": len(PHOTOS), "buckets": len(ALBUMS), "moments": len(PHOTOS),
            "excluded_recent": 3, "excluded_similar": 1, "excluded_disliked": 0,
            "paired": 1, "paired_for_fit": 1, "dropped_duplicates": 0, "dropped_screenshots": 0,
            "distinct_sources": len(ALBUMS), "seed": 42, "library_age_ms": 1200,
            "timings_ms": {"library": 4, "history": 1, "similarity": 6, "draw": 3,
                           "faces": 2, "pairs": 1, "total": 17},
        },
    }


def frame(scene: str = ""):
    settings = {
        "engine": "web",
        "dwell": "45s", "transition": "fade", "transition_time": "1.5s",
        "motion": "kenburns", "motion_amount": 0.08,
        "fit": "auto", "fill_max_scale": 3,
        "face_bias": "end", "face_bias_window": 0.55,
        "pan_max_upscale": 1.5, "pan_min_width": 0.55,
        "pair_mode": "needed", "pair_portraits": 0.5, "pair_min_distance": 0.15,
        "pair_reach": "near", "backdrop": "blur",
        "show_source": True, "show_date": True, "show_place": True,
        "overlay_drift": True, "drift_amplitude": 24, "drift_period": "4m0s",
        "edge_margin": 2.5, "widget_background": 0,
        "widgets": [
            {"id": "caption", "type": "caption", "slot": "bottom-left", "scale": 1},
            {"id": "clock", "type": "clock", "slot": "top-right", "scale": 1},
            {"id": "climate-1", "type": "climate", "slot": "top-left", "scale": 1,
             "entity": "climate.living_room", "arrows": "temperature"},
            {"id": "light-1", "type": "light", "slot": "top-left", "scale": 1,
             "entity": "light.kitchen", "arrows": "scene"},
        ],
    }
    # Aiming the pan at a face is the default, and it works by *not* travelling far — the point of
    # the window is to keep the subject on screen for the whole slot. That is the wrong setting for
    # a picture of the travel itself, so the shot of the reveal is taken with the bias off, which is
    # a setting somebody may well prefer anyway.
    if scene == "pan":
        settings["face_bias"] = "off"
    # A pair still arrives on its faces, but over the whole travel rather than a window of it —
    # otherwise the two barely move and the one thing the shot is of, which is that they move
    # *apart*, cannot be seen.
    if scene == "pair":
        settings["face_bias_window"] = 1
    return settings


# A lamp whose scenes are all the same colour at different levels — the Hue white presets, near
# enough. Not what the documentation photographs; what a check poses the lamp as.
#
# Colour alone cannot tell these four apart, so brightness is the only thing that can, and that makes
# this the shape of scene set that catches a frame overlaying half a scene onto a tile: the press
# says "this colour" and leaves the level at whatever the lamp is doing, and the nearest match to
# that half-and-half is the scene the lamp is *leaving*. The tile then names one scene while the
# command activates another, which is exactly the fault this was written to hold still.
WHITE_SCENES = [
    {"entity": "scene.kitchen_concentrate", "name": "Concentrate", "turns_on": True,
     "colour": "#fff3e0", "brightness": 100},
    {"entity": "scene.kitchen_energize", "name": "Energize", "turns_on": True,
     "colour": "#f2f6ff", "brightness": 100},
    {"entity": "scene.kitchen_read", "name": "Read", "turns_on": True,
     "colour": "#ffe4c4", "brightness": 80},
    {"entity": "scene.kitchen_relax", "name": "Relax", "turns_on": True,
     "colour": "#ffd39b", "brightness": 40},
]


def widgets(lamp: str = ""):
    """What a house looks like from the brain. Invented, and obviously so."""
    if lamp == "whites":
        out = widgets()
        tile = out["tiles"]["light.kitchen"]
        tile["scenes"] = WHITE_SCENES
        tile["colour"], tile["brightness"] = "#ffd39b", 40   # sitting on Relax
        return out
    return {
        "configured": True,
        "tiles": {
            "climate.living_room": {
                "entity": "climate.living_room", "domain": "climate", "name": "Living room",
                "available": True, "current": 21.4, "target": 22.0, "step": 0.5,
                "min_temp": 5, "max_temp": 30, "status": "heating", "active": True,
                "mode": "heat", "preset": "comfort",
                "hvac_modes": ["off", "heat", "auto"],
                "preset_modes": ["eco", "comfort", "boost"],
            },
            "light.kitchen": {
                "entity": "light.kitchen", "domain": "light", "name": "Kitchen",
                "available": True, "on": True, "brightness": 62, "colour": "#ffb45a",
                "status": "on", "active": True,
                "scenes": [
                    {"entity": "scene.kitchen_off", "name": "Everything off", "turns_on": False},
                    {"entity": "scene.kitchen_warm", "name": "Warm evening", "turns_on": True,
                     "colour": "#ffb45a", "brightness": 62},
                    {"entity": "scene.kitchen_read", "name": "Reading", "turns_on": True,
                     "colour": "#ffe9c4", "brightness": 100},
                    {"entity": "scene.kitchen_night", "name": "Night", "turns_on": True,
                     "colour": "#5f6ede", "brightness": 12},
                ],
            },
        },
    }


def verdicts():
    """A few opinions from the sofa, so the tab that lists them has something in it."""
    said = list(PHOTOS)[:4]
    return [
        {"asset_id": photo_id, "verdict": "dislike" if i % 2 else "like",
         "device": "living-room", "at": f"2026-08-2{i}T21:40:00+03:00",
         "thumbnail": f"/media/{photo_id}?size=thumbnail", "in_pool": i != 3,
         "city": PHOTOS[photo_id]["city"], "country": PHOTOS[photo_id]["country"]}
        for i, photo_id in enumerate(said)
    ]


def strip(source_key: str, asset_id: str):
    """The source this photograph came from, in capture order."""
    frames = [slot(p["id"]) for p in PHOTOS.values() if p["album"] == source_key]
    frames.sort(key=lambda f: f["taken_at"])
    at = next((i for i, f in enumerate(frames) if f["asset_id"] == asset_id), 0)
    return {"frames": frames, "at": at}


# ---- the rest of the console's world --------------------------------------

def status():
    return {
        "viewers": ["you"], "all_users": False, "albums": len(ALBUMS),
        "pool_assets": len(PHOTOS),
        "portraits": sum(1 for p in PHOTOS.values() if p["height"] > p["width"]),
        "library_taken_at": "2026-08-22T20:00:00+03:00",
        "media": {"disk": True, "api": False},
        "history": {"plays": 812, "assets": 604, "devices": 2,
                    "latest": "2026-08-22T21:58:00+03:00"},
        "media_cache": {"items": 41, "bytes": 38_112_400},
        "screens": [{"device": "living-room", "width": 1920, "height": 1080, "dpr": 1,
                     "physical_width": 1920, "physical_height": 1080,
                     "seen": "2026-08-22T21:58:00+03:00"}],
    }


def albums():
    out = []
    for key, name in ALBUMS.items():
        members = [p for p in PHOTOS.values() if p["album"] == key]
        out.append({
            "id": key, "name": name, "assets": len(members) * 37,
            "spread_days": 2 if key == "coast" else 900,
            "latest": max(p["taken_at"] for p in members),
            "cover": f"/media/{members[0]['id']}?size=thumbnail",
            "event": key == "coast", "selected": True,
        })
    return out


def buckets():
    out = []
    for key, name in ALBUMS.items():
        members = [p for p in PHOTOS.values() if p["album"] == key]
        out.append({
            "key": key, "name": name, "kind": "album", "assets": len(members) * 37,
            "moments": len(members) * 9, "counted_moments": len(members) * 6.2,
            "exempt": False, "spread_days": 2 if key == "coast" else 900,
            "weight": len(members) * 6.2, "share": 1 / len(ALBUMS),
            "manual": 1, "event": key == "coast",
        })
    return out


def people():
    return [
        {"id": "p1", "name": "Somebody", "assets": 214, "share": 0.19, "weight": 1,
         "face": "/media/demo-14?size=thumbnail"},
        {"id": "p2", "name": "Somebody else", "assets": 96, "share": 0.08, "weight": 1,
         "face": "/media/demo-06?size=thumbnail"},
        {"id": "p3", "name": "A third person", "assets": 41, "share": 0.03, "weight": 0,
         "face": "/media/demo-07?size=thumbnail"},
    ]


def settings():
    return {
        "history_window": "72h", "size_exponent": 0.45, "event_spread_days": 3,
        "event_damping": 0.5, "exempt_album_pattern": "^film ",
        "cluster_gap": "2m", "cluster_span": "10m", "cluster_max": 12,
        "diversity": {"enabled": True, "threshold": 0.12},
        "album_weights": {}, "person_weights": {},
        "sources": {"use_albums": True, "album_ids": [], "favorites": True, "rated": False,
                    "recent_by": "taken", "recent_days": 30, "recent_weight": 0.5,
                    "favorite_weight": 1.5, "rated_weight": 1.0,
                    "exclude_duplicates": True, "exclude_screenshots": True},
    }


ROUTES = {
    "/api/devices": lambda q: {"devices": [], "pending": []},
    "/api/status": lambda q: status(),
    "/api/albums": lambda q: albums(),
    "/api/buckets": lambda q: buckets(),
    "/api/people": lambda q: people(),
    "/api/settings": lambda q: settings(),
    "/api/frame": lambda q: frame(),
    "/api/widgets": lambda q: widgets(q.get("lamp", "")),
    "/api/verdicts": lambda q: verdicts(),
    "/api/users": lambda q: [{"id": "u1", "name": "you", "email": "", "admin": True}],
    # Nothing configured, which is the interesting case: it is what a sidecar beside Immich looks
    # like out of the box, and the case in which the cards used to be inert.
    "/api/immich": lambda q: {"public_url": ""},
    "/api/hass": lambda q: {"url": "http://home-assistant.invalid:8123", "has_token": True,
                            "reachable": True},
    "/api/hass/entities": lambda q: [],
}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass  # the shooter's output is the interesting one

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(length)
        # Signing in always works here. This stands in for the real thing so the console's own
        # login can be exercised without an Immich server and without anybody's password.
        if self.path.split("?")[0] == "/api/session":
            return self.json({"user": "demo@example.invalid", "name": "Demo"})
        self.send_response(204)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        path, _, query = self.path.partition("?")
        params = dict(p.split("=", 1) for p in query.split("&") if "=" in p)

        if path in ("/api/plan", "/api/next"):
            return self.json(plan(params.get("scene", "hero")))
        if path == "/api/strip":
            return self.json(strip(params.get("source", "film"), params.get("asset_id", "")))
        if path in ROUTES:
            return self.json(ROUTES[path](params))
        if path == "/api/session":
            # Signed in, unless the camera asked to see the door.
            if "locked" in params:
                self.send_response(401)
                body = b'{"error":"not signed in","first_run":true}'
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                return self.wfile.write(body)
            return self.json({"user": "demo@example.invalid", "name": "Demo"})

        if path.startswith("/api/"):
            # Including /api/events. The player would hold that stream open forever, and a headless
            # browser measuring virtual time would then never decide the page had settled.
            return self.send_error(404)

        if path.startswith("/media/"):
            photo_id = path[len("/media/"):]
            if photo_id not in PHOTOS:
                return self.send_error(404)
            return self.blob(rendition(photo_id, params.get("size", "preview")), "image/jpeg")

        if path == "/demo.js":
            return self.blob(DEMO_JS.encode(), "application/javascript")
        if path in ("/", "/index.html"):
            return self.document("index.html")
        if path == "/frame":
            return self.document("frame.html")

        asset = (WEB / path.lstrip("/")).resolve()
        if not str(asset).startswith(str(WEB)) or not asset.is_file():
            return self.send_error(404)
        types = {".js": "application/javascript", ".css": "text/css",
                 ".svg": "image/svg+xml", ".html": "text/html"}
        return self.blob(asset.read_bytes(), types.get(asset.suffix, "application/octet-stream"))

    def document(self, name):
        """The brain's own page, with the camera's shim spliced in ahead of the player."""
        html = (WEB / name).read_text()
        html = html.replace('<script src="/common.js"></script>',
                            '<script src="/demo.js"></script>\n'
                            '<script src="/common.js"></script>', 1)
        return self.blob(html.encode(), "text/html; charset=utf-8")

    def json(self, value):
        self.blob(json.dumps(value).encode(), "application/json")

    def blob(self, body: bytes, kind: str):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)


# Runs before the player does, and only ever here.
#
# Three things a camera needs that a television does not: a coin that always lands the same way, so
# a photograph does not pan left in one frame and right in the next; no event stream, because a
# browser measuring virtual time would wait on it forever; and a way to press buttons.
DEMO_JS = r"""
(function () {
    const args = new URLSearchParams(location.search);

    let seed = (parseInt(args.get('seed') || '7', 10) * 2654435761) >>> 0 || 1;
    Math.random = function () {
        seed ^= seed << 13; seed >>>= 0;
        seed ^= seed >>> 17;
        seed ^= seed << 5; seed >>>= 0;
        return seed / 4294967296;
    };

    // Enough of an EventSource to be ignored. It has to answer addEventListener, because the
    // player wires four handlers onto it and a throw there takes the whole start-up with it.
    window.EventSource = function () {
        this.addEventListener = function () {};
        this.removeEventListener = function () {};
        this.close = function () {};
    };

    // "1500:down,2600:right,3700:right" — virtual milliseconds, then a key.
    for (const step of (args.get('press') || '').split(',').filter(Boolean)) {
        const [at, key] = step.split(':');
        setTimeout(() => window.frameKey && window.frameKey(key), Number(at));
    }

    // Where in the slot to photograph it.
    //
    // Not by letting the clock run there. A headless browser advancing virtual time renders the
    // page at its own cadence, so a transition sampled every 1.4 seconds of virtual time lands on
    // the same rendered position twice in every three tries — which in an animation reads as a
    // stutter in the product rather than in the camera. Measured: steps of 9.8 grey levels and
    // 0.0, alternating, never anything between.
    //
    // So the transition is seeked instead of waited for. It is the real one, still driven by the
    // real stylesheet; it is simply asked what it looks like at a given moment, which is a thing
    // the animation API exists to answer.
    // seek=<ms>    where in the slot to hold the transitions, applied once the player has started
    // settle=<ms>  at that moment instead, run every finite animation to its end — for shots of a
    //              state somebody pressed their way into, where the interesting thing has already
    //              happened and any motion left is the interface catching up
    // hold=<ms>    where a settle leaves the long ones. The pan starts deliberately away from its
    //              subject and arrives on it, so the start of the travel is the least flattering
    //              instant of every photograph, and it is the one a naive settle would pick.
    const seek = args.get('seek');
    const settle = args.get('settle');
    const hold = Number(args.get('hold') || 1500);
    if (seek !== null || settle !== null) {
        setTimeout(() => {
            for (const animation of document.getAnimations()) {
                animation.pause();
                const timing = animation.effect ? animation.effect.getComputedTiming() : {};
                const endless = timing.activeDuration === Infinity;
                // Only the long ones are worth seeking: the pan, which lasts a whole slot, and the
                // burn-in drift, which lasts minutes. The short ones are start-up business — a
                // photograph fading in over .45s, a layer crossing over — and seeking those to the
                // same instant means photographing a picture that has not appeared yet.
                if (endless || (timing.duration || 0) > 5000) {
                    // A settle is about the interface catching up, not about the photograph
                    // finishing its journey: running a forty-six-second pan to its end would show
                    // every frame at the far edge of its own travel, which is not what a slideshow
                    // looks like at any moment anybody would see it.
                    animation.currentTime = seek !== null ? Number(seek) : hold;
                    continue;
                }
                // Asking an endless animation to finish is an error rather than a no-op.
                try { animation.finish(); } catch (e) { /* leave it paused where it is */ }
            }
        }, seek !== null ? 2000 : Number(settle));
    }

    // Which console tab to open on. The console remembers the last one in localStorage, which a
    // fresh headless profile never has, so without this every shot of the console is of Preview.
    const tab = args.get('tab');
    if (tab) {
        window.addEventListener('load', () => setTimeout(() => {
            if (window.selectTab) selectTab(tab); else console.log('DEMO no tabs on the page');
        }, 300));
    }

    // Types into the login form and presses the button, so that the console's own door can be
    // exercised by a camera that has no hands.
    if (args.has('signin')) {
        window.addEventListener('load', () => setTimeout(() => {
            const form = document.getElementById('gate-form');
            if (!form) return console.log('DEMO no gate on the page');
            document.getElementById('gate-email').value = 'demo@example.invalid';
            document.getElementById('gate-password').value = 'whatever';
            console.log('DEMO submitting');
            form.requestSubmit
                ? form.requestSubmit()
                : document.getElementById('gate-go').click();
        }, 800));
    }

    // Bound, because fetch called with the wrong `this` is an illegal invocation and the player's
    // only symptom would be a black rectangle.
    const original = window.fetch.bind(window);
    // Both are asked for by path, so they have to travel with the request: which photographs the
    // plan opens with, and how the lamp is posed.
    const pose = ['scene', 'lamp'].filter((k) => args.get(k))
        .map((k) => k + '=' + encodeURIComponent(args.get(k))).join('&');
    window.fetch = (input, init) => {
        // Every widget command the player sends, written where --dump-dom will show it. What a tile
        // *says* and what it *sends* are two different facts, and the whole class of bug here is
        // them disagreeing — so a check that reads only the screen cannot see it.
        if (typeof input === 'string' && input === '/api/widgets/command') {
            const body = JSON.parse((init && init.body) || '{}');
            const sent = document.body.dataset.sent || '';
            document.body.dataset.sent = sent + (sent ? ',' : '') + (body.mode || body.action);
        }
        if (pose && typeof input === 'string' && input.startsWith('/api/')) {
            input += (input.includes('?') ? '&' : '?') + pose;
        }
        return original(input, init);
    };
})();
"""


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=8479)
    args = parser.parse_args()

    if not WEB.is_dir():
        sys.exit(f"no player to serve: {WEB} is missing")
    print(f"demo brain on http://127.0.0.1:{args.port}  ({len(PHOTOS)} photographs)")
    ThreadingHTTPServer(("0.0.0.0", args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()

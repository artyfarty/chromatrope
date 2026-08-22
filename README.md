<div align="center">

<img src="assets/icon-256.png" alt="" width="112" height="112">

# chromatrope

**An Android TV photo frame for a self-hosted [Immich](https://immich.app) library —
with a brain that decides what is worth showing.**

</div>

![The frame: a photograph, the caption, the clock, and two Home Assistant tiles](assets/media/frame.jpg)

Most photo frames shuffle. A shuffle over twenty thousand photographs is mostly the album you took
four hundred pictures in, mostly the same four seconds of a burst, and mostly the same faces. This
one has opinions about that — and a browser UI where every one of them is a number you can turn.

**[Install it →](docs/installation.md)**

---

## What it does

### Filling the screen means panning across it

A portrait on a landscape screen is either a column between two margins or a crop of a third of
itself. So it is scaled until it covers, and revealed over the length of the slot — the whole
photograph, seen exactly once. The travel is the overflow itself, not an arbitrary percentage.

![A portrait being revealed downward, at the speed it actually happens](assets/media/pan.webp)

*Three seconds out of a forty-five-second slot, at the speed it actually happens. It is supposed to
be slow enough that nobody catches it moving.*

- **Aim the pan at a face**, at the start or the end of it, over as much or as little of the
  photograph as you like. Face boxes arrive already normalised: Immich's live in a different
  coordinate system from the asset, and about a third of any real library hides that
  ([why](docs/portrait-rendering.md)).
- **A resolution cap.** A photograph too small to fill the screen is not blown up past it; it plays
  in a narrower column instead. Old phones and astrophotography stop looking like mistakes.
- **Cross-fades, thumbhash placeholders, EXIF orientation repaired** on the way past rather than on
  the playback path.

### Two portraits, side by side

From the same moment, the neighbour in time, or anywhere in the album — panning in opposite
directions, so it reads as two photographs rather than one wide one sliding past.

![Two portraits side by side, panning in opposite directions](assets/media/pair.webp)

*A whole slot this time, at fifteen times the speed — otherwise there is nothing to see, which is
rather the point of the one above.*

Three modes: never, only where one photograph could not have filled the screen on its own, or that
plus a probability. A partner the embeddings say is a near-duplicate is refused, because two
near-identical portraits read as a rendering fault rather than a diptych.

### Choosing what to show

- **Bursts collapse into one slot.** Fourteen frames of the same instant is one photograph as far as
  a wall is concerned. Configurable gap, span and count; albums matching a pattern opt out, for
  bulk-digitised film whose timestamps cannot be trusted.
- **Album size buys airtime sub-linearly.** An exponent between "every album equal" and "big albums
  dominate", because both extremes are wrong. Default: ten times bigger, three times the airtime.
- **Events are damped against collections.** An album spanning one afternoon is one thing that
  happened; an album spanning ten years is a curated set. They should not compete on volume.
- **Visual near-duplicates are passed over** using Immich's own CLIP embeddings — the same view
  photographed on five separate trips is years apart and seconds alike, which no amount of temporal
  clustering can see.
- **Face balancing.** Somebody photographed two thousand times and somebody photographed forty are
  not equally likely to come up, and left alone the wall becomes a portrait of whoever holds the
  camera least. Inverse-frequency weighting against the *median* participant, including
  "photographs of no one", which is usually the largest group.
- **Playback history is shared across every screen in the house**, so two frames do not show the
  same photograph minutes apart.
- **Per-album and per-person multipliers**, where zero means never — a ban is the bottom of a scale
  rather than a separate list with its own rules.
- **Pools beyond albums**: favourites, star ratings, recent uploads, each with its own weight.
  Duplicates and screenshots dropped, with the counts shown.
- **Multi-user libraries**: the frame shows the library *as seen by* one or several Immich accounts,
  including partner sharing.

[The whole value system →](docs/selection-model.md)

### From the sofa

**Down** opens a filmstrip through the *source* the photograph came from — the album, in capture
order, including the burst frames clustering collapsed into one slot.

![The filmstrip: browsing the album a photograph came from](assets/media/strip.webp)

It is a control that appears at the bottom, not another view: opening and closing it does not restart
the photograph or its pan, and the frame you stop on plays out as though the slideshow had chosen it.

**Centre** opens the action menu — *never show this again* (immediate, everywhere, and re-plans every
screen in the house), *like*, or ban a face in it, with a picker showing the faces themselves.

![The action menu over a photograph](assets/media/menu.jpg)

**Up** hands the pad to the widgets: navigate the corners, adjust what is there, and the slideshow
keeps running throughout. **Back** or inactivity returns to just watching.

### Widgets over the photograph

- **Any number per corner**, stacked, laid out within that quarter of the screen.
- **Thermostats and lights** from Home Assistant: name, current and target temperature, and what the
  unit is *actually doing* — `hvac_action`, not `hvac_mode`, because a radiator at its setpoint and a
  radiator switched off read identically on a wall and must not here.
- **Scene stepping**: arrows walk a light's scenes, drawn as a bulb in the colour that scene makes
  *that* light, with the name auto-fitted underneath.
- **Per-widget arrow actions**: a radiator wants its setpoint, a colour lamp wants its scenes, an air
  conditioner driven by preset wants neither.
- **Clock, date and the photo caption** — source, date and place, with both dates shown when a pair
  spans two days.
- **Burn-in protection** that mirrors per corner and only ever drifts *inward*, so the configured
  margin is the closest an overlay ever comes to an edge rather than its average.
- Commands are bounded by an allowlist of **what somebody deliberately put on a frame**. That is the
  whole authorisation model, and it is one a person can see.

[Widgets and Home Assistant →](docs/widgets.md)

### The console

A browser UI, embedded in the binary, on the same port.

![The console: the real plan, with every slot explaining itself](assets/media/console.jpg)

- **Preview** — the real player running the real plan, so tuning in a browser means something about
  the television. Every slot says which source it came from, what share of the draw that source has,
  and what the sampler turned down on the way here.
- **Albums** — pick them, weight them, see cover, size and date.
- **Overlay** — arrange widgets into corners, pick entities from Home Assistant's own list.
- **Weights** — every source the sampler draws from, with its assets, moments, temporal spread and
  resulting share. This is what makes the weighting arguable rather than mysterious.
- **Faces** — everyone in the pool, or everyone in the library, with a multiplier each.
- **Screens** — what has been let in, and what is asking to be.
- **Kept & binned**, and **Settings**, clamped on write.

Changes reach every screen over server-sent events in seconds. So do new versions of the player
itself: the plan carries a hash of the embedded web assets, and a screen that notices it has changed
reloads. Deploying the brain is the whole of deploying the renderer.

### A fallback renderer for weaker screens

The player is a web page, which is why it can be what it is: the look is developed in a browser and
reaches every screen the moment the brain restarts. It costs 18 ms a frame and 493 MB on a Shield
against a 16.7 ms budget — fine to look at there, dropping nothing, and more than some hardware has.

So the app also carries a **native renderer**, drawing the scene itself with no dependencies at all
— 5 ms a frame and 362 MB on the same device — and one setting in the brain says which a screen
should use. It is deliberately and permanently the smaller of the two: photographs, pairs, the pan,
the backdrop, the caption, the clock, and no Home Assistant tiles, Grafana panels or filmstrip.
Where they overlap they agree, because the pan is a line-for-line port with tests either side.

[Which renderer, and why →](docs/adr/0001-rendering-engine.md)

### Who may do what

The console is entered with your **Immich administrator account** — the same one you administer the
photo library with. There are no accounts here: the server whose photographs these are already knows
who is allowed, so it is asked, and non-administrators are refused.

A television cannot be typed into, so **a new screen shows an eight-character code** and somebody
approves it in the console. It then holds a token of its own — not anybody else's credential — that
plays photographs and nudges the widgets already on its frame, and nothing more. Revoking it in
**Screens** stops that screen on its very next request.

The brain is locked from its first start; there is no window where it is not.
[The whole model →](docs/authorisation.md)

### When things break

The NAS reboots.

- The TV plays from its **local cache** and says so quietly rather than showing an error. The native
  renderer writes down the last plan it was given, so a cold start with no brain at all is still the
  evening's photographs.
- The brain reads Immich's **database first and its HTTP API as a fallback** — two transports behind
  one interface, so a schema that moved is not the end of the slideshow.
- A **startup schema guard** fails loudly rather than silently returning nothing, because Immich's
  schema is internal and unversioned.
- Media bytes are read **straight off the mounted volume**: no API key, no network hop, and the frame
  keeps playing while `immich_server` restarts.

---

## The two halves

| | |
| --- | --- |
| **`brain/`** — a Go service beside Immich | Decides **what** to show. Reads Immich's Postgres (read-only, always), assembles pools, clusters bursts, weights sources, remembers what has played, and serves both the screens and the console. One static binary; the whole admin UI is embedded in it. |
| **`tv/`** — an Android TV app | Decides nothing. Renders **how** it is shown, keeps a local cache, and holds no credentials at all. Runs as a screensaver or as an ordinary app. |

The seam is a JSON render plan. A screen never talks to Immich, Home Assistant or anything else —
only to the brain. That is what lets a television in a living room be treated as untrusted.

## Installing

The brain is a sidecar in its own compose project, joined to Immich's network. It needs three things
from the host and nothing else: a **read-only** Postgres role, Immich's media volume mounted
**read-only**, and a directory of its own.

```sh
cp brain/config.example.yaml deploy/config.yaml   # fill it in, chmod 0600
cp deploy/env.example deploy/.env                 # Immich's upload location, network, port
cd deploy && docker compose up -d --build
```

**[The full walkthrough — the database role, the mount, the television →](docs/installation.md)**

**Without a television**, `GET /frame` is the whole player as its own document: any browser in the
house is a photo frame. There is also a CLI, for looking at a library without a screen:

```sh
brain users                  # the accounts on the Immich server
brain probe                  # pools, albums, faces, oddities
brain plan -n 20 -seed 42    # draw a plan and explain it
brain serve
```

## Layout

```
brain/          the Go service
  internal/
    immich/     the library as the selection model sees it, and both transports
    selection/  clustering, weighting, sampling, face balance, pairing
    playlist/   library -> slots; the seam between "what" and "how"
    hass/       Home Assistant: reading, and the bounded acting
    httpapi/    the HTTP surface, and the embedded console and player
    store/      our own state: history, verdicts, tuned settings
tv/             the Android TV client — the shell, and the native renderer in scene/
docs/           design notes, findings, and decisions with their losing alternatives
assets/         the mark, and the demo harness the screenshots above come from
```

Everything worth knowing that is not obvious from the code is in [`docs/`](docs/index.md) — API
quirks, the coordinate-system trap, measured numbers, and why each decision went the way it did.

## Conventions

- **Immich's database is read-only, always.** Every reference to its schema stays inside the
  schema-mapping package, behind a startup guard.
- **The TV client holds no secrets of anybody else's.** Immich, Home Assistant and Grafana
  credentials live in the brain alone; a screen carries only its own token, which an administrator
  issued and can revoke.
- **Configuration comes from files**, never from hardcoded values, and environment variables only
  where a platform leaves no alternative.
- **Anything read from the database must also be expressible over the HTTP API**, so the fallback
  transport stays honest.

## About the pictures above

They are the real player, not mock-ups — but the photographs are not anybody's. They are public
domain, from Wikimedia Commons, listed with their sources in
[`assets/demo/photos.json`](assets/demo/photos.json), and the harness that serves them to the player
and photographs the result is [`assets/demo/`](assets/demo).

## Support

If this is useful to you:

| | |
| --- | --- |
| ETH / Polygon | `0x7c888B61286Ea00E01e2b6979A2265588f7dfDaA` |
| TRON | `TFMuwm3zz5a5uDFUMei9tCUeUYCQNEuQTt` |

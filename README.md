<div align="center">

<img src="assets/icon-256.png" alt="" width="128" height="128">

# chromatrope

**An Android TV photo frame with an [Immich](https://immich.app) library behind it —
and a brain that decides what is worth showing.**

</div>

A *chromatrope* is a magic-lantern slide of two counter-rotating painted discs, producing an
endlessly morphing pattern. The 19th-century magic lantern is also where *dissolving views* — the
cross-fade — were invented. This is the same trick with your own photographs.

Most photo frames shuffle. A shuffle over twenty thousand photographs is mostly the album you took
four hundred pictures in, mostly the same four seconds of a burst, and mostly the same faces. This
one has opinions about that.

---

## The two halves

| | |
| --- | --- |
| **`brain/`** — a Go service beside Immich | Decides **what** to show. Reads Immich's Postgres (read-only, always), assembles pools, clusters bursts, weights sources, remembers what has played, and serves both the screens and a browser console. One static binary; the whole admin UI is embedded in it. |
| **`tv/`** — an Android TV app | Decides nothing. Renders **how** it is shown, keeps a local cache, and holds no credentials at all. Runs as a screensaver (dream) or as an app, with either of two renderers. |

The seam between them is a JSON render plan. A screen never talks to Immich, Home Assistant or
anything else — only to the brain.

---

## What it does

### Choosing what to show

- **Bursts collapse into one slot.** Fourteen frames of the same instant is one photograph as far
  as a wall is concerned. Configurable gap, span and count; albums matching a pattern opt out, for
  bulk-digitised film whose timestamps cannot be trusted.
- **Album size buys airtime, but sub-linearly.** An exponent between "every album equal" and "big
  albums dominate", because both extremes are wrong. Default: ten times bigger, three times the
  airtime.
- **Events are damped against collections.** An album spanning one afternoon is one thing that
  happened; an album spanning ten years is a curated set. They should not compete on volume.
- **Visual near-duplicates are passed over** using Immich's own CLIP embeddings — the axis
  clustering structurally cannot see, since the same view photographed on five separate trips is
  years apart and seconds alike.
- **Playback history is shared across every screen in the house.** Two frames in one home should
  not show the same photograph minutes apart.
- **Face balancing.** Somebody photographed two thousand times and somebody photographed forty are
  not equally likely to come up, and left alone the wall becomes a portrait of whoever holds the
  camera least. Inverse-frequency weighting against the *median* participant — including
  "photographs of no one", which is usually the largest group of all.
- **Per-album and per-person multipliers**, where zero means never. A ban is the bottom of a scale
  rather than a separate list with its own rules.
- **Duplicates and screenshots dropped**, with the counts shown, because a filter nobody can see is
  a filter nobody trusts.
- **Pools beyond albums**: favourites, star ratings, recent uploads, each with its own weight.
- **Multi-user libraries**: the frame shows the library *as seen by* one or several Immich accounts,
  including partner sharing.

### How it looks

- **Cross-fades and Ken Burns**, with the drift aimed at a face when there is one — start or end of
  the pan, configurable.
- **Fill means pan.** A portrait on a landscape screen is scaled to cover and revealed top to
  bottom over the slot, so the whole photograph is seen exactly once.
- **A resolution cap on the pan.** A photograph too small to fill the screen is not blown up past
  the cap; it is shown in a narrower column instead. Old phones and astrophotography stop looking
  like mistakes.
- **Two portraits, side by side.** From the same moment, the neighbour in time, or anywhere in the
  album, depending on what kind of album it is — panning in opposite directions, and refusing a
  partner the embeddings say is a near-duplicate, because that reads as a rendering fault rather
  than a diptych. Three modes: never, only when one photograph could not have filled the screen, or
  that plus a probability.
- **Faces arrive as fractions of the displayed image**, normalised once in the brain. Immich's face
  boxes live in a different coordinate system than the asset, and roughly a third of any real
  library happens to hide that — see [docs/portrait-rendering.md](docs/portrait-rendering.md).
- **Thumbhash placeholders**, so a cold start paints something plausible before any image arrives.
- **EXIF orientation repaired** on the way past, not on the playback path.

### A fallback renderer, for screens the player is too heavy for

The player is a web page, which is why it can be as good as it is: the look is developed and argued
over in a browser, and a new one reaches every screen in the house the moment the brain restarts. It
costs 18 ms a frame on a Shield against a 16.7 ms budget, and 493 MB — fine to look at there,
dropping nothing, and more than some hardware has.

So the television app also carries a **native renderer**, drawing the scene itself with no
dependencies at all — 5 ms a frame and 362 MB on the same hardware — and one setting in the brain
says which a screen should use. It is deliberately
and permanently the smaller of the two — photographs, pairs, the pan, the backdrop, the caption, the
clock, and no Home Assistant tiles, Grafana panels or filmstrip — because a second *complete*
renderer costs twice to build and twice to change forever after. The console marks the widgets it
will not draw rather than letting them quietly fail to appear.

Where they overlap they agree: the pan is a line-for-line port, under test. A device in a mixed
house can overrule the setting and pin itself.

### From the sofa

- **Up** enters the widgets: navigate the corners with the D-pad, act on what is there. **The
  slideshow keeps running.**
- **Centre** opens the action menu on the photograph: **never show this again** (immediate,
  everywhere, and re-plans every screen in the house), **like**, or ban a face in it — with a
  picker showing the faces themselves, because a list of names is a list of names.
- **Down** opens a filmstrip through the *source* the photograph came from — the album, in capture
  order, including the burst frames clustering collapsed. It is a control that appears at the
  bottom, not another view: opening and closing it does not restart the photograph or its pan, and
  the frame you stop on plays out as though the slideshow had chosen it.
- **Back** or inactivity returns to just watching.

### Widgets over the photograph

- **Any number per corner**, stacked, laid out within that quarter of the screen.
- **Thermostats and lights** from Home Assistant: name, current and target temperature, what the
  unit is *actually doing* (`hvac_action`, not `hvac_mode` — a radiator at its setpoint and a
  radiator switched off read identically on a wall and must not here), brightness, colour.
- **Scene stepping**: arrows walk a light's scenes, drawn as a coloured bulb in the colour that
  scene makes *that* light, with the name auto-fitted underneath.
- **Per-widget arrow actions**, because the useful answer differs per device: a radiator wants its
  setpoint, a colour lamp wants its scenes, an air conditioner controlled by preset wants neither.
- **Clock, date, and the photo caption** — source, date and place, with both dates shown when a pair
  spans two days.
- **Burn-in protection** that mirrors per corner and only ever drifts *inward*, so the configured
  margin is the closest an overlay ever comes to the edge rather than its average.
- **Optional backdrop panel**, from fully transparent upward, because text alone reads beautifully
  over a dark sky and vanishes over a bright one.
- Commands are bounded by an allowlist of **what somebody deliberately put on a frame**. That is the
  whole authorisation model, and it is one a person can see.

### The console

A browser UI, embedded in the binary, served from the same port:

- **Preview** — the real player, running the real plan, so tuning in a browser means something about
  the television. Every slot explains itself: which source, what share of the draw, what the sampler
  turned down on the way here.
- **Albums** — pick them, weight them, see cover, size and date.
- **Overlay** — arrange widgets into corners, pick entities from Home Assistant's own list.
- **Weights** — every source the sampler draws from, with its assets, moments, temporal spread and
  resulting share. This is what makes the weighting arguable instead of mysterious.
- **Faces** — everyone in the pool, or everyone in the library, with a multiplier each.
- **Kept & binned** — what has been liked or thrown out, with links into Immich.
- **Settings** — the knobs, clamped on write.

Changes reach every screen over server-sent events in seconds. So do **new versions of the player
itself**: the plan carries a hash of the embedded web assets, and a screen that notices it has
changed reloads. Deploying the brain is the whole of deploying the renderer.

### When things break

Degradation is a feature. The NAS reboots.

- The TV plays from its **local cache** and says so quietly, rather than showing an error. The
  native renderer writes down the last plan it was given, so a cold start with no brain at all is
  still the evening's photographs rather than a black screen.
- The brain reads Immich's **database first and its HTTP API as a fallback** — two transports behind
  one interface, so a schema that moved is not the end of the slideshow.
- A **startup schema guard** fails loudly rather than silently returning nothing, because Immich's
  schema is internal and unversioned.
- Media bytes are read **straight off the mounted volume** when running as a sidecar: no API key, no
  network hop, and the frame keeps playing while `immich_server` restarts.

---

## Running it

**The brain** — a sidecar in its own compose project, joining Immich's network:

```sh
cp brain/config.example.yaml deploy/config.yaml   # then fill it in, chmod 0600
cp deploy/env.example deploy/.env                 # Immich's upload location, network, port
cd deploy && docker compose up -d --build
```

It needs three things from the host, and nothing else:

| | Access |
| --- | --- |
| Immich's Postgres, via a **dedicated read-only role** (never Immich's own user) | read-only |
| Immich's media volume, mounted at the same path Immich uses | read-only |
| A directory for its own state | read-write |

The exact grants — including the two non-obvious ones — are in
[`brain/config.example.yaml`](brain/config.example.yaml) and
[docs/immich-integration.md](docs/immich-integration.md).

Then open the console on the configured port (`:8477` by default).

**The television** — build and install the app, point it at the brain, and set it as the
screensaver:

```sh
cd tv && ./scripts/build.sh
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

Details, including how to measure it on the device, in [docs/tv-client.md](docs/tv-client.md).

**Without a television**, `GET /frame` is the whole player as its own document. Any browser in the
house is a frame.

The brain also has a CLI, for looking at a library without a screen:

```sh
brain users     # the accounts on the Immich server
brain probe     # what the library looks like: pools, albums, faces, oddities
brain plan -n 20 -seed 42    # draw a plan and explain it
brain serve
```

---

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
tv/             the Android TV client
  app/src/main/kotlin/io/chromatrope/tv/
    *.kt        the shell: the dream, the activity, and which renderer is drawing
    scene/      the native renderer: the plan, the pan, the stage, the overlay
docs/           design notes, findings, and the decisions with their losing alternatives
assets/         the mark, and the script that draws it
spikes/         the de-risking experiments that came before the code
```

Everything worth knowing that is not obvious from the code is in [`docs/`](docs/index.md) — API
quirks, the coordinate-system trap, measured numbers, and why each decision went the way it did.

## Conventions

- **Immich's database is read-only, always.** Every reference to its schema stays inside the
  schema-mapping package, behind a startup guard.
- **The TV client holds no secrets.** Immich, Home Assistant and Grafana credentials live in the
  brain alone.
- **Configuration comes from files**, never from hardcoded values, and environment variables only
  where a platform leaves no alternative.
- **Anything read from the database must also be expressible over the HTTP API**, so the fallback
  transport stays honest.

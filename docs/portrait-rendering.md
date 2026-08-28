# Portrait rendering — Ken Burns, face bias, orientation

Portraits are the hard case for a landscape TV: centre-cropping a tall image throws away most of it
and usually decapitates the subject. Findings here are carried over from the predecessor fork, where
they were developed against a real library, plus what the new architecture lets us do better.

## Vertical Ken Burns pan

For an image taller than the display, apply a scale plus a vertical translation that pans it
top-to-bottom (or the reverse) across the slot's dwell time.

This is the primary treatment because it works for **100 %** of portraits and needs no server-side
analysis. In Compose it is a `graphicsLayer` transform, i.e. a GPU-composited RenderNode property —
panning is close to free, and the same mechanism generalises to slow drifts on landscape images.

## Face-aware biasing (a refinement, not a prerequisite)

When a portrait has detected faces, narrow the pan range so the subject stays in frame throughout, and
start the pan from the side away from the face. With multiple faces, bias toward the largest box or
the centre of mass — visually fine for small groups.

Measured on the reference library (Immich 3.0.1, ~42 k images): **14 082 portraits, of which 3 966
have a visible detected face — 28 %**. The predecessor project measured ~39 % by a slightly
different count; either way, **the majority of portraits have no face data**. Face bias is therefore
a refinement layered on the uniform pan, never a precondition for cinematic treatment.

Unlike in the predecessor project, the cost of face data is no longer an argument against using it:
every face box for every portrait comes back in one 63 ms query (see
[immich-integration.md](immich-integration.md)), rather than one HTTP request per portrait.

### The coordinate-frame trap

Immich's face bounding boxes are **not** necessarily in the original asset's coordinate system. They
are in the frame of whatever image the ML actually ran on, which is usually — but *not always* — a
downscaled preview:

```
asset.width / height           → original dimensions          (e.g. 4000×6000)
face.imageWidth / imageHeight  → the ML frame the box lives in (e.g. 1440×2160)
face.boundingBoxX1..Y2         → pixel coords inside that ML frame
```

Normalise against **`face.imageWidth`/`imageHeight`**, never against the asset dimensions, then
project the resulting 0..1 fraction onto whatever is actually displayed. Getting this wrong shifts
every box consistently toward the upper-left, because the naïve ratio treats the coordinates as too
small a fraction of the image.

Measured on the reference library, 32 478 visible face rows:

- **68 % (22 005) have a frame that differs from the asset's dimensions**, 32 % happen to match.
  So a naïve implementation would look correct on a third of the library — which is exactly how this
  bug survives casual testing.
- The ML frame's long side ranges from 160 to **6 687 px**. The predecessor's note that Immich caps
  it around 1440–2160 is **not true in general** — detections in this library ran at full resolution
  too. Never derive the frame from an assumed cap; always read `imageWidth`/`imageHeight` off the
  face row itself.

Whether the boxes are stored pre- or post-EXIF-rotation was never rigorously proven; sampling
suggested Immich normalises before storing. If boxes come out misaligned specifically on
EXIF-rotated assets, that is the thing to check first.

## Orientation: a defect the brain should now fix outright

**Symptom.** A small share of shot-in-portrait photos decode with landscape pixel dimensions, so any
aspect-ratio branch classifies them as landscape: they get centre-cropped sideways and sit still while
correct portraits pan, which makes them very conspicuous.

**Cause.** Not a rendering bug — a pan only scales and translates, it never rotates. The usual root
cause is upstream: preview generation stripped EXIF orientation from the served image without
rotating the pixels first (seen with some HEIC sources, re-scans, and certain camera makes).

**Diagnosis.** Open the asset in Immich's own web UI. Sideways there too → server-side; a *Refresh
metadata* / *Regenerate thumbnail* usually fixes it. Correct there but sideways for us → our decode
path.

**Where it lives, measured.** Orientation cohorts across the reference library's images:

| `asset_exif.orientation` | assets | stored landscape | stored portrait |
| --- | ---: | ---: | ---: |
| *(empty)* | 12 109 | 7 809 | 3 665 |
| `1` (upright) | 11 683 | 9 283 | 1 972 |
| `3` (180°) | 9 402 | 9 386 | 1 |
| `6` (90° CW) | 7 650 | 6 | 7 582 |
| `0` (**not a valid EXIF value**) | 1 406 | 853 | 553 |
| `8` (90° CCW) | 309 | 0 | 307 |
| `7` | 2 | 0 | 2 |

Two conclusions fall out:

1. **`asset.width`/`height` are post-orientation display dimensions** — the rotated cohorts (`6`,
   `8`) are stored as portrait almost without exception. Immich's own metadata therefore tells us
   the *correct* shape, independently of what the served JPEG decodes to.
2. The suspect population is the **empty and `0` cohorts** (~13.5 k assets): assets whose EXIF
   orientation was never recorded or was recorded as an invalid `0`. That is where a preview
   generated without a rotation tag lands.

**This makes detection deterministic.** The brain decodes the rendition it is about to serve and
compares its aspect with Immich's `width`/`height`. If they are transposed, the pixels are rotated —
no guesswork, no heuristics on image content, and it is a one-off cost off the playback path.

The remaining open question is **direction** for the EXIF-less cohort: a transposed shape says the
image is rotated but not which way. For assets with orientation `6`/`8` the tag answers it; for the
empty/`0` cohort the fallback is a fixed default (clockwise is the common camera case) plus a
per-asset override in config. Worth confirming against a handful of real examples before choosing
the default.

**Measured on the reference library, and the answer was "nothing to fix".** The repair is
implemented in the media path and ran over the whole suspicious cohort — portrait-shaped assets
whose EXIF orientation is missing or the invalid `0` — and corrected **zero** renditions. Immich's
generated previews agree with Immich's own recorded dimensions throughout.

That narrows the defect rather than dismissing it. What the check can catch is an **internally
inconsistent** pipeline: metadata says portrait, the file decodes landscape. What it cannot catch is
Immich being wrong in both places at once — a genuinely portrait photo that Immich believes is
landscape and generated a landscape preview for. That is the case the diagnostic below identifies as
server-side, and it needs content analysis rather than arithmetic.

Related, from the same measurement: 8 988 assets have original EXIF dimensions transposed against
their display dimensions. For 7 958 of them the orientation tag says exactly that (`6` or `8`), which
is correct handling. The residue is **584 with no orientation tag and 429 tagged upright (`1`)** —
about 2.4 % of the library, where Immich decided a shape its own EXIF does not justify. If sideways
photos do turn up on screen, that residue is where to look first.

**Why it is cheap to fix at all.** In the predecessor app this was deferred because the fix meant
re-reading EXIF from the stream on the client and rotating bitmaps in the hot path, with a benchmark
needed to prove it didn't slow down the common correct case. With the brain proxying and normalising
media (see [immich-integration.md](immich-integration.md)), orientation can be resolved **once,
server-side, off the playback path**: compare stored EXIF orientation and dimensions against the
decoded frame, rotate when they disagree, cache the corrected result, and hand the TV an image that
is already upright. The client keeps a single trivial rule — trust what it is given.

## Related opportunities

Once portraits are reliably upright and their subject location is known, two features become
natural rather than special-cased:

- **Portrait pairing** — show two portraits side by side in one slot instead of pillar-boxing one,
  which is also the simplest useful collage and a good first exercise of the layout engine.
- **Backdrop fill** — instead of black bars, a blurred, darkened enlargement of the same image or a
  wash of its dominant colour, computed once by the brain and shipped as a render hint.

## The pan is capped by what the photograph can resolve

Filling a 1080p television with a portrait taken on a 2012 telephone means showing 960 pixels across
1920, and panning through that magnifies the softness rather than the picture. Measured across a
200-slot plan of the reference library, the enlargement needed to fill the screen:

| source | example asset | needed |
| --- | --- | ---: |
| film scans | 10064×6689 | 0.19× — being *reduced* |
| modern phone | 4032×3024 | 0.44× |
| an older phone album (portraits) | 2448×3264 | up to 1.5× |
| the 960×1280 telephone era | 960×1280 | 2.0× |
| the astro album | 152×152 | **12.6×** |

Two settings, both on the frame:

- **`pan_max_upscale`** (default 1.5) — above this the photograph is shown in a **narrower column**:
  still panned, still moving, but at a scale its own pixels support, with the backdrop either side.
- **`pan_min_width`** (default 0.55, as a fraction of the intended size) — below this there is no
  column worth panning through, so the photograph is shown whole and held still. A pan across a strip
  down the middle of the screen is fidgeting, not motion.

Zero on the first turns the whole thing off. It disables the cap rather than forbidding all motion,
because somebody who does not want this should be able to say so.

At the defaults, on a 200-slot plan of the real library: **189 full-width pans, 10 narrowed columns,
1 held still** — which is the intervention being as small as it should be. The one held still is the
astro album, and no arithmetic saves a 152-pixel asset; that one is a question for the pool filters,
not for the pan.

The arithmetic, given a photograph W×H on a screen of Wd×Hd device pixels:

```
fitted = imgAspect > screenAspect ? Wd/W : Hd/H     // enlargement when merely fitted inside
room   = pan_max_upscale / fitted                    // the largest scale within the cap
```

`fitted` uses the *device* pixels, not CSS pixels: a 960-CSS-pixel viewport at dpr 2 is showing 1920
real ones, and the softness is a property of the real ones.

The console's preview cards carry the number, measured against whatever a screen last reported its
own size to be rather than against the laptop looking at the console — so the classification is
something to look at rather than something to take on trust.

## Two portraits at once

A portrait on a sixteen-by-nine screen has two bad options and no good one: cropped to a third of
itself, or shown as a column between two blurred margins. Two of them side by side is the
arrangement the shape was asking for — each gets a half-screen frame of aspect 0.89 against a
portrait's 0.75, so almost nothing is cut and nothing is padded.

**Which second one depends on what the album is**, because "another photograph from here" means
different things in different albums:

| the album | the partner | why |
| --- | --- | --- |
| has a burst cluster containing it | another frame of that moment, if `pair_from_burst` | two frames of the same instant belong together more than anything else could — when they are not the same frame twice, which is the catch below |
| is a **collection** (spans years) | the photograph next to it in time, or anywhere in the album if `pair_reach` says so | a collection's photographs are only related by being near each other; reaching further is a deliberate collision of two unrelated moments, which is either the charm or the problem depending on the album |
| is an **event** (one afternoon) | any other portrait from it | every photograph in an event is already about the same thing, so the temporal neighbour would only ever be the frame taken four seconds later — which is the burst case again. Events ignore `pair_reach` for the same reason |

### The burst partner is often the same photograph twice

The most natural-looking option and the most likely to produce two near-identical portraits side by
side, which reads as a rendering fault rather than a diptych. Both are true, so neither keeping it
nor dropping it is the answer: it is bounded by `pair_min_distance`, a cosine distance over the
library's own embeddings, and candidates closer than that to the subject are discarded.

**The threshold was reasoned about, and the reasoning was wrong.** Exact near-duplicates sit around
0.05, so 0.05 looked obvious. Swept against a fixed plan of the real library:

| `pair_min_distance` | pairs taken within a minute of each other |
| ---: | ---: |
| 0 (off) | 5 of 12 |
| 0.05 | 5 |
| 0.08 | 5 |
| **0.15** | **2** |
| 0.30 | 2 |

A burst of a *portrait session* has real pose variation and lands nearer 0.15, which is why nothing
below it did anything. 0.15 is the default; 0 turns the check off and saves the query.

Partners are chosen in a second pass, after the slots are settled, because the check needs one
nearest-neighbour query per pair — about 130 ms for a hundred-and-twenty-slot plan, which is worth
spending deliberately rather than by accident in the middle of drawing.

The event/collection split is the same `event_spread_days` the sampler weights on, so there is one
definition of what an album is rather than two that can disagree.

**The two pan in opposite directions.** Both drifting the same way reads as one wide picture sliding
past; against each other it reads as two, which is what it is.

A partner counts as drawn, so the same photograph never appears twice in one batch — once beside
another and once alone would read as a mistake.

### A slot is a row of panes

One pane ordinarily, two for a pair. Nothing downstream has to know which it is: a pair is not a
special case of a slot, it is a slot with two panes in it. The resolution cap above then measures
against the pane's own share of the screen rather than the whole of it — half a screen needs half the
pixels, and a portrait that cannot fill a television may fill a column of one nicely.

How often is `pair_portraits`, from never to always, defaulting to half. A wall of diptychs is its
own kind of monotony.

**Not yet paired:** the action menu acts on the first of the two. Judging the right half of a diptych
needs the same selector the face work will need, and is waiting on it.

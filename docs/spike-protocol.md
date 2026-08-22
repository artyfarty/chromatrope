# M0 spike protocol

Two independent de-risking spikes before committing to the M1 build. Each has an explicit pass/fail
bar, so the outcome is a decision rather than an impression. They can run in either order; the
database spike needs no TV at all.

## Spike A — Immich database — **PASSED** (2026-08-21)

**Question:** can the brain get everything the selection model needs from Immich's database, faster
and more simply than over the API, and are the embeddings usable?

**Result: yes, decisively.** Against a production library of ~45 k assets on Immich 3.0.1:

- full album pool with per-asset attribution and EXIF in **one 232 ms query** — the API path needs a
  paginated request sequence per album;
- every face box for every portrait in **63 ms** — the same data over the API cost roughly 13 minutes
  in the predecessor project, which is why face bias was shelved there;
- the sampler's entire album-shape input (size + temporal spread per album) in **66 ms**, and it
  confirms the design premise: albums separate cleanly into events (days) and collections (years);
- CLIP embeddings on 98.6 % of assets, vchord-indexed, **7.5 ms warm** per nearest-neighbour query,
  with near neighbours at cosine 0.047–0.067 against a population median of 0.449.

Findings are written up in [immich-integration.md](immich-integration.md) (schema map, timings),
[selection-model.md](selection-model.md) (album shape, diversity axis) and
[portrait-rendering.md](portrait-rendering.md) (face-frame statistics, orientation cohorts). Two
corrections to inherited knowledge came out of it: the ML face frame is **not** capped around
1440–2160 px, and the orientation defect is deterministically detectable rather than a heuristic.

The original protocol follows, for reference and for re-runs after Immich upgrades.

Steps:

1. Connect read-only and enumerate the schema areas we depend on: assets, album membership, EXIF,
   faces, embeddings.
2. Build a full source pool for a realistic album selection **in one query**, with per-asset album
   attribution included. Record wall-clock time and row count.
3. Fetch face boxes for every portrait in that pool in one query. Compare with the API path's cost
   (one request per portrait — measured at roughly 13 minutes for a few thousand assets in the
   predecessor project).
4. Confirm the CLIP embeddings are readable and that a nearest-neighbour query over them returns
   sensible neighbours for a hand-picked asset.
5. Write down the exact tables/columns touched — that list becomes the schema guard.

**Pass:** pool assembly is comfortably sub-second-ish for the real library, attribution comes free,
faces are one query, and embeddings return plausible neighbours.
**Fail / partial:** if embeddings turn out to be unusable or the schema is more volatile than
expected, the DB path degrades to an optimisation and the API path becomes primary — the interface
split makes that a config change.

## Spike B — device rendering — **DONE** (2026-08-22)

Run the cheap way round: rather than building a native stage to compare against a hypothetical web
one, the web player was pointed at the television through a WebView shell and measured as a finished
thing. Numbers, and what they decided, are in [adr/0001](adr/0001-rendering-engine.md); the shell
and how to measure it again are in [tv-client.md](tv-client.md).

The original protocol follows.

### Original protocol

**Question:** does the native scene hold frame pacing and memory on the primary device, and what does
a WebView panel cost when one is present?

Runs on the SHIELD. Prerequisite: the user's explicit go-ahead before anything is installed on it.

1. **Dream lifecycle** — a `DreamService` hosting Compose (`LifecycleRegistry` + `SavedStateRegistry`
   wired by hand), `setInteractive(true)`, exiting correctly on user activity; D-pad next/previous.
2. **Decode** — 20 real previews at 1440 px: decode time each, steady-state RSS, cache behaviour
   under the device's ~3 GB.
3. **Ken Burns** — `graphicsLayer` pan at the 1080p surface: frame pacing over a sustained run, not a
   ten-second sample.
4. **GL stage** — one gl-transition shader ported to GL ES 3.2: frame pacing plus shader compile
   time, and where the compile lands in the slot lifecycle.
5. **WebView panel** — via remote debugging, confirm on `chrome://gpu` that the renderer is a real
   GPU path and not SwiftShader, and that GPU rasterization is on; measure the cost of a transparent
   panel composited over the scene.
6. **Endurance** — leave it running overnight and compare memory and pacing at the end against the
   start. Screensavers run for hours; a leak that is invisible in ten minutes is the failure mode
   that actually matters.

**Pass:** stable pacing at the 1080p surface, flat memory across the overnight run, dream lifecycle
clean.
**Fail:** would reopen [adr/0001](adr/0001-rendering-engine.md) — but note that a WebView stage must
then be shown to do *better*, not merely to be an alternative.

## Reporting

Both spikes write their numbers back into the relevant doc (`adr/0001`, `immich-integration.md`)
rather than living in a session transcript. Spike code is throwaway; the measurements are not.

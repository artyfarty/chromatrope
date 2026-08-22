# Brain HTTP API

What the brain serves. Two audiences share one surface: a frame consuming slots, and a browser
tuning how those slots are chosen.

Default listen address is `:8477` (`brain serve -addr`).

## The render plan

`GET /api/plan?n=24[&seed=N]` — preview slots **without** recording them.
`GET /api/next?device=NAME&n=5` — the same, recorded as played.

The split matters: the admin console re-plans on every settings change, and if those previews
counted as playback the history would fill with photos nobody saw.

```jsonc
{
  "version": 1,
  "slots": [{
    "asset_id": "…",
    "source": "Album name",        // or the pool name — what the frame labels the photo with
    "pool": "album|favorite|rated|recent",
    "burst": 3,                    // how many near-identical frames this moment stood in for
    "taken_at": "2021-11-28T22:47:41+03:00",
    "city": "…", "country": "…",
    "width": 6000, "height": 4000, "portrait": false,
    "thumbhash": "base64",         // decodes to a blurred placeholder, no round-trip needed
    "faces": [{"x":0.64,"y":0.33,"w":0.06,"h":0.12,"area":0.0075}],
    "media": {"preview": "/media/…?size=preview", "thumbnail": "/media/…?size=thumbnail"}
  }],
  "diagnostics": { "…": "why this plan looks the way it does" }
}
```

Two deliberate properties:

- **Faces arrive as fractions of the displayed image**, already normalised against the detector's
  frame. No client ever has to know that Immich's boxes live in a different coordinate system than
  the asset (see [portrait-rendering.md](portrait-rendering.md)) — the trap is paid off once, here.
- **`thumbhash` is always present.** A client can paint a plausible blur instantly, including on the
  first frame after a cold start, before any image has been fetched.

`version` is the contract. The brain may get cleverer about selection without a client rebuild only
for as long as this shape holds; changing a field's meaning means bumping it.

## Playback feedback

`POST /api/shown` — `{"device":"…","asset_id":"…","source":"…"}`

The client reports what it **actually displayed**, which may differ from what it was given: a viewer
can skip a slot. History that records intent rather than reality drifts away from what anyone saw,
and both repeat-avoidance and visual diversity read from that history.

## Media

`GET /media/{assetId}?size=preview|thumbnail` — proxied Immich renditions, cached in memory.

Clients never talk to Immich. An API key must not sit on a television, and a browser `<img>` cannot
send the `x-api-key` header Immich requires anyway. This is also the seam where bytes get normalised
off the playback path — orientation correction lands here.

Returns `503` when no API key is configured; the console then falls back to placeholders rather than
showing broken images.

## Presentation

`GET /api/frame`, `PUT /api/frame` — how a slot is shown, as opposed to which photograph it holds.
The plan response carries this too, so a client learns both in one request.

| Field | What it decides |
| --- | --- |
| `dwell`, `transition`, `transition_time` | how long a slot lasts and how it gives way |
| `fit` (`fill`/`fit`/`auto`), `fill_max_scale` | whether to cover the screen and pan across the overflow, or show the whole photo inside a backdrop |
| `motion`, `motion_amount` | the drift; the extra zoom exists so photos already the shape of the screen still move |
| `face_bias` (`off`/`start`/`end`), `face_bias_window` | where the pan aims, and how much of the photo a biased pan covers |
| `overlay_drift`, `drift_amplitude`, `drift_period` | burn-in protection for the overlays |
| `widgets` | one per corner: `caption`, `clock`, `date`, `entity`, `panel`, each with a `scale` |
| `show_source`, `show_date`, `show_place` | what the caption says |

**Filling means panning.** A portrait on a landscape screen is scaled until it covers and then
revealed top to bottom over the slot — the only way a tall photograph can be seen large. The pan's
range is the overflow itself rather than a percentage, so the whole photo is seen exactly once.

## Live updates

`GET /api/events` — a server-sent event stream. Two events, both with an empty payload:

- **`frame`** — presentation changed. Apply it to the photograph already on screen.
- **`selection`** — eligibility changed. The batch in hand was chosen under rules that no longer
  apply, so ask for a new one.

Without this a screen learns of a change only when it asks for its next batch, which at a
forty-five-second dwell is half an hour away — long enough that somebody adjusting a caption would
reasonably conclude it was broken. Server-sent events rather than websockets: the traffic is one-way
and a handful of bytes an hour, and both browsers and Android clients reconnect on their own.

## Tuning

`GET /api/settings`, `PUT /api/settings` — the selection knobs, as documented in
[selection-model.md](selection-model.md). Values are clamped and the exempt-album regex is compiled
on write, so a bad value is rejected rather than breaking the next plan.

These live in the brain's own database, not in the YAML file. The file is what an operator sets up
once — credentials, hosts, viewers; these are what somebody turns while watching a screen. Rewriting
a hand-maintained config file on every slider move is not a thing to do.

`GET /api/buckets` — every source the sampler draws from, with its assets, moments, temporal spread
and resulting share of the draw. This is what makes the weighting arguable instead of mysterious.

`GET /api/status` — viewers, library size, history and media-cache stats.
`GET /api/users` — the accounts on the Immich server, for choosing viewers.
`POST /api/refresh` — drop the library snapshot and re-read it now.

## The console

`GET /frame` serves the player alone, with no console around it — a television loads this, and so can
any other screen in the house. It asks `/api/next` and identifies itself, so what it shows is
recorded; the console previews through `/api/plan`, so browsing never pollutes history.

`GET /` serves the admin UI, embedded in the binary — a deployment that needs a directory of static
files alongside it is a deployment that will eventually be missing them.

It draws detected face boxes over every thumbnail on purpose: if the coordinate normalisation ever
regresses, the boxes drift toward the top-left and it is visible at a glance rather than buried in
arithmetic.

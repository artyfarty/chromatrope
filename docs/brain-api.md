# Brain HTTP API

What the brain serves. Two audiences share one surface: a frame consuming slots, and a browser
tuning how those slots are chosen.

Default listen address is `:8477` (`brain serve -addr`).

**Everything here is behind one of three classes of route** — open, frame, admin — and which is
which is [authorisation.md](authorisation.md). In short: the documents are open, a paired screen may
play and act on the widgets on its own frame, and everything else wants an Immich administrator. A
screen is let in by showing a code somebody approves in the console; it then carries a token as
`Authorization: Bearer` or as a cookie.

## The render plan

`GET /api/plan?n=24[&seed=N]` — a preview, for the console. **Admin.**
`GET /api/next?n=5[&vw=&vh=&dpr=]` — a batch a screen intends to play. **A paired screen only**, and
which screen is whichever one its token names.

Neither writes history any more; only [`/api/shown`](#playback-feedback) does. The split still
matters, for two smaller reasons: `next` is a particular screen asking, so the plan can be made
against what that screen says its viewport is — whether a photograph can fill it is a question about
a particular screen — and a console re-planning on every settings change should not be
indistinguishable from a television settling in for the evening.

```jsonc
{
  "version": 1,
  "renderer": "f6ac1d869eba",   // which player this brain serves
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

`POST /api/shown` — `{"asset_id":"…","source":"…"}`

The client reports what it **actually displayed**, one photograph at a time, as each goes up. Both
halves of a pair are reported: both were on the wall.

Which screen it was comes from the token, not from the message. History is shared across the house,
so a screen writing into another screen's is a screen deciding what everybody else has already seen.

This is the only thing that writes history. `/api/next` used to write the whole batch down as it
handed it over, which counted forty photographs whether or not anybody saw them — so an app restart
burned forty assets of history in a second, and forty is a whole evening's worth. With the reference
library that had put 3610 of 5402 assets inside the seventy-two-hour window, which left
repeat-avoidance vetoing nine draws in ten and the slideshow repeating itself: exactly the thing
history exists to prevent.

A client that never reports gets no repeat-avoidance, which is the honest consequence of a client
that cannot say what it showed.

`POST /api/history/prune[?hours=N]` — forget plays older than N hours, or all of them. History is a
veto, and a veto over most of the library leaves the sampler nothing to draw from.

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
| `engine` (`web`/`native`) | which implementation draws the frame, for clients that have a choice |
| `dwell`, `transition`, `transition_time` | how long a slot lasts and how it gives way |
| `fit` (`fill`/`fit`/`auto`), `fill_max_scale` | whether to cover the screen and pan across the overflow, or show the whole photo inside a backdrop |
| `motion`, `motion_amount` | the drift; the extra zoom exists so photos already the shape of the screen still move |
| `face_bias` (`off`/`start`/`end`), `face_bias_window` | where the pan aims, and how much of the photo a biased pan covers |
| `overlay_drift`, `drift_amplitude`, `drift_period` | burn-in protection for the overlays; the wander is inward-only |
| `edge_margin`, `widget_background` | the closest the overlays come to the edge, and how solid they are — see [widgets.md](widgets.md) |
| `widgets` | a list, each naming a corner: `caption`, `clock`, `date`, `climate`, `light`, `entity`, `panel`, with a `scale` |
| `show_source`, `show_date`, `show_place` | what the caption says |

A corner holds as many widgets as the list puts there, stacked in list order. It held one until it
was pointed out that three radiators are three tiles.

**`engine` is a setting about the client, not about the picture**, which is why it sits with the
presentation rather than in a category of its own: it is turned while watching a wall, and the wall
is what it changes. Only the television client has a choice to make about it — a browser cannot be
anything but the web player and ignores it. The native renderer draws a smaller set of widgets, and
which ones it drops is stated by the brain (`config.EngineOmits`) so that the console can mark them
where somebody is placing them. See [tv-client.md](tv-client.md).

**Filling means panning.** A portrait on a landscape screen is scaled until it covers and then
revealed top to bottom over the slot — the only way a tall photograph can be seen large. The pan's
range is the overflow itself rather than a percentage, so the whole photo is seen exactly once.

## Live updates

`GET /api/events` — a server-sent event stream. Three events:

- **`frame`** — presentation changed. Apply it to the photograph already on screen. Empty payload.
- **`selection`** — eligibility changed. The batch in hand was chosen under rules that no longer
  apply, so ask for a new one. Empty payload.
- **`hello`** — which player this brain serves, sent as soon as the stream opens. A screen that
  finds it has changed reloads itself, and since the stream reconnects on its own after the brain
  restarts, that is how a deployed renderer reaches a television nobody is standing in front of.
- **`widgets`** — entity values, carried **in the event**. They change every few seconds and amount
  to a few hundred bytes; making every screen in the house fetch them separately on every change
  would be a round trip per screen per five seconds to deliver what already fits in the notification.
  The stream opens with one, so connecting and being up to date are the same act.

Without this a screen learns of a change only when it asks for its next batch, which at a
forty-five-second dwell is half an hour away — long enough that somebody adjusting a caption would
reasonably conclude it was broken. Server-sent events rather than websockets: the traffic is one-way
and a handful of bytes an hour, and both browsers and Android clients reconnect on their own.

## Widgets and Home Assistant

`GET /api/widgets` — every entity the overlay currently shows, reduced to what a tile draws: name,
current and target temperature, what the unit is doing, brightness, colour, availability. Read once
on startup; changes arrive on the event stream, so polling this defeats the point.

`POST /api/widgets/command` — `{"entity":"…","action":"…","value":22.5,"mode":"…"}`

Actions: `toggle`, `set_temperature`, `set_brightness`, `set_hvac_mode`, `set_preset_mode`,
`activate_scene`. `mode` carries whatever the action names rather than measures.

The brain acts only on entities that some widget currently shows. That allowlist is the whole of the
authorisation model: this surface is unauthenticated because it serves a television on a home
network, so what it can be made to do has to be bounded by something a person can see. Adding a
widget grants the permission; removing it takes it away.

Temperatures are quantised to the entity's own `target_temp_step` before the service call, and a
brightness of zero becomes `turn_off` rather than a request some integrations accept and then sit
there, lit, at their minimum.

`GET /api/hass`, `PUT /api/hass` — where Home Assistant is, and the token to reach it. `GET` never
returns the token, only whether one is stored; `PUT` takes `token: null` to mean "leave it alone",
which is the only way a console that never receives it can avoid clearing it. `PUT` reports whether
the instance was actually reachable, but saves either way — an instance that happens to be rebooting
is not a reason to refuse to write down its address.

`GET /api/hass/entities[?domain=climate]` — the instance's entities, for the console's picker.
Typing an entity id from memory is how a widget ends up quietly showing nothing.

## Verdicts

`POST /api/verdict` — `{"asset_id":"…","verdict":"like|dislike|none"}` — who said it comes from the
token.

`none` clears rather than storing an opinion of nothing. A dislike publishes a `selection` event, so
the batches every screen is holding are re-drawn rather than playing out a photograph somebody has
just thrown away.

`GET /api/verdicts[?verdict=like]` — what has been said, newest first, with enough of each
photograph to recognise it. Assets that have since left the pool are listed and marked
`in_pool: false`: somebody wanting to find and clear one is exactly the person who cannot find it any
other way.

No link per item. Every card in the console opens the photograph in Immich, and that address comes
from the single endpoint below rather than being repeated on every row — building the same URL in two
places is how it came to be built in neither.

`GET /api/immich`, `PUT /api/immich` — where **a browser** reaches Immich, which is not necessarily
where the brain does. A sidecar talks to the database and the disk and may never have been told a URL
at all, so this is stored separately from `immich.api.base_url` and falls back to it. When even that
is empty the console guesses `<this page's host>:2283` — Immich's default port on the machine the
console is being served from, which is where it is in nearly every one of these installations — and
says on the page that it is guessing.

## The filmstrip

`GET /api/strip?source=<key>&asset_id=<id>&n=40` — the photographs either side of one, within the
source it came from, ordered by capture time. `source` is a slot's `source_key`: an album id, or a
pool name.

Deliberately not the plan. The plan is a curated sequence drawn from everywhere; this is the album,
and it is the only place the burst frames that clustering collapsed into one slot can be seen. The
window is centred on the asset and clamped at the ends rather than wrapped — an album has a first and
a last picture.

## People

`GET /api/people` — everybody Immich's face clustering knows, counted **over the current pool** with
their share of it and their multiplier. `face` is a link to Immich's own crop of their face, served
from the media volume: a list of names is a list of names, and a list of faces is something a person
recognises themselves in.

`POST /api/people/weight` — `{"person":"…","weight":0}`. The remote's end of the list the console
edits; from the sofa the only useful value is zero. Publishes a `selection` event, because who is
eligible has changed.

Face boxes in the plan carry `person` and `name`, which is what turns a rectangle into something a
remote can act on.

## Tuning

`GET /api/settings`, `PUT /api/settings` — the selection knobs, as documented in
[selection-model.md](selection-model.md). Values are clamped and the exempt-album regex is compiled
on write, so a bad value is rejected rather than breaking the next plan.

These live in the brain's own database, not in the YAML file. The file is what an operator sets up
once — credentials, hosts, viewers; these are what somebody turns while watching a screen. Rewriting
a hand-maintained config file on every slider move is not a thing to do.

`GET /api/buckets` — every source the sampler draws from, with its assets, moments, temporal spread
and resulting share of the draw. This is what makes the weighting arguable instead of mysterious.

`GET /api/status` — viewers, library size, history and media-cache stats, plus **what each screen
says its viewport is**. A player reports `vw`, `vh` and `dpr` with every batch it asks for, because
"the margin looks wrong on the television" has several possible causes — the stylesheet, a panel
cropping its own edges, a viewport that is not the size of the screen — and they have different
fixes. Having the screen state its own size turns the question into arithmetic.
`GET /api/users` — the accounts on the Immich server, for choosing viewers.
`POST /api/refresh` — drop the library snapshot and re-read it now.

## The console

`GET /frame` serves the player alone, with no console around it — a television loads this, and so can
any other screen in the house. It asks `/api/next` and identifies itself, so what it shows is
recorded; the console previews through `/api/plan`, so browsing never pollutes history.

`GET /` serves the admin UI, embedded in the binary — a deployment that needs a directory of static
files alongside it is a deployment that will eventually be missing them.

The two are **separate documents** sharing `player.css` and `player.js`. `/frame` used to be the
console with the console scripted away, which put a second of admin interface on the wall at every
start and left the settings one stray navigation from a remote on the sofa. One implementation, two
pages: the console's half never reaches a television.

Every plan carries a `renderer` field, and the event stream opens with it. It is a hash of the
embedded web assets, so deploying the brain is the whole of deploying the player.

It draws detected face boxes over every thumbnail on purpose: if the coordinate normalisation ever
regresses, the boxes drift toward the top-left and it is visible at a glance rather than buried in
arithmetic.

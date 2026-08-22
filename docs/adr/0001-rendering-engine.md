# ADR 0001 — Rendering engine: native scene, web only at the edges

**Status:** accepted, and confirmed by measurement on the target device (2026-08-22)
**Date:** 2026-08-21

## Context

The predecessor project (a fork of AerialViews) was constrained by the Android View system and a
video-first rendering path; stills were a second-class citizen and cinematic treatment had to be
bolted on with matrix animations. This project is stills-first and expects to grow transitions,
animations and collages, so the rendering substrate is the load-bearing choice.

Target hardware, measured rather than assumed:

- NVIDIA SHIELD — Android 11 (**API 30**), OpenGL ES **3.2**, arm64, ~3 GB RAM, window surface
  **1920×1080** (the UI is composited at 1080p and scaled to the panel).
- Its Android System WebView is Chromium **145** (Play-updated, so modern).
- Google TV / Chromecast devices are a secondary target and block third-party screensavers entirely
  (see below).

API 30 rules out **AGSL / `RuntimeShader`** (API 33+), so any shader work on the primary device must
go through OpenGL ES.

## Options considered

1. **Web-first**: full-screen WebView renders the whole scene (WebGL2 + CSS), Kotlin shell only hosts it.
2. **Native scene**: Compose + Coil for the photo stage, an OpenGL ES 3.2 stage for shader
   transitions, Compose for overlays, WebView confined to arbitrary-HTML widgets.
3. **Flutter**: strong compositing and shader story, but awkward inside a `DreamService`, and it
   would put a platform-view boundary exactly where the HTML widgets live.

## Decision

**Option 2.** The photo stage is native.

Reasoning, in the order that actually decided it:

- **WebView is not Chrome.** It is single-process with a combined UI/compositor thread, and WebGL
  calls cross a command buffer with synchronous IPC — the documented source of multi-hundred-
  millisecond stalls on specific GPU drivers. Unlike the browser, WebView applies **no GPU blocklist
  and no driver workarounds**, and it can silently fall back to software rasterization. On a TV box
  with a lightly-tested driver, that risk lands on the one surface that must look perfect.
- **The web's apparent advantage on transitions was illusory.** gl-transitions are plain GLSL; they
  port to GL ES 3.2 essentially unchanged. What the web actually offered was layout, text and
  iteration speed — none of which is needed by the photo stage itself.
- **Where the web *is* genuinely better — layout of arbitrary content and the config UI — we keep
  it**, as a confined WebView panel and as the browser-side config SPA.

Charts do not need a WebView at all: the brain renders Grafana panels to PNG server-side
(`/render/d-solo`) and the TV draws an image. HASS entity values arrive as data in the render plan
and are drawn by native widgets. WebView is therefore an escape hatch, not a dependency.

## Staging

- **M1** — Compose-only stage: cross-fade and Ken Burns via `graphicsLayer` (GPU-composited
  RenderNode transforms, so panning is nearly free), collages via ordinary layout.
- **M2** — add a GL ES 3.2 stage for shader transitions when the effect vocabulary outgrows
  transform+alpha.

## Consequences and known traps

- If the GL stage is hosted in a `SurfaceView`, **`setZOrderOnTop(true)` will hide every ordinary
  View in the window**, including overlay Compose content and the WebView panel; and
  `setZOrderMediaOverlay` cannot be changed after the window is attached. `TextureView` gives honest
  alpha blending with overlays at the cost of an extra copy. In M1 the question does not arise,
  because a Compose stage is ordinary views.
- Compose inside a `DreamService` needs `LifecycleRegistry` + `SavedStateRegistry` wired onto the
  ComposeView by hand (`DreamServiceCompat` pattern), and `setInteractive(true)` for D-pad control.
- **Google TV / Chromecast has blocked third-party screensavers since 2022**; the workarounds are an
  ADB-set `screensaver_components` or launching the app as a plain activity. The app must therefore
  work as a normal full-screen activity as well as a dream — which also makes it usable on any other
  display.

## Measured on the Shield, 2026-08-22

The spike was run the cheap way round: the browser console's player was pointed at the television
through a WebView shell, so the web renderer could be measured *as a finished thing* rather than as
a guess. The same device, the same photographs, 90-second samples during continuous panning.

| | web renderer (WebView) | native (the predecessor app) |
| --- | ---: | ---: |
| CPU frame time, p50 | **18 ms** | **5 ms** |
| p99 | 21 ms | 5 ms |
| GPU frame time, p50 | **15 ms** | **4 ms** |
| Missed vsyncs | 0 | 0 |
| Resident memory | 236 MB | 144 MB |

The display runs at 1920×1080 / 59.94 Hz, so the frame budget is **16.7 ms**. The web renderer sits
just past it — consistently, without spikes or missed vsyncs, but past it. That is the worst place
to be for this product specifically: the motion is a slow linear pan, which is the pattern where
dropped frames are most visible. Native has roughly 3.5× the headroom on identical work.

Retiring the faded-out layer from compositing changed nothing (18 ms before and after), which places
the cost in animating one full-screen scaled photograph rather than in anything incidental.

**So the decision stands, now on evidence rather than reasoning.** The scene is native.

Two things the spike produced that are worth keeping regardless:

- **The web player is the design surface.** The look — cover-and-pan, vertical reveal for portraits,
  face bias, captions, widget slots — was developed and argued over in a browser at a fraction of
  the cost of doing it on a television, and the native renderer now has a working reference to
  match rather than a description to interpret.
- **The WebView client works today.** It is a legitimate way to put the product on any screen in the
  house — an old tablet, a spare monitor — and it stays as that, rather than being thrown away.

## The native renderer, built (2026-08-22)

M1 exists. Both renderers now ship in the same APK and the brain chooses between them —
`frame.engine`, `web` or `native`, one setting in the console. A browser ignores it, because a
browser cannot be anything but the web player; a device can pin itself with `-e engine web|native`,
because one number for a house is the wrong shape when the house holds a Shield and a stick.

Two things about the shape of it differ from what this ADR decided, and both are worth writing down.

**It is built on the View system, not Compose.** The staging above says "Compose-only stage:
cross-fade and Ken Burns via `graphicsLayer`", and what it is actually built from is two `ImageView`s
and four `LinearLayout`s. The reason is the reason the renderer exists at all: it is for hardware the
WebView is too heavy for, and an APK that pulls in a UI toolkit and an image library to draw two
photographs and a caption is pushing in the opposite direction. The M1 vocabulary is a cross-fade, a
linear transform and text in four corners — `View.translationX` and `scaleX` are RenderNode
properties, which is the same GPU path `graphicsLayer` compiles down to, so nothing was given up but
the syntax. The client's dependency list is still empty, and the one dependency that was added
(JUnit) never reaches a device.

This does not foreclose M2. When the effect vocabulary outgrows transform-and-alpha, or when the
overlay needs the real layout the Home Assistant tiles need, Compose is what to reach for — and by
then it will be paying for something.

**It leaves things out on purpose.** No Home Assistant tiles, no Grafana panels, no filmstrip, no
face picker. Those are most of the weight and all of the difficulty in the web player: a value
system, a live stream of entity states, an interactive mode with a focus ring, a scene cursor that
has to guess which scene a lamp is showing. A renderer that runs everywhere is worth more than a
second complete one, and half of what makes the first one good is that it was allowed to be
expensive. The brain states which widget types the chosen engine will not draw
(`config.EngineOmits`) and the console marks them where somebody is placing them, so this is a
stated limitation rather than a tile that quietly fails to appear.

What both renderers share is not code — they are in different languages — but arithmetic. The pan,
the cover scale, the enlargement cap, the face bias and the pairing are a line-for-line port of
`planMotion()` in `player.js`, and the port is under test on the JVM
(`tv/app/src/test/kotlin/.../MotionTest.kt`). That is what makes "the same look, drawn twice" a
claim with something behind it.

## What would reopen this

A primary device where the surface is 4K and the native decode path becomes the bottleneck instead —
or a WebView that closes a 3.5× gap, which would take a change in the platform rather than in this
code.

## A later data point: the filmstrip (2026-08-22)

Measured on the same Shield while sweeping the filmstrip, against the idle slideshow in the same
session. `dumpsys gfxinfo`, 1000–1900 frames each, 16.7 ms budget:

| | median | p90 | p95 | p99 | missed vsync |
| --- | ---: | ---: | ---: | ---: | ---: |
| idle slideshow | 18 ms | 20 ms | 26 ms | 125 ms | 7 |
| sweeping the strip | 18 ms | 24 ms | 53 ms | 150 ms | 7 |

The interesting number is the one that does **not** move. The median is 18 ms whatever the player is
doing, which is the figure this ADR was decided on — the cost of the web stack itself, not of
anything drawn on top of it. The strip adds 4 ms at p90 and doubles p95, and that is after the
obvious work was taken out of the key path (see [on-screen-actions.md](../on-screen-actions.md)):
the thumbnails are Immich's own 11 kB webp and were never the cost.

So an interaction that feels heavy on this client will keep feeling heavy however carefully it is
written, because it starts 1.3 budgets behind. Nothing here reopens the decision; it is one more
measurement pointing the same way.

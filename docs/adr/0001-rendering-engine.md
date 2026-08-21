# ADR 0001 — Rendering engine: native scene, web only at the edges

**Status:** accepted, pending confirmation by the M0 device spike (see [../spike-protocol.md](../spike-protocol.md))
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

## What would reopen this

Measured evidence from the M0 spike that the native stage cannot hold frame pacing or memory on the
SHIELD, *and* that a WebView stage can — or a future primary device where the surface is 4K and the
native decode path becomes the bottleneck instead.

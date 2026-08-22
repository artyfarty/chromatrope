# The television client

A shell that hosts a renderer, handles the remote, and plugs into Android's screensaver machinery.
It needs one URL, and the library, the selection and the image bytes all arrive from the brain.

It holds **no credentials of anybody else's** — no Immich key, no Home Assistant token, nothing that
would be worth stealing off a television. The one thing it does hold is its own: a token the brain
issued to this screen when an administrator let it in, which plays photographs and nudges the
widgets on its own frame, and revoking it stops this screen and nothing else. That is what lets a
screen in a living room be treated as untrusted. See [authorisation.md](authorisation.md).

**A new screen shows a pairing code** and waits for somebody to approve it in the console's
**Screens** tab. Both renderers do this — the web player draws it as a page, the native one draws it
itself — and neither can be typed into, which is the entire reason the code goes the other way.

Source: [`tv/`](../tv). Package `io.chromatrope.tv`; debug builds install as `…tv.debug`, so a test
can never disturb a screensaver somebody is using.

## Two ways in, both required

- **`FrameDream`** — the screensaver proper, started by Android when the television has been left
  alone. It is **interactive** on purpose: a dream normally exits at the first sign of life, which
  would make the remote useless on something people look at and then want to move through.
- **`FrameActivity`** — the player as an ordinary full-screen app. Not a fallback: Google TV has
  blocked third-party screensavers since 2022, so on that hardware it is the only way in. It also
  makes the thing testable without waiting for a device to go idle.

## The remote

Handled by the host rather than the page, because a directional pad arrives as key events to the app
and the page has no way to hear them until it has focus — which, on a screensaver, it may never take.

The native renderer gets the same key events through the same interface and answers them itself:
left and right move through the plan, the centre key opens the action menu (like, never again,
pause), and up and down are swallowed rather than passed on — they belong to the widgets and the
filmstrip, which it does not draw, and on a screensaver an unused key ends the dream. Everything
below is about the web renderer.

The shell does not interpret the pad; it forwards every direction to one entry point in the page,
`frameKey('up'|'down'|'left'|'right'|'ok'|'back')`, and the page decides what the press means.
Left and right move through the plan while the slideshow has the pad and adjust a thermostat while
the widgets do — and only the page knows which of those is true.

**Back is the exception, and the reason there is a bridge at all.** It means *stop adjusting the
thermostat* while the page is interactive and *wake the television up* otherwise.
`evaluateJavascript` answers asynchronously while `dispatchKeyEvent` has to decide now, so the page
tells the shell when the mode changes — `ChromatropeHost.setInteractive(bool)` — and the shell
remembers. Two other methods, and no more: `setEngine(name)`, because a page cannot replace itself
with a native renderer and has to ask the shell to; and `setToken(token)`, so that a screen let in
while running the web player is still the same screen if it later switches to the native one. Three
methods, nothing else exposed — the less of the host a page can reach, the less a compromised brain
could do with it.

The interactive mode itself is [widgets.md](widgets.md).

## What it renders: the web player, or the fallback

The app ships two renderers and they are not equals.

**`web` is the renderer.** A `WebView` on the brain's own player (`/frame`) — the same one the
console previews with. It is complete, it is where the look is developed and argued over at a
fraction of what doing that on a television costs, and it reaches every screen in the house the
moment the brain restarts. This is the default and the thing to leave alone.

**`native` is a reduced fallback**, for a screen that cannot run the above. It draws the
photographs, the pairs, the pan, the backdrop and the caption, and nothing else. It is deliberately
and permanently smaller: a second complete renderer costs twice to build and twice to change forever
after, which is not a trade worth making so that a Shield can save two milliseconds — see
[adr/0001](adr/0001-rendering-engine.md), which was reversed on exactly this.

Measured against each other on a Shield, same APK, same photographs
([adr/0001](adr/0001-rendering-engine.md)):

| | `web` | `native` |
| --- | --- | --- |
| What it is | a `WebView` on the brain's player | this app, drawing with the View system |
| CPU / GPU frame time, p50 | 18 ms / 15 ms | 5 ms / 2 ms |
| Missed vsyncs, either way | 0 | 0 |
| Resident | 493 MB | 362 MB |
| Draws | everything | photographs, pairs, the pan, the backdrop, caption, clock, date |
| Does not draw | — | Home Assistant tiles, Grafana panels, the filmstrip, the face picker |
| Deployed by | deploying the brain | installing an APK |

The budget is 16.7 ms, so the web player is past it — consistently, with nothing dropped and nothing
visible. That is a reason to have a fallback for hardware with less headroom, and not a reason to
switch a screen that is fine.

Where they overlap they agree, because they run the same arithmetic: `Motion.kt` is a line-for-line
port of `planMotion()` in `player.js` — cover scale, the enlargement cap, the narrow column, the
face bias, the opposite directions of a pair — and it is under test on the JVM. A screen that has
fallen back still looks like the others rather than like a different product.

The shell (`FrameHost`) holds whichever one is drawing and swaps it when the brain's answer changes;
both implement one interface (`FrameSurface`) and the shell knows nothing else about them.

**Nothing is asked of the brain before the first pixel.** The renderer that starts is the one that
was right last time; whichever it turns out to be reports what the brain actually wants as soon as
it has read a plan, and the swap happens then. A television that has to complete a round trip before
it can draw is a black rectangle at exactly the moment a room goes quiet.

### Choosing, and pinning

The setting lives in the brain rather than on the device because turning it in a browser and
watching the wall is the only comfortable way to find out whether a screen needs the fallback.

```sh
# in the brain, for every screen at once: Settings → Frame → Renderer, or
curl -X PUT http://<brain-host>:8477/api/frame -d '{"engine":"native"}'

# on one device, overruling the brain — for the odd screen out in a mixed house
adb shell am start -n io.chromatrope.tv.debug/io.chromatrope.tv.FrameActivity -e engine native
adb shell am start -n io.chromatrope.tv.debug/io.chromatrope.tv.FrameActivity -e engine auto
```

`auto` clears the pin and goes back to following the brain. The console marks widgets the chosen
renderer will not draw, so a missing tile is a stated limitation rather than a mystery; the brain
owns that list (`config.EngineOmits`) and a test keeps the console's copy of it honest.

### What the native renderer keeps when the brain goes away

Degradation is a feature. The last plan is written to disk on every fetch and the photographs are in
a bounded disk cache, so a cold start with no brain at all is still a slideshow — the evening's
photographs, played again, rather than an error on a wall. It reconnects to the event stream by
itself and picks up whatever changed while it was gone.

## Building and installing

The sources live in this repository, but the Android toolchain on the development machine is the
Windows one, so [`tv/scripts/build.sh`](../tv/scripts/build.sh) mirrors the module to an NTFS
workspace and runs Gradle there. Overrides: `ASCR_TV_WORKSPACE`, `ASCR_ANDROID_SDK`.

```sh
./tv/scripts/build.sh                  # assembleDebug
adb install -r <workspace>/app/build/outputs/apk/debug/app-debug.apk
```

`adb` here is a Windows binary, so it needs a **Windows path** to the APK — a `/mnt/c/...` path
fails with "failed to stat".

## Configuring a device

A television cannot reasonably be typed into, so configuration arrives by intent:

```sh
adb shell am start -n io.chromatrope.tv.debug/io.chromatrope.tv.FrameActivity \
  -e url http://<brain-host>:8477 -e device living-room [-e engine native|web|auto]
```

The device name here is a **suggestion**: it is what the pairing screen offers itself as, and an
administrator confirms or changes it when they let the screen in. It defaults to the hardware model.
It matters because it is what shared playback history is keyed on — a screen that could name itself
could read another screen's history and decide what the house had already seen, which is why the
name comes from the token rather than from the request.

Everything else — albums, weights, dwell, overlays — is set in the brain's console, which is a far
better place to choose albums than a remote control.

## Making it the screensaver

```sh
adb shell settings get secure screensaver_components      # note the old value first
adb shell settings put secure screensaver_components \
  io.chromatrope.tv.debug/io.chromatrope.tv.FrameDream
```

Keep the previous value: restoring is the same command with it. On Google TV hardware this is the
only way to select a third-party screensaver at all, and on some devices it does not take.

## Measuring it

```sh
adb shell dumpsys gfxinfo <pkg> reset && sleep 90 && adb shell dumpsys gfxinfo <pkg>
adb shell dumpsys meminfo <pkg> | grep TOTAL
adb exec-out screencap -p > shot.png
```

Read the percentiles rather than the "janky frames" percentage: a renderer that is *consistently*
just past the vsync budget reports ~98 % janky while looking perfectly smooth, and one that misses
badly but rarely reports far less. `Number Missed Vsync` and the 50th/99th percentiles are what
actually describe the experience.

### What size does it think it is

The player reports its viewport with every batch it asks for, and `GET /api/status` (and the
console's status bar) shows it per screen. When a margin looks wrong on the television and right in a
browser, this is the first thing to read: `1920×1080` physical against a `960×540` CSS viewport at
dpr 2 means the page has the whole screen and the stylesheet is what to argue with. Anything else
means the window is not the display, and no amount of CSS will fix it.

For reference, the display side of the same question:

```sh
adb shell wm size; adb shell wm density
adb shell dumpsys window windows | grep -A6 <pkg>   # mFrame, mAppBounds, w…dp h…dp
```

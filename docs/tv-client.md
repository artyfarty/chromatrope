# The television client

A shell that hosts the player, handles the remote, and plugs into Android's screensaver machinery.
It holds **no credentials of any kind**: it needs one URL, and the library, the selection and the
image bytes all arrive from the brain. That is what lets a screen in a living room be treated as
untrusted.

Source: [`tv/`](../tv). Package `io.chromatrope.tv`; debug builds install as `…tv.debug`, so a test
can never disturb a screensaver somebody is using.

## Two ways in, both required

- **`FrameDream`** — the screensaver proper, started by Android when the television has been left
  alone. It is **interactive** on purpose: a dream normally exits at the first sign of life, which
  would make the remote useless on something people look at and then want to move through.
- **`FrameActivity`** — the player as an ordinary full-screen app. Not a fallback: Google TV has
  blocked third-party screensavers since 2022, so on that hardware it is the only way in. It also
  makes the thing testable without waiting for a device to go idle.

The remote is handled by the host rather than the page, because a directional pad arrives as key
events to the app and the page has no way to hear them until it has focus — which, on a screensaver,
it may never take. Right and left move through the plan; centre pauses; back ends the dream.

## What it renders

Today: a `WebView` pointed at the brain's own player (`/frame`). That is the same renderer the
browser console previews with, which is the whole point — the look is developed in a browser and
measured on the television without being written twice.

Whether it stays is settled by measurement, not preference: see
[adr/0001](adr/0001-rendering-engine.md), which records the numbers from the device (18 ms per frame
against native's 5 ms, against a 16.7 ms budget). The native renderer is the destination; the
WebView is a working client in the meantime and a way to put this on any other screen in the house.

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
  -e url http://<brain-host>:8477 -e device living-room
```

The device name is what playback history uses to tell two screens apart; it defaults to the hardware
model. Everything else — albums, weights, dwell, overlays — is set in the brain's console, which is
a far better place to choose albums than a remote control.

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

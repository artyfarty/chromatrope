# Architecture

Two components, split along the seam **"what to show" vs "how to show it"**, because those two
halves have opposite iteration profiles: selection logic changes constantly and wants a restart-fast
home, while the renderer wants deterministic control of the GPU and memory.

```
NAS, own compose stack attached to Immich's network
  brain (Go)
    ├── Immich Postgres, read-only role  ── metadata, albums, faces, exif, embeddings
    ├── Immich HTTP API                  ── image bytes; also full fallback transport
    ├── own store                        ── playback history, pool weights, config, device profiles
    ├── widget aggregation               ── HASS websocket, Grafana panel PNGs (tokens live here)
    └── HTTP: /api/next, /media/..., /ws, config SPA
                    │
TV (Kotlin, Compose + GL ES)
    └── thin player: scene, transitions, overlays, local cache, D-pad, DreamService
```

## Responsibility split

| Concern | Lives in | Why |
| --- | --- | --- |
| Which asset appears in the next slot | brain | Needs the whole library, history across devices, and frequent algorithm changes. |
| Clustering, weighting, dedup | brain | Same; also cheap next to the DB, expensive over HTTP. |
| Credentials for Immich / HASS / Grafana | brain | The TV is a display in a living room; it should hold no secrets. |
| Widget *values* (entity states, chart images) | brain | One aggregation point, cached, no per-TV integrations. |
| Transitions, Ken Burns, collage layout | TV | Needs GPU-level determinism; see [adr/0001](adr/0001-rendering-engine.md). |
| Decode, bitmap cache, frame pacing | TV | Dominates device memory; must be controlled locally. |
| Playback continuity when the NAS is down | TV | See degraded mode below. |
| Telling screens that settings changed | brain | A push, not a poll: see [brain-api.md](brain-api.md). |
| Acting on a Home Assistant entity | brain | The token is there, and the allowlist of what may be acted on is "what a widget currently shows": see [widgets.md](widgets.md). |
| Which widget the remote is pointing at | TV | Focus is a property of the screen somebody is standing in front of, not of the house. |

## Data flow for one slot

1. TV asks the brain for the next *N* slots (it keeps a lookahead buffer, it does not ask per frame).
2. The brain returns a **render plan** per slot: media URLs (through the brain's own media endpoint,
   so no Immich credentials are needed client-side), display metadata (pool/album name, place, capture
   date), rendering hints (portrait/landscape, face rectangles, suggested pan direction, dominant
   colour for the backdrop), dwell time, and the widget payloads that should be visible.
3. TV prefetches and decodes ahead of time, then renders the slot and reports back what it actually
   showed, so history/dedup stay accurate across devices.

The render plan is the contract between the halves. Keep it explicit and versioned: the brain may
gain smarter selection without an APK rebuild only for as long as the plan's shape stays stable.

## Degraded mode (a first-class requirement)

The NAS reboots, gets upgraded, and occasionally breaks. The TV must therefore:

- keep a **local cache** of recent render plans and their decoded-source images, sized in the tens of
  slots — enough for an evening;
- when the brain is unreachable, keep playing from that cache, reshuffling locally, and surface the
  state as a discreet indicator rather than an error screen;
- resume cleanly, without a burst of catch-up requests, when the brain returns.

## The client, as built

The television client ([tv-client.md](tv-client.md)) is a shell around a renderer: dream service,
activity, remote control, and one configured URL. It holds no credentials.

The renderer inside it is the brain's own web player, which is also what the console previews with —
one implementation, developed in a browser and measured on the device. Beside it the app carries a
**reduced native fallback** for hardware that cannot run a WebView doing this, and the brain says
which a screen should use. Which is the product and which is the escape hatch was argued twice and
settled in [adr/0001](adr/0001-rendering-engine.md), along with the device measurements.

## Deployment shape

The brain runs as its **own compose project** joined to Immich's network — not as an edit to Immich's
own compose file, which stays upstream-clean. It needs:

- a read-only Postgres role on Immich's database (never the Immich superuser);
- an Immich API key with the minimal permission set (see [immich-integration.md](immich-integration.md));
- its own persistent volume for playback history and config.

A second TV is just another device profile; the brain is already the shared point of truth for
"what was shown recently", so cross-device repetition is avoidable by construction.

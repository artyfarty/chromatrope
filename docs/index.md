# Docs index — chromatrope

This is the index of project documentation. Read the relevant doc here **before** planning work, and keep this index in sync when you add, rename, or remove docs.

The front door is the [README](../README.md): what the thing is and what it does. These are the
working notes underneath it — the *why*, the quirks, and the measurements.

| Document | What it covers |
| --- | --- |
| [installation.md](installation.md) | The walkthrough: from an Immich install to a photograph on a wall — the read-only role, the mount, compose, choosing what it shows, the television. |
| [architecture.md](architecture.md) | The brain/TV split, data flow, degraded mode, where each responsibility lives. |
| [selection-model.md](selection-model.md) | The "what to show" value system: source pools, temporal clustering, spread-weighted album sampling. Ported from the AerialViews fork. |
| [immich-integration.md](immich-integration.md) | Reading Immich: the DB-first path, the HTTP API fallback, Immich v3 API quirks, schema-guard requirements, least-privilege access. |
| [portrait-rendering.md](portrait-rendering.md) | Portrait handling: Ken Burns pan, face bias, the face-bbox coordinate-frame gotcha, the EXIF-orientation defect and how the brain fixes it. |
| [brain-api.md](brain-api.md) | The brain's HTTP surface: the render plan a frame consumes, playback feedback, media proxying, and the tuning endpoints behind the admin console. |
| [authorisation.md](authorisation.md) | Who may do what: signing in with an Immich administrator account, the three classes of route, letting a screen in by code, and what a stolen token is worth. |
| [on-screen-actions.md](on-screen-actions.md) | What the remote can do to a photograph: the action menu, like and never-again, where verdicts live, and the filmstrip through a source. |
| [widgets.md](widgets.md) | What appears over the photograph: corner stacks, the thermostat/light value system, how Home Assistant is read and acted on, and the remote's interactive mode. |
| [tv-client.md](tv-client.md) | The Android shell: the dream and the activity, the web player and the reduced native fallback, building and installing it, configuring a device, and how to measure it. |
| [deployment.md](deployment.md) | Running the brain as a sidecar beside Immich: what it needs from the host, the two things that will bite, and measured numbers. |
| [spike-protocol.md](spike-protocol.md) | The M0 de-risking spikes (device rendering + Immich DB) and their pass/fail criteria. |
| [adr/0001-rendering-engine.md](adr/0001-rendering-engine.md) | Decision: native scene — **reversed in part**. The web player is the renderer; native is a reduced fallback for hardware that cannot run it. The device measurements, and the cost they did not weigh. |
| [adr/0002-brain-placement.md](adr/0002-brain-placement.md) | Decision: the brain is a Go service co-located with Immich, reading its DB, not an in-app Kotlin module. |

## Conventions

- One doc per topic/area (architecture, an external API, a parsing quirk, a decision record).
- Record hard-won knowledge: API quirks, edge cases, known limitations, and the *why* behind decisions.
- When code changes invalidate a doc, update the doc in the same change.
- Decisions that were argued about go in `adr/` with the losing alternatives and the condition that
  would reopen them — so they don't get re-litigated from scratch a month later.
- **No personal data**: use placeholders (`<immich-host>`, `<nas>`, `<device-ip>`) rather than real
  addresses, album names, or paths.

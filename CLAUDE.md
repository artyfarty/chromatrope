# chromatrope

Android TV photo-frame screensaver backed by an Immich-side brain — smart slideshow, cinematic
stills, HASS/Grafana widgets, browser-based config.

> **Visibility:** Public

## What this is

A screensaver / photo frame for Android TV (primary target: NVIDIA SHIELD) that plays stills from
a self-hosted [Immich](https://immich.app) library. It is split in two:

- **`brain/`** — a Go service that runs next to Immich (own compose stack, attached to Immich's
  network). It decides *what* to show: source pools, temporal clustering, weighted sampling,
  playback history, widget data aggregation. Serves the TV client and the browser config UI.
- **`tv/`** — an Android TV app (Kotlin, Compose + OpenGL ES) that decides *how* to show it:
  transitions, Ken Burns, collages, overlays, widget rendering. Deliberately thin — no secrets,
  no selection logic, but a local cache so it keeps playing when the brain is unreachable.

The named ancestor: a *chromatrope* is a magic-lantern slide of two counter-rotating painted discs
producing an endlessly morphing pattern. The 19th-century magic lantern is also where *dissolving
views* — the cross-fade — was invented.

## Directives

- All configuration (URLs, API keys, DB credentials, hostnames) **must** come from configuration files, never hardcoded. Prefer stable file-based formats (yaml, toml) for config; use environment variables **only** when there is genuinely no other way (e.g. a secret that must not touch disk, or a platform that injects config solely via env). Use generic placeholders in examples.
- **Read `docs/` before planning** — always consult existing research, findings, and design docs before proposing changes or starting new work. Start from the docs index (`docs/index.md`) to find the relevant document. The docs contain hard-won knowledge about API quirks, country-specific parsing rules, and known limitations.
- **Update `docs/` before committing** — when implementation reveals new findings, edge cases, or changes to architecture/decisions, update the relevant docs first, and keep the docs index (`docs/index.md`) in sync. Docs must stay in sync with the code. If a doc doesn't exist for a new area, create one and add it to the index.
- **Language** — all committed artifacts (code, comments, identifiers, commit messages, docs, `CLAUDE.md`) are written in **English**. The agent's conversation with the user may be in **any language** — match the user; only the artifacts are English-only.

## Project-specific directives

- **Immich's database is read-only, always.** The brain reads Immich's Postgres through a
  dedicated read-only role. It must never write to Immich's schema — all of our own state lives in
  our own store. Immich's schema is internal and unversioned: keep every reference to it inside the
  schema-mapping package, and keep the startup schema guard working (see `docs/`).
- **Two transports, one interface.** Anything read from Immich's DB must also be expressible over
  Immich's HTTP API, so the brain can fall back when the DB is unavailable or its schema moved.
  Don't let SQL specifics leak into selection logic.
- **The TV client holds no secrets.** Immich/HASS/Grafana credentials live in the brain only. The
  TV app talks to the brain and to nothing else.
- **Degradation is a feature, not an afterthought.** The NAS reboots. The TV must keep playing from
  its local cache, and say so quietly rather than showing an error screen.

## Sibling-project initialization

- If you create a **sibling project** (anything at `../<name>` outside this repo), don't leave it as a bare folder. Give it the same baseline setup this project has, before writing substantial code into it:
  - its own `CLAUDE.md` stating the project's purpose, directives, and intended visibility;
  - a `docs/` folder with an index (`docs/index.md`) for design notes and findings;
  - its own initialized git repository with a sensible `.gitignore`.
- First decide and record the new project's visibility (private vs. public) and apply matching precautions — e.g. keep personal data and internal hostnames/IPs out of anything that may become public.

## Public-project rules

- This is a **public** project: `origin` is the private Gitea, `github` is the public mirror at
  `github.com/artyfarty/chromatrope`. Treat everything committed as world-readable, including
  commit messages and everything already in the history.
- **Never expose personal data** in code, comments, examples, commit messages, docs, or any committed file: IP addresses, hostnames, domain names of personal infra, API keys/tokens/passwords, asset/user IDs, GPS coordinates of real photos, or paths/filenames that reveal personal info. Store deployment-specific details in Claude memory (outside repo scope), not in project files. Use generic placeholders in examples.
- **Real library specifics count as personal data**, and they are the ones that slip through: album
  names, person names, device names, folder names. Measured numbers from the reference library are
  fine — they are what makes a claim checkable — but the thing measured gets a generic name. An
  album name reached a public commit exactly this way, in a table of measurements.
- A `LICENSE` file is present (MIT); keep it accurate.

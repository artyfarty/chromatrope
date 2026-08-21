# ADR 0002 — The brain runs next to Immich, in Go, reading its database

**Status:** accepted
**Date:** 2026-08-21

## Context

"What to show" needs the whole library's metadata, a persistent history, and constant algorithmic
tinkering. Three placements were on the table:

1. **In-app Kotlin module** (Ktor server inside the Android app, optionally also runnable as a
   container). Maximises reuse of the predecessor fork's ~1500 lines of Immich code and works with
   no infrastructure at all.
2. **Homelab service, HTTP-only** — same logic, but remote, talking to Immich over its public API.
3. **Homelab service co-located with Immich**, reading Immich's Postgres directly, with the HTTP API
   kept as a fallback transport.

## Decision

**Option 3, written in Go.**

### Why co-location with the database wins

Most of the predecessor fork's Immich code was not logic — it was *transport workarounds*, and
direct SQL deletes the entire category:

| Worked around over the API | In SQL |
| --- | --- |
| Immich v3 returns an empty `assets` array from the album endpoint → per-album paginated `search/metadata` | one join |
| `search/metadata` never says which album an asset came from, yet per-asset attribution drives both the overlay and the album-weighted sampling | a column in that same join |
| Face boxes moved to a per-asset endpoint in v3 → one request **per portrait** (measured at roughly 13 minutes of warm-up for a few thousand assets) | one query for the whole library |
| 250-item pages, cursor handling, pool stitching | `LIMIT`/nothing |

More importantly, the database offers capability the API does not: Immich stores **CLIP embeddings**
for smart search in pgvector. That is the direct route to visual-diversity sampling ("don't show
three similar sunsets in a row"), similarity-based sequencing, and semantic pools without manual
curation — features that would be the difference between a slideshow and a good photo frame.

Secondary but real: algorithm changes ship with a container restart instead of an APK rebuild;
multiple TVs share one history; expensive work (clustering the library, computing per-asset render
hints) can run on a schedule instead of at screensaver start.

### Why Go rather than Kotlin

The reuse argument that favoured Kotlin was carried almost entirely by the API client — the parts
SQL replaces. What remains is pure logic (clustering, weighted sampling: a few hundred lines) with
unit tests that act as an executable specification, and that ports cheaply to any language.

With reuse neutralised, Go wins the remaining criteria for a service that lives in a compose stack:
a single static binary, `pgx`, a small resident footprint, trivial cross-compilation and CI, and
`embed.FS` for shipping the config SPA inside the binary. The Android app stays Kotlin; the two
halves meet over HTTP, so the language split costs nothing at the seam.

## Consequences

- **Immich's schema is internal and unversioned**, and it was reshaped substantially at v2→v3.
  Reading it directly means accepting breakage on upgrades. Mitigations are mandatory, not optional:
  a dedicated **read-only** Postgres role; all schema knowledge confined to one mapping package; a
  **startup schema guard** that verifies expected tables/columns and the server version and fails
  loudly — falling back to API mode rather than silently serving an empty pool.
- The HTTP API path stays a **working** fallback rather than dead code. It is also what makes the
  project usable by anyone who cannot reach the database.
- The TV client depends on the NAS for new content; this is covered by the local cache and degraded
  mode described in [../architecture.md](../architecture.md).
- The brain deploys as its own compose project attached to Immich's network, leaving Immich's own
  compose file untouched.

## What would reopen this

If the schema guard starts firing on routine Immich upgrades often enough to be a maintenance tax,
demote the DB to an optimisation and make the API path primary — the interface split is designed to
make that a configuration change, not a rewrite.

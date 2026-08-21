# Immich integration — database first, API as fallback

Two transports behind one interface: SQL against Immich's Postgres for metadata, and Immich's HTTP
API for image bytes and as a complete fallback. Rationale in
[adr/0002](adr/0002-brain-placement.md).

Everything here was verified against Immich **3.x**.

## Database path (primary, read-only)

**Access.** A dedicated read-only role, never Immich's own database user. The brain must never write
to Immich's schema; all of our state lives in our own store. The exact grants are in
`brain/config.example.yaml`; two of them are not obvious and both were learned the hard way:

- **On PostgreSQL 14 and older, `GRANT SELECT` alone does not produce a read-only role.** The
  `public` schema grants `CREATE` to `PUBLIC` by default (fixed in PG 15), so a freshly created
  role can still create objects in Immich's own schema. Close it with
  `REVOKE CREATE ON SCHEMA public FROM PUBLIC` and verify with
  `has_schema_privilege('<role>','public','CREATE') = false` rather than by attempting a write.
- **`ALTER DEFAULT PRIVILEGES … GRANT SELECT ON TABLES` is what survives Immich upgrades.** Without
  it, every migration that adds a table leaves the brain without access to it — and the failure
  surfaces later, on production, as missing data rather than as an error.

**Effect on Immich itself: none.** Immich connects as a superuser, which bypasses privilege checks
entirely, and the schema owner keeps its own `CREATE` — the revoke only removes the implicit grant
to unnamed roles. Three situations would change that, all of them under the operator's control:

1. switching Immich to a **non-superuser, non-owner** role that relied on `PUBLIC`'s default
   `CREATE` — its migrations would then fail until it is granted `CREATE` or made schema owner;
2. a future Immich version creating objects **in a new schema** — the default privileges do not
   reach there, and the brain's schema guard (which inspects `public`) would report missing tables
   rather than silently serving nothing;
3. **restoring the database from a dump taken before this setup** — the old ACL returns and the role
   disappears, so the grants have to be reapplied.

**Confinement.** All knowledge of Immich's table and column names lives in a single schema-mapping
package. Selection logic consumes our own domain types, so a schema change is a localised repair and
the API fallback stays behaviourally identical.

**Schema guard (mandatory).** Immich's schema is internal, unversioned, and was reshaped
substantially between v2 and v3. On startup the brain must:

1. read the server version;
2. verify that every table/column it depends on exists with the expected type;
3. on mismatch, log loudly, alert, and **fall back to API mode** — never silently serve an empty pool,
   which is exactly how this class of breakage hides (the observed symptom of the v3 album change was
   "no assets found", not an error).

An integration test that runs the guard against a live instance is the cheapest early warning.

**What we read:** assets (id, type, capture time, dimensions, favourite/rating flags), album
membership *with attribution*, EXIF (place, orientation, camera), detected faces with their bounding
boxes and the frame those boxes were measured in, and CLIP embeddings for diversity sampling.

### Schema map (measured against Immich 3.0.1, Postgres 14)

v3 uses **singular** table names; a v2-era guess (`assets`, `albums_assets_assets`, `exif`,
`asset_faces`) will find nothing. Quoted camelCase column names are mandatory.

| What | Where |
| --- | --- |
| Assets | `asset` — `id`, `type`, `localDateTime`, `fileCreatedAt`, `width`, `height`, `isFavorite`, `originalPath`, `deletedAt`, `visibility` (enum, `timeline`), `isOffline`, `duration`, `stackId`, `duplicateId`, **`thumbhash`** |
| Album membership | `album_asset` (`albumId`, `assetId`), indexed both ways; album names in `album.albumName` |
| EXIF / place / rating | `asset_exif` — `orientation`, `city`, `state`, `country`, `dateTimeOriginal`, `rating`, `latitude`/`longitude`, `timeZone`, `make`/`model` |
| Faces | `asset_face` — `boundingBoxX1..Y2`, **`imageWidth`/`imageHeight`** (the frame the box lives in), `personId`, `isVisible`, `deletedAt` |
| CLIP embeddings | `smart_search` (`assetId`, `embedding vector(512)`), indexed by `clip_index` — vchordrq, cosine |
| Face embeddings | `face_search` + `face_index` |
| Rendered files on disk | `asset_file` (`type` ∈ `preview`, `thumbnail`, `fullsize`, `encoded_video`, `sidecar`; `path`) |

Filter for playable stills: `deletedAt IS NULL AND visibility = 'timeline' AND isOffline = false AND
type = 'IMAGE'`.

### Measured cost (real library: ~45 k live assets, ~42 k images, 323 albums)

| Query | Time |
| --- | --- |
| Full album pool — every album asset with attribution, EXIF, dimensions, thumbhash, in one query (19 868 rows) | **232 ms** |
| Per-album size and temporal spread — the sampler's entire input | **66 ms** |
| Every face box for every portrait, one query (5 719 rows) | **63 ms** |
| CLIP nearest-neighbour, cold / warm | **432 ms / 7.5 ms** |

For comparison, the same face data over the HTTP API costs one request per portrait — roughly 13
minutes of warm-up in the predecessor project. Pool assembly over the API costs one paginated
request sequence *per album*. This is the measurement that justifies [adr/0002](adr/0002-brain-placement.md).

### The vector index is easy to lose by accident

Nearest-neighbour queries against `smart_search` are only fast while the planner can use
`clip_index`. Two ordinary-looking ways of writing the same query silently disable it, and both were
hit while building the diversity scorer:

- **The probe vector must arrive as a scalar subquery, not a joined CTE.** Written as
  `WITH probe AS (…) SELECT … FROM smart_search s, probe p ORDER BY s.embedding <=> p.embedding`,
  the sort key references another relation's column, the index cannot serve it, and the plan becomes
  a sequential scan plus a sort of every embedding in the library — cost 2925 against 47.
- **The row limit must not be a bound parameter.** With `LIMIT $2`, the generic plan cannot tell
  that only a handful of rows are wanted and falls back to the same scan-and-sort. Measured on a
  batch of eight references: **8.7 s with `LIMIT $2`, 147 ms with the limit interpolated.**

Both variants return identical rows, so nothing fails — the feature just becomes too slow to use,
which is the kind of regression that gets blamed on "vector search being heavy". Any change to these
queries should be checked with `EXPLAIN` looking for `Index Scan using clip_index`.

Two things the probe turned up that are worth building on:

- **`asset.thumbhash` is populated for every asset** — a few dozen bytes that decode to a blurred
  preview. Ship it in the render plan and the TV can paint a plausible placeholder instantly, with
  no network round-trip, which is also the answer for the first frame after a cold start.
- **`asset_file` gives on-disk paths** for `preview`/`fullsize` renditions. If the brain mounts
  Immich's media volume read-only, it can serve bytes without touching the API at all. Treat this as
  an optimisation to consider later, not a requirement: it trades a second coupling to Immich's
  internals for lower latency.

## HTTP API path (image bytes, and the full fallback)

Auth is the `x-api-key` header; shared-link mode uses a `key`/`slug` query parameter instead. Response
DTOs should ignore unknown fields — Immich returns far more than we need.

### Least-privilege API key

The brain only ever reads. Granular permissions actually required:

| Endpoint | Permission |
| --- | --- |
| `GET /api/albums`, `GET /api/albums/{id}` | `album.read` |
| `POST /api/search/metadata`, `POST /api/search/random` | `asset.read` |
| `GET /api/assets/{id}` | `asset.read` |
| `GET /api/faces?id=` | `face.read` |
| `GET /api/assets/{id}/thumbnail` | `asset.view` |
| `GET /api/assets/{id}/original` | `asset.download` |

Minimal working set: `asset.read`, `asset.view`, `album.read`, `face.read`. Add `asset.download`
only if originals (rather than previews) are ever served. `person.read` is **not** needed. Never grant
`all`, and never any write permission.

### v3 API quirks the fallback must handle

These cost real debugging time in the predecessor project; they are transport bugs, not logic:

1. **Album assets are no longer inlined.** `GET /api/albums/{id}` returns metadata and `assetCount`
   but an **always-empty** `assets` array. Fetch album contents via `POST /api/search/metadata` with
   an `albumIds` filter, paginating on `assets.nextPage` (1-based `page`, 250 per page is the
   practical maximum). Album *names* can be resolved in one bulk `GET /api/albums`.
2. **Attribution forces per-album fetches.** `search/metadata` does not report which album an asset
   came from, and that attribution is required by both the source label and the sampler — so asset
   fetches stay per-album (run concurrently) even though names are batched.
3. **`GET /api/assets/random` was removed** in favour of `POST /api/search/random`.
4. **Face boxes left the asset detail.** In v2 they were embedded in `people[].faces[]`; in v3 they
   live at `GET /api/faces?id={assetId}`, one entry per detected face with `boundingBoxX1..Y2` plus
   the `imageWidth`/`imageHeight` of the frame the detection ran on — see
   [portrait-rendering.md](portrait-rendering.md) for the coordinate-frame trap.
5. **`GET /api/albums` renamed `shared` to `isShared`.** Only affects the album picker's owned/shared
   split; v3 ignores the unknown old parameter rather than erroring.

## Serving media to the TV

The TV never talks to Immich. The brain exposes its own media endpoint and proxies bytes, which buys
three things beyond credential isolation:

- **a cache** under our control, sized and evicted for slideshow access patterns;
- **normalisation** — orientation correction (see [portrait-rendering.md](portrait-rendering.md)),
  consistent sizing for the display surface, and precomputed render hints such as the dominant colour
  used for backdrops;
- **freedom to change the source** later (originals vs previews, another library entirely) without
  touching the client.

Prefer Immich's preview size over originals for playback: the display surface on the primary device is
1080p, and originals cost bandwidth, decode time and memory for no visible gain.

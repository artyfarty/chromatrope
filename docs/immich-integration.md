# Immich integration — database first, API as fallback

Two transports behind one interface: SQL against Immich's Postgres for metadata, and Immich's HTTP
API for image bytes and as a complete fallback. Rationale in
[adr/0002](adr/0002-brain-placement.md).

Everything here was verified against Immich **3.x**.

## Database path (primary, read-only)

**Access.** A dedicated read-only role, never Immich's own database user. The brain must never write
to Immich's schema; all of our state lives in our own store.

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

# Deploying the brain

The brain runs as a **sidecar beside Immich**: same host, same docker network, same media volume.
That placement is the whole architecture (see [adr/0002](adr/0002-brain-placement.md)); this doc is
how to actually stand it up.

Files live in [`deploy/`](../deploy): its own compose project, deliberately not an edit to Immich's
own compose file, which is upstream-managed.

**Standing it up for the first time is [installation.md](installation.md)** — the linear
walkthrough, including the database role and the television. This page is the reference underneath
it: what it needs and why, the traps, and measured numbers.

## What it needs from the host

| | Why | Access |
| --- | --- | --- |
| Immich's Postgres, on Immich's docker network | metadata: pools, albums, faces, embeddings | **read-only role**, never Immich's own user |
| Immich's media volume, mounted at `/data` | image bytes | **read-only** |
| A directory for its own state | playback history, tuned settings | read-write |

Nothing else. In this shape the brain needs **no Immich API key and no network tunnel** — the API
transport exists only for running it somewhere that is not a sidecar.

## Setup

1. **Create the read-only role** (once, against Immich's database). The exact grants — including the
   two non-obvious ones — are in [immich-integration.md](immich-integration.md) and
   `brain/config.example.yaml`. Verify with
   `has_schema_privilege('<role>','public','CREATE') = false`.

2. **Copy the source to the host** and prepare the deploy directory:

   ```sh
   git archive --format=tar HEAD | ssh <host> 'mkdir -p ~/chromatrope && tar -x -C ~/chromatrope'
   ```

3. **Write `deploy/.env`** from `env.example`: Immich's `UPLOAD_LOCATION`, the name of Immich's
   docker network, the port, the timezone, and the uid/gid the container runs as.

4. **Write `deploy/config.yaml`** (mode `0600` — it holds the database password) with
   `host: immich_postgres`, `media_root: /data` and a state path under `/var/lib/chromatrope`.

5. `docker compose up -d --build`, then open the console on the configured port.

## Two things that will bite

- **Mount the media volume at the same path Immich uses.** Immich records absolute paths from
  inside its own container (`/data/thumbs/...`); mounting elsewhere means every path needs
  rewriting, which `media_path_prefix` supports but nobody should have to think about.
- **The container runs as the user that owns `config.yaml` and `state/`** (`BRAIN_UID`/`BRAIN_GID`).
  The image ships an unprivileged user of its own, but a container reading a `0600` config written
  by a human has to *be* that human — the alternative is loosening permissions on a file holding a
  database password. For the same reason state is a bind mount rather than a named volume: named
  volumes are created root-owned, and a non-root container then cannot write to them.

## Measured, on a library of ~45 k assets

| | Sidecar (container network) | Workstation (SSH tunnel) |
| --- | ---: | ---: |
| Library assembly, cold: 20 k assets with attribution, EXIF and thumbhash | **630 ms** | 1.2 s |
| Plan of 24 slots | **63 ms** | 840 ms |
| Preview (1876×1440, 523 KB) from disk | **72 ms** | n/a — needs an API key |
| Thumbnail from disk | **16–24 ms** | n/a |

The workstation column is what development looked like before this deployment existed: an
`ssh -N -L` tunnel to the Postgres container and no image bytes at all. It still works — the tunnel
script is [`brain/scripts/dev-tunnel.sh`](../brain/scripts/dev-tunnel.sh) — but it is scaffolding,
not a deployment.

## Upgrades

Immich upgrades are the risk this deployment carries; the schema guard is what makes them safe
rather than silent. If Immich moves something the brain depends on, it refuses to start and names
what moved, instead of quietly serving an empty pool. See
[immich-integration.md](immich-integration.md) for what is checked and why the default privileges
grant matters for new tables.

## When Docker Hub is unreachable

The image builds `FROM golang:…-alpine` and `FROM alpine:…`, and a NAS that cannot reach
`registry-1.docker.io` fails the build with `EOF` on a `HEAD` request while everything else on the
network is fine — GitHub, Gitea and the LAN all answered normally when this happened.

Pull the same images from Google's mirror and tag them under the names the Dockerfile asks for. No
repository change, because the outage is not a property of the project:

```sh
for img in golang:<version>-alpine alpine:<version>; do
  docker pull mirror.gcr.io/library/$img && docker tag mirror.gcr.io/library/$img $img
done
```

The build then finds them locally and never asks the registry.

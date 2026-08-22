# Installing it

From nothing to a photograph on a wall. Reckon on half an hour, most of it waiting for a build.

This is the walkthrough. [deployment.md](deployment.md) is the reference beside it — what the brain
needs from the host and why, the two things that will bite, and measured numbers.

## Before you start

| | |
| --- | --- |
| **Immich**, running under docker compose | any recent version; the brain reads its database and its media, and writes to neither |
| **Shell access to the Immich host**, with docker | the brain runs beside Immich, not on your laptop |
| **A little disk** | the brain's own state is a few megabytes; the media cache is in memory |
| An **Android TV** device | optional — `GET /frame` makes any browser a photo frame |

The brain is a single Go binary in a container. It has no database of its own beyond a SQLite file
and it stores nothing you would miss.

---

## 1. A read-only role in Immich's database

**Immich's database is read-only, always.** Do not reuse Immich's own database user: it can write,
and the point of this step is that nothing here can.

```sh
docker exec -it immich_postgres psql -U postgres -d immich
```

```sql
CREATE ROLE chromatrope LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT
  PASSWORD 'pick-something-long';

GRANT CONNECT ON DATABASE immich TO chromatrope;
GRANT USAGE ON SCHEMA public TO chromatrope;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO chromatrope;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO chromatrope;
ALTER ROLE chromatrope SET default_transaction_read_only = on;

-- PostgreSQL 14 and older leave a write hole: any role may create objects in `public`.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
```

Check the last one took, because it is the one that is silently missing otherwise:

```sql
SELECT has_schema_privilege('chromatrope', 'public', 'CREATE');   -- must be false
```

Immich's schema is internal and unversioned, so the brain also runs a **startup schema guard**: if a
column it depends on has moved, it says so loudly rather than quietly returning an empty library.
When Immich upgrades and the brain refuses to start, that guard is what is talking, and
[immich-integration.md](immich-integration.md) is where the mapping lives.

## 2. Get the source onto the host

```sh
git clone <this-repo> ~/chromatrope
cd ~/chromatrope/deploy
```

## 3. Tell it about the host

```sh
cp env.example .env
```

Three of these matter:

- **`IMMICH_UPLOAD_LOCATION`** — exactly what Immich's own `UPLOAD_LOCATION` is. It gets mounted at
  `/data`, read-only, and the paths in Immich's database are absolute paths from inside Immich's own
  container, so mounting it at the same place is what makes the mapping a no-op.
- **`IMMICH_NETWORK`** — the docker network Immich's compose project created. Find it with:

  ```sh
  docker inspect immich_postgres -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}} {{end}}'
  ```

- **`BRAIN_UID` / `BRAIN_GID`** — the user that owns `config.yaml` and `state/`. The container runs
  as that user, because a container reading a `0600` file holding a database password has to *be*
  the person who wrote it.

## 4. Tell it about Immich

```sh
cp ../brain/config.example.yaml config.yaml
chmod 0600 config.yaml            # it holds a password
```

The whole of the required part is:

```yaml
immich:
  db:
    host: immich_postgres         # reachable by name on Immich's network
    port: 5432
    database: immich
    user: chromatrope
    password: pick-something-long

  # Immich's media, mounted read-only at the path Immich itself uses.
  media_root: /data
  media_path_prefix: /data

store:
  path: /var/lib/chromatrope/chromatrope.db
```

Everything else in that file has a working default. In this shape the brain needs **no Immich API
key at all** — it reads metadata from the database and image bytes off the disk, which is also why a
frame keeps playing while `immich_server` restarts.

> Running somewhere that is *not* beside Immich? Then fill in `immich.api` instead — base URL and a
> key with `asset.read`, `asset.view`, `album.read`, `face.read`. It is the fallback transport, and
> it is slower: see the numbers in [deployment.md](deployment.md).

## 5. Start it

```sh
docker compose up -d --build
docker compose logs -f brain
```

The log tells you whether the schema guard passed and how large the library it found is. Then open
the console:

```
http://<immich-host>:8477
```

## 6. Sign in

It will ask for an **Immich administrator account** — the same one you administer the photo library
with. There are no accounts here: the server whose photographs these are already knows who is
allowed, and it is asked. Non-administrators are refused.

The brain is locked from its very first start, so this is the only way in and there is no window
where it is not. See [authorisation.md](authorisation.md) for the whole model.

## 7. Choose what it shows

In the console, in this order:

1. **Settings → Library** — which Immich accounts the frame sees the library *as*. Leave it at
   everyone for one-person installs; pick accounts for a shared server, including partner sharing.
2. **Albums** — pick them, or leave every album selected. Weight the ones you care about; zero means
   never.
3. **Preview** — the real player, running a real plan. Every slot explains itself: which source,
   what share of the draw, what the sampler turned down on the way. This is where the tuning
   actually happens, because it is the only place the arithmetic is arguable.
4. **Weights** — if a source is coming up too often or not enough, this is the page that says why.

The knobs are documented in [selection-model.md](selection-model.md). The two worth knowing on day
one: **album size buys airtime sub-linearly** (so a four-hundred-photo weekend does not eat the
wall), and **playback history is a veto shared by every screen in the house**.

## 8. Put it on a television

```sh
cd tv && ./scripts/build.sh
adb install -r app/build/outputs/apk/debug/app-debug.apk

adb shell am start -n io.chromatrope.tv.debug/io.chromatrope.tv.FrameActivity \
  -e url http://<immich-host>:8477 -e device living-room
```

Then make it the screensaver — note the old value first, because that is how you put it back:

```sh
adb shell settings get secure screensaver_components
adb shell settings put secure screensaver_components \
  io.chromatrope.tv.debug/io.chromatrope.tv.FrameDream
```

**It will show a pairing code.** Go back to the console, open **Screens**, check the code matches
what is on the television, name it and approve — it starts playing within a few seconds. The name is
what shared playback history uses to tell two screens apart, which is why an administrator chooses
it rather than the screen. Everything else is set in the console, which is a far better place to
choose albums than a remote control.

Google TV hardware has blocked third-party screensavers since 2022; there the app is launched as an
ordinary activity instead. The full story, including which renderer a screen should use and how to
pin one, is in [tv-client.md](tv-client.md).

**No television?** `http://<immich-host>:8477/frame` is the whole player as its own document. Any
browser in the house is a photo frame, and an old tablet is a good one — it shows a code and is
paired the same way.

## 9. Optional: the house on the photograph

Thermostats, lights and Grafana panels in the corners of the frame. Skip this and everything else is
unaffected — the widgets simply have nothing to show.

Home Assistant is configured in the console (**Overlay → Home Assistant**) or in `config.yaml`, and
what the console holds wins. It needs a long-lived access token, minted for an account whose
permissions are what a photo frame should have — this is the credential that lets a remote control
turn the heating off.

The credentials live in the brain and only in the brain. A television holds none of them, which is
what lets a screen in a living room be treated as untrusted. What the remote can then do is bounded
by an allowlist of **what somebody deliberately put on a frame**: adding a widget grants the
permission, removing it takes it away. See [widgets.md](widgets.md).

---

## Keeping it running

**Upgrading.** `git pull && docker compose up -d --build`. Screens notice by themselves: the plan
carries a hash of the embedded player, and a screen that sees it change reloads. Deploying the brain
is the whole of deploying the renderer.

**Backing up.** `deploy/state/` — playback history and everything tuned in the console. A few
megabytes. `config.yaml` if you would rather not write the password out again. Nothing else here is
yours; the photographs are Immich's problem.

**When Immich upgrades and the brain will not start**, the schema guard has found something moved.
That is the guard working. [immich-integration.md](immich-integration.md) has the mapping, which is
deliberately all in one package.

**When the slideshow starts repeating itself**, history has become a veto over most of the library —
which a small library reaches on its own, and a long day of testing reaches quickly. Console →
**Forget what has been shown**, or `POST /api/history/prune?hours=N`.

**When a margin looks wrong on the television and right in a browser**, read what the screen says it
is: the console's status bar shows each screen's reported viewport. `1920×1080` physical against a
`960×540` CSS viewport at dpr 2 means the page has the whole screen and the stylesheet is what to
argue with. Anything else means the window is not the display.

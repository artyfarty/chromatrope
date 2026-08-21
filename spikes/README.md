# Spikes

Throwaway probes that answer one question each before a design is committed to. The code here is
disposable; the **measurements are not** — every spike writes its findings back into `docs/`
(see [../docs/spike-protocol.md](../docs/spike-protocol.md)) rather than leaving them in a session
transcript.

Rules for anything in this directory:

- **Read-only against real systems.** A spike may query, time, and count. It may not write, migrate,
  or configure.
- **No credentials in files.** Runners read secrets from wherever the target system already keeps
  them (e.g. Immich's own `.env` on its host), and take hosts from environment overrides with
  neutral defaults.
- **Output is not committed.** Results may contain library specifics; `spikes/**/out/` is ignored.
  Distilled, anonymised conclusions go into `docs/`.

## `immich-db` — Spike A

Probes Immich's Postgres to establish whether the brain can read what the selection model needs
directly from the database, and at what cost.

```sh
./run.sh 01-schema-probe.sql          # what the schema actually looks like
```

Overrides: `ASCR_SSH_HOST` (default `nas`), `ASCR_DB_CTR` (default `immich_postgres`),
`ASCR_IMMICH_ENV` (default `~/immich/.env` on the remote).

Phase 1 is pure introspection — table and column names, sizes, indexes, vector columns. The pool
assembly, face-fetch and embedding-neighbour probes are written against whatever phase 1 reports,
since the v2→v3 reshaping means the naming cannot be assumed in advance.

#!/usr/bin/env bash
# Dev-only: forward Immich's Postgres to localhost so the brain can be run from a workstation.
#
# Immich does not publish the database port (correctly), so development goes through SSH to the
# container's address on the Docker network. Nothing is changed on the host: this is a plain
# port-forward that lives only as long as the script runs.
#
# In production the brain runs inside the same Docker network and connects to the container
# directly, so this script has no production counterpart.
#
#   usage: ./dev-tunnel.sh          # foreground, Ctrl-C to stop

set -euo pipefail

SSH_HOST="${ASCR_SSH_HOST:-nas}"
DB_CTR="${ASCR_DB_CTR:-immich_postgres}"
LOCAL_PORT="${ASCR_DB_LOCAL_PORT:-15432}"

# Resolve the container's current address — it changes when the compose stack is recreated.
ctr_ip=$(ssh "$SSH_HOST" "docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' $DB_CTR")
[ -n "$ctr_ip" ] || { echo "could not resolve $DB_CTR address on $SSH_HOST" >&2; exit 1; }

echo "forwarding localhost:$LOCAL_PORT -> $ctr_ip:5432 (via $SSH_HOST); Ctrl-C to stop"
exec ssh -N -L "${LOCAL_PORT}:${ctr_ip}:5432" "$SSH_HOST"

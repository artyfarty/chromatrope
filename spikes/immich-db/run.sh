#!/usr/bin/env bash
# Spike A runner — probe Immich's Postgres from the workstation.
#
# Executes a .sql file inside the Immich database container over SSH. Credentials are read from
# Immich's own .env on the host; nothing is hardcoded here and nothing is written to the database.
#
#   usage: ./run.sh <file.sql> [more.sql ...]
#
# Environment overrides:
#   ASCR_SSH_HOST   ssh alias of the Immich host      (default: nas)
#   ASCR_DB_CTR     name of the Immich db container   (default: immich_postgres)
#   ASCR_IMMICH_ENV path to Immich's .env on the host (default: ~/immich/.env)

set -euo pipefail

SSH_HOST="${ASCR_SSH_HOST:-nas}"
DB_CTR="${ASCR_DB_CTR:-immich_postgres}"
IMMICH_ENV="${ASCR_IMMICH_ENV:-\$HOME/immich/.env}"

if [ $# -eq 0 ]; then
	echo "usage: $0 <file.sql> [more.sql ...]" >&2
	exit 2
fi

for sql in "$@"; do
	[ -r "$sql" ] || { echo "no such sql file: $sql" >&2; exit 2; }

	echo "=============================================================="
	echo "== $(basename "$sql")"
	echo "=============================================================="

	# The SQL is streamed over stdin so it never lands on the remote disk.
	# \timing is enabled so every probe reports its own wall-clock cost.
	ssh "$SSH_HOST" "
		set -a; . $IMMICH_ENV; set +a
		docker exec -i -e PGPASSWORD=\"\$DB_PASSWORD\" $DB_CTR \
			psql -U \"\${DB_USERNAME:-postgres}\" -d \"\${DB_DATABASE_NAME:-immich}\" \
			     -v ON_ERROR_STOP=1 --pset pager=off -q -c '\\timing on' -f -
	" < "$sql"

	echo
done

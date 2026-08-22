#!/usr/bin/env bash
# Ship the committed tree to the sidecar host and restart it.
#
#   ./scripts/deploy.sh [--no-build]
#
# Why a script rather than a one-liner: `git archive HEAD` run from a subdirectory archives only
# that subtree, which silently extracts a module's contents over the deployment root and leaves the
# real one stale — the deploy appears to succeed and the running code does not change. Anchoring
# with `git -C` at the repository root makes the working directory irrelevant.

set -euo pipefail

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
HOST="${ASCR_SSH_HOST:-nas}"
DEST="${ASCR_DEPLOY_DIR:-chromatrope}"

if ! git -C "$REPO" diff --quiet HEAD --; then
	echo "warning: uncommitted changes are not deployed — only HEAD is shipped" >&2
fi

echo "→ syncing $(git -C "$REPO" rev-parse --short HEAD) to $HOST:~/$DEST"
git -C "$REPO" archive --format=tar HEAD | ssh "$HOST" "mkdir -p '$DEST' && tar -x -C '$DEST'"

if [ "${1:-}" = "--no-build" ]; then
	echo "→ synced, not rebuilding"
	exit 0
fi

echo "→ rebuilding and restarting"
ssh "$HOST" "cd '$DEST/deploy' && docker compose build brain && docker compose up -d --force-recreate" \
	2>&1 | grep -E "Built|Started|ERROR|error" || true

ssh "$HOST" "cd '$DEST/deploy' && docker compose ps --format '{{.Name}}\t{{.Status}}'"

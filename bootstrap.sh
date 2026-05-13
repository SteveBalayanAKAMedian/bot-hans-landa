#!/usr/bin/env bash
# bootstrap.sh — first-time setup and re-deploy helper for bot-hans-landa.
# Idempotent: safe to re-run after edits to .env or source.

set -euo pipefail

err()  { printf '\033[31m[ERR ]\033[0m %s\n' "$*" >&2; }
warn() { printf '\033[33m[WARN]\033[0m %s\n' "$*" >&2; }
info() { printf '\033[36m[INFO]\033[0m %s\n' "$*"; }

require_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        err "Missing dependency: $1"
        return 1
    fi
}

cd "$(dirname "$0")"

info "Checking prerequisites"
require_cmd docker || exit 1
if ! docker compose version >/dev/null 2>&1; then
    err "docker compose plugin not found (run 'docker compose version' to diagnose)"
    exit 1
fi

if [ ! -f .env ]; then
    cp .env.example .env
    warn ".env did not exist; created it from .env.example."
    warn "Edit .env to fill TELEGRAM_TOKEN, CHAT_ID and ADMIN_USER_ID, then re-run this script."
    exit 0
fi

# Load .env without exporting the script's own state.
set -a
# shellcheck disable=SC1091
source .env
set +a

missing=0
for v in TELEGRAM_TOKEN CHAT_ID ADMIN_USER_ID DB_PATH ACTIVITY_WINDOW_DAYS SWEEP_INTERVAL_HOURS ENGAGEMENT_INTERVAL_HOURS; do
    if [ -z "${!v:-}" ]; then
        err "Missing required env var: $v"
        missing=1
    fi
done
if [ "$missing" -ne 0 ]; then
    err "Fix .env, then re-run."
    exit 1
fi

# Light sanity check on CHAT_ID: groups/supergroups have negative IDs.
case "$CHAT_ID" in
    -*) ;;
    *) warn "CHAT_ID '$CHAT_ID' is not negative — supergroup IDs usually start with -100. Continuing anyway." ;;
esac

info "Building image and starting container"
docker compose up -d --build

info "Recent log lines:"
docker compose logs --tail 20 bot || true

cat <<'EOF'

Next steps:
  1. From your admin Telegram account, DM the bot and send /start.
     The bot cannot DM you (weekly kick sweeps) until you do this once.
  2. Tail logs:   docker compose logs -f bot
  3. Stop bot:    docker compose down
  4. Re-deploy after code changes: ./bootstrap.sh
EOF

#!/usr/bin/env bash
# Automated PostgreSQL logical backup (custom compressed pg_dump) for Ötzi Tattoo.
# Suggested cron on VPS (daily at 03:15 UTC):
#   15 3 * * * cd /opt/otzi-tatto-app && ./deploy/backup/backup-postgres.sh >> /var/log/otzi-backup.log 2>&1
set -Eeuo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
cd "$REPO_ROOT"

COMPOSE_FILE="${OTZI_COMPOSE_FILE:-docker-compose.prod.yml}"
ENV_FILE="${OTZI_ENV_FILE:-.env.prod}"
BACKUP_DIR="${OTZI_BACKUP_DIR:-${REPO_ROOT}/backups/postgres}"
RETENTION_DAYS="${OTZI_BACKUP_RETENTION_DAYS:-14}"
RCLONE_REMOTE="${OTZI_BACKUP_RCLONE_REMOTE:-}"
HEALTHCHECK_PING_URL="${OTZI_BACKUP_PING_URL:-}"

if [[ ! -f "$COMPOSE_FILE" ]]; then
  echo "[BACKUP][ERROR] Compose file not found: $COMPOSE_FILE" >&2
  exit 1
fi
if [[ ! -f "$ENV_FILE" ]]; then
  echo "[BACKUP][ERROR] Env file not found: $ENV_FILE" >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

TIMESTAMP="$(date -u +%Y%m%dT%H%M%SZ)"
TARGET_FILE="${BACKUP_DIR}/otzi_pg_${TIMESTAMP}.dump"
TMP_FILE="${TARGET_FILE}.tmp"

cleanup() {
  rm -f "$TMP_FILE"
}
trap cleanup EXIT

echo "[BACKUP] Starting pg_dump at ${TIMESTAMP}..."
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" exec -T postgres \
  sh -c 'pg_dump -Fc --no-owner --no-acl -U "${POSTGRES_USER:-otzi}" "${POSTGRES_DB:-otzi}"' > "$TMP_FILE"

if [[ ! -s "$TMP_FILE" ]]; then
  echo "[BACKUP][ERROR] Generated dump is empty" >&2
  exit 1
fi

# Verify archive table of contents inside the postgres container before promoting.
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" exec -T postgres \
  pg_restore --list > /dev/null < "$TMP_FILE"

mv -f "$TMP_FILE" "$TARGET_FILE"
chmod 600 "$TARGET_FILE"
SIZE_HUMAN="$(du -h "$TARGET_FILE" | awk '{print $1}')"
echo "[BACKUP] Verified dump saved: ${TARGET_FILE} (${SIZE_HUMAN})"

if [[ "$RETENTION_DAYS" =~ ^[0-9]+$ ]] && [[ "$RETENTION_DAYS" -gt 0 ]]; then
  DELETED_COUNT="$(find "$BACKUP_DIR" -maxdepth 1 -type f -name 'otzi_pg_*.dump' -mtime "+${RETENTION_DAYS}" -print -delete | wc -l | tr -d ' ')"
  echo "[BACKUP] Retention prune (> ${RETENTION_DAYS}d): removed ${DELETED_COUNT} old dump(s)"
fi

if [[ -n "$RCLONE_REMOTE" ]]; then
  if command -v rclone >/dev/null 2>&1; then
    rclone copyto "$TARGET_FILE" "${RCLONE_REMOTE%/}/$(basename "$TARGET_FILE")"
    echo "[BACKUP] Off-site copy synced to ${RCLONE_REMOTE}"
  else
    echo "[BACKUP][WARN] OTZI_BACKUP_RCLONE_REMOTE set, but rclone is not installed" >&2
  fi
fi

if [[ -n "$HEALTHCHECK_PING_URL" ]] && command -v curl >/dev/null 2>&1; then
  curl -fsS -m 10 "$HEALTHCHECK_PING_URL" >/dev/null || echo "[BACKUP][WARN] Ping callback failed" >&2
fi

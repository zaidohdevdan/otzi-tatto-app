#!/usr/bin/env bash
# Lightweight /health monitor + AI daily usage alert for VPS cron.
# Usage (every 5 min): */5 * * * * cd /opt/otzi-tatto-app && ./deploy/backup/healthcheck-alert.sh https://app.seudominio.com.br/health
set -Eeuo pipefail

TARGET_URL="${1:-${OTZI_HEALTHCHECK_URL:-http://127.0.0.1:8080/health}}"
ALERT_WEBHOOK_URL="${OTZI_ALERT_WEBHOOK_URL:-}"

send_alert() {
  local message="$1"
  echo "[HEALTH][ALERT] ${message}" >&2
  if [[ -n "$ALERT_WEBHOOK_URL" ]]; then
    curl -fsS -m 10 -H "Content-Type: application/json" \
      -d "{\"text\":\"[Ötzi Tattoo] ${message}\"}" \
      "$ALERT_WEBHOOK_URL" >/dev/null || true
  fi
}

BODY="$(curl -fsS -m 8 "$TARGET_URL" 2>/dev/null)" || {
  send_alert "Falha ao consultar ${TARGET_URL}"
  exit 1
}

if ! grep -q '"status":"ok"' <<< "$BODY" || ! grep -q '"db_ok":true' <<< "$BODY"; then
  send_alert "API degradada em ${TARGET_URL}: ${BODY}"
  exit 1
fi

USED="$(sed -n 's/.*"ai_global_daily_used":\([0-9]*\).*/\1/p' <<< "$BODY")"
CAP="$(sed -n 's/.*"ai_global_daily_cap":\([0-9]*\).*/\1/p' <<< "$BODY")"
if [[ -n "$USED" && -n "$CAP" && "$CAP" -gt 0 ]]; then
  if (( USED * 5 >= CAP * 4 )); then
    send_alert "Uso global diário de IA em ${USED}/${CAP} (>= 80%)."
  fi
fi

echo "[HEALTH][OK] ${BODY}"

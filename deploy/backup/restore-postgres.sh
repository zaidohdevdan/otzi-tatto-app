#!/usr/bin/env bash
# Safe PostgreSQL restore script for Ötzi Tattoo .dump archives.
# Usage: ./deploy/backup/restore-postgres.sh backups/postgres/otzi_pg_20261128T031500Z.dump --yes
set -Eeuo pipefail

if [[ $# -lt 2 ]] || [[ "$2" != "--yes" ]]; then
  echo "Uso: $0 <caminho_para_arquivo.dump> --yes" >&2
  echo "ATENÇÃO: este comando sobrescreve os dados atuais do PostgreSQL." >&2
  exit 1
fi

DUMP_FILE="$1"
if [[ ! -f "$DUMP_FILE" ]] || [[ ! -s "$DUMP_FILE" ]]; then
  echo "[RESTORE][ERROR] Arquivo de backup inválido ou vazio: $DUMP_FILE" >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
cd "$REPO_ROOT"

COMPOSE_FILE="${OTZI_COMPOSE_FILE:-docker-compose.prod.yml}"
ENV_FILE="${OTZI_ENV_FILE:-.env.prod}"

if [[ ! -f "$COMPOSE_FILE" ]] || [[ ! -f "$ENV_FILE" ]]; then
  echo "[RESTORE][ERROR] Compose ($COMPOSE_FILE) ou Env ($ENV_FILE) não encontrado." >&2
  exit 1
fi

echo "[RESTORE] Validando integridade do dump..."
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" exec -T postgres \
  pg_restore --list > /dev/null < "$DUMP_FILE"

echo "[RESTORE] Restaurando $DUMP_FILE..."
docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" exec -T postgres \
  sh -c 'pg_restore --clean --if-exists --no-owner --no-acl -U "${POSTGRES_USER:-otzi}" -d "${POSTGRES_DB:-otzi}"' < "$DUMP_FILE"

echo "[RESTORE] Concluído com sucesso."

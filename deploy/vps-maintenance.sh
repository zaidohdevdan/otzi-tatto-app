#!/usr/bin/env bash
# ==============================================================================
# Ötzi Tattoo — Script Unificado de Deploy & Manutenção na VPS
# ==============================================================================
# Orquestra em ordem segura as rotinas de infraestrutura em produção:
#   Pré-voo (.env.prod / disco) -> Git -> Backup PostgreSQL ->
#   Frontend PWA & Proxy Reverso (Caddy/TLS) -> Backend (API Go /health) ->
#   Manutenção PostgreSQL -> Limpeza Docker (sem tocar volumes) -> Relatório.
#
# Exemplos de uso manual:
#   ./deploy/vps-maintenance.sh --full
#   ./deploy/vps-maintenance.sh --deploy
#   ./deploy/vps-maintenance.sh --maint
#   ./deploy/vps-maintenance.sh --front
#   ./deploy/vps-maintenance.sh --back
#   ./deploy/vps-maintenance.sh --db
#   ./deploy/vps-maintenance.sh --docker
#   ./deploy/vps-maintenance.sh --status
#   ./deploy/vps-maintenance.sh --full --dry-run --skip-git
#
# Exemplos de cron na VPS (como root ou usuário com acesso ao Docker):
#   # Manutenção semanal de praxe (domingo 04:00 UTC)
#   0 4 * * 0 cd /opt/otzi-tatto-app && ./deploy/vps-maintenance.sh --maint >> /var/log/otzi-maintenance.log 2>&1
#   # Backup lógico diário do PostgreSQL (03:15 UTC)
#   15 3 * * * cd /opt/otzi-tatto-app && ./deploy/backup/backup-postgres.sh >> /var/log/otzi-backup.log 2>&1
#   # Monitoramento de saúde a cada 5 minutos
#   */5 * * * * cd /opt/otzi-tatto-app && ./deploy/backup/healthcheck-alert.sh https://app.seudominio.com.br/health >> /var/log/otzi-health.log 2>&1
# ==============================================================================
set -Eeuo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "$REPO_ROOT"

MODE="full"
DRY_RUN=false
SKIP_GIT=false
SKIP_BACKUP=false
SKIP_DOCKER_PRUNE=false
BRANCH="${OTZI_GIT_BRANCH:-main}"
ENV_FILE="${OTZI_ENV_FILE:-.env.prod}"
COMPOSE_FILE="${OTZI_COMPOSE_FILE:-docker-compose.prod.yml}"
LOCK_FILE="${OTZI_MAINT_LOCK_FILE:-/tmp/otzi-vps-maintenance.lock}"
API_HEALTH_TIMEOUT="${OTZI_API_HEALTH_TIMEOUT:-60}"
DOCKER_PRUNE_UNTIL="${OTZI_DOCKER_PRUNE_UNTIL:-168h}"

OTZI_DOMAIN_VAL=""

log_info() {
  printf '[%s] [INFO] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"
}

log_warn() {
  printf '[%s] [WARN] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" >&2
}

log_error() {
  printf '[%s] [ERROR] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" >&2
}

section() {
  printf '\n==============================================================================\n'
  printf '[%s] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"
  printf '==============================================================================\n'
}

usage() {
  cat <<'EOF'
Uso: ./deploy/vps-maintenance.sh [MODO] [OPÇÕES]

Modos (escolha no máximo um; padrão: --full):
  --full               Ciclo completo: Pré-voo -> Git -> Backup -> Front/Caddy -> Back/API -> Banco -> Docker -> Relatório
  --deploy             Atualização de código/app: Pré-voo -> Git -> Backup -> Front/Caddy -> Back/API -> Healthcheck
  --maint              Manutenção periódica (sem git pull nem rebuild): Pré-voo -> Backup -> Proxy/TLS -> Banco -> Docker -> Relatório
  --front              Rebuild/reload apenas do Frontend PWA + validação Caddy/TLS
  --back               Rebuild/restart apenas da API Go + validação /health + reload Caddy
  --db                 Backup preventivo + manutenção PostgreSQL (limpeza de tokens expirados + VACUUM ANALYZE + métricas)
  --docker             Limpeza segura de imagens e build cache antigos (nunca remove volumes)
  --status             Diagnóstico somente leitura (containers, /health, TLS, banco, disco/RAM, logs)

Opções:
  --dry-run            Simula e exibe ações sem alterar containers, git, banco ou imagens
  --skip-git           Pula a etapa de git fetch/pull
  --skip-backup        Pula o backup preventivo do PostgreSQL
  --skip-docker-prune  Pula a remoção de imagens/cache no Docker
  --branch <nome>      Branch Git para atualização (padrão: main)
  --env-file <arq>     Arquivo de variáveis de produção (padrão: .env.prod)
  --compose-file <arq> Arquivo Docker Compose de produção (padrão: docker-compose.prod.yml)
  -h, --help           Exibe esta ajuda
EOF
}

parse_args() {
  local mode_selected=false
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --full|--deploy|--maint|--front|--back|--db|--docker|--status)
        if [[ "$mode_selected" == true ]]; then
          log_error "Informe apenas um modo por execução."
          exit 2
        fi
        MODE="${1#--}"
        mode_selected=true
        shift
        ;;
      --dry-run)
        DRY_RUN=true
        shift
        ;;
      --skip-git)
        SKIP_GIT=true
        shift
        ;;
      --skip-backup)
        SKIP_BACKUP=true
        shift
        ;;
      --skip-docker-prune)
        SKIP_DOCKER_PRUNE=true
        shift
        ;;
      --branch)
        if [[ $# -lt 2 ]] || [[ -z "${2:-}" ]]; then
          log_error "--branch exige um valor."
          exit 2
        fi
        BRANCH="$2"
        shift 2
        ;;
      --env-file)
        if [[ $# -lt 2 ]] || [[ -z "${2:-}" ]]; then
          log_error "--env-file exige um caminho."
          exit 2
        fi
        ENV_FILE="$2"
        shift 2
        ;;
      --compose-file)
        if [[ $# -lt 2 ]] || [[ -z "${2:-}" ]]; then
          log_error "--compose-file exige um caminho."
          exit 2
        fi
        COMPOSE_FILE="$2"
        shift 2
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        log_error "Opção desconhecida: $1"
        usage >&2
        exit 2
        ;;
    esac
  done
}

acquire_lock() {
  if command -v flock >/dev/null 2>&1; then
    exec 9>"$LOCK_FILE"
    if ! flock -n 9; then
      log_error "Outra instância de manutenção já está em execução (lock: $LOCK_FILE)."
      exit 1
    fi
  else
    local lock_dir="${LOCK_FILE}.d"
    if ! mkdir "$lock_dir" 2>/dev/null; then
      log_error "Outra instância de manutenção já está em execução (lock: $lock_dir)."
      exit 1
    fi
    trap 'rmdir "'"$lock_dir"'" 2>/dev/null || true' EXIT
  fi
}

run_cmd() {
  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] $*"
    return 0
  fi
  "$@"
}

dc() {
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

run_dc() {
  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] docker compose --env-file $ENV_FILE -f $COMPOSE_FILE $*"
    return 0
  fi
  dc "$@"
}

# Lê um valor não-secreto de ENV_FILE sem executar `source` e sem logar segredos.
read_env_value() {
  local key="$1"
  awk -F= -v k="$key" '
    $0 ~ /^[[:space:]]*#/ { next }
    $1 ~ "^[[:space:]]*" k "[[:space:]]*$" {
      val = substr($0, index($0, "=") + 1)
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", val)
      gsub(/^["\x27]|["\x27]$/, "", val)
      print val
      exit
    }
  ' "$ENV_FILE"
}

env_has_nonempty_key() {
  local key="$1"
  local val
  val="$(read_env_value "$key")"
  [[ -n "$val" ]]
}

service_container_id() {
  local service="$1"
  dc ps -q "$service" 2>/dev/null | head -n 1 || true
}

is_service_running() {
  local service="$1"
  local cid
  cid="$(service_container_id "$service")"
  if [[ -z "$cid" ]]; then
    return 1
  fi
  local state
  state="$(docker inspect -f '{{.State.Running}}' "$cid" 2>/dev/null || echo "false")"
  [[ "$state" == "true" ]]
}

wait_service_healthy() {
  local service="$1"
  local timeout="${2:-60}"
  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Aguardaria saúde do serviço '$service' (timeout=${timeout}s)."
    return 0
  fi
  local elapsed=0
  while (( elapsed < timeout )); do
    local cid
    cid="$(service_container_id "$service")"
    if [[ -n "$cid" ]]; then
      local status
      status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$cid" 2>/dev/null || echo "unknown")"
      if [[ "$status" == "healthy" ]]; then
        log_info "Serviço '$service' está healthy (${elapsed}s)."
        return 0
      fi
      if [[ "$status" == "exited" ]] || [[ "$status" == "dead" ]]; then
        log_error "Serviço '$service' encerrou com status '$status'."
        dc logs --tail=40 "$service" >&2 || true
        return 1
      fi
    fi
    sleep 2
    elapsed=$((elapsed + 2))
  done
  log_error "Timeout (${timeout}s) aguardando '$service' ficar healthy."
  dc logs --tail=40 "$service" >&2 || true
  return 1
}

domain_is_real() {
  [[ -n "$OTZI_DOMAIN_VAL" ]] &&
    [[ "$OTZI_DOMAIN_VAL" != "app.seudominio.com.br" ]] &&
    [[ "$OTZI_DOMAIN_VAL" != *"seudominio"* ]] &&
    [[ "$OTZI_DOMAIN_VAL" != *"example.com"* ]]
}

step_preflight() {
  section "1. Pré-voo & Validação de Infraestrutura"

  local missing_bins=()
  for bin in docker git curl; do
    if ! command -v "$bin" >/dev/null 2>&1; then
      missing_bins+=("$bin")
    fi
  done
  if (( ${#missing_bins[@]} > 0 )); then
    log_error "Ferramentas obrigatórias ausentes: ${missing_bins[*]}"
    exit 1
  fi

  if ! docker info >/dev/null 2>&1; then
    log_error "Daemon do Docker inacessível ou sem permissão."
    exit 1
  fi
  if ! docker compose version >/dev/null 2>&1; then
    log_error "Plugin 'docker compose' não disponível."
    exit 1
  fi

  if [[ ! -f "$COMPOSE_FILE" ]]; then
    log_error "Arquivo Compose não encontrado: $COMPOSE_FILE"
    exit 1
  fi
  if [[ ! -f "$ENV_FILE" ]]; then
    log_error "Arquivo de ambiente não encontrado: $ENV_FILE (copie de .env.prod.example)."
    exit 1
  fi

  local perms
  perms="$(stat -c '%a' "$ENV_FILE" 2>/dev/null || echo "unknown")"
  if [[ "$perms" != "600" ]] && [[ "$perms" != "400" ]]; then
    log_warn "Permissões de '$ENV_FILE' são '$perms'. Recomendado: chmod 600 $ENV_FILE"
  else
    log_info "Permissões de '$ENV_FILE': $perms (OK)"
  fi

  local required_keys=(
    OTZI_DOMAIN
    OTZI_ACME_EMAIL
    POSTGRES_PASSWORD
    OTZI_JWT_SECRET
    OTZI_MP_ACCESS_TOKEN
    OTZI_MP_WEBHOOK_SECRET
  )
  local missing_keys=()
  for key in "${required_keys[@]}"; do
    if ! env_has_nonempty_key "$key"; then
      missing_keys+=("$key")
    fi
  done
  if (( ${#missing_keys[@]} > 0 )); then
    log_error "Variáveis obrigatórias vazias/ausentes em '$ENV_FILE': ${missing_keys[*]}"
    exit 1
  fi
  log_info "Variáveis obrigatórias presentes em '$ENV_FILE' (valores omitidos por segurança)."

  if ! env_has_nonempty_key OTZI_CLOUDFLARE_API_TOKEN &&
     ! env_has_nonempty_key OTZI_GEMINI_API_KEY &&
     ! env_has_nonempty_key OTZI_DASHSCOPE_API_KEY; then
    log_warn "Nenhuma chave de IA configurada (Cloudflare/Gemini/DashScope); a extração usará modo determinístico."
  fi
  if ! env_has_nonempty_key OTZI_SMTP_HOST || ! env_has_nonempty_key OTZI_MAIL_FROM; then
    log_warn "SMTP incompleto em '$ENV_FILE'; recuperação de senha não enviará e-mails."
  fi

  OTZI_DOMAIN_VAL="$(read_env_value OTZI_DOMAIN)"
  if ! domain_is_real; then
    log_warn "OTZI_DOMAIN parece placeholder ('$OTZI_DOMAIN_VAL'). Checagens HTTPS externas serão tratadas como aviso."
  else
    log_info "Domínio alvo configurado: $OTZI_DOMAIN_VAL"
  fi

  dc config --quiet
  log_info "Sintaxe do '$COMPOSE_FILE' validada."

  local disk_pct
  disk_pct="$(df -P / | awk 'NR==2 {gsub(/%/, "", $5); print $5}')"
  if [[ -n "$disk_pct" ]]; then
    log_info "Uso de disco em '/': ${disk_pct}%"
    if (( disk_pct >= 95 )) && [[ "$MODE" != "status" ]] && [[ "$MODE" != "docker" ]]; then
      if [[ "$DRY_RUN" == true ]]; then
        log_warn "[DRY-RUN] Disco em '/' atingiu ${disk_pct}% (>= 95%)."
      else
        log_error "Disco em '/' crítico (${disk_pct}% >= 95%). Execute --docker ou libere espaço antes."
        exit 1
      fi
    elif (( disk_pct >= 85 )); then
      log_warn "Disco em '/' elevado (${disk_pct}% >= 85%). Considere executar '--docker'."
    fi
  fi
}

step_git() {
  section "2. Atualização Git (branch: $BRANCH)"
  if [[ "$SKIP_GIT" == true ]]; then
    log_info "Etapa Git ignorada (--skip-git)."
    return 0
  fi

  local dirty
  dirty="$(git status --porcelain)"
  if [[ -n "$dirty" ]]; then
    if [[ "$DRY_RUN" == true ]]; then
      log_warn "[DRY-RUN] Árvore Git possui alterações locais; em execução real exigiria árvore limpa ou --skip-git."
    else
      log_error "Árvore Git possui alterações locais não commitadas. Resolva ou use --skip-git."
      git status --short >&2
      exit 1
    fi
  fi

  local prev_rev
  prev_rev="$(git rev-parse --short HEAD)"
  log_info "Commit atual: $prev_rev"

  run_cmd git fetch --prune origin
  run_cmd git checkout "$BRANCH"
  run_cmd git pull --ff-only origin "$BRANCH"

  if [[ "$DRY_RUN" == false ]]; then
    local new_rev
    new_rev="$(git rev-parse --short HEAD)"
    if [[ "$prev_rev" == "$new_rev" ]]; then
      log_info "Repositório já estava atualizado em $new_rev."
    else
      log_info "Atualizado de $prev_rev para $new_rev:"
      git log --oneline "${prev_rev}..${new_rev}"
    fi
  fi
}

step_backup() {
  section "3. Backup Preventivo do PostgreSQL"
  if [[ "$SKIP_BACKUP" == true ]]; then
    log_info "Backup ignorado (--skip-backup)."
    return 0
  fi

  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Executaria ./deploy/backup/backup-postgres.sh (se postgres estiver ativo)."
    return 0
  fi

  if ! is_service_running postgres; then
    log_warn "Serviço 'postgres' não está em execução ainda; pulando dump preventivo."
    return 0
  fi

  if [[ ! -x "./deploy/backup/backup-postgres.sh" ]]; then
    log_error "Script de backup não encontrado ou sem permissão de execução: ./deploy/backup/backup-postgres.sh"
    exit 1
  fi

  OTZI_COMPOSE_FILE="$COMPOSE_FILE" OTZI_ENV_FILE="$ENV_FILE" ./deploy/backup/backup-postgres.sh
}

step_check_proxy_tls() {
  local check_label="Checagem Proxy Reverso (Caddy) & Certificado TLS"
  log_info "$check_label"

  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Validaria Caddyfile, rotas HTTPS e expiração do certificado TLS."
    return 0
  fi

  if is_service_running caddy; then
    dc exec -T caddy caddy validate --config /etc/caddy/Caddyfile >/dev/null
    log_info "Caddyfile validado dentro do container 'caddy'."
  else
    log_warn "Container 'caddy' não está em execução."
    return 0
  fi

  if ! domain_is_real; then
    log_info "Domínio placeholder ('$OTZI_DOMAIN_VAL'); pulando sondagem HTTPS pública."
    return 0
  fi

  local base_url="https://${OTZI_DOMAIN_VAL}"
  local root_code manifest_code
  root_code="$(curl -sS -o /dev/null -w '%{http_code}' -m 10 "${base_url}/" || echo "000")"
  manifest_code="$(curl -sS -o /dev/null -w '%{http_code}' -m 10 "${base_url}/manifest.webmanifest" || echo "000")"
  log_info "HTTPS GET ${base_url}/ -> HTTP ${root_code} | /manifest.webmanifest -> HTTP ${manifest_code}"

  if [[ "$root_code" != "200" ]] || [[ "$manifest_code" != "200" ]]; then
    log_warn "Resposta inesperada no frontend HTTPS (verifique DNS/portas 80/443 ou logs do caddy)."
  fi

  if command -v openssl >/dev/null 2>&1; then
    local cert_dates
    cert_dates="$(echo | openssl s_client -servername "$OTZI_DOMAIN_VAL" -connect "${OTZI_DOMAIN_VAL}:443" 2>/dev/null | openssl x509 -noout -dates 2>/dev/null || true)"
    if [[ -n "$cert_dates" ]]; then
      log_info "Certificado TLS (${OTZI_DOMAIN_VAL}): $(tr '\n' '; ' <<< "$cert_dates")"
    else
      log_warn "Não foi possível inspecionar certificado TLS externo em ${OTZI_DOMAIN_VAL}:443."
    fi
  fi
}

step_frontend_proxy() {
  section "4. Frontend PWA & Proxy Reverso (Caddy)"
  run_dc build caddy
  if [[ "$MODE" == "front" ]]; then
    # Garante que a rede e dependências existam sem recriar api/postgres desnecessariamente.
    if ! is_service_running api; then
      run_dc up -d postgres api
      wait_service_healthy api "$API_HEALTH_TIMEOUT"
    fi
  fi
  run_dc up -d --no-deps caddy
  step_check_proxy_tls
}

step_backend() {
  section "5. Backend API Go & Banco de Dados (Migrations)"
  run_dc up -d postgres
  wait_service_healthy postgres 60

  run_dc build api
  run_dc up -d --no-deps api
  wait_service_healthy api "$API_HEALTH_TIMEOUT"

  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Verificaria /health interno e externo e recarregaria Caddy."
    return 0
  fi

  local internal_health
  internal_health="$(dc exec -T api wget -qO- http://127.0.0.1:8080/health || true)"
  if ! grep -q '"status":"ok"' <<< "$internal_health"; then
    log_error "Healthcheck interno da API falhou: ${internal_health:-sem resposta}"
    dc logs --tail=50 api >&2 || true
    exit 1
  fi
  log_info "Healthcheck interno OK: $internal_health"

  if is_service_running caddy; then
    dc exec -T caddy caddy reload --config /etc/caddy/Caddyfile >/dev/null
    log_info "Caddy recarregado para apontar para o container 'api' atualizado."
  fi

  if domain_is_real && [[ -x "./deploy/backup/healthcheck-alert.sh" ]]; then
    if ! ./deploy/backup/healthcheck-alert.sh "https://${OTZI_DOMAIN_VAL}/health"; then
      log_warn "Healthcheck externo via HTTPS falhou (confira DNS/Caddy); API interna já confirmada OK."
    fi
  fi
}

step_database() {
  section "6. Manutenção do PostgreSQL"
  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Limparia tokens expirados (>7d) em password_reset_tokens, rodaria VACUUM (ANALYZE) e coletaria métricas."
    return 0
  fi

  if ! is_service_running postgres; then
    log_warn "Serviço 'postgres' não está em execução; pulando manutenção do banco."
    return 0
  fi
  wait_service_healthy postgres 30

  if [[ "$MODE" != "status" ]]; then
    log_info "Removendo tokens antigos (> 7 dias) em password_reset_tokens..."
    dc exec -T postgres sh -c '
      psql -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-otzi}" -d "${POSTGRES_DB:-otzi}" \
        -c "DELETE FROM password_reset_tokens WHERE expires_at < NOW() - INTERVAL '\''7 days'\'' OR (used_at IS NOT NULL AND used_at < NOW() - INTERVAL '\''7 days'\'');"
    '

    log_info "Executando VACUUM (ANALYZE)..."
    dc exec -T postgres sh -c '
      psql -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-otzi}" -d "${POSTGRES_DB:-otzi}" \
        -c "VACUUM (ANALYZE);"
    '
  fi

  log_info "Métricas do PostgreSQL:"
  dc exec -T postgres sh -c '
    psql -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-otzi}" -d "${POSTGRES_DB:-otzi}" -c "
      SELECT
        pg_database.datname AS banco,
        pg_size_pretty(pg_database_size(pg_database.datname)) AS tamanho_total,
        (SELECT count(*) FROM pg_stat_activity WHERE datname = pg_database.datname) AS conexoes
      FROM pg_database
      WHERE datname = current_database();
    " -c "
      SELECT
        relname AS tabela,
        n_live_tup AS linhas_est,
        pg_size_pretty(pg_total_relation_size(relid)) AS tamanho
      FROM pg_stat_user_tables
      ORDER BY pg_total_relation_size(relid) DESC;
    "
  '

  local pg_cert_end
  pg_cert_end="$(dc exec -T postgres sh -c 'openssl x509 -in /var/lib/postgresql/certs/server.crt -noout -enddate 2>/dev/null || true')"
  if [[ -n "$pg_cert_end" ]]; then
    log_info "Certificado TLS interno do PostgreSQL: $pg_cert_end"
  fi
}

step_docker() {
  section "7. Manutenção Docker (Sem Remover Volumes)"
  if [[ "$SKIP_DOCKER_PRUNE" == true ]]; then
    log_info "Limpeza Docker ignorada (--skip-docker-prune)."
    return 0
  fi

  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Mostraria 'docker system df' e executaria image/builder prune (--filter until=${DOCKER_PRUNE_UNTIL}) sem tocar volumes."
    return 0
  fi

  log_info "Uso Docker antes da limpeza:"
  docker system df

  # Segurança: nunca executar `docker system prune --volumes` ou `docker volume prune`.
  docker image prune -f
  docker image prune -af --filter "until=${DOCKER_PRUNE_UNTIL}"
  docker builder prune -f --filter "until=${DOCKER_PRUNE_UNTIL}"

  log_info "Uso Docker após limpeza:"
  docker system df
}

step_status_report() {
  section "8. Relatório de Infraestrutura, Containers & Logs"
  if [[ "$DRY_RUN" == true ]]; then
    log_info "[DRY-RUN] Exibiria status dos containers, saúde, recursos do sistema e erros recentes nos logs."
    return 0
  fi

  dc ps
  printf '\n--- Sistema (Disco / Memória / Uptime) ---\n'
  df -h /
  free -h || true
  uptime || true

  if is_service_running api; then
    printf '\n--- Healthcheck Interno API ---\n'
    dc exec -T api wget -qO- http://127.0.0.1:8080/health || log_warn "Sem resposta em /health"
    printf '\n'
  fi

  printf '\n--- Alertas Recentes nos Logs (últimas 80 linhas por serviço) ---\n'
  local svc matches
  for svc in api caddy postgres; do
    if is_service_running "$svc"; then
      matches="$(dc logs --tail=80 --no-color "$svc" 2>&1 | grep -iE 'error|fatal|panic|warn' | tail -n 10 || true)"
      if [[ -n "$matches" ]]; then
        printf '[%s]\n%s\n' "$svc" "$matches"
      else
        printf '[%s] Nenhum erro/alerta recente encontrado.\n' "$svc"
      fi
    else
      printf '[%s] Container não está em execução.\n' "$svc"
    fi
  done
}

main() {
  parse_args "$@"
  acquire_lock

  log_info "Iniciando modo '${MODE}' (dry_run=${DRY_RUN}, compose=${COMPOSE_FILE}, env=${ENV_FILE})"
  step_preflight

  case "$MODE" in
    full)
      step_git
      step_backup
      step_frontend_proxy
      step_backend
      step_database
      step_docker
      step_status_report
      ;;
    deploy)
      step_git
      step_backup
      step_frontend_proxy
      step_backend
      step_status_report
      ;;
    maint)
      step_backup
      section "4. Validação Proxy Reverso (Caddy) & TLS"
      step_check_proxy_tls
      step_database
      step_docker
      step_status_report
      ;;
    front)
      step_frontend_proxy
      ;;
    back)
      step_backend
      ;;
    db)
      step_backup
      step_database
      ;;
    docker)
      step_docker
      ;;
    status)
      section "2. Proxy Reverso (Caddy) & TLS"
      step_check_proxy_tls
      step_database
      step_status_report
      ;;
  esac

  section "Concluído (modo: ${MODE})"
}

main "$@"

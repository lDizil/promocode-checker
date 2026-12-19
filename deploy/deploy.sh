#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DEPLOY_DIR="${DEPLOY_DIR:-${SCRIPT_DIR}}"
COMPOSE_FILE="${COMPOSE_FILE:-${DEPLOY_DIR}/compose.yaml}"
ENV_FILE="${ENV_FILE:-${DEPLOY_DIR}/.env}"
STATE_DIR="${STATE_DIR:-${DEPLOY_DIR}/.state}"
CURRENT_STATE_FILE="${STATE_DIR}/current.env"
PREVIOUS_STATE_FILE="${STATE_DIR}/previous.env"
HISTORY_FILE="${STATE_DIR}/history.log"
LOCK_FILE="${STATE_DIR}/deploy.lock"

DOCKER_BIN="${DOCKER_BIN:-docker}"
CURL_BIN="${CURL_BIN:-curl}"

GHCR_LOGGED_IN=0
GHCR_DOCKER_CONFIG=""
LOCK_DIR_PATH=""

log() {
  printf '[%s] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"
}

die() {
  log "ERROR: $*" >&2
  exit 1
}

cleanup() {
  if [[ "${GHCR_LOGGED_IN}" -eq 1 ]]; then
    "${DOCKER_BIN}" logout ghcr.io >/dev/null 2>&1 || true
  fi
  if [[ -n "${GHCR_DOCKER_CONFIG}" && -d "${GHCR_DOCKER_CONFIG}" ]]; then
    rm -rf "${GHCR_DOCKER_CONFIG}" >/dev/null 2>&1 || true
  fi
  if [[ -n "${LOCK_DIR_PATH}" && -d "${LOCK_DIR_PATH}" ]]; then
    rmdir "${LOCK_DIR_PATH}" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

usage() {
  cat <<'EOF'
Usage:
  deploy.sh deploy   --backend-image <ref> --frontend-image <ref> [--farm-image <ref>] [--ref <git-ref>] [--sha <git-sha>] [--skip-pull] [--ghcr-token-stdin]
  deploy.sh rollback [--backend-image <ref> --frontend-image <ref> [--farm-image <ref>]] [--ref <label>] [--sha <git-sha>] [--skip-pull] [--ghcr-token-stdin]
  deploy.sh smoke
  deploy.sh status
EOF
}

acquire_lock() {
  mkdir -p "${STATE_DIR}"
  if command -v flock >/dev/null 2>&1; then
    exec 9>"${LOCK_FILE}"
    if ! flock -w 300 9; then
      die "Could not acquire deploy lock ${LOCK_FILE} within 300s"
    fi
  else
    local lock_dir="${LOCK_FILE}.d"
    local waited=0
    while ! mkdir "${lock_dir}" 2>/dev/null; do
      if (( waited >= 300 )); then
        die "Could not acquire fallback lock ${lock_dir} within 300s"
      fi
      sleep 1
      waited=$((waited + 1))
    done
    LOCK_DIR_PATH="${lock_dir}"
  fi
}

load_dotenv_file() {
  local file="$1"
  local line key val
  while IFS= read -r line || [[ -n "${line}" ]]; do
    line="${line%$'\r'}"
    [[ "${line}" =~ ^[[:space:]]*(#|$) ]] && continue
    [[ "${line}" == *"="* ]] || die "Invalid line in ${file}: ${line}"
    key="${line%%=*}"
    val="${line#*=}"
    key="${key#"${key%%[![:space:]]*}"}"
    key="${key%"${key##*[![:space:]]}"}"
    [[ "${key}" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || die "Invalid variable name '${key}' in ${file}"
    if [[ "${#val}" -ge 2 ]]; then
      local first_ch="${val:0:1}"
      local last_ch="${val:${#val}-1:1}"
      if [[ ( "${first_ch}" == '"' && "${last_ch}" == '"' ) || ( "${first_ch}" == "'" && "${last_ch}" == "'" ) ]]; then
        val="${val:1:${#val}-2}"
      fi
    fi
    printf -v "${key}" '%s' "${val}"
    # shellcheck disable=SC2163
    export "${key}"
  done < "${file}"
}

load_env() {
  [[ -f "${COMPOSE_FILE}" ]] || die "Compose file not found: ${COMPOSE_FILE}"
  [[ -f "${ENV_FILE}" ]] || die "Environment file not found: ${ENV_FILE} (copy from .env.test.example)"

  load_dotenv_file "${ENV_FILE}"

  local required=(
    COMPOSE_PROJECT_NAME
    POSTGRES_DB
    POSTGRES_USER
    POSTGRES_PASSWORD
  )
  local var
  for var in "${required[@]}"; do
    [[ -n "${!var:-}" ]] || die "Required variable ${var} is empty in ${ENV_FILE}"
  done

  API_PORT="${API_PORT:-18080}"
  FRONTEND_PORT="${FRONTEND_PORT:-13000}"
  FARM_HTTP_PORT="${FARM_HTTP_PORT:-18090}"
  FARM_ENABLED="${FARM_ENABLED:-auto}"
  FRONTEND_SMOKE_PATH="${FRONTEND_SMOKE_PATH:-/about/verification}"
  FRONTEND_SMOKE_MARKER="${FRONTEND_SMOKE_MARKER:-Рабочий код}"
  PUBLIC_SMOKE_URL="${PUBLIC_SMOKE_URL:-}"
  SMOKE_TIMEOUT_SECONDS="${SMOKE_TIMEOUT_SECONDS:-60}"
  SMOKE_INTERVAL_SECONDS="${SMOKE_INTERVAL_SECONDS:-2}"
}

farm_secrets_configured() {
  [[ -n "${FARM_POSTGRES_PASSWORD:-}" \
    && -n "${FARM_SESSION_ENCRYPTION_KEY:-}" \
    && -n "${FARM_CONSUMER_TOKEN:-}" \
    && -n "${FARM_ADMIN_TOKEN:-}" \
    && -n "${FARM_NODE_TOKEN:-}" ]]
}

farm_enabled() {
  [[ "${FARM_ENABLED:-auto}" != "false" && -n "${FARM_IMAGE:-}" ]] && farm_secrets_configured
}

compose_cmd() {
  "${DOCKER_BIN}" compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" "$@"
}

read_state_file() {
  local file="$1"
  local prefix="$2"

  printf -v "${prefix}_BACKEND_IMAGE" '%s' ''
  printf -v "${prefix}_FRONTEND_IMAGE" '%s' ''
  printf -v "${prefix}_FARM_IMAGE" '%s' ''
  printf -v "${prefix}_DEPLOY_REF" '%s' ''
  printf -v "${prefix}_DEPLOY_SHA" '%s' ''
  printf -v "${prefix}_DEPLOYED_AT" '%s' ''

  if [[ ! -f "${file}" ]]; then
    return 1
  fi

  local BACKEND_IMAGE=""
  local FRONTEND_IMAGE=""
  local FARM_IMAGE=""
  local DEPLOY_REF=""
  local DEPLOY_SHA=""
  local DEPLOYED_AT=""

  # shellcheck disable=SC1090
  source "${file}"

  printf -v "${prefix}_BACKEND_IMAGE" '%s' "${BACKEND_IMAGE}"
  printf -v "${prefix}_FRONTEND_IMAGE" '%s' "${FRONTEND_IMAGE}"
  printf -v "${prefix}_FARM_IMAGE" '%s' "${FARM_IMAGE}"
  printf -v "${prefix}_DEPLOY_REF" '%s' "${DEPLOY_REF}"
  printf -v "${prefix}_DEPLOY_SHA" '%s' "${DEPLOY_SHA}"
  printf -v "${prefix}_DEPLOYED_AT" '%s' "${DEPLOYED_AT}"
  return 0
}

write_state_file() {
  local target_file="$1"
  local backend_image="$2"
  local frontend_image="$3"
  local farm_image="$4"
  local deploy_ref="$5"
  local deploy_sha="$6"
  local deployed_at="$7"

  mkdir -p "${STATE_DIR}"
  local tmp_file
  tmp_file="$(mktemp "${STATE_DIR}/.state.XXXXXX")"
  chmod 600 "${tmp_file}"
  {
    printf 'BACKEND_IMAGE=%q\n' "${backend_image}"
    printf 'FRONTEND_IMAGE=%q\n' "${frontend_image}"
    printf 'FARM_IMAGE=%q\n' "${farm_image}"
    printf 'DEPLOY_REF=%q\n' "${deploy_ref}"
    printf 'DEPLOY_SHA=%q\n' "${deploy_sha}"
    printf 'DEPLOYED_AT=%q\n' "${deployed_at}"
  } > "${tmp_file}"
  mv -f "${tmp_file}" "${target_file}"
}

append_history() {
  local action="$1"
  local status="$2"
  local deploy_ref="$3"
  local deploy_sha="$4"
  local backend_image="$5"
  local frontend_image="$6"
  local farm_image="${7:-}"

  mkdir -p "${STATE_DIR}"
  if [[ -n "${farm_image}" ]]; then
    printf '%s | %s | %s | %s | %s | %s | %s | %s\n' \
      "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
      "${action}" \
      "${status}" \
      "${deploy_ref}" \
      "${deploy_sha}" \
      "${backend_image}" \
      "${frontend_image}" \
      "${farm_image}" >> "${HISTORY_FILE}"
  else
    printf '%s | %s | %s | %s | %s | %s | %s\n' \
      "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
      "${action}" \
      "${status}" \
      "${deploy_ref}" \
      "${deploy_sha}" \
      "${backend_image}" \
      "${frontend_image}" >> "${HISTORY_FILE}"
  fi
}

login_ghcr_if_needed() {
  local token_stdin="$1"
  local token=""

  if [[ "${token_stdin}" -eq 1 ]]; then
    IFS= read -r token || true
  elif [[ -n "${GHCR_TOKEN:-}" ]]; then
    token="${GHCR_TOKEN}"
  fi

  if [[ -n "${token}" ]]; then
    local user="${GHCR_USER:-github-actions}"
    GHCR_DOCKER_CONFIG="$(mktemp -d)"
    chmod 700 "${GHCR_DOCKER_CONFIG}"
    export DOCKER_CONFIG="${GHCR_DOCKER_CONFIG}"
    log "Logging into ghcr.io as ${user} for image pull"
    printf '%s\n' "${token}" | "${DOCKER_BIN}" login ghcr.io -u "${user}" --password-stdin >/dev/null
    GHCR_LOGGED_IN=1
  fi
}

ensure_images_present() {
  local skip_pull="$1"
  shift

  if [[ "${skip_pull}" -eq 1 ]]; then
    return 0
  fi

  local img
  for img in "$@"; do
    [[ -n "${img}" ]] || continue
    if ! "${DOCKER_BIN}" image inspect "${img}" >/dev/null 2>&1; then
      log "Pulling missing image ${img}"
      "${DOCKER_BIN}" pull "${img}"
    fi
  done
}

check_http_contains() {
  local url="$1"
  local expected="$2"
  local body
  body="$("${CURL_BIN}" -fsS --connect-timeout 3 --max-time 5 "${url}" 2>/dev/null)" || return 1
  [[ "${body}" == *"${expected}"* ]]
}

check_local_endpoints() {
  local api_base="http://127.0.0.1:${API_PORT}"
  local fe_base="http://127.0.0.1:${FRONTEND_PORT}"

  check_http_contains "${api_base}/health" '"status":"ok"' || return 1
  check_http_contains "${api_base}/ready" '"status":"ready"' || return 1
  check_http_contains "${api_base}/api/v1/merchants" '"items":' || return 1
  check_http_contains "${fe_base}${FRONTEND_SMOKE_PATH}" "${FRONTEND_SMOKE_MARKER}" || return 1

  if farm_enabled; then
    local farm_base="http://127.0.0.1:${FARM_HTTP_PORT}"
    check_http_contains "${farm_base}/health" '"status":"ok"' || return 1
    check_http_contains "${farm_base}/ready" '"status":"ready"' || return 1
  fi
  return 0
}

check_public_endpoints() {
  local base="${PUBLIC_SMOKE_URL%/}"
  [[ -n "${base}" ]] || return 0

  check_http_contains "${base}/health" '"status":"ok"' || return 1
  check_http_contains "${base}/ready" '"status":"ready"' || return 1
  check_http_contains "${base}/api/v1/merchants" '"items":' || return 1
  check_http_contains "${base}${FRONTEND_SMOKE_PATH}" "${FRONTEND_SMOKE_MARKER}" || return 1
  return 0
}

run_smoke_checks() {
  local timeout="${SMOKE_TIMEOUT_SECONDS}"
  local interval="${SMOKE_INTERVAL_SECONDS}"
  local deadline=$(( $(date +%s) + timeout ))

  if farm_enabled; then
    log "Running local smoke checks (timeout=${timeout}s): api=127.0.0.1:${API_PORT}, frontend=127.0.0.1:${FRONTEND_PORT}${FRONTEND_SMOKE_PATH}, farm=127.0.0.1:${FARM_HTTP_PORT}"
  else
    log "Running local smoke checks (timeout=${timeout}s): api=127.0.0.1:${API_PORT}, frontend=127.0.0.1:${FRONTEND_PORT}${FRONTEND_SMOKE_PATH}"
  fi
  while true; do
    if check_local_endpoints; then
      if farm_enabled; then
        log "Local smoke checks passed (/health, /ready, /api/v1/merchants, ${FRONTEND_SMOKE_PATH}, farm /health, farm /ready)"
      else
        log "Local smoke checks passed (/health, /ready, /api/v1/merchants, ${FRONTEND_SMOKE_PATH})"
      fi
      break
    fi
    if (( $(date +%s) >= deadline )); then
      log "ERROR: Local smoke checks timed out after ${timeout}s" >&2
      return 1
    fi
    sleep "${interval}"
  done

  if [[ -n "${PUBLIC_SMOKE_URL}" ]]; then
    local pub_deadline=$(( $(date +%s) + 20 ))
    log "Running public smoke checks against ${PUBLIC_SMOKE_URL%/}"
    while true; do
      if check_public_endpoints; then
        log "Public smoke checks passed (${PUBLIC_SMOKE_URL%/})"
        break
      fi
      if (( $(date +%s) >= pub_deadline )); then
        log "ERROR: Public smoke checks failed against ${PUBLIC_SMOKE_URL%/}" >&2
        return 1
      fi
      sleep "${interval}"
    done
  fi
  return 0
}

stop_farm_container() {
  local fallback_image="${1:-placeholder-farm}"
  if [[ -z "${fallback_image}" ]]; then
    fallback_image="placeholder-farm"
  fi
  (
    export FARM_IMAGE="${fallback_image}"
    compose_cmd --profile farm rm -sf farm-control-plane
  ) >/dev/null 2>&1 || true
}

dump_diagnostics() {
  local include_farm="${1:-0}"
  log "--- Container status ---"
  if [[ "${include_farm}" -eq 1 ]]; then
    compose_cmd --profile farm ps || true
    log "--- Recent api, ingest, frontend & farm-control-plane logs ---"
    compose_cmd --profile farm logs --tail=60 --no-color api ingest frontend farm-control-plane || true
  else
    compose_cmd ps || true
    log "--- Recent api, ingest & frontend logs ---"
    compose_cmd logs --tail=60 --no-color api ingest frontend || true
  fi
}

start_rollback_stack() {
  local with_farm="${1:-0}"
  local stop_farm="${2:-0}"
  local stop_farm_image="${3:-}"

  if [[ "${with_farm}" -eq 1 ]]; then
    compose_cmd --profile farm up -d --wait farm-postgres || return 1
    compose_cmd --profile farm up -d --no-build farm-control-plane || return 1
    compose_cmd --profile farm up -d --no-build --remove-orphans api frontend || return 1
    if ! compose_cmd --profile farm up -d --no-build ingest; then
      log "WARNING: Rollback image failed to start ingest; stopping ingest container so a newer release does not remain running" >&2
      compose_cmd --profile farm rm -sf ingest >/dev/null 2>&1 || true
    fi
  else
    if [[ "${stop_farm}" -eq 1 ]]; then
      log "Stopping farm-control-plane because target release does not include farm"
      stop_farm_container "${stop_farm_image}"
    fi
    compose_cmd up -d --no-build --remove-orphans api frontend || return 1
    if ! compose_cmd up -d --no-build ingest; then
      log "WARNING: Rollback image failed to start ingest; stopping ingest container so a newer release does not remain running" >&2
      compose_cmd rm -sf ingest >/dev/null 2>&1 || true
    fi
  fi
  return 0
}

do_deploy() {
  local backend_image=""
  local frontend_image=""
  local farm_image=""
  local deploy_ref="unknown"
  local deploy_sha="unknown"
  local skip_pull=0
  local token_stdin=0

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --backend-image) [[ $# -ge 2 ]] || die "Missing value for $1"; backend_image="$2"; shift 2 ;;
      --frontend-image) [[ $# -ge 2 ]] || die "Missing value for $1"; frontend_image="$2"; shift 2 ;;
      --farm-image) [[ $# -ge 2 ]] || die "Missing value for $1"; farm_image="$2"; shift 2 ;;
      --ref) [[ $# -ge 2 ]] || die "Missing value for $1"; deploy_ref="$2"; shift 2 ;;
      --sha) [[ $# -ge 2 ]] || die "Missing value for $1"; deploy_sha="$2"; shift 2 ;;
      --skip-pull) skip_pull=1; shift ;;
      --ghcr-token-stdin) token_stdin=1; shift ;;
      *) die "Unknown deploy argument: $1" ;;
    esac
  done

  [[ -n "${backend_image}" ]] || die "--backend-image is required"
  [[ -n "${frontend_image}" ]] || die "--frontend-image is required"

  acquire_lock
  load_env
  login_ghcr_if_needed "${token_stdin}"

  local has_current=0
  if read_state_file "${CURRENT_STATE_FILE}" "CUR"; then
    has_current=1
    log "Current working release: ref=${CUR_DEPLOY_REF} sha=${CUR_DEPLOY_SHA}"
  else
    log "No previous working release recorded yet (initial deploy)"
  fi

  local use_farm=0
  local recorded_farm_image=""
  if [[ -n "${farm_image}" ]]; then
    if [[ "${FARM_ENABLED}" == "false" ]]; then
      log "Skipping farm-control-plane: FARM_ENABLED=false in .env"
    elif ! farm_secrets_configured; then
      log "Skipping farm-control-plane: FARM_* secrets are not configured in .env"
    else
      use_farm=1
      recorded_farm_image="${farm_image}"
    fi
  fi

  export BACKEND_IMAGE="${backend_image}"
  export FRONTEND_IMAGE="${frontend_image}"
  export FARM_IMAGE="${recorded_farm_image}"

  if [[ "${skip_pull}" -eq 0 ]]; then
    log "Pulling images for ref=${deploy_ref} sha=${deploy_sha}"
    if ! compose_cmd pull api frontend; then
      append_history "deploy" "pull_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
      die "Failed to pull images; running containers were not modified"
    fi
    if [[ "${use_farm}" -eq 1 ]]; then
      if ! compose_cmd --profile farm pull farm-control-plane; then
        append_history "deploy" "pull_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
        die "Failed to pull farm image; running containers were not modified"
      fi
    fi
  fi

  log "Ensuring PostgreSQL is running and healthy"
  if ! compose_cmd up -d --wait postgres; then
    append_history "deploy" "postgres_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
    die "PostgreSQL failed to start"
  fi

  log "Running database migrations (/app/migrate up)"
  if ! compose_cmd --profile migrate run --rm migrate; then
    append_history "deploy" "migrate_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
    die "Database migrations failed; api, ingest, and frontend were not replaced"
  fi

  if [[ "${use_farm}" -eq 1 ]]; then
    log "Ensuring Farm PostgreSQL is running and healthy"
    if ! compose_cmd --profile farm up -d --wait farm-postgres; then
      append_history "deploy" "farm_postgres_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
      die "Farm PostgreSQL failed to start; running containers were not replaced"
    fi

    log "Running farm database migrations (/app/migrate up)"
    if ! compose_cmd --profile farm-migrate run --rm farm-migrate; then
      append_history "deploy" "farm_migrate_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
      die "Farm database migrations failed; api, ingest, frontend, and farm-control-plane were not replaced"
    fi
  fi

  log "Seeding base merchants (/app/seed)"
  if ! compose_cmd --profile seed run --rm seed; then
    append_history "deploy" "seed_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
    die "Base merchants seed failed; api, ingest, and frontend were not replaced"
  fi

  local deploy_ok=1
  if [[ "${use_farm}" -eq 1 ]]; then
    log "Starting farm-control-plane, api, ingest, and frontend containers"
    if ! compose_cmd --profile farm up -d --no-build farm-control-plane; then
      deploy_ok=0
    elif ! compose_cmd --profile farm up -d --no-build --remove-orphans api ingest frontend; then
      deploy_ok=0
    elif ! run_smoke_checks; then
      deploy_ok=0
    fi
  else
    if [[ "${has_current}" -eq 1 && -n "${CUR_FARM_IMAGE}" ]]; then
      log "Stopping previously running farm-control-plane (farm disabled for this release)"
      stop_farm_container "${CUR_FARM_IMAGE}"
    fi
    log "Starting api, ingest, and frontend containers"
    if ! compose_cmd up -d --no-build --remove-orphans api ingest frontend; then
      deploy_ok=0
    elif ! run_smoke_checks; then
      deploy_ok=0
    fi
  fi

  if [[ "${deploy_ok}" -eq 0 ]]; then
    log "Deployment failed for ref=${deploy_ref} sha=${deploy_sha}" >&2
    dump_diagnostics "${use_farm}"

    if [[ "${has_current}" -eq 1 && -n "${CUR_BACKEND_IMAGE}" && -n "${CUR_FRONTEND_IMAGE}" ]]; then
      log "Auto-rollback: restoring last known-good release (ref=${CUR_DEPLOY_REF}, sha=${CUR_DEPLOY_SHA})"
      export BACKEND_IMAGE="${CUR_BACKEND_IMAGE}"
      export FRONTEND_IMAGE="${CUR_FRONTEND_IMAGE}"
      export FARM_IMAGE="${CUR_FARM_IMAGE}"

      local rb_use_farm=0
      local rb_stop_farm=0
      if farm_enabled; then
        rb_use_farm=1
      else
        export FARM_IMAGE=""
        if [[ "${use_farm}" -eq 1 ]]; then
          rb_stop_farm=1
        fi
      fi

      local rb_pull_ok=1
      if [[ "${rb_use_farm}" -eq 1 ]]; then
        ensure_images_present "${skip_pull}" "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" "${CUR_FARM_IMAGE}" || rb_pull_ok=0
      else
        ensure_images_present "${skip_pull}" "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" || rb_pull_ok=0
      fi

      if [[ "${rb_pull_ok}" -eq 1 ]] \
        && start_rollback_stack "${rb_use_farm}" "${rb_stop_farm}" "${recorded_farm_image}" \
        && run_smoke_checks; then
        append_history "deploy" "rolled_back" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
        log "Auto-rollback SUCCEEDED: test stand restored to ref=${CUR_DEPLOY_REF} sha=${CUR_DEPLOY_SHA}"
      else
        append_history "deploy" "rollback_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
        log "CRITICAL: Auto-rollback failed; manual intervention required" >&2
        dump_diagnostics "${rb_use_farm}"
      fi
    else
      append_history "deploy" "failed_no_previous" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"
      log "No previous working release available for auto-rollback" >&2
    fi
    exit 1
  fi

  local now
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  if [[ "${has_current}" -eq 1 ]] && [[ "${CUR_BACKEND_IMAGE}" != "${backend_image}" || "${CUR_FRONTEND_IMAGE}" != "${frontend_image}" || "${CUR_FARM_IMAGE}" != "${recorded_farm_image}" ]]; then
    write_state_file "${PREVIOUS_STATE_FILE}" \
      "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" "${CUR_FARM_IMAGE}" "${CUR_DEPLOY_REF}" "${CUR_DEPLOY_SHA}" "${CUR_DEPLOYED_AT}"
  fi
  write_state_file "${CURRENT_STATE_FILE}" \
    "${backend_image}" "${frontend_image}" "${recorded_farm_image}" "${deploy_ref}" "${deploy_sha}" "${now}"
  append_history "deploy" "ok" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}" "${recorded_farm_image}"

  log "Deployment SUCCEEDED: ref=${deploy_ref} sha=${deploy_sha}"
}

do_rollback() {
  local target_backend=""
  local target_frontend=""
  local target_farm=""
  local target_ref=""
  local target_sha=""
  local skip_pull=0
  local token_stdin=0

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --backend-image) [[ $# -ge 2 ]] || die "Missing value for $1"; target_backend="$2"; shift 2 ;;
      --frontend-image) [[ $# -ge 2 ]] || die "Missing value for $1"; target_frontend="$2"; shift 2 ;;
      --farm-image) [[ $# -ge 2 ]] || die "Missing value for $1"; target_farm="$2"; shift 2 ;;
      --ref) [[ $# -ge 2 ]] || die "Missing value for $1"; target_ref="$2"; shift 2 ;;
      --sha) [[ $# -ge 2 ]] || die "Missing value for $1"; target_sha="$2"; shift 2 ;;
      --skip-pull) skip_pull=1; shift ;;
      --ghcr-token-stdin) token_stdin=1; shift ;;
      *) die "Unknown rollback argument: $1" ;;
    esac
  done

  if [[ -n "${target_backend}" || -n "${target_frontend}" || -n "${target_farm}" ]]; then
    [[ -n "${target_backend}" && -n "${target_frontend}" ]] || die "Provide both --backend-image and --frontend-image, or neither"
  fi

  acquire_lock
  load_env
  login_ghcr_if_needed "${token_stdin}"

  local has_current=0
  if read_state_file "${CURRENT_STATE_FILE}" "CUR"; then
    has_current=1
  fi

  if [[ -z "${target_backend}" ]]; then
    read_state_file "${PREVIOUS_STATE_FILE}" "PREV" || die "No previous release found in ${PREVIOUS_STATE_FILE}"
    [[ -n "${PREV_BACKEND_IMAGE}" && -n "${PREV_FRONTEND_IMAGE}" ]] || die "Previous release state is incomplete"
    target_backend="${PREV_BACKEND_IMAGE}"
    target_frontend="${PREV_FRONTEND_IMAGE}"
    target_farm="${PREV_FARM_IMAGE}"
    target_ref="${target_ref:-${PREV_DEPLOY_REF}}"
    target_sha="${target_sha:-${PREV_DEPLOY_SHA}}"
  else
    target_ref="${target_ref:-manual-rollback}"
    target_sha="${target_sha:-explicit}"
  fi

  local use_farm=0
  local recorded_farm_image=""
  if [[ -n "${target_farm}" ]]; then
    if [[ "${FARM_ENABLED}" == "false" ]]; then
      log "Skipping farm-control-plane on rollback: FARM_ENABLED=false in .env"
    elif ! farm_secrets_configured; then
      log "Skipping farm-control-plane on rollback: FARM_* secrets are not configured in .env"
    else
      use_farm=1
      recorded_farm_image="${target_farm}"
    fi
  fi

  local stop_farm=0
  if [[ "${use_farm}" -eq 0 && "${has_current}" -eq 1 && -n "${CUR_FARM_IMAGE}" ]]; then
    stop_farm=1
  fi

  log "Rolling back stack to ref=${target_ref} sha=${target_sha} (backend=${target_backend}, frontend=${target_frontend}, farm=${recorded_farm_image:-disabled})"
  export BACKEND_IMAGE="${target_backend}"
  export FRONTEND_IMAGE="${target_frontend}"
  export FARM_IMAGE="${recorded_farm_image}"

  if ! ensure_images_present "${skip_pull}" "${target_backend}" "${target_frontend}" "${recorded_farm_image}"; then
    append_history "rollback" "pull_failed" "${target_ref}" "${target_sha}" "${target_backend}" "${target_frontend}" "${recorded_farm_image}"
    die "Failed to fetch rollback images"
  fi

  local rb_ok=1
  if ! compose_cmd up -d --wait postgres; then
    rb_ok=0
  elif ! start_rollback_stack "${use_farm}" "${stop_farm}" "${CUR_FARM_IMAGE:-}"; then
    rb_ok=0
  elif ! run_smoke_checks; then
    rb_ok=0
  fi

  if [[ "${rb_ok}" -eq 0 ]]; then
    log "Rollback target failed smoke checks" >&2
    dump_diagnostics "${use_farm}"
    if [[ "${has_current}" -eq 1 && ( "${CUR_BACKEND_IMAGE}" != "${target_backend}" || "${CUR_FRONTEND_IMAGE}" != "${target_frontend}" || "${CUR_FARM_IMAGE}" != "${recorded_farm_image}" ) ]]; then
      log "Reverting back to prior active release (ref=${CUR_DEPLOY_REF}, sha=${CUR_DEPLOY_SHA})"
      export BACKEND_IMAGE="${CUR_BACKEND_IMAGE}"
      export FRONTEND_IMAGE="${CUR_FRONTEND_IMAGE}"
      export FARM_IMAGE="${CUR_FARM_IMAGE}"

      local cur_use_farm=0
      local revert_stop_farm=0
      if farm_enabled; then
        cur_use_farm=1
      else
        export FARM_IMAGE=""
        if [[ "${use_farm}" -eq 1 ]]; then
          revert_stop_farm=1
        fi
      fi
      start_rollback_stack "${cur_use_farm}" "${revert_stop_farm}" "${recorded_farm_image}" || true
      run_smoke_checks || true
    fi
    append_history "rollback" "failed" "${target_ref}" "${target_sha}" "${target_backend}" "${target_frontend}" "${recorded_farm_image}"
    exit 1
  fi

  local now
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  if [[ "${has_current}" -eq 1 ]] && [[ "${CUR_BACKEND_IMAGE}" != "${target_backend}" || "${CUR_FRONTEND_IMAGE}" != "${target_frontend}" || "${CUR_FARM_IMAGE}" != "${recorded_farm_image}" ]]; then
    write_state_file "${PREVIOUS_STATE_FILE}" \
      "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" "${CUR_FARM_IMAGE}" "${CUR_DEPLOY_REF}" "${CUR_DEPLOY_SHA}" "${CUR_DEPLOYED_AT}"
  fi
  write_state_file "${CURRENT_STATE_FILE}" \
    "${target_backend}" "${target_frontend}" "${recorded_farm_image}" "${target_ref}" "${target_sha}" "${now}"
  append_history "rollback" "ok" "${target_ref}" "${target_sha}" "${target_backend}" "${target_frontend}" "${recorded_farm_image}"

  log "Rollback SUCCEEDED: now running ref=${target_ref} sha=${target_sha}"
}

do_smoke() {
  load_env
  if read_state_file "${CURRENT_STATE_FILE}" "CUR" && [[ -n "${CUR_FARM_IMAGE}" ]]; then
    export FARM_IMAGE="${CUR_FARM_IMAGE}"
  fi
  run_smoke_checks
}

do_status() {
  load_env
  echo "=== Current release ==="
  if read_state_file "${CURRENT_STATE_FILE}" "CUR"; then
    printf 'ref:      %s\nsha:      %s\ndeployed: %s\nbackend:  %s\nfrontend: %s\nfarm:     %s\n' \
      "${CUR_DEPLOY_REF}" "${CUR_DEPLOY_SHA}" "${CUR_DEPLOYED_AT}" "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" "${CUR_FARM_IMAGE:-(disabled)}"
    export BACKEND_IMAGE="${CUR_BACKEND_IMAGE}"
    export FRONTEND_IMAGE="${CUR_FRONTEND_IMAGE}"
    export FARM_IMAGE="${CUR_FARM_IMAGE}"
  else
    echo "(none)"
    export BACKEND_IMAGE="placeholder-backend"
    export FRONTEND_IMAGE="placeholder-frontend"
    export FARM_IMAGE=""
  fi

  echo ""
  echo "=== Previous release ==="
  if read_state_file "${PREVIOUS_STATE_FILE}" "PREV"; then
    printf 'ref:      %s\nsha:      %s\ndeployed: %s\nbackend:  %s\nfrontend: %s\nfarm:     %s\n' \
      "${PREV_DEPLOY_REF}" "${PREV_DEPLOY_SHA}" "${PREV_DEPLOYED_AT}" "${PREV_BACKEND_IMAGE}" "${PREV_FRONTEND_IMAGE}" "${PREV_FARM_IMAGE:-(disabled)}"
  else
    echo "(none)"
  fi

  echo ""
  echo "=== Containers ==="
  if farm_enabled; then
    compose_cmd --profile farm ps
  else
    compose_cmd ps
  fi

  if [[ -f "${HISTORY_FILE}" ]]; then
    echo ""
    echo "=== Recent history ==="
    tail -n 10 "${HISTORY_FILE}"
  fi
}

main() {
  local cmd="${1:-}"
  shift || true
  case "${cmd}" in
    deploy) do_deploy "$@" ;;
    rollback) do_rollback "$@" ;;
    smoke) do_smoke "$@" ;;
    status) do_status "$@" ;;
    -h|--help|help|"") usage; [[ -n "${cmd}" ]] || exit 1 ;;
    *) die "Unknown command: ${cmd}" ;;
  esac
}

main "$@"

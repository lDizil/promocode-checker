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
  deploy.sh deploy   --backend-image <ref> --frontend-image <ref> [--ref <git-ref>] [--sha <git-sha>] [--skip-pull] [--ghcr-token-stdin]
  deploy.sh rollback [--backend-image <ref> --frontend-image <ref>] [--ref <label>] [--sha <git-sha>] [--skip-pull] [--ghcr-token-stdin]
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
  FRONTEND_SMOKE_PATH="${FRONTEND_SMOKE_PATH:-/about/verification}"
  FRONTEND_SMOKE_MARKER="${FRONTEND_SMOKE_MARKER:-Рабочий код}"
  PUBLIC_SMOKE_URL="${PUBLIC_SMOKE_URL:-}"
  SMOKE_TIMEOUT_SECONDS="${SMOKE_TIMEOUT_SECONDS:-60}"
  SMOKE_INTERVAL_SECONDS="${SMOKE_INTERVAL_SECONDS:-2}"
}

compose_cmd() {
  "${DOCKER_BIN}" compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" "$@"
}

read_state_file() {
  local file="$1"
  local prefix="$2"

  printf -v "${prefix}_BACKEND_IMAGE" '%s' ''
  printf -v "${prefix}_FRONTEND_IMAGE" '%s' ''
  printf -v "${prefix}_DEPLOY_REF" '%s' ''
  printf -v "${prefix}_DEPLOY_SHA" '%s' ''
  printf -v "${prefix}_DEPLOYED_AT" '%s' ''

  if [[ ! -f "${file}" ]]; then
    return 1
  fi

  local BACKEND_IMAGE=""
  local FRONTEND_IMAGE=""
  local DEPLOY_REF=""
  local DEPLOY_SHA=""
  local DEPLOYED_AT=""

  # shellcheck disable=SC1090
  source "${file}"

  printf -v "${prefix}_BACKEND_IMAGE" '%s' "${BACKEND_IMAGE}"
  printf -v "${prefix}_FRONTEND_IMAGE" '%s' "${FRONTEND_IMAGE}"
  printf -v "${prefix}_DEPLOY_REF" '%s' "${DEPLOY_REF}"
  printf -v "${prefix}_DEPLOY_SHA" '%s' "${DEPLOY_SHA}"
  printf -v "${prefix}_DEPLOYED_AT" '%s' "${DEPLOYED_AT}"
  return 0
}

write_state_file() {
  local target_file="$1"
  local backend_image="$2"
  local frontend_image="$3"
  local deploy_ref="$4"
  local deploy_sha="$5"
  local deployed_at="$6"

  mkdir -p "${STATE_DIR}"
  local tmp_file
  tmp_file="$(mktemp "${STATE_DIR}/.state.XXXXXX")"
  chmod 600 "${tmp_file}"
  {
    printf 'BACKEND_IMAGE=%q\n' "${backend_image}"
    printf 'FRONTEND_IMAGE=%q\n' "${frontend_image}"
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

  mkdir -p "${STATE_DIR}"
  printf '%s | %s | %s | %s | %s | %s | %s\n' \
    "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    "${action}" \
    "${status}" \
    "${deploy_ref}" \
    "${deploy_sha}" \
    "${backend_image}" \
    "${frontend_image}" >> "${HISTORY_FILE}"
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
  local backend_image="$2"
  local frontend_image="$3"

  if [[ "${skip_pull}" -eq 1 ]]; then
    return 0
  fi

  local img
  for img in "${backend_image}" "${frontend_image}"; do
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

  log "Running local smoke checks (timeout=${timeout}s): api=127.0.0.1:${API_PORT}, frontend=127.0.0.1:${FRONTEND_PORT}${FRONTEND_SMOKE_PATH}"
  while true; do
    if check_local_endpoints; then
      log "Local smoke checks passed (/health, /ready, /api/v1/merchants, ${FRONTEND_SMOKE_PATH})"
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

dump_diagnostics() {
  log "--- Container status ---"
  compose_cmd ps || true
  log "--- Recent api, ingest & frontend logs ---"
  compose_cmd logs --tail=60 --no-color api ingest frontend || true
}

start_rollback_stack() {
  compose_cmd up -d --no-build --remove-orphans api frontend || return 1
  if ! compose_cmd up -d --no-build ingest; then
    log "WARNING: Rollback image failed to start ingest; stopping ingest container so a newer release does not remain running" >&2
    compose_cmd rm -sf ingest >/dev/null 2>&1 || true
  fi
  return 0
}

do_deploy() {
  local backend_image=""
  local frontend_image=""
  local deploy_ref="unknown"
  local deploy_sha="unknown"
  local skip_pull=0
  local token_stdin=0

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --backend-image) backend_image="$2"; shift 2 ;;
      --frontend-image) frontend_image="$2"; shift 2 ;;
      --ref) deploy_ref="$2"; shift 2 ;;
      --sha) deploy_sha="$2"; shift 2 ;;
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

  export BACKEND_IMAGE="${backend_image}"
  export FRONTEND_IMAGE="${frontend_image}"

  if [[ "${skip_pull}" -eq 0 ]]; then
    log "Pulling images for ref=${deploy_ref} sha=${deploy_sha}"
    if ! compose_cmd pull api frontend; then
      append_history "deploy" "pull_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
      die "Failed to pull images; running containers were not modified"
    fi
  fi

  log "Ensuring PostgreSQL is running and healthy"
  if ! compose_cmd up -d --wait postgres; then
    append_history "deploy" "postgres_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
    die "PostgreSQL failed to start"
  fi

  log "Running database migrations (/app/migrate up)"
  if ! compose_cmd --profile migrate run --rm migrate; then
    append_history "deploy" "migrate_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
    die "Database migrations failed; api, ingest, and frontend were not replaced"
  fi

  log "Seeding base merchants (/app/seed)"
  if ! compose_cmd --profile seed run --rm seed; then
    append_history "deploy" "seed_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
    die "Base merchants seed failed; api, ingest, and frontend were not replaced"
  fi

  log "Starting api, ingest, and frontend containers"
  local deploy_ok=1
  if ! compose_cmd up -d --no-build --remove-orphans api ingest frontend; then
    deploy_ok=0
  elif ! run_smoke_checks; then
    deploy_ok=0
  fi

  if [[ "${deploy_ok}" -eq 0 ]]; then
    log "Deployment failed for ref=${deploy_ref} sha=${deploy_sha}" >&2
    dump_diagnostics

    if [[ "${has_current}" -eq 1 && -n "${CUR_BACKEND_IMAGE}" && -n "${CUR_FRONTEND_IMAGE}" ]]; then
      log "Auto-rollback: restoring last known-good release (ref=${CUR_DEPLOY_REF}, sha=${CUR_DEPLOY_SHA})"
      export BACKEND_IMAGE="${CUR_BACKEND_IMAGE}"
      export FRONTEND_IMAGE="${CUR_FRONTEND_IMAGE}"

      if ensure_images_present "${skip_pull}" "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" \
        && start_rollback_stack \
        && run_smoke_checks; then
        append_history "deploy" "rolled_back" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
        log "Auto-rollback SUCCEEDED: test stand restored to ref=${CUR_DEPLOY_REF} sha=${CUR_DEPLOY_SHA}"
      else
        append_history "deploy" "rollback_failed" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
        log "CRITICAL: Auto-rollback failed; manual intervention required" >&2
        dump_diagnostics
      fi
    else
      append_history "deploy" "failed_no_previous" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"
      log "No previous working release available for auto-rollback" >&2
    fi
    exit 1
  fi

  local now
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  if [[ "${has_current}" -eq 1 ]] && [[ "${CUR_BACKEND_IMAGE}" != "${backend_image}" || "${CUR_FRONTEND_IMAGE}" != "${frontend_image}" ]]; then
    write_state_file "${PREVIOUS_STATE_FILE}" \
      "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" "${CUR_DEPLOY_REF}" "${CUR_DEPLOY_SHA}" "${CUR_DEPLOYED_AT}"
  fi
  write_state_file "${CURRENT_STATE_FILE}" \
    "${backend_image}" "${frontend_image}" "${deploy_ref}" "${deploy_sha}" "${now}"
  append_history "deploy" "ok" "${deploy_ref}" "${deploy_sha}" "${backend_image}" "${frontend_image}"

  log "Deployment SUCCEEDED: ref=${deploy_ref} sha=${deploy_sha}"
}

do_rollback() {
  local target_backend=""
  local target_frontend=""
  local target_ref=""
  local target_sha=""
  local skip_pull=0
  local token_stdin=0

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --backend-image) target_backend="$2"; shift 2 ;;
      --frontend-image) target_frontend="$2"; shift 2 ;;
      --ref) target_ref="$2"; shift 2 ;;
      --sha) target_sha="$2"; shift 2 ;;
      --skip-pull) skip_pull=1; shift ;;
      --ghcr-token-stdin) token_stdin=1; shift ;;
      *) die "Unknown rollback argument: $1" ;;
    esac
  done

  if [[ -n "${target_backend}" || -n "${target_frontend}" ]]; then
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
    target_ref="${target_ref:-${PREV_DEPLOY_REF}}"
    target_sha="${target_sha:-${PREV_DEPLOY_SHA}}"
  else
    target_ref="${target_ref:-manual-rollback}"
    target_sha="${target_sha:-explicit}"
  fi

  log "Rolling back stack to ref=${target_ref} sha=${target_sha} (backend=${target_backend}, frontend=${target_frontend})"
  export BACKEND_IMAGE="${target_backend}"
  export FRONTEND_IMAGE="${target_frontend}"

  if ! ensure_images_present "${skip_pull}" "${target_backend}" "${target_frontend}"; then
    append_history "rollback" "pull_failed" "${target_ref}" "${target_sha}" "${target_backend}" "${target_frontend}"
    die "Failed to fetch rollback images"
  fi

  local rb_ok=1
  if ! compose_cmd up -d --wait postgres; then
    rb_ok=0
  elif ! start_rollback_stack; then
    rb_ok=0
  elif ! run_smoke_checks; then
    rb_ok=0
  fi

  if [[ "${rb_ok}" -eq 0 ]]; then
    log "Rollback target failed smoke checks" >&2
    dump_diagnostics
    if [[ "${has_current}" -eq 1 && ( "${CUR_BACKEND_IMAGE}" != "${target_backend}" || "${CUR_FRONTEND_IMAGE}" != "${target_frontend}" ) ]]; then
      log "Reverting back to prior active release (ref=${CUR_DEPLOY_REF}, sha=${CUR_DEPLOY_SHA})"
      export BACKEND_IMAGE="${CUR_BACKEND_IMAGE}"
      export FRONTEND_IMAGE="${CUR_FRONTEND_IMAGE}"
      start_rollback_stack || true
      run_smoke_checks || true
    fi
    append_history "rollback" "failed" "${target_ref}" "${target_sha}" "${target_backend}" "${target_frontend}"
    exit 1
  fi

  local now
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  if [[ "${has_current}" -eq 1 ]] && [[ "${CUR_BACKEND_IMAGE}" != "${target_backend}" || "${CUR_FRONTEND_IMAGE}" != "${target_frontend}" ]]; then
    write_state_file "${PREVIOUS_STATE_FILE}" \
      "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}" "${CUR_DEPLOY_REF}" "${CUR_DEPLOY_SHA}" "${CUR_DEPLOYED_AT}"
  fi
  write_state_file "${CURRENT_STATE_FILE}" \
    "${target_backend}" "${target_frontend}" "${target_ref}" "${target_sha}" "${now}"
  append_history "rollback" "ok" "${target_ref}" "${target_sha}" "${target_backend}" "${target_frontend}"

  log "Rollback SUCCEEDED: now running ref=${target_ref} sha=${target_sha}"
}

do_smoke() {
  load_env
  run_smoke_checks
}

do_status() {
  load_env
  echo "=== Current release ==="
  if read_state_file "${CURRENT_STATE_FILE}" "CUR"; then
    printf 'ref:      %s\nsha:      %s\ndeployed: %s\nbackend:  %s\nfrontend: %s\n' \
      "${CUR_DEPLOY_REF}" "${CUR_DEPLOY_SHA}" "${CUR_DEPLOYED_AT}" "${CUR_BACKEND_IMAGE}" "${CUR_FRONTEND_IMAGE}"
    export BACKEND_IMAGE="${CUR_BACKEND_IMAGE}"
    export FRONTEND_IMAGE="${CUR_FRONTEND_IMAGE}"
  else
    echo "(none)"
    export BACKEND_IMAGE="placeholder-backend"
    export FRONTEND_IMAGE="placeholder-frontend"
  fi

  echo ""
  echo "=== Previous release ==="
  if read_state_file "${PREVIOUS_STATE_FILE}" "PREV"; then
    printf 'ref:      %s\nsha:      %s\ndeployed: %s\nbackend:  %s\nfrontend: %s\n' \
      "${PREV_DEPLOY_REF}" "${PREV_DEPLOY_SHA}" "${PREV_DEPLOYED_AT}" "${PREV_BACKEND_IMAGE}" "${PREV_FRONTEND_IMAGE}"
  else
    echo "(none)"
  fi

  echo ""
  echo "=== Containers ==="
  compose_cmd ps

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

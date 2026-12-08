#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
DEPLOY_SCRIPT="${REPO_ROOT}/deploy/deploy.sh"

TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "${TMP_ROOT}"' EXIT

MOCK_BIN="${TMP_ROOT}/bin"
WORK_DIR="${TMP_ROOT}/stack"
mkdir -p "${MOCK_BIN}" "${WORK_DIR}"

cp "${REPO_ROOT}/deploy/compose.yaml" "${WORK_DIR}/compose.yaml"
cat > "${WORK_DIR}/.env" <<'EOF'
COMPOSE_PROJECT_NAME=promocode-test-unit
POSTGRES_DB=promocode_test
POSTGRES_USER=promocode_test
POSTGRES_PASSWORD=unit_test_password
API_PORT=18080
FRONTEND_PORT=13000
FRONTEND_SMOKE_PATH=/about/verification
FRONTEND_SMOKE_MARKER="Рабочий код"
SMOKE_TIMEOUT_SECONDS=1
SMOKE_INTERVAL_SECONDS=1
EOF

MOCK_STATE="${TMP_ROOT}/mock_state"
mkdir -p "${MOCK_STATE}"
touch "${MOCK_STATE}/docker.log" "${MOCK_STATE}/images.txt"

cat > "${MOCK_BIN}/docker" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

STATE="${MOCK_STATE}"
echo "docker $*" >> "${STATE}/docker.log"

case "${1:-}" in
  login)
    cat >/dev/null
    echo "logged_in" > "${STATE}/ghcr_login"
    exit 0
    ;;
  logout)
    echo "logged_out" > "${STATE}/ghcr_logout"
    exit 0
    ;;
  image)
    if [[ "${2:-}" == "inspect" ]]; then
      grep -Fxq "${3:-}" "${STATE}/images.txt"
      exit $?
    fi
    ;;
  pull)
    echo "${2:-}" >> "${STATE}/images.txt"
    exit 0
    ;;
  compose)
    shift
    while [[ $# -gt 0 ]]; do
      case "$1" in
        --env-file|-f|--profile) shift 2 ;;
        *) break ;;
      esac
    done
    subcmd="${1:-}"
    case "${subcmd}" in
      pull)
        echo "${BACKEND_IMAGE}" >> "${STATE}/images.txt"
        echo "${FRONTEND_IMAGE}" >> "${STATE}/images.txt"
        exit 0
        ;;
      run)
        if [[ "${BACKEND_IMAGE}" == *"bad-migrate"* ]]; then
          echo "simulated migration error" >&2
          exit 1
        fi
        echo "${BACKEND_IMAGE}" > "${STATE}/last_migrated"
        exit 0
        ;;
      up)
        if [[ "$*" == *"api"* ]]; then
          echo "${BACKEND_IMAGE}" > "${STATE}/running_backend"
          echo "${FRONTEND_IMAGE}" > "${STATE}/running_frontend"
        fi
        exit 0
        ;;
      ps|logs)
        echo "mock ${subcmd}"
        exit 0
        ;;
    esac
    ;;
esac
exit 0
EOF

cat > "${MOCK_BIN}/curl" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

STATE="${MOCK_STATE}"
url="${*: -1}"
running_backend="$(cat "${STATE}/running_backend" 2>/dev/null || true)"
running_frontend="$(cat "${STATE}/running_frontend" 2>/dev/null || true)"

if [[ "${running_backend}" == *"broken"* || "${running_frontend}" == *"broken"* ]]; then
  exit 22
fi

case "${url}" in
  */health) echo '{"status":"ok"}' ;;
  */ready) echo '{"status":"ready"}' ;;
  */api/v1/merchants) echo '{"items":[]}' ;;
  */about/verification) echo '<html><title>Рабочий код</title></html>' ;;
  *) exit 22 ;;
esac
EOF

chmod +x "${MOCK_BIN}/docker" "${MOCK_BIN}/curl" "${DEPLOY_SCRIPT}"

assert_eq() {
  local expected="$1"
  local actual="$2"
  local msg="$3"
  if [[ "${expected}" != "${actual}" ]]; then
    echo "ASSERT FAILED (${msg}): expected='${expected}' actual='${actual}'" >&2
    exit 1
  fi
}

run_deploy() {
  MOCK_STATE="${MOCK_STATE}" \
  DEPLOY_DIR="${WORK_DIR}" \
  DOCKER_BIN="${MOCK_BIN}/docker" \
  CURL_BIN="${MOCK_BIN}/curl" \
    "${DEPLOY_SCRIPT}" "$@"
}

echo "=== Case 1: initial deploy succeeds and logs out of GHCR ==="
printf 'dummy-token\n' | GHCR_USER=tester run_deploy deploy \
  --ghcr-token-stdin \
  --backend-image ghcr.io/org/backend@sha256:v1 \
  --frontend-image ghcr.io/org/frontend@sha256:v1 \
  --ref main --sha 1111111

assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_backend")" "v1 backend running"
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/last_migrated")" "v1 migrated"
assert_eq "logged_out" "$(cat "${MOCK_STATE}/ghcr_logout")" "ghcr logged out"
[[ -f "${WORK_DIR}/.state/current.env" ]] || { echo "missing current.env" >&2; exit 1; }
[[ ! -f "${WORK_DIR}/.state/previous.env" ]] || { echo "previous.env must not exist on first deploy" >&2; exit 1; }

echo "=== Case 2: second deploy promotes v1 to previous.env and activates v2 ==="
run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v2 \
  --frontend-image ghcr.io/org/frontend@sha256:v2 \
  --ref feat/next --sha 2222222

assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "v2 backend running"
grep -q 'sha256:v1' "${WORK_DIR}/.state/previous.env"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"

echo "=== Case 3: failed migration does not replace running v2 containers ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:bad-migrate \
  --frontend-image ghcr.io/org/frontend@sha256:v3 \
  --ref feat/bad-mig --sha 3333333; then
  echo "expected migration failure to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "v2 untouched after migrate failure"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"

echo "=== Case 4: broken smoke check auto-rolls back to last working v2 and exits non-zero ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:broken-v3 \
  --frontend-image ghcr.io/org/frontend@sha256:v3 \
  --ref feat/broken --sha 4444444; then
  echo "expected broken deploy to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "auto-rolled back to v2 backend"
assert_eq "ghcr.io/org/frontend@sha256:v2" "$(cat "${MOCK_STATE}/running_frontend")" "auto-rolled back to v2 frontend"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"
grep -q 'rolled_back' "${WORK_DIR}/.state/history.log"

echo "=== Case 5: manual rollback restores v1 without re-running migrate ==="
prev_migrated="$(cat "${MOCK_STATE}/last_migrated")"
run_deploy rollback
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_backend")" "manual rollback to v1 backend"
assert_eq "ghcr.io/org/frontend@sha256:v1" "$(cat "${MOCK_STATE}/running_frontend")" "manual rollback to v1 frontend"
assert_eq "${prev_migrated}" "$(cat "${MOCK_STATE}/last_migrated")" "rollback must not run migrate"
grep -q 'sha256:v1' "${WORK_DIR}/.state/current.env"
grep -q 'sha256:v2' "${WORK_DIR}/.state/previous.env"

echo "=== Case 6: status and standalone smoke succeed ==="
run_deploy status >/dev/null
run_deploy smoke >/dev/null

echo "ALL DEPLOY TESTS PASSED"

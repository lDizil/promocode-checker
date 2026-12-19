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
PROMOCODE_INGEST_INTERVAL=30m
FRONTEND_SMOKE_PATH=/about/verification
FRONTEND_SMOKE_MARKER="Рабочий код"
SMOKE_TIMEOUT_SECONDS=1
SMOKE_INTERVAL_SECONDS=1
EOF

MOCK_STATE="${TMP_ROOT}/mock_state"
mkdir -p "${MOCK_STATE}"
touch "${MOCK_STATE}/docker.log" "${MOCK_STATE}/images.txt" "${MOCK_STATE}/run_order.log"
echo "0" > "${MOCK_STATE}/seed_count"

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
    profile=""
    while [[ $# -gt 0 ]]; do
      case "$1" in
        --env-file|-f) shift 2 ;;
        --profile) profile="$2"; shift 2 ;;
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
        service="${*: -1}"
        if [[ "${profile}" == "migrate" || "${service}" == "migrate" ]]; then
          if [[ "${BACKEND_IMAGE}" == *"bad-migrate"* ]]; then
            echo "simulated migration error" >&2
            exit 1
          fi
          echo "${BACKEND_IMAGE}" > "${STATE}/last_migrated"
          echo "migrate:${BACKEND_IMAGE}" >> "${STATE}/run_order.log"
          exit 0
        fi
        if [[ "${profile}" == "seed" || "${service}" == "seed" ]]; then
          if [[ "${BACKEND_IMAGE}" == *"legacy-no-seed"* ]]; then
            echo "exec /app/seed: no such file or directory" >&2
            exit 127
          fi
          if [[ "${BACKEND_IMAGE}" == *"bad-seed"* ]]; then
            echo "simulated seed error" >&2
            exit 1
          fi
          count="$(cat "${STATE}/seed_count")"
          echo $((count + 1)) > "${STATE}/seed_count"
          echo "${BACKEND_IMAGE}" > "${STATE}/last_seeded"
          echo "seed:${BACKEND_IMAGE}" >> "${STATE}/run_order.log"
          exit 0
        fi
        exit 0
        ;;
      up)
        if [[ " $* " == *" ingest "* ]]; then
          if [[ "${BACKEND_IMAGE}" == *"legacy-no-ingest"* ]]; then
            echo "exec /app/ingest: no such file or directory" >&2
            exit 1
          fi
          echo "${BACKEND_IMAGE}" > "${STATE}/running_ingest"
        fi
        if [[ " $* " == *" api "* ]]; then
          echo "${BACKEND_IMAGE}" > "${STATE}/running_backend"
        fi
        if [[ " $* " == *" frontend "* ]]; then
          echo "${FRONTEND_IMAGE}" > "${STATE}/running_frontend"
        fi
        exit 0
        ;;
      rm)
        if [[ " $* " == *" ingest "* ]]; then
          echo "stopped" > "${STATE}/running_ingest"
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

echo "=== Case 1: initial deploy runs migrate -> seed, starts api/ingest/frontend, logs out of GHCR ==="
printf 'dummy-token\n' | GHCR_USER=tester run_deploy deploy \
  --ghcr-token-stdin \
  --backend-image ghcr.io/org/backend@sha256:v1 \
  --frontend-image ghcr.io/org/frontend@sha256:v1 \
  --ref main --sha 1111111

assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_backend")" "v1 backend running"
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_ingest")" "v1 ingest running"
assert_eq "ghcr.io/org/frontend@sha256:v1" "$(cat "${MOCK_STATE}/running_frontend")" "v1 frontend running"
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/last_migrated")" "v1 migrated"
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/last_seeded")" "v1 seeded"
assert_eq "1" "$(cat "${MOCK_STATE}/seed_count")" "seed ran once on initial deploy"
assert_eq $'migrate:ghcr.io/org/backend@sha256:v1\nseed:ghcr.io/org/backend@sha256:v1' "$(tail -n 2 "${MOCK_STATE}/run_order.log")" "seed runs strictly after migrate"
assert_eq "logged_out" "$(cat "${MOCK_STATE}/ghcr_logout")" "ghcr logged out"
[[ -f "${WORK_DIR}/.state/current.env" ]] || { echo "missing current.env" >&2; exit 1; }
[[ ! -f "${WORK_DIR}/.state/previous.env" ]] || { echo "previous.env must not exist on first deploy" >&2; exit 1; }

echo "=== Case 2: second deploy promotes v1 to previous.env, re-runs idempotent seed, activates v2 ==="
run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v2 \
  --frontend-image ghcr.io/org/frontend@sha256:v2 \
  --ref feat/next --sha 2222222

assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "v2 backend running"
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_ingest")" "v2 ingest running"
assert_eq "ghcr.io/org/frontend@sha256:v2" "$(cat "${MOCK_STATE}/running_frontend")" "v2 frontend running"
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/last_seeded")" "v2 seeded"
assert_eq "2" "$(cat "${MOCK_STATE}/seed_count")" "seed ran idempotently on second deploy"
grep -q 'sha256:v1' "${WORK_DIR}/.state/previous.env"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"

echo "=== Case 3: failed migration does not run seed or replace running v2 containers ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:bad-migrate \
  --frontend-image ghcr.io/org/frontend@sha256:v3 \
  --ref feat/bad-mig --sha 3333333; then
  echo "expected migration failure to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "v2 untouched after migrate failure"
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_ingest")" "v2 ingest untouched after migrate failure"
assert_eq "2" "$(cat "${MOCK_STATE}/seed_count")" "seed must not run when migrate fails"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"

echo "=== Case 4: failed seed does not replace running v2 containers ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:bad-seed \
  --frontend-image ghcr.io/org/frontend@sha256:v3 \
  --ref feat/bad-seed --sha 3555555; then
  echo "expected seed failure to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "v2 untouched after seed failure"
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_ingest")" "v2 ingest untouched after seed failure"
assert_eq "ghcr.io/org/frontend@sha256:v2" "$(cat "${MOCK_STATE}/running_frontend")" "v2 frontend untouched after seed failure"
grep -q 'seed_failed' "${WORK_DIR}/.state/history.log"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"

echo "=== Case 5: broken smoke check auto-rolls back api/ingest/frontend to v2 without re-running migrate or seed ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:broken-v3 \
  --frontend-image ghcr.io/org/frontend@sha256:v3 \
  --ref feat/broken --sha 4444444; then
  echo "expected broken deploy to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_backend")" "auto-rolled back to v2 backend"
assert_eq "ghcr.io/org/backend@sha256:v2" "$(cat "${MOCK_STATE}/running_ingest")" "auto-rolled back to v2 ingest"
assert_eq "ghcr.io/org/frontend@sha256:v2" "$(cat "${MOCK_STATE}/running_frontend")" "auto-rolled back to v2 frontend"
assert_eq "ghcr.io/org/backend@sha256:broken-v3" "$(cat "${MOCK_STATE}/last_seeded")" "auto-rollback must not re-run seed"
assert_eq "3" "$(cat "${MOCK_STATE}/seed_count")" "seed count reflects only forward deploy attempts"
grep -q 'sha256:v2' "${WORK_DIR}/.state/current.env"
grep -q 'rolled_back' "${WORK_DIR}/.state/history.log"

echo "=== Case 6: manual rollback restores v1 (including ingest) without re-running migrate or seed ==="
prev_migrated="$(cat "${MOCK_STATE}/last_migrated")"
prev_seeded="$(cat "${MOCK_STATE}/last_seeded")"
prev_seed_count="$(cat "${MOCK_STATE}/seed_count")"
run_deploy rollback
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_backend")" "manual rollback to v1 backend"
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_ingest")" "manual rollback to v1 ingest"
assert_eq "ghcr.io/org/frontend@sha256:v1" "$(cat "${MOCK_STATE}/running_frontend")" "manual rollback to v1 frontend"
assert_eq "${prev_migrated}" "$(cat "${MOCK_STATE}/last_migrated")" "rollback must not run migrate"
assert_eq "${prev_seeded}" "$(cat "${MOCK_STATE}/last_seeded")" "rollback must not run seed"
assert_eq "${prev_seed_count}" "$(cat "${MOCK_STATE}/seed_count")" "rollback must not increment seed count"
grep -q 'sha256:v1' "${WORK_DIR}/.state/current.env"
grep -q 'sha256:v2' "${WORK_DIR}/.state/previous.env"

echo "=== Case 7: manual rollback to legacy image without /app/seed or /app/ingest succeeds and stops ingest ==="
run_deploy rollback \
  --backend-image ghcr.io/org/backend@sha256:legacy-no-seed-legacy-no-ingest \
  --frontend-image ghcr.io/org/frontend@sha256:v0 \
  --ref rollback:legacy --sha legacy0
assert_eq "ghcr.io/org/backend@sha256:legacy-no-seed-legacy-no-ingest" "$(cat "${MOCK_STATE}/running_backend")" "legacy backend running"
assert_eq "ghcr.io/org/frontend@sha256:v0" "$(cat "${MOCK_STATE}/running_frontend")" "legacy frontend running"
assert_eq "stopped" "$(cat "${MOCK_STATE}/running_ingest")" "ingest stopped when rollback image lacks /app/ingest"
assert_eq "${prev_seed_count}" "$(cat "${MOCK_STATE}/seed_count")" "legacy rollback must not invoke seed"

echo "=== Case 8: auto-rollback back to legacy image stops broken newer ingest container ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:broken-v4 \
  --frontend-image ghcr.io/org/frontend@sha256:v4 \
  --ref feat/broken-v4 --sha 5555555; then
  echo "expected broken deploy to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:legacy-no-seed-legacy-no-ingest" "$(cat "${MOCK_STATE}/running_backend")" "auto-rollback restored legacy backend"
assert_eq "ghcr.io/org/frontend@sha256:v0" "$(cat "${MOCK_STATE}/running_frontend")" "auto-rollback restored legacy frontend"
assert_eq "stopped" "$(cat "${MOCK_STATE}/running_ingest")" "auto-rollback stopped newer broken ingest"

echo "=== Case 9: status and standalone smoke succeed ==="
run_deploy status >/dev/null
run_deploy smoke >/dev/null

echo "ALL DEPLOY TESTS PASSED"

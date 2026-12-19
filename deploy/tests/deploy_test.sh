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
touch "${MOCK_STATE}/docker.log" "${MOCK_STATE}/images.txt" "${MOCK_STATE}/run_order.log" "${MOCK_STATE}/start_order.log" "${MOCK_STATE}/curl.log"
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
        if [[ " $* " == *" api "* ]]; then
          echo "${BACKEND_IMAGE}" >> "${STATE}/images.txt"
        fi
        if [[ " $* " == *" frontend "* ]]; then
          echo "${FRONTEND_IMAGE}" >> "${STATE}/images.txt"
        fi
        if [[ " $* " == *" farm-control-plane "* ]]; then
          echo "${FARM_IMAGE}" >> "${STATE}/images.txt"
        fi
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
        if [[ "${profile}" == "farm-migrate" || "${service}" == "farm-migrate" ]]; then
          if [[ "${FARM_IMAGE:-}" == *"bad-farm-migrate"* ]]; then
            echo "simulated farm migration error" >&2
            exit 1
          fi
          echo "${FARM_IMAGE}" > "${STATE}/last_farm_migrated"
          echo "farm-migrate:${FARM_IMAGE}" >> "${STATE}/run_order.log"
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
        if [[ " $* " == *" farm-postgres "* ]]; then
          echo "healthy" > "${STATE}/running_farm_postgres"
        fi
        if [[ " $* " == *" farm-control-plane "* ]]; then
          echo "${FARM_IMAGE}" > "${STATE}/running_farm"
          echo "farm-control-plane:${FARM_IMAGE}" >> "${STATE}/start_order.log"
        fi
        if [[ " $* " == *" ingest "* ]]; then
          if [[ "${BACKEND_IMAGE}" == *"legacy-no-ingest"* ]]; then
            echo "exec /app/ingest: no such file or directory" >&2
            exit 1
          fi
          echo "${BACKEND_IMAGE}" > "${STATE}/running_ingest"
        fi
        if [[ " $* " == *" api "* ]]; then
          echo "${BACKEND_IMAGE}" > "${STATE}/running_backend"
          echo "core:${BACKEND_IMAGE}" >> "${STATE}/start_order.log"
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
        if [[ " $* " == *" farm-control-plane "* ]]; then
          echo "stopped" > "${STATE}/running_farm"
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
echo "${url}" >> "${STATE}/curl.log"
running_backend="$(cat "${STATE}/running_backend" 2>/dev/null || true)"
running_frontend="$(cat "${STATE}/running_frontend" 2>/dev/null || true)"
running_farm="$(cat "${STATE}/running_farm" 2>/dev/null || true)"

if [[ "${url}" == http://127.0.0.1:18090/* ]]; then
  if [[ -z "${running_farm}" || "${running_farm}" == "stopped" || "${running_farm}" == *"broken"* ]]; then
    exit 22
  fi
  case "${url}" in
    */health) echo '{"status":"ok"}' ;;
    */ready) echo '{"status":"ready"}' ;;
    *) exit 22 ;;
  esac
  exit 0
fi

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

echo "=== Case 10: deploy with --farm-image skips farm gracefully when FARM_* secrets are not in .env ==="
case10_out="$(run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v4-nofarm \
  --frontend-image ghcr.io/org/frontend@sha256:v4-nofarm \
  --farm-image ghcr.io/org/farm@sha256:farm-v0 \
  --ref feat/no-farm-secrets --sha 6666666)"
printf '%s\n' "${case10_out}"
[[ "${case10_out}" == *"Skipping farm-control-plane: FARM_* secrets are not configured in .env"* ]] || {
  echo "expected notice about missing FARM_* secrets" >&2
  exit 1
}
[[ ! -f "${MOCK_STATE}/running_farm" ]] || { echo "farm must not start when secrets are missing" >&2; exit 1; }
[[ ! -f "${MOCK_STATE}/last_farm_migrated" ]] || { echo "farm-migrate must not run when secrets are missing" >&2; exit 1; }
grep -q "FARM_IMAGE=''" "${WORK_DIR}/.state/current.env"

cat >> "${WORK_DIR}/.env" <<'EOF'
FARM_POSTGRES_DB=promocode_farm
FARM_POSTGRES_USER=promocode_farm
FARM_POSTGRES_PASSWORD=unit_test_farm_password
FARM_HTTP_PORT=18090
FARM_GRPC_PORT=19090
FARM_SESSION_ENCRYPTION_KEY=00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff
FARM_CONSUMER_TOKEN=unit-consumer-token-0123456789abcdef0123456789
FARM_ADMIN_TOKEN=unit-admin-token-0123456789abcdef0123456789abcd
FARM_NODE_TOKEN=unit-node-token-0123456789abcdef0123456789abcde
EOF

echo "=== Case 11: farm-enabled deploy runs migrate -> farm-migrate -> seed -> farm-control-plane -> core + farm smoke ==="
: > "${MOCK_STATE}/curl.log"
run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v5 \
  --frontend-image ghcr.io/org/frontend@sha256:v5 \
  --farm-image ghcr.io/org/farm@sha256:farm-v1 \
  --ref feat/farm-v1 --sha 7777777

assert_eq "healthy" "$(cat "${MOCK_STATE}/running_farm_postgres")" "farm-postgres started and healthy"
assert_eq "ghcr.io/org/farm@sha256:farm-v1" "$(cat "${MOCK_STATE}/last_farm_migrated")" "farm-v1 migrated"
assert_eq "ghcr.io/org/farm@sha256:farm-v1" "$(cat "${MOCK_STATE}/running_farm")" "farm-v1 running"
assert_eq "ghcr.io/org/backend@sha256:v5" "$(cat "${MOCK_STATE}/running_backend")" "v5 backend running"
assert_eq "ghcr.io/org/backend@sha256:v5" "$(cat "${MOCK_STATE}/running_ingest")" "v5 ingest running"
assert_eq "ghcr.io/org/frontend@sha256:v5" "$(cat "${MOCK_STATE}/running_frontend")" "v5 frontend running"
assert_eq $'migrate:ghcr.io/org/backend@sha256:v5\nfarm-migrate:ghcr.io/org/farm@sha256:farm-v1\nseed:ghcr.io/org/backend@sha256:v5' \
  "$(tail -n 3 "${MOCK_STATE}/run_order.log")" "strict migrate -> farm-migrate -> seed order"
assert_eq $'farm-control-plane:ghcr.io/org/farm@sha256:farm-v1\ncore:ghcr.io/org/backend@sha256:v5' \
  "$(tail -n 2 "${MOCK_STATE}/start_order.log")" "farm-control-plane starts before api/ingest/frontend"
grep -Fxq 'http://127.0.0.1:18090/health' "${MOCK_STATE}/curl.log"
grep -Fxq 'http://127.0.0.1:18090/ready' "${MOCK_STATE}/curl.log"
grep -q 'FARM_IMAGE=ghcr.io/org/farm@sha256:farm-v1' "${WORK_DIR}/.state/current.env"
grep -q "FARM_IMAGE=''" "${WORK_DIR}/.state/previous.env"

: > "${MOCK_STATE}/curl.log"
run_deploy smoke >/dev/null
grep -Fxq 'http://127.0.0.1:18090/health' "${MOCK_STATE}/curl.log"
grep -Fxq 'http://127.0.0.1:18090/ready' "${MOCK_STATE}/curl.log"
run_deploy status >/dev/null

echo "=== Case 12: farm-migrate failure aborts before seed and leaves running containers untouched ==="
seed_before_farm_fail="$(cat "${MOCK_STATE}/seed_count")"
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v6 \
  --frontend-image ghcr.io/org/frontend@sha256:v6 \
  --farm-image ghcr.io/org/farm@sha256:bad-farm-migrate \
  --ref feat/bad-farm-mig --sha 8888888; then
  echo "expected farm-migrate failure to return non-zero" >&2
  exit 1
fi
assert_eq "${seed_before_farm_fail}" "$(cat "${MOCK_STATE}/seed_count")" "seed must not run when farm-migrate fails"
assert_eq "ghcr.io/org/farm@sha256:farm-v1" "$(cat "${MOCK_STATE}/running_farm")" "farm-v1 untouched after farm-migrate failure"
assert_eq "ghcr.io/org/backend@sha256:v5" "$(cat "${MOCK_STATE}/running_backend")" "v5 backend untouched after farm-migrate failure"
assert_eq "ghcr.io/org/frontend@sha256:v5" "$(cat "${MOCK_STATE}/running_frontend")" "v5 frontend untouched after farm-migrate failure"
grep -q 'farm_migrate_failed' "${WORK_DIR}/.state/history.log"
grep -q 'FARM_IMAGE=ghcr.io/org/farm@sha256:farm-v1' "${WORK_DIR}/.state/current.env"

echo "=== Case 13: broken farm smoke check auto-rolls back farm-control-plane and core to farm-v1/v5 ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v6 \
  --frontend-image ghcr.io/org/frontend@sha256:v6 \
  --farm-image ghcr.io/org/farm@sha256:broken-farm-v2 \
  --ref feat/broken-farm --sha 9999999; then
  echo "expected broken farm deploy to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/farm@sha256:farm-v1" "$(cat "${MOCK_STATE}/running_farm")" "auto-rolled back to farm-v1"
assert_eq "ghcr.io/org/backend@sha256:v5" "$(cat "${MOCK_STATE}/running_backend")" "auto-rolled back to v5 backend"
assert_eq "ghcr.io/org/backend@sha256:v5" "$(cat "${MOCK_STATE}/running_ingest")" "auto-rolled back to v5 ingest"
assert_eq "ghcr.io/org/frontend@sha256:v5" "$(cat "${MOCK_STATE}/running_frontend")" "auto-rolled back to v5 frontend"
assert_eq "ghcr.io/org/farm@sha256:broken-farm-v2" "$(cat "${MOCK_STATE}/last_farm_migrated")" "auto-rollback must not re-run farm-migrate"
grep -q 'FARM_IMAGE=ghcr.io/org/farm@sha256:farm-v1' "${WORK_DIR}/.state/current.env"

echo "=== Case 14: manual rollback from farm release to legacy non-farm release stops farm-control-plane ==="
: > "${MOCK_STATE}/curl.log"
prev_farm_migrated="$(cat "${MOCK_STATE}/last_farm_migrated")"
run_deploy rollback
assert_eq "ghcr.io/org/backend@sha256:v4-nofarm" "$(cat "${MOCK_STATE}/running_backend")" "rolled back to non-farm backend"
assert_eq "ghcr.io/org/frontend@sha256:v4-nofarm" "$(cat "${MOCK_STATE}/running_frontend")" "rolled back to non-farm frontend"
assert_eq "stopped" "$(cat "${MOCK_STATE}/running_farm")" "farm-control-plane stopped on rollback to non-farm release"
assert_eq "${prev_farm_migrated}" "$(cat "${MOCK_STATE}/last_farm_migrated")" "rollback must not run farm-migrate"
if grep -q '127.0.0.1:18090' "${MOCK_STATE}/curl.log"; then
  echo "non-farm rollback smoke check must not query farm port" >&2
  exit 1
fi
grep -q "FARM_IMAGE=''" "${WORK_DIR}/.state/current.env"
grep -q 'FARM_IMAGE=ghcr.io/org/farm@sha256:farm-v1' "${WORK_DIR}/.state/previous.env"

echo "=== Case 15: auto-rollback from broken first farm deploy back to non-farm release stops farm-control-plane ==="
if run_deploy deploy \
  --backend-image ghcr.io/org/backend@sha256:v7 \
  --frontend-image ghcr.io/org/frontend@sha256:v7 \
  --farm-image ghcr.io/org/farm@sha256:broken-farm-v3 \
  --ref feat/broken-farm-v3 --sha aaaaaaa; then
  echo "expected broken farm deploy to return non-zero" >&2
  exit 1
fi
assert_eq "ghcr.io/org/backend@sha256:v4-nofarm" "$(cat "${MOCK_STATE}/running_backend")" "auto-rollback restored non-farm backend"
assert_eq "ghcr.io/org/frontend@sha256:v4-nofarm" "$(cat "${MOCK_STATE}/running_frontend")" "auto-rollback restored non-farm frontend"
assert_eq "stopped" "$(cat "${MOCK_STATE}/running_farm")" "auto-rollback stopped broken farm-control-plane"
grep -q "FARM_IMAGE=''" "${WORK_DIR}/.state/current.env"

echo "=== Case 16: manual rollback back to previous farm release restarts farm-control-plane and checks farm health ==="
: > "${MOCK_STATE}/curl.log"
run_deploy rollback
assert_eq "ghcr.io/org/backend@sha256:v5" "$(cat "${MOCK_STATE}/running_backend")" "restored v5 backend"
assert_eq "ghcr.io/org/frontend@sha256:v5" "$(cat "${MOCK_STATE}/running_frontend")" "restored v5 frontend"
assert_eq "ghcr.io/org/farm@sha256:farm-v1" "$(cat "${MOCK_STATE}/running_farm")" "restarted farm-v1"
grep -Fxq 'http://127.0.0.1:18090/health' "${MOCK_STATE}/curl.log"
grep -Fxq 'http://127.0.0.1:18090/ready' "${MOCK_STATE}/curl.log"
grep -q 'FARM_IMAGE=ghcr.io/org/farm@sha256:farm-v1' "${WORK_DIR}/.state/current.env"

echo "=== Case 17: legacy state file without FARM_IMAGE key rolls back cleanly and stops farm-control-plane ==="
cat > "${WORK_DIR}/.state/previous.env" <<'EOF'
BACKEND_IMAGE=ghcr.io/org/backend@sha256:v1
FRONTEND_IMAGE=ghcr.io/org/frontend@sha256:v1
DEPLOY_REF=legacy-main
DEPLOY_SHA=1111111
DEPLOYED_AT=2026-12-10T00:00:00Z
EOF
: > "${MOCK_STATE}/curl.log"
run_deploy rollback
assert_eq "ghcr.io/org/backend@sha256:v1" "$(cat "${MOCK_STATE}/running_backend")" "restored legacy v1 backend"
assert_eq "ghcr.io/org/frontend@sha256:v1" "$(cat "${MOCK_STATE}/running_frontend")" "restored legacy v1 frontend"
assert_eq "stopped" "$(cat "${MOCK_STATE}/running_farm")" "farm-control-plane stopped when rolling back to legacy state file"
if grep -q '127.0.0.1:18090' "${MOCK_STATE}/curl.log"; then
  echo "legacy state file rollback smoke check must not query farm port" >&2
  exit 1
fi

echo "ALL DEPLOY TESTS PASSED"

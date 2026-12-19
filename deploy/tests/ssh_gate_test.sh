#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
GATE_SCRIPT="${REPO_ROOT}/deploy/ssh-gate.sh"

TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "${TMP_ROOT}"' EXIT

FAKE_DEPLOY="${TMP_ROOT}/deploy.sh"
LOG_FILE="${TMP_ROOT}/invoked.log"
GATE_CONF="${TMP_ROOT}/gate.conf"

cat > "${FAKE_DEPLOY}" <<EOF
#!/usr/bin/env bash
set -euo pipefail
printf 'DEPLOY_DIR=%s GHCR_USER=%s ARGS=%s\n' "\${DEPLOY_DIR:-}" "\${GHCR_USER:-}" "\$*" > "${LOG_FILE}"
EOF
chmod +x "${FAKE_DEPLOY}" "${GATE_SCRIPT}"

cat > "${GATE_CONF}" <<EOF
DEPLOY_DIR=${TMP_ROOT}
DEPLOY_SCRIPT=${FAKE_DEPLOY}
ALLOWED_IMAGE_PREFIX=ghcr.io/ldizil/promocode-checker
EOF

expect_allow() {
  local label="$1"
  local cmd="$2"
  rm -f "${LOG_FILE}"
  if ! GATE_CONFIG="${GATE_CONF}" "${GATE_SCRIPT}" -- "${cmd}"; then
    echo "FAIL (${label}): expected ALLOW for '${cmd}'" >&2
    exit 1
  fi
  echo "PASS allow: ${label}"
}

expect_deny() {
  local label="$1"
  local cmd="$2"
  rm -f "${LOG_FILE}"
  if GATE_CONFIG="${GATE_CONF}" "${GATE_SCRIPT}" -- "${cmd}" >/dev/null 2>&1; then
    echo "FAIL (${label}): expected DENY for '${cmd}'" >&2
    exit 1
  fi
  if [[ -f "${LOG_FILE}" ]]; then
    echo "FAIL (${label}): deploy script was invoked despite DENY" >&2
    exit 1
  fi
  echo "PASS deny:  ${label}"
}

DIGEST="sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

expect_allow "status" "status"
expect_allow "smoke" "smoke"
expect_allow "deploy by digest" \
  "deploy --ghcr-token-stdin --ghcr-user prorok210 --backend-image ghcr.io/ldizil/promocode-checker/backend@${DIGEST} --frontend-image ghcr.io/ldizil/promocode-checker/frontend@${DIGEST} --ref BR-812-test-deploy --sha b44b3b7"
grep -q 'GHCR_USER=prorok210' "${LOG_FILE}"
expect_allow "deploy by digest with farm image" \
  "deploy --ghcr-token-stdin --ghcr-user prorok210 --backend-image ghcr.io/ldizil/promocode-checker/backend@${DIGEST} --frontend-image ghcr.io/ldizil/promocode-checker/frontend@${DIGEST} --farm-image ghcr.io/ldizil/promocode-checker/farm@${DIGEST} --ref BR-829-deploy-farm-control-plane --sha b44b3b7"
grep -q "ARGS=deploy --backend-image ghcr.io/ldizil/promocode-checker/backend@${DIGEST} --frontend-image ghcr.io/ldizil/promocode-checker/frontend@${DIGEST} --farm-image ghcr.io/ldizil/promocode-checker/farm@${DIGEST} --ref BR-829-deploy-farm-control-plane --sha b44b3b7 --ghcr-token-stdin" "${LOG_FILE}"
expect_allow "rollback previous" "rollback --ghcr-token-stdin --ghcr-user prorok210"
expect_allow "rollback by tag" \
  "rollback --ghcr-token-stdin --ghcr-user prorok210 --backend-image ghcr.io/ldizil/promocode-checker/backend:test-b44b3b7 --frontend-image ghcr.io/ldizil/promocode-checker/frontend:test-b44b3b7 --ref rollback:test-b44b3b7 --sha test-b44b3b7"
expect_allow "rollback by tag with farm image" \
  "rollback --ghcr-token-stdin --ghcr-user prorok210 --backend-image ghcr.io/ldizil/promocode-checker/backend:test-b44b3b7 --frontend-image ghcr.io/ldizil/promocode-checker/frontend:test-b44b3b7 --farm-image ghcr.io/ldizil/promocode-checker/farm:test-b44b3b7 --ref rollback:test-b44b3b7 --sha test-b44b3b7"
grep -q ' --farm-image ghcr.io/ldizil/promocode-checker/farm:test-b44b3b7 ' "${LOG_FILE}"

expect_deny "empty interactive shell" ""
expect_deny "arbitrary command id" "id"
expect_deny "scp upload attempt" "scp -t /opt/promocode-checker/test"
expect_deny "status with extra arg" "status --help"
expect_deny "rogue image alpine" \
  "deploy --backend-image alpine:3.24 --frontend-image alpine:3.24 --ref main --sha b44b3b7"
expect_deny "rogue org image" \
  "deploy --backend-image ghcr.io/attacker/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --ref main --sha b44b3b7"
expect_deny "swapped component image" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/frontend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --ref main --sha b44b3b7"
expect_deny "shell metachar semicolon" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --ref main;id --sha b44b3b7"
expect_deny "command substitution" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --ref \$(id) --sha b44b3b7"
expect_deny "path traversal in ref" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --ref ../etc --sha b44b3b7"
expect_deny "disallowed skip-pull flag" \
  "deploy --skip-pull --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --ref main --sha b44b3b7"
expect_deny "newline injection" $'status\nid'
expect_deny "rollback with only one image" \
  "rollback --backend-image ghcr.io/ldizil/promocode-checker/backend:main"
expect_deny "deploy with rogue org farm image" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --farm-image ghcr.io/attacker/promocode-checker/farm:main --ref main --sha b44b3b7"
expect_deny "deploy with swapped backend image passed as farm image" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --farm-image ghcr.io/ldizil/promocode-checker/backend:main --ref main --sha b44b3b7"
expect_deny "deploy with invalid farm digest" \
  "deploy --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --farm-image ghcr.io/ldizil/promocode-checker/farm@sha256:not-a-valid-digest --ref main --sha b44b3b7"
expect_deny "rollback with only farm image" \
  "rollback --farm-image ghcr.io/ldizil/promocode-checker/farm:main"
expect_deny "rollback with backend and farm image without frontend" \
  "rollback --backend-image ghcr.io/ldizil/promocode-checker/backend:main --farm-image ghcr.io/ldizil/promocode-checker/farm:main"
expect_deny "rollback with swapped farm image" \
  "rollback --backend-image ghcr.io/ldizil/promocode-checker/backend:main --frontend-image ghcr.io/ldizil/promocode-checker/frontend:main --farm-image ghcr.io/ldizil/promocode-checker/backend:main"

echo "ALL SSH GATE TESTS PASSED"

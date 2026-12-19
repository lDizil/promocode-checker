#!/usr/bin/env bash
set -euo pipefail

# Root-owned SSH ForceCommand dispatcher for least-privilege deploy users.
# Validates the incoming command strictly against an allowlist of actions and
# GHCR image prefixes before invoking deploy.sh. No shell, no scp, no arbitrary
# docker arguments, and no untrusted environment variables.

export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
umask 077

GATE_CONFIG="${GATE_CONFIG:-/etc/promocode-checker/test-gate.conf}"

deny() {
  printf 'DENIED: %s\n' "$*" >&2
  exit 1
}

load_gate_config() {
  [[ -f "${GATE_CONFIG}" ]] || deny "Gate config missing: ${GATE_CONFIG}"
  local line key val
  while IFS= read -r line || [[ -n "${line}" ]]; do
    line="${line%$'\r'}"
    [[ "${line}" =~ ^[[:space:]]*(#|$) ]] && continue
    [[ "${line}" == *"="* ]] || deny "Invalid line in gate config"
    key="${line%%=*}"
    val="${line#*=}"
    case "${key}" in
      DEPLOY_DIR) DEPLOY_DIR="${val}" ;;
      DEPLOY_SCRIPT) DEPLOY_SCRIPT="${val}" ;;
      ALLOWED_IMAGE_PREFIX) ALLOWED_IMAGE_PREFIX="${val}" ;;
      *) deny "Unsupported key in gate config: ${key}" ;;
    esac
  done < "${GATE_CONFIG}"

  [[ -n "${DEPLOY_DIR:-}" ]] || deny "DEPLOY_DIR not set in gate config"
  [[ -n "${ALLOWED_IMAGE_PREFIX:-}" ]] || deny "ALLOWED_IMAGE_PREFIX not set in gate config"
  DEPLOY_SCRIPT="${DEPLOY_SCRIPT:-${DEPLOY_DIR}/deploy.sh}"
  [[ -x "${DEPLOY_SCRIPT}" ]] || deny "Deploy script not executable: ${DEPLOY_SCRIPT}"
}

validate_safe_token() {
  local tok="$1"
  [[ -n "${tok}" ]] || deny "Empty argument"
  [[ "${tok}" =~ ^[A-Za-z0-9._/:@=-]+$ ]] || deny "Disallowed characters in argument"
  [[ "${tok}" != *".."* ]] || deny "Path traversal sequence is forbidden"
}

validate_image_ref() {
  local component="$1"
  local image="$2"
  local expected_repo="${ALLOWED_IMAGE_PREFIX}/${component}"
  local rest=""

  if [[ "${image}" == "${expected_repo}@"* ]]; then
    rest="${image#"${expected_repo}@"}"
    [[ "${rest}" =~ ^sha256:[0-9a-f]{64}$ ]] || deny "Invalid digest for ${component} image"
  elif [[ "${image}" == "${expected_repo}:"* ]]; then
    rest="${image#"${expected_repo}:"}"
    [[ "${rest}" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ ]] || deny "Invalid tag for ${component} image"
  else
    deny "Image not in allowed repository ${expected_repo}"
  fi
}

validate_git_ref() {
  local ref="$1"
  [[ "${ref}" =~ ^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$ ]] || deny "Invalid ref value"
  [[ "${ref}" != *".."* ]] || deny "Invalid ref value"
}

validate_git_sha() {
  local sha="$1"
  [[ "${sha}" =~ ^[A-Za-z0-9._:-]{4,64}$ ]] || deny "Invalid sha value"
  [[ "${sha}" != *".."* ]] || deny "Invalid sha value"
}

validate_ghcr_user() {
  local user="$1"
  [[ "${user}" =~ ^[A-Za-z0-9][A-Za-z0-9-]{0,63}$ ]] || deny "Invalid ghcr user"
}

main() {
  load_gate_config

  local raw_cmd=""
  if [[ "${1:-}" == "--" ]]; then
    raw_cmd="${2:-}"
  else
    raw_cmd="${SSH_ORIGINAL_COMMAND:-}"
  fi

  [[ -n "${raw_cmd}" ]] || deny "Interactive shell is disabled; specify one of: deploy, rollback, smoke, status"
  if [[ "${raw_cmd}" == *$'\n'* || "${raw_cmd}" == *$'\r'* || "${raw_cmd}" == *$'\t'* ]]; then
    deny "Control characters are forbidden in command"
  fi

  # Disable pathname expansion before splitting strictly on single spaces.
  set -f
  local -a args=()
  IFS=' ' read -r -a args <<< "${raw_cmd}"
  set +f

  [[ "${#args[@]}" -ge 1 ]] || deny "Empty command"

  local tok
  for tok in "${args[@]}"; do
    validate_safe_token "${tok}"
  done

  local action="${args[0]}"
  local -a forward_args=()
  local ghcr_user=""
  local backend_image=""
  local frontend_image=""
  local farm_image=""
  local deploy_ref=""
  local deploy_sha=""
  local token_stdin=0

  local i=1
  local n="${#args[@]}"

  case "${action}" in
    status|smoke)
      (( n == 1 )) || deny "${action} accepts no arguments"
      exec env -i PATH="${PATH}" HOME="/root" DEPLOY_DIR="${DEPLOY_DIR}" "${DEPLOY_SCRIPT}" "${action}"
      ;;
    deploy)
      while (( i < n )); do
        case "${args[$i]}" in
          --ghcr-token-stdin)
            token_stdin=1
            i=$((i + 1))
            ;;
          --ghcr-user)
            (( i + 1 < n )) || deny "Missing value for --ghcr-user"
            ghcr_user="${args[$((i + 1))]}"
            validate_ghcr_user "${ghcr_user}"
            i=$((i + 2))
            ;;
          --backend-image)
            (( i + 1 < n )) || deny "Missing value for --backend-image"
            backend_image="${args[$((i + 1))]}"
            validate_image_ref "backend" "${backend_image}"
            i=$((i + 2))
            ;;
          --frontend-image)
            (( i + 1 < n )) || deny "Missing value for --frontend-image"
            frontend_image="${args[$((i + 1))]}"
            validate_image_ref "frontend" "${frontend_image}"
            i=$((i + 2))
            ;;
          --farm-image)
            (( i + 1 < n )) || deny "Missing value for --farm-image"
            farm_image="${args[$((i + 1))]}"
            validate_image_ref "farm" "${farm_image}"
            i=$((i + 2))
            ;;
          --ref)
            (( i + 1 < n )) || deny "Missing value for --ref"
            deploy_ref="${args[$((i + 1))]}"
            validate_git_ref "${deploy_ref}"
            i=$((i + 2))
            ;;
          --sha)
            (( i + 1 < n )) || deny "Missing value for --sha"
            deploy_sha="${args[$((i + 1))]}"
            validate_git_sha "${deploy_sha}"
            i=$((i + 2))
            ;;
          *)
            deny "Disallowed deploy option: ${args[$i]}"
            ;;
        esac
      done

      [[ -n "${backend_image}" ]] || deny "--backend-image is required"
      [[ -n "${frontend_image}" ]] || deny "--frontend-image is required"
      [[ -n "${deploy_ref}" ]] || deny "--ref is required"
      [[ -n "${deploy_sha}" ]] || deny "--sha is required"

      forward_args=(deploy --backend-image "${backend_image}" --frontend-image "${frontend_image}")
      if [[ -n "${farm_image}" ]]; then
        forward_args+=(--farm-image "${farm_image}")
      fi
      forward_args+=(--ref "${deploy_ref}" --sha "${deploy_sha}")
      if [[ "${token_stdin}" -eq 1 ]]; then
        forward_args+=(--ghcr-token-stdin)
      fi
      exec env -i PATH="${PATH}" HOME="/root" DEPLOY_DIR="${DEPLOY_DIR}" GHCR_USER="${ghcr_user}" "${DEPLOY_SCRIPT}" "${forward_args[@]}"
      ;;
    rollback)
      while (( i < n )); do
        case "${args[$i]}" in
          --ghcr-token-stdin)
            token_stdin=1
            i=$((i + 1))
            ;;
          --ghcr-user)
            (( i + 1 < n )) || deny "Missing value for --ghcr-user"
            ghcr_user="${args[$((i + 1))]}"
            validate_ghcr_user "${ghcr_user}"
            i=$((i + 2))
            ;;
          --backend-image)
            (( i + 1 < n )) || deny "Missing value for --backend-image"
            backend_image="${args[$((i + 1))]}"
            validate_image_ref "backend" "${backend_image}"
            i=$((i + 2))
            ;;
          --frontend-image)
            (( i + 1 < n )) || deny "Missing value for --frontend-image"
            frontend_image="${args[$((i + 1))]}"
            validate_image_ref "frontend" "${frontend_image}"
            i=$((i + 2))
            ;;
          --farm-image)
            (( i + 1 < n )) || deny "Missing value for --farm-image"
            farm_image="${args[$((i + 1))]}"
            validate_image_ref "farm" "${farm_image}"
            i=$((i + 2))
            ;;
          --ref)
            (( i + 1 < n )) || deny "Missing value for --ref"
            deploy_ref="${args[$((i + 1))]}"
            validate_git_ref "${deploy_ref}"
            i=$((i + 2))
            ;;
          --sha)
            (( i + 1 < n )) || deny "Missing value for --sha"
            deploy_sha="${args[$((i + 1))]}"
            validate_git_sha "${deploy_sha}"
            i=$((i + 2))
            ;;
          *)
            deny "Disallowed rollback option: ${args[$i]}"
            ;;
        esac
      done

      forward_args=(rollback)
      if [[ -n "${backend_image}" || -n "${frontend_image}" || -n "${farm_image}" ]]; then
        [[ -n "${backend_image}" && -n "${frontend_image}" ]] || deny "Provide both --backend-image and --frontend-image"
        forward_args+=(--backend-image "${backend_image}" --frontend-image "${frontend_image}")
        if [[ -n "${farm_image}" ]]; then
          forward_args+=(--farm-image "${farm_image}")
        fi
      fi
      if [[ -n "${deploy_ref}" ]]; then
        forward_args+=(--ref "${deploy_ref}")
      fi
      if [[ -n "${deploy_sha}" ]]; then
        forward_args+=(--sha "${deploy_sha}")
      fi
      if [[ "${token_stdin}" -eq 1 ]]; then
        forward_args+=(--ghcr-token-stdin)
      fi
      exec env -i PATH="${PATH}" HOME="/root" DEPLOY_DIR="${DEPLOY_DIR}" GHCR_USER="${ghcr_user}" "${DEPLOY_SCRIPT}" "${forward_args[@]}"
      ;;
    *)
      deny "Command not allowed: ${action}"
      ;;
  esac
}

main "$@"

#!/usr/bin/env bash
set -euo pipefail

# Open a loopback-only SSH tunnel to the Checker Farm Control Plane on a remote VPS.
# Forwards both gRPC (Web Runner Node) and HTTP Admin REST (capture-session --upload)
# strictly on 127.0.0.1. Requires an SSH user with AllowTcpForwarding enabled
# (the restricted CI deploy user has forwarding disabled).

usage() {
  cat <<'EOF'
Usage:
  VPS_HOST=<host> VPS_USER=<user> [SSH_KEY=/path/to/key] ./scripts/tunnel.sh [options]

Environment variables (can also be overridden via flags):
  VPS_HOST          Remote VPS hostname or IP (required)
  VPS_USER          SSH username with TCP forwarding enabled (required)
  VPS_PORT          Remote SSH port (default: 22)
  SSH_KEY           Optional path to SSH private key
  LOCAL_GRPC_PORT   Local loopback port for Farm gRPC (default: 19090)
  REMOTE_GRPC_PORT  Remote loopback port for Farm gRPC on VPS (default: 19090)
  LOCAL_HTTP_PORT   Local loopback port for Farm HTTP Admin/Health (default: 18090)
  REMOTE_HTTP_PORT  Remote loopback port for Farm HTTP on VPS (default: 18090)

Options:
  --host <host>
  --user <user>
  --port <ssh-port>
  --key <path>
  --local-grpc-port <port>
  --remote-grpc-port <port>
  --local-http-port <port>
  --remote-http-port <port>
  -h, --help
EOF
}

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

validate_port() {
  local name="$1"
  local value="$2"
  [[ "${value}" =~ ^[0-9]+$ ]] || die "${name} must be a numeric TCP port (got '${value}')"
  (( value >= 1 && value <= 65535 )) || die "${name} must be between 1 and 65535 (got '${value}')"
}

main() {
  local vps_host="${VPS_HOST:-}"
  local vps_user="${VPS_USER:-}"
  local vps_port="${VPS_PORT:-22}"
  local ssh_key="${SSH_KEY:-}"
  local local_grpc_port="${LOCAL_GRPC_PORT:-19090}"
  local remote_grpc_port="${REMOTE_GRPC_PORT:-19090}"
  local local_http_port="${LOCAL_HTTP_PORT:-18090}"
  local remote_http_port="${REMOTE_HTTP_PORT:-18090}"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --host) [[ $# -ge 2 ]] || die "Missing value for $1"; vps_host="$2"; shift 2 ;;
      --user) [[ $# -ge 2 ]] || die "Missing value for $1"; vps_user="$2"; shift 2 ;;
      --port) [[ $# -ge 2 ]] || die "Missing value for $1"; vps_port="$2"; shift 2 ;;
      --key) [[ $# -ge 2 ]] || die "Missing value for $1"; ssh_key="$2"; shift 2 ;;
      --local-grpc-port) [[ $# -ge 2 ]] || die "Missing value for $1"; local_grpc_port="$2"; shift 2 ;;
      --remote-grpc-port) [[ $# -ge 2 ]] || die "Missing value for $1"; remote_grpc_port="$2"; shift 2 ;;
      --local-http-port) [[ $# -ge 2 ]] || die "Missing value for $1"; local_http_port="$2"; shift 2 ;;
      --remote-http-port) [[ $# -ge 2 ]] || die "Missing value for $1"; remote_http_port="$2"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) die "Unknown option: $1 (use --help for usage)" ;;
    esac
  done

  if [[ -z "${vps_host}" || -z "${vps_user}" ]]; then
    usage >&2
    die "VPS_HOST and VPS_USER are required"
  fi

  validate_port "VPS_PORT" "${vps_port}"
  validate_port "LOCAL_GRPC_PORT" "${local_grpc_port}"
  validate_port "REMOTE_GRPC_PORT" "${remote_grpc_port}"
  validate_port "LOCAL_HTTP_PORT" "${local_http_port}"
  validate_port "REMOTE_HTTP_PORT" "${remote_http_port}"

  local -a ssh_args=(
    -N
    -p "${vps_port}"
    -o ExitOnForwardFailure=yes
    -o ServerAliveInterval=30
    -o ServerAliveCountMax=3
    -L "127.0.0.1:${local_grpc_port}:127.0.0.1:${remote_grpc_port}"
    -L "127.0.0.1:${local_http_port}:127.0.0.1:${remote_http_port}"
  )

  if [[ -n "${ssh_key}" ]]; then
    [[ -f "${ssh_key}" ]] || die "SSH key file not found: ${ssh_key}"
    ssh_args+=(-i "${ssh_key}")
  fi

  printf 'Opening SSH tunnel to %s@%s (port %s):\n' "${vps_user}" "${vps_host}" "${vps_port}"
  printf '  Farm gRPC: 127.0.0.1:%s -> 127.0.0.1:%s\n' "${local_grpc_port}" "${remote_grpc_port}"
  printf '  Farm HTTP: 127.0.0.1:%s -> 127.0.0.1:%s\n' "${local_http_port}" "${remote_http_port}"
  printf 'Press Ctrl+C to close the tunnel.\n'

  exec ssh "${ssh_args[@]}" "${vps_user}@${vps_host}"
}

main "$@"

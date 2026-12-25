#!/usr/bin/env bash
# ==============================================================================
# Multigravity E2E Sandbox & Blind-Vault Helper (Linux / Bash)
# ==============================================================================
# Parity counterpart: e2e-sandbox.ps1 (Windows / PowerShell)
#
# Subcommands:
#   init [run_id]                     Create isolated sandbox, git repo, port & token file
#   check-tauri-diff [base_ref]       Exit 0 if desktop/src-tauri/ changed, 10 if unchanged
#   vault-check <qa_home> <profile>   Blindly check auth status & vault presence (no secrets printed)
#   teardown <run_dir>                Stop recorded daemon PID and remove sandbox directory
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"

find_mg_bin() {
  if [[ -n "${MULTIGRAVITY_BIN:-}" && -x "${MULTIGRAVITY_BIN}" ]]; then
    printf '%s\n' "${MULTIGRAVITY_BIN}"
    return 0
  fi
  if [[ -x "${REPO_ROOT}/bin/multigravity" ]]; then
    printf '%s\n' "${REPO_ROOT}/bin/multigravity"
    return 0
  fi
  if command -v multigravity >/dev/null 2>&1; then
    command -v multigravity
    return 0
  fi
  echo "error: multigravity binary not found (set MULTIGRAVITY_BIN or build bin/multigravity)" >&2
  return 1
}

pick_free_port() {
  if command -v python3 >/dev/null 2>&1; then
    python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
    return 0
  fi
  # Fallback within ephemeral range
  echo $(( 39000 + (RANDOM % 20000) ))
}

generate_token() {
  if command -v python3 >/dev/null 2>&1; then
    python3 -c 'import secrets; print(secrets.token_hex(24))'
    return 0
  fi
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 24
    return 0
  fi
  od -An -N24 -tx1 /dev/urandom | tr -d ' \n'
}

cmd_init() {
  local run_id="${1:-$(date +%Y%m%d-%H%M%S)-$$}"
  if [[ ! "${run_id}" =~ ^[a-zA-Z0-9][a-zA-Z0-9_-]*$ ]]; then
    echo "error: invalid run_id '${run_id}'" >&2
    exit 1
  fi

  local base_tmp="${TMPDIR:-/tmp}"
  base_tmp="${base_tmp%/}"
  local run_dir="${base_tmp}/mg-e2e-${run_id}"

  mkdir -p "${run_dir}/profiles" "${run_dir}/sandbox-repo" "${run_dir}/evidence"
  chmod 700 "${run_dir}" "${run_dir}/profiles" "${run_dir}/evidence"

  # Initialize minimal disposable git repository for workspace/worktree/dispatch checks
  (
    cd "${run_dir}/sandbox-repo"
    git init -q -b main 2>/dev/null || git init -q
    git config user.name "Multigravity E2E"
    git config user.email "e2e@localhost.invalid"
    printf '# E2E Sandbox Repository\n' > README.md
    printf 'hello e2e\n' > sample.txt
    git add README.md sample.txt
    git commit -q -m "chore: seed e2e sandbox repo"
  )

  local port
  port="$(pick_free_port)"

  # Store CSPRNG bearer token in mode 0600 file; never echo token value to stdout
  local token_file="${run_dir}/token.txt"
  (
    umask 077
    generate_token > "${token_file}"
  )
  chmod 600 "${token_file}"

  cat > "${run_dir}/state.env" <<EOF
RUN_ID=${run_id}
RUN_DIR=${run_dir}
MULTIGRAVITY_HOME=${run_dir}/profiles
SANDBOX_REPO=${run_dir}/sandbox-repo
EVIDENCE_DIR=${run_dir}/evidence
MULTIGRAVITY_PORT=${port}
MULTIGRAVITY_API_URL=http://127.0.0.1:${port}
TOKEN_FILE=${token_file}
EOF
  chmod 600 "${run_dir}/state.env"

  printf '%s\n' "${run_dir}"
}

cmd_check_tauri_diff() {
  local base_ref="${1:-HEAD}"
  local changed=""

  if [[ "${base_ref}" == "HEAD" ]]; then
    # Inspect staged + unstaged + untracked files against HEAD
    changed="$(git -C "${REPO_ROOT}" status --porcelain -- desktop/src-tauri/ 2>/dev/null || true)"
  else
    changed="$(git -C "${REPO_ROOT}" diff --name-only "${base_ref}" -- desktop/src-tauri/ 2>/dev/null || true)"
  fi

  if [[ -n "${changed}" ]]; then
    echo "LAYER_C_REQUIRED"
    return 0
  fi
  echo "LAYER_C_SKIPPED (no desktop/src-tauri changes)"
  return 10
}

cmd_vault_check() {
  if [[ $# -lt 2 ]]; then
    echo "usage: $0 vault-check <qa_home> <profile>" >&2
    exit 1
  fi
  local qa_home="$1"
  local profile="$2"

  if [[ ! "${profile}" =~ ^[a-zA-Z0-9][a-zA-Z0-9-]*$ ]]; then
    echo "error: invalid profile name '${profile}'" >&2
    exit 1
  fi

  local mg_bin
  mg_bin="$(find_mg_bin)"

  # Check auth status blindly; never print full JSON or any token fields
  local status_out=""
  if status_out="$(MULTIGRAVITY_HOME="${qa_home}" GEMINI_FORCE_FILE_STORAGE=true "${mg_bin}" login status "${profile}" --json 2>/dev/null)"; then
    if printf '%s' "${status_out}" | grep -Eq '"authenticated"[[:space:]]*:[[:space:]]*true'; then
      echo "AUTHENTICATED"
      return 0
    fi
  fi

  # Blindly check whether an external vault entry exists without reading its contents
  local vault_found=0
  if [[ -n "${MULTIGRAVITY_E2E_VAULT_DIR:-}" && -f "${MULTIGRAVITY_E2E_VAULT_DIR}/${profile}.env" ]]; then
    vault_found=1
  elif [[ -n "${MULTIGRAVITY_E2E_VAULT_DIR:-}" && -f "${MULTIGRAVITY_E2E_VAULT_DIR}/${profile}.json" ]]; then
    vault_found=1
  elif [[ -n "${MULTIGRAVITY_E2E_VAULT_FILE:-}" && -f "${MULTIGRAVITY_E2E_VAULT_FILE}" ]]; then
    if grep -Eq "^(E2E_)?(${profile//-/_}|${profile})_" "${MULTIGRAVITY_E2E_VAULT_FILE}" 2>/dev/null; then
      vault_found=1
    fi
  fi

  if [[ "${vault_found}" -eq 1 ]]; then
    echo "VAULT_PRESENT_NEEDS_LOGIN"
    return 2
  fi

  echo "NEEDS_HUMAN_LOGIN"
  return 3
}

cmd_teardown() {
  if [[ $# -lt 1 ]]; then
    echo "usage: $0 teardown <run_dir>" >&2
    exit 1
  fi
  local run_dir="$1"
  local base_tmp="${TMPDIR:-/tmp}"
  base_tmp="${base_tmp%/}"

  # Strict safety boundary: only ever delete mg-e2e-* directly inside /tmp or $TMPDIR
  local resolved_dir=""
  resolved_dir="$(cd "${run_dir}" 2>/dev/null && pwd -P)" || {
    echo "already removed: ${run_dir}"
    return 0
  }
  local resolved_base=""
  resolved_base="$(cd "${base_tmp}" 2>/dev/null && pwd -P)"

  case "${resolved_dir}" in
    "${resolved_base}"/mg-e2e-*|/tmp/mg-e2e-*)
      ;;
    *)
      echo "error: refusing to delete path outside ${resolved_base}/mg-e2e-*: ${resolved_dir}" >&2
      exit 1
      ;;
  esac

  if [[ -f "${resolved_dir}/daemon.pid" ]]; then
    local pid
    pid="$(tr -d '[:space:]' < "${resolved_dir}/daemon.pid")"
    if [[ "${pid}" =~ ^[0-9]+$ ]] && kill -0 "${pid}" 2>/dev/null; then
      kill "${pid}" 2>/dev/null || true
      sleep 0.5
      if kill -0 "${pid}" 2>/dev/null; then
        kill -9 "${pid}" 2>/dev/null || true
      fi
    fi
  fi

  rm -rf -- "${resolved_dir}"
  echo "CLEANED: ${resolved_dir}"
}

main() {
  local sub="${1:-}"
  shift || true
  case "${sub}" in
    init)
      cmd_init "$@"
      ;;
    check-tauri-diff)
      cmd_check_tauri_diff "$@"
      ;;
    vault-check)
      cmd_vault_check "$@"
      ;;
    teardown)
      cmd_teardown "$@"
      ;;
    -h|--help|help|"")
      sed -n '2,12p' "${BASH_SOURCE[0]}"
      exit 0
      ;;
    *)
      echo "error: unknown subcommand '${sub}'" >&2
      exit 1
      ;;
  esac
}

main "$@"

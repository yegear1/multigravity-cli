#!/usr/bin/env bash
# ==============================================================================
# Multigravity E2E Evidence Secret Scanner & Redactor (Linux / Bash)
# ==============================================================================
# Parity counterpart: sanitize-check.ps1 (Windows / PowerShell)
#
# Usage:
#   sanitize-check.sh <evidence_dir> --in-place   Redact matching secrets in text files
#   sanitize-check.sh <evidence_dir> --check      Exit 1 if any secret pattern remains
#
# Never prints matched secret values to stdout or stderr.
# ==============================================================================

set -euo pipefail

if [[ $# -lt 2 ]]; then
  echo "usage: $0 <evidence_dir> <--in-place|--check>" >&2
  exit 1
fi

TARGET_DIR="$1"
MODE="$2"

if [[ ! -d "${TARGET_DIR}" ]]; then
  echo "error: directory not found: ${TARGET_DIR}" >&2
  exit 1
fi

if [[ "${MODE}" != "--in-place" && "${MODE}" != "--check" ]]; then
  echo "error: mode must be --in-place or --check" >&2
  exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
  echo "error: python3 is required for sanitize-check.sh" >&2
  exit 1
fi

python3 - "${TARGET_DIR}" "${MODE}" <<'PYEOF'
import os
import re
import sys

target_dir = sys.argv[1]
mode = sys.argv[2]

TEXT_EXTS = {
    ".log", ".txt", ".json", ".jsonl", ".ndjson",
    ".md", ".yaml", ".yml", ".env", ".csv", ".html", ".xml", ""
}

PATTERNS = [
    ("oauth_access_token", re.compile(r"ya29\.[A-Za-z0-9._\-]+")),
    ("oauth_refresh_token", re.compile(r"1//[A-Za-z0-9._\-]{16,}")),
    ("bearer_header", re.compile(r"(Bearer\s+)(?!\[redacted\])[A-Za-z0-9._\-]{12,}", re.IGNORECASE)),
    ("csrf_flag", re.compile(r"(--csrf_token[=\s]+)(?!\[redacted\])\S+", re.IGNORECASE)),
    ("host_bridge_flag", re.compile(r"(--host_bridge_token[=\s]+)(?!\[redacted\])\S+", re.IGNORECASE)),
    ("json_secret_field", re.compile(
        r'("(?:access_token|refresh_token|id_token|csrf_token|host_bridge_token|installation_id|password|client_secret)"\s*:\s*")'
        r'(?!\[redacted\])[^"]{4,}(")',
        re.IGNORECASE
    )),
    ("env_secret_assign", re.compile(
        r'((?:MULTIGRAVITY_API_TOKEN|E2E_PASSWORD|OAUTH_TOKEN)\s*=\s*)(?!\[redacted\])\S+',
        re.IGNORECASE
    )),
]

findings = []
modified_files = 0

for root, _dirs, files in os.walk(target_dir):
    for name in sorted(files):
        path = os.path.join(root, name)
        _, ext = os.path.splitext(name)
        if ext.lower() not in TEXT_EXTS:
            continue
        # Skip binary files defensively
        try:
            with open(path, "rb") as f:
                raw = f.read()
        except OSError:
            continue
        if b"\x00" in raw[:4096]:
            continue
        text = raw.decode("utf-8", errors="replace")

        if mode == "--in-place":
            updated = text
            for label, pat in PATTERNS:
                if label in ("bearer_header", "csrf_flag", "host_bridge_flag", "env_secret_assign"):
                    updated = pat.sub(r"\1[redacted]", updated)
                elif label == "json_secret_field":
                    updated = pat.sub(r"\1[redacted]\2", updated)
                else:
                    updated = pat.sub("[redacted]", updated)
            if updated != text:
                with open(path, "w", encoding="utf-8") as f:
                    f.write(updated)
                modified_files += 1
        else:
            for label, pat in PATTERNS:
                count = len(pat.findall(text))
                if count > 0:
                    rel = os.path.relpath(path, target_dir)
                    findings.append((rel, label, count))

if mode == "--in-place":
    print(f"SANITIZED_FILES={modified_files}")
    sys.exit(0)

if findings:
    for rel, label, count in findings:
        print(f"LEAK_DETECTED file={rel} rule={label} count={count}", file=sys.stderr)
    sys.exit(1)

print("SANITIZE_CHECK=CLEAN")
sys.exit(0)
PYEOF

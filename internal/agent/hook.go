package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const preInvocationHookScript = `#!/bin/sh
# Installed by multigravity-cli to report Antigravity session metadata.
# Never reads or writes authentication tokens.

if [ -z "${MG_SESSION_ID:-}" ] || [ -z "${MG_DAEMON_URL:-}" ]; then
  exit 0
fi

INPUT="$(cat 2>/dev/null || true)"
if [ -z "$INPUT" ]; then
  exit 0
fi

PAYLOAD=""
if command -v python3 >/dev/null 2>&1; then
  PAYLOAD="$(printf '%s' "$INPUT" | python3 -c '
import json, sys
try:
    data = json.load(sys.stdin)
except Exception:
    sys.exit(0)
cid = data.get("conversationId") or data.get("conversation_id") or ""
tp = data.get("transcriptPath") or data.get("transcript_path") or ""
if cid or tp:
    print(json.dumps({"conversation_id": cid, "transcript_path": tp}))
' 2>/dev/null || true)"
elif command -v jq >/dev/null 2>&1; then
  PAYLOAD="$(printf '%s' "$INPUT" | jq -c '
    {
      conversation_id: (.conversationId // .conversation_id // ""),
      transcript_path: (.transcriptPath // .transcript_path // "")
    } | select(.conversation_id != "" or .transcript_path != "")
  ' 2>/dev/null || true)"
else
  CID="$(printf '%s' "$INPUT" | sed -n 's/.*"\(conversationId\|conversation_id\)"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\2/p' | head -n 1)"
  TP="$(printf '%s' "$INPUT" | sed -n 's/.*"\(transcriptPath\|transcript_path\)"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\2/p' | head -n 1)"
  if [ -n "$CID" ] || [ -n "$TP" ]; then
    CID_ESC="$(printf '%s' "$CID" | sed 's/\\/\\\\/g; s/"/\\"/g')"
    TP_ESC="$(printf '%s' "$TP" | sed 's/\\/\\\\/g; s/"/\\"/g')"
    PAYLOAD="{\"conversation_id\":\"${CID_ESC}\",\"transcript_path\":\"${TP_ESC}\"}"
  fi
fi

if [ -z "$PAYLOAD" ]; then
  exit 0
fi

BASE_URL="${MG_DAEMON_URL%/}"
URL="${BASE_URL}/api/v1/agent/sessions/${MG_SESSION_ID}/report-session"

if [ -n "${MG_API_TOKEN:-}" ]; then
  curl -sS -m 2 -X POST "$URL" \
    -H "Content-Type: application/json" \
    -H "Authorization: Bearer ${MG_API_TOKEN}" \
    -d "$PAYLOAD" >/dev/null 2>&1 &
else
  curl -sS -m 2 -X POST "$URL" \
    -H "Content-Type: application/json" \
    -d "$PAYLOAD" >/dev/null 2>&1 &
fi

exit 0
`

// EnsureAgyPreInvocationHook installs the per-profile PreInvocation hook script
// and idempotently merges it into <profileDir>/.gemini/config/hooks.json without
// clobbering existing hooks. It never touches authentication token files.
func EnsureAgyPreInvocationHook(profileDir string) (string, error) {
	profileDir = strings.TrimSpace(profileDir)
	if profileDir == "" {
		return "", errors.New("profile directory is required")
	}

	hooksDir := filepath.Join(profileDir, ".multigravity", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create hooks dir: %w", err)
	}

	scriptPath := filepath.Join(hooksDir, "report-session.sh")
	if err := os.WriteFile(scriptPath, []byte(preInvocationHookScript), 0755); err != nil {
		return "", fmt.Errorf("failed to write hook script: %w", err)
	}
	// Enforce executable bit even if file already existed with narrower mode.
	if err := os.Chmod(scriptPath, 0755); err != nil {
		return "", fmt.Errorf("failed to chmod hook script: %w", err)
	}

	configDir := filepath.Join(profileDir, ".gemini", "config")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create gemini config dir: %w", err)
	}

	hooksJSONPath := filepath.Join(configDir, "hooks.json")
	root := make(map[string]any)

	if raw, err := os.ReadFile(hooksJSONPath); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed != "" {
			if err := json.Unmarshal(raw, &root); err != nil {
				return "", fmt.Errorf("failed to parse existing hooks.json: %w", err)
			}
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to read hooks.json: %w", err)
	}

	var preHooks []any
	if existing, ok := root["PreInvocation"]; ok && existing != nil {
		arr, ok := existing.([]any)
		if !ok {
			return "", errors.New("existing PreInvocation entry in hooks.json is not an array")
		}
		preHooks = arr
	}

	if !hookListContainsCommand(preHooks, scriptPath) {
		preHooks = append(preHooks, map[string]any{
			"type":    "command",
			"command": scriptPath,
			"timeout": 5,
		})
	}

	root["PreInvocation"] = preHooks

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal hooks.json: %w", err)
	}
	encoded = append(encoded, '\n')

	if err := os.WriteFile(hooksJSONPath, encoded, 0644); err != nil {
		return "", fmt.Errorf("failed to write hooks.json: %w", err)
	}

	return scriptPath, nil
}

func hookListContainsCommand(entries []any, command string) bool {
	for _, entry := range entries {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if cmd, ok := m["command"].(string); ok && cmd == command {
			return true
		}
		if nested, ok := m["hooks"].([]any); ok {
			if hookListContainsCommand(nested, command) {
				return true
			}
		}
	}
	return false
}

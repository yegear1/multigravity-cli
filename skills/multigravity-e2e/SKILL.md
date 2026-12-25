---
name: multigravity-e2e
description: Runs real end-to-end tests for multigravity-cli, REST daemon, OpenAI/Anthropic gateway, native MCP server, and Desktop UI (web + conditional Tauri) across Linux and Windows using isolated sandboxes and blind-vault QA accounts.
---

# Multigravity End-to-End QA (`multigravity-e2e`)

Canonical operational playbook for executing **real, literal** end-to-end validation of `yegear1/multigravity-cli` across Linux and Windows without mutating repository code, touching real user profiles, exposing credentials, or manipulating the host OS keyring.

## 1. Scope & Blast Radius

- **MUTABLE PATHS:**
  - Ephemeral Layer A sandbox directory (`${TMPDIR:-/tmp}/mg-e2e-<run-id>/` on Linux; `%TEMP%\mg-e2e-<run-id>\` on Windows), including `profiles/`, `sandbox-repo/`, and `evidence/`.
  - Dedicated QA profile home for Layer B ONLY when explicitly requested (`~/AntigravityProfiles-E2E` on Linux; `%USERPROFILE%\AntigravityProfiles-E2E` on Windows) — never delete or reset `e2e-a`/`e2e-b` credentials during routine runs.
- **IMMUTABLE PATHS:**
  - All repository source files, tests, docs, and git history (`**/*`).
  - Real user profile storage (`~/AntigravityProfiles`, `%USERPROFILE%\AntigravityProfiles`).
  - Host dotfiles (`.ssh`, `.aws`, `.gitconfig`, `.config/gh`) and host OS credential managers (`gemini:antigravity` keyring entry).
- **FORBIDDEN ACTIONS:**
  - MUST NOT edit, stage, or commit repository files while executing this skill.
  - MUST NOT run CRUD, `clean`, `delete`, `rename`, or `ai sync` against the default `MULTIGRAVITY_HOME`.
  - MUST NOT read, echo, log, paste, or commit credentials, passwords, cookies, OAuth tokens (`ya29.*`, `1//*`, `jetski-standalone-oauth-token`, `antigravity-oauth-token`), `--csrf_token`, `--host_bridge_token`, `installation_id`, or `MULTIGRAVITY_API_TOKEN`.
  - MUST NOT manipulate the global OS keyring (`gemini:antigravity`) or disable `GEMINI_FORCE_FILE_STORAGE=true`.
  - MUST NOT bypass CAPTCHAs, MFA, "verify you are human" gates, or anti-bot challenges; pause and ask the user to complete interactive OAuth login directly.
  - MUST NOT mark any scenario `PASS` without captured command/HTTP/screenshot evidence and a clean `sanitize-check` exit code `0`.

## 2. Execution Layers

| Layer | Mode | Default? | Requirements | What It Tests |
| :--- | :--- | :---: | :--- | :--- |
| **Layer A** | **Real Local** (zero quota, zero network) | **Yes** | `multigravity` binary, `git`, optional `pnpm` + `agent-browser` for Desktop web | CLI lifecycle, isolation sentinels, prefix collision guard, `doctor`/`catalog`/`logs`/`dev-logs`/`snapshot`, `serve` REST + SSE + auth, `mcp serve` (stdio + HTTP/SSE), Desktop web UI (`pnpm dev`) |
| **Layer B** | **Live Test Accounts** (opt-in) | **Opt-in** | Dedicated `MULTIGRAVITY_HOME` (`AntigravityProfiles-E2E`) with `e2e-a`, `e2e-b`, and `e2e-unauth` | `login status`, real `quota`/`history`/`alerts`, gateway `/v1/models`, `/v1/chat/completions`, `/v1/messages` (SSE), `401` on `e2e-unauth`, `headless`/`exec` fan-out, `dispatch` + ephemeral worktree cleanup |
| **Layer C** | **Native Tauri Desktop** (conditional) | **Only if `desktop/src-tauri/` changed or `--layer-c`** | `cargo`/`rustc`, `xvfb-run` (Linux) or desktop session (Windows), optional `tauri-driver` | Native Tauri window boot, managed Go sidecar spawn (`daemon.rs`), `pick_folder`, native popout, clean shutdown without orphan daemon |

**Layer C trigger rule:** Always run `check-tauri-diff` before deciding whether to run Layer C. If exit code is `10` (no changes under `desktop/src-tauri/`) and the user did not explicitly request Layer C, mark Layer C as `SKIPPED (no desktop/src-tauri changes)`.

## 3. Cross-Platform Parity (Linux & Windows)

Use the matching helper script for the active OS; behavior and exit codes are identical:

| Operation | Linux (Bash) | Windows (PowerShell) |
| :--- | :--- | :--- |
| Create ephemeral sandbox | `skills/multigravity-e2e/scripts/e2e-sandbox.sh init` | `pwsh -File skills/multigravity-e2e/scripts/e2e-sandbox.ps1 init` |
| Check Layer C trigger | `skills/multigravity-e2e/scripts/e2e-sandbox.sh check-tauri-diff [base_ref]` | `pwsh -File skills/multigravity-e2e/scripts/e2e-sandbox.ps1 check-tauri-diff [base_ref]` |
| Blind vault/auth check | `skills/multigravity-e2e/scripts/e2e-sandbox.sh vault-check <qa_home> <profile>` | `pwsh -File skills/multigravity-e2e/scripts/e2e-sandbox.ps1 vault-check <qa_home> <profile>` |
| Save dev-logs cursor | `skills/multigravity-e2e/scripts/e2e-sandbox.sh capture-cursor <run_dir>` | `pwsh -File skills/multigravity-e2e/scripts/e2e-sandbox.ps1 capture-cursor <run_dir>` |
| Capture dev-logs delta | `skills/multigravity-e2e/scripts/e2e-sandbox.sh capture-devlogs <run_dir> [level]` | `pwsh -File skills/multigravity-e2e/scripts/e2e-sandbox.ps1 capture-devlogs <run_dir> [level]` |
| Teardown sandbox | `skills/multigravity-e2e/scripts/e2e-sandbox.sh teardown <run_dir>` | `pwsh -File skills/multigravity-e2e/scripts/e2e-sandbox.ps1 teardown <run_dir>` |
| Redact evidence logs | `skills/multigravity-e2e/scripts/sanitize-check.sh <dir> --in-place` | `pwsh -File skills/multigravity-e2e/scripts/sanitize-check.ps1 <dir> -InPlace` |
| Assert clean evidence | `skills/multigravity-e2e/scripts/sanitize-check.sh <dir> --check` | `pwsh -File skills/multigravity-e2e/scripts/sanitize-check.ps1 <dir> -Check` |

> **Windows binary:** use `bin\multigravity.exe` (or `multigravity.exe` in `PATH`). **Linux binary:** use `./bin/multigravity` (or `multigravity` in `PATH`).

## 4. Progressive Disclosure References

- [`references/scenarios-matrix.md`](./references/scenarios-matrix.md): Exact verified CLI commands, REST endpoints, MCP checks, Gateway probes, Desktop UI assertions, and Layer B/C gates.
- [`references/test-env-setup.md`](./references/test-env-setup.md): QA profile home layout (`e2e-a`, `e2e-b`, `e2e-unauth`), blind vault contract, OAuth/CAPTCHA escalation rules, and tool prerequisites for Linux and Windows.
- [`references/report-template.md`](./references/report-template.md): Final PASS/FAIL/BLOCKED/SKIPPED report format and severity classification.

## 5. Operational Procedure

### Step 1: Pre-Flight & Mode Selection
1. Resolve active OS (`linux` / `windows`), binary path, and available tools (`git`, `python3`/`jq`, `pnpm`, `agent-browser`, `agy`, `xvfb-run`, `cargo`).
2. Emit a short numbered test plan listing active layers (`A`, optional `B`, conditional `C`) and target QA home before running commands.
3. Run `check-tauri-diff` to decide Layer C automatically:
   - Exit `0`: schedule Layer C (or report `BLOCKED` if `cargo`/display driver is absent).
   - Exit `10`: mark Layer C `SKIPPED (no desktop/src-tauri changes)`.

### Step 2: Provision Isolated Layer A Sandbox
1. Run `e2e-sandbox init` to create `<run_dir>` with `profiles/`, `sandbox-repo/`, `evidence/`, an ephemeral free port, and a `0600`/ACL-restricted random API token file (`token.txt`).
2. Export `MULTIGRAVITY_HOME=<run_dir>/profiles`, `MULTIGRAVITY_API_URL=http://127.0.0.1:<port>`, and load `MULTIGRAVITY_API_TOKEN` inside the shell **without printing it**.
3. Ensure cleanup (`teardown <run_dir>`) is registered via shell `trap` / PowerShell `try ... finally` so daemons and temp dirs are always cleaned up.

### Step 3: Execute Layer A (Real Local)
Follow [`references/scenarios-matrix.md`](./references/scenarios-matrix.md) sections A1–A6:
1. **A1 Profiles & Isolation:** lifecycle CRUD, sentinels (`.isolated_*`), prefix-collision check (`e2e-a` vs `e2e-a2`), `export`/`import`, `clean`, `delete`.
2. **A2 Diagnostics & Redaction:** `doctor --json`, `catalog --json`, `logs` redaction check, `snapshot create/list/rollback/delete`.
3. **A3 Daemon REST, SSE & Dev Logs Ring Buffer:** start `multigravity serve --port <port> --auth-token "$MULTIGRAVITY_API_TOKEN"` (record PID in `<run_dir>/daemon.pid`), run `capture-cursor <run_dir>` to snapshot the starting `latest_id`, verify `401` without token, `/api/v1/health`, `/api/v1/profiles`, `X-Trace-ID` correlation, `since_id` delta queries, `format=markdown` (`Accept: text/markdown`, `Cache-Control: no-store`), `413` oversized payload cap (`> 64KB`), and `multigravity dev-logs` parity.
4. **A4 Native MCP Server:** stdio handshake (`2024-11-05`, stdout strictly single-line JSON-RPC) + `POST /mcp` tool call + `isError: true` handling + `dev_logs` tool proxy against the running Layer A daemon (`url` override when invoked via standalone stdio MCP).
5. **A5 Worktree & Sandbox Git:** inspect `workspace` and `worktree` behavior against `<run_dir>/sandbox-repo` without mutating the repository under test.
6. **A6 Desktop Web UI (`pnpm dev`):** launch `desktop/` dev server pointing `VITE_MULTIGRAVITY_API_URL` and `VITE_MULTIGRAVITY_API_TOKEN` at the Layer A daemon; drive with `agent-browser --session mg-e2e-<run-id>` (never share a `preview_*` tab across parallel workers); verify 0 console errors, key views, dialogs, reload persistence, client error bridge forwarding into `GET /api/v1/dev/logs?source=web`, and screenshots saved under `<run_dir>/evidence/`.

### Step 4: Execute Layer B (Live Test Accounts — Opt-In Only)
Run ONLY when the user requests live/account testing:
1. Target `QA_HOME` (`~/AntigravityProfiles-E2E` on Linux; `%USERPROFILE%\AntigravityProfiles-E2E` on Windows). Never use default `~/AntigravityProfiles`.
2. Verify all three profiles exist (`e2e-a`, `e2e-b`, `e2e-unauth`).
3. Run `vault-check <QA_HOME> <profile>` for `e2e-a` and `e2e-b`:
   - `AUTHENTICATED`: proceed.
   - `VAULT_PRESENT_NEEDS_LOGIN`: run the user's configured blind vault login helper ONLY if non-interactive and no CAPTCHA/MFA is presented; otherwise escalate.
   - `NEEDS_HUMAN_LOGIN`: mark Layer B auth as `BLOCKED` and ask the user to sign in interactively (`MULTIGRAVITY_HOME="<QA_HOME>" multigravity login <profile>`). Never ask for passwords in chat.
4. Keep `e2e-unauth` intentionally logged out.
5. Execute scenarios B1–B4 from [`references/scenarios-matrix.md`](./references/scenarios-matrix.md) with minimal token budgets (`max_tokens >= 60` on gateway probes).

### Step 5: Execute Layer C (Conditional Native Tauri)
Run ONLY when `check-tauri-diff` exited `0` or `--layer-c` was requested:
- Verify `cargo`/`rustc` and display driver (`xvfb-run` on Linux, native desktop on Windows). If missing, mark Layer C `BLOCKED` with exact missing prerequisite.
- Execute scenarios C1–C3 from [`references/scenarios-matrix.md`](./references/scenarios-matrix.md) and confirm no orphan `multigravity` sidecar remains after close.

### Step 6: Dev-Logs Delta Gate, Sanitize Evidence, Teardown & Report
1. While the daemon is still running, run `capture-devlogs <run_dir> warn dev-logs-summary.md` to save the run delta (`--since-id <cursor> --level warn --include-crash --format markdown`) and report `ERRORS=<n>`. Fail the gate if any unexpected `error`-level entry exists outside intentional negative probes (e.g., A3.2 `401`, A3.4 `404`/`413`, A6 synthetic bridge test).
2. Run `sanitize-check --in-place` followed by `sanitize-check --check` on `<run_dir>/evidence/`. Halt report generation if `--check` exits non-zero.
3. Run `e2e-sandbox teardown <run_dir>` (keep screenshots/sanitized report only if copied to the artifact dir or user requested retention).
4. Emit the report using [`references/report-template.md`](./references/report-template.md), ending strictly with one of:
   - `E2E passed`
   - `E2E failed`
   - `E2E blocked`

## 6. Fail-Stop & Escalation Protocol

- If boot, daemon startup, `agent-browser`, or `sanitize-check` fails **2 consecutive times** with the same root cause, STOP immediately, tear down running daemons, emit the partial matrix + exact error (redacted), and end with `E2E blocked` (for missing prerequisites/auth) or `E2E failed` (for confirmed app defects).
- Never silently downgrade a failing gate to `PASS` or `SKIPPED`.

## 7. Contrast Pairs

```text
// BAD: Mutates real profiles, prints token, ignores platform parity and Tauri gate
MULTIGRAVITY_API_TOKEN=secret123 multigravity delete test-profile --force
echo "Loaded password $PASS from vault"

// GOOD: Isolated temp sandbox, blind token file, conditional Layer C, sanitized report
run_dir="$(skills/multigravity-e2e/scripts/e2e-sandbox.sh init)"
trap 'skills/multigravity-e2e/scripts/e2e-sandbox.sh teardown "$run_dir"' EXIT
skills/multigravity-e2e/scripts/e2e-sandbox.sh check-tauri-diff origin/main || true
skills/multigravity-e2e/scripts/e2e-sandbox.sh vault-check "$HOME/AntigravityProfiles-E2E" e2e-a
skills/multigravity-e2e/scripts/sanitize-check.sh "$run_dir/evidence" --in-place
skills/multigravity-e2e/scripts/sanitize-check.sh "$run_dir/evidence" --check
```

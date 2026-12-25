# Scenarios Matrix (`multigravity-e2e`)

All commands, flags, and REST endpoints below are verified against `yegear1/multigravity-cli`. Set `MG` to `./bin/multigravity` (Linux) or `.\bin\multigravity.exe` (Windows), and ensure `MULTIGRAVITY_HOME` points to `<run_dir>/profiles` (Layer A) or `~/AntigravityProfiles-E2E` / `%USERPROFILE%\AntigravityProfiles-E2E` (Layer B).

---

## Layer A — Real Local (Zero Quota, Zero Network)

### A1. Profile Lifecycle, Isolation Sentinels & Prefix Guard

| ID | Check | Command / Action | Expected Result |
| :--- | :--- | :--- | :--- |
| A1.1 | Create isolated profile | `$MG new e2e-a --isolated-mcp --isolated-skills --isolated-config --isolated-gh --isolated-dotfiles --color "#0ea5e9"` | Exit `0`; `.isolated_*` sentinel files exist inside `$MULTIGRAVITY_HOME/e2e-a/` |
| A1.2 | Create prefix-collision sibling | `$MG new e2e-a2 --auth-only` | Exit `0`; sibling directory exists separately |
| A1.3 | Machine-readable list & status | `$MG list --json` and `$MG status --json` | Valid JSON on stdout (no ANSI/banner); contains `e2e-a` and `e2e-a2` |
| A1.4 | Sharing status | `$MG mcp status e2e-a --json`, `$MG skills status e2e-a`, `$MG config status e2e-a`, `$MG gh status e2e-a` | Reports isolated state matching sentinels |
| A1.5 | Color, clone, rename, stats | `$MG color e2e-a`, `$MG clone e2e-a e2e-clone`, `$MG rename e2e-clone e2e-renamed`, `$MG stats --json` | Exit `0`; `e2e-renamed` present and `e2e-clone` absent |
| A1.6 | Export / import round-trip | `$MG export e2e-renamed <run_dir>/e2e-renamed.tar.gz` -> `$MG import <run_dir>/e2e-renamed.tar.gz e2e-imported` | Archive created and imported cleanly; no token files included |
| A1.7 | Clean & delete | `$MG clean e2e-imported` -> `$MG delete e2e-imported --force` -> `$MG delete e2e-renamed --force` | Exit `0`; deleted profiles no longer appear in `$MG list --json` |
| A1.8 | Name validation guard | `$MG new "bad name!"` | Non-zero exit; rejects names failing `^[a-zA-Z0-9][a-zA-Z0-9-]*$` |

### A2. Diagnostics, Logs Redaction, Catalog & Snapshots

| ID | Check | Command / Action | Expected Result |
| :--- | :--- | :--- | :--- |
| A2.1 | Doctor JSON | `$MG doctor --json` | Valid JSON on stdout |
| A2.2 | Catalog redaction | `$MG catalog --json` | Valid JSON; no raw secret env values, headers, or URL query creds exposed |
| A2.3 | IDE log redaction | Seed synthetic canonical `main.log` (`<run_dir>/profiles/e2e-a/.config/Antigravity/logs/main.log` on Linux; `<run_dir>\profiles\e2e-a\AppData\Roaming\Antigravity\logs\main.log` on Windows) with dummy `--csrf_token=DUMMY123 --host_bridge_token=DUMMY456`; run `$MG logs e2e-a --json` | Output contains `[redacted]` and does **not** contain `DUMMY123` or `DUMMY456` |
| A2.4 | Snapshot lifecycle | `$MG snapshot create e2e-a` -> `$MG snapshot list e2e-a --json` -> `$MG snapshot rollback e2e-a <id>` -> `$MG snapshot delete e2e-a <id>` | Exit `0`; snapshot excludes auth tokens |
| A2.5 | Unauthenticated quota state | `$MG quota e2e-a --json` | Never reports `remaining_fraction: 1` without live LS telemetry (`quota_known: false`, `0`) |

### A3. Daemon REST, Auth, SSE & Dev Logs

Start daemon against Layer A sandbox:
```text
$MG serve --host 127.0.0.1 --port <PORT> --auth-token "$MULTIGRAVITY_API_TOKEN"
```
(Wait until `GET /health` returns HTTP `200`, max 10s.)

| ID | Check | Request / Command | Expected Result |
| :--- | :--- | :--- | :--- |
| A3.1 | Health probe | `GET /health` and `GET /api/v1/health` | HTTP `200`, valid JSON envelope |
| A3.2 | Auth enforcement | `GET /api/v1/profiles` **without** `Authorization` header | HTTP `401` |
| A3.3 | Authenticated REST pair | `GET /api/v1/profiles` and `GET /api/profiles` with `Authorization: Bearer <token>` | HTTP `200`, `"success": true`, lists `e2e-a` and `e2e-a2` |
| A3.4 | Ring-buffer capture, `trace_id` & `since_id` delta | Record `cursor=latest_id` from `GET /api/v1/dev/logs`. Send `GET /api/v1/profiles/nonexistent-e2e` with `X-Trace-ID: e2e-trace-1` (expects `404`) and `POST /api/v1/dev/logs` (synthetic client payload with `source: "web"`). Query `GET /api/v1/dev/logs?since_id=<cursor>&trace_id=e2e-trace-1` | Returns HTTP `200`, `Cache-Control: no-store`, captures only new matching entries, and redacts bearer/secret tokens |
| A3.5 | Markdown negotiation & CLI `dev-logs` parity | Query `GET /api/v1/dev/logs?format=markdown` (and `Accept: text/markdown`) + run `$MG dev-logs --url "$MULTIGRAVITY_API_URL" --token "$MULTIGRAVITY_API_TOKEN" --since-id <cursor> --include-crash --json` and `--format markdown` | `text/markdown; charset=utf-8` on HTTP Markdown mode; valid JSON and Markdown table on CLI |
| A3.6 | Payload cap guard | Send `POST /api/v1/dev/logs` with body `> 64KB` (do not spam >60 req/min unless explicitly testing `429` limiter) | HTTP `413` (`log payload too large`) |
| A3.7 | Alerts & workspaces | `GET /api/v1/alerts`, `GET /api/v1/workspaces`, `GET /api/v1/catalog` | HTTP `200`, valid JSON |

### A4. Native MCP Server (stdio + HTTP)

| ID | Check | Command / Request | Expected Result |
| :--- | :--- | :--- | :--- |
| A4.1 | Stdio handshake | Pipe MCP `initialize` (`protocolVersion: "2024-11-05"`) + `tools/list` JSON-RPC lines to `$MG mcp serve` | `stdout` contains strictly valid single-line JSON-RPC responses (zero banners/logs on `stdout`; diagnostics on `stderr` only) |
| A4.2 | HTTP JSON-RPC | `POST /mcp` on the running Layer A daemon (`Authorization: Bearer <token>`) with `initialize` and `tools/list` | HTTP `200`, valid JSON-RPC result listing registered tools |
| A4.3 | Error containment | Call an MCP tool with an invalid profile name | Returns `isError: true` in `CallToolResult` without crashing server |
| A4.4 | MCP `dev_logs` proxy | Invoke `dev_logs` tool via standalone stdio MCP with `{"url": "<MULTIGRAVITY_API_URL>", "since_id": <cursor>}` (and via `POST /mcp`) | Returns sanitized ring-buffer entries matching A3.4 |

### A5. Worktree & Sandbox Git Boundaries

| ID | Check | Command / Action | Expected Result |
| :--- | :--- | :--- | :--- |
| A5.1 | Workspace detection | Run `$MG workspace list` and `$MG workspace current` inside `<run_dir>/sandbox-repo` | Exit `0`; repo under test (`yegear1/multigravity-cli`) untouched |
| A5.2 | Dispatch list / dashboard | `$MG dispatch list --json` and `$MG dispatch dashboard --json` | Valid JSON on stdout |

### A6. Desktop Web UI (`desktop/` via `pnpm dev` + `agent-browser`)

Start Vite dev server pointing at the Layer A daemon:
- Linux: `VITE_MULTIGRAVITY_API_URL="$MULTIGRAVITY_API_URL" VITE_MULTIGRAVITY_API_TOKEN="$MULTIGRAVITY_API_TOKEN" pnpm --dir desktop dev --host 127.0.0.1 --port 5173`
- Windows (PowerShell): set `$env:VITE_MULTIGRAVITY_API_URL` and `$env:VITE_MULTIGRAVITY_API_TOKEN`, run `pnpm --dir desktop dev --host 127.0.0.1 --port 5173`.

Drive with isolated session `agent-browser --session mg-e2e-<run-id>`:

| ID | Check | Action | Expected Result |
| :--- | :--- | :--- | :--- |
| A6.1 | Boot & zero runtime errors | Open `http://127.0.0.1:5173`, wait for network settle, check `console` and `errors` | 0 uncaught errors; `DashboardView` renders profiles `e2e-a`, `e2e-a2` |
| A6.2 | Responsive screenshots | Capture Desktop (`1280x800`) and narrow min-width (`960x620`, matching `tauri.conf.json`) | Saved to `<run_dir>/evidence/desktop-1280.png` and `desktop-960.png`; no clipped controls or horizontal overflow |
| A6.3 | Profile dialog flow | Open `NewProfileDialog`, create `e2e-ui-temp`, verify row appears, reload page | `e2e-ui-temp` persists after reload; clean up via API/CLI |
| A6.4 | DevLogsPanel, bridge & Inspector | Open `DevLogsPanel` and `RightInspector`, verify entries from A3.4 appear; verify client error bridge (`POST /api/v1/dev/logs`) delivers `source=web` entries with zero raw bearer token visible in UI or DOM | Entries render cleanly; zero leaked tokens in DOM/UI |
| A6.5 | Failover & GoTo dialogs | Open/dismiss `GoToPicker` and `FailoverDialog` | Keyboard/escape closes cleanly, zero console errors |

---

## Layer B — Live Test Accounts (Opt-In Only)

Requires dedicated `QA_HOME` (`~/AntigravityProfiles-E2E` on Linux; `%USERPROFILE%\AntigravityProfiles-E2E` on Windows) containing:
- `e2e-a` (authenticated via file vault)
- `e2e-b` (authenticated via file vault)
- `e2e-unauth` (intentionally logged out)

| ID | Check | Command / Request | Expected Result |
| :--- | :--- | :--- | :--- |
| B1.1 | Auth status parity | `$MG login status e2e-a --json`, `e2e-b --json`, `e2e-unauth --json` | `e2e-a` and `e2e-b`: `authenticated: true`; `e2e-unauth`: `authenticated: false` |
| B1.2 | Live quota & history | `$MG quota --json`, `$MG quota history --json`, `$MG alerts --json` | Valid JSON; no CSRF token serialized anywhere |
| B2.1 | Gateway models | `GET /v1/models` with Bearer token against daemon running on `QA_HOME` | HTTP `200`, lists supported model IDs |
| B2.2 | Gateway 401 invariant | Route request targeting `e2e-unauth` (or pool with only unauthenticated profile) | Returns HTTP **`401`** (`profile_unauthenticated` / `authentication_error` on `/v1/messages`), **NOT `429`** |
| B2.3 | Live completion probe (OpenAI) | `POST /v1/chat/completions` with minimal prompt (`"reply ok"`, `max_tokens: 64`) | HTTP `200`, non-empty completion; inbound `Authorization` header never leaked upstream |
| B2.4 | Live completion probe (Anthropic) | `POST /v1/messages` with minimal prompt (`"reply ok"`, `max_tokens: 64`) | HTTP `200`, valid Anthropic message/SSE stream |
| B3.1 | Headless isolation & `exec` | `$MG exec e2e-a "echo ok" --json` (and fan-out if both profiles have quota > 0.05) | Runs with per-profile `HOME` isolation and `GEMINI_FORCE_FILE_STORAGE=true`; host keyring untouched |
| B4.1 | Dispatch ephemeral worktree | `$MG dispatch run` on `<run_dir>/sandbox-repo` with tiny read/edit task -> inspect `diff` -> `prune` | Ephemeral worktree and branch (`multigravity-plan-*`/`multigravity-task-*`) removed on cleanup |

> **Safety Gate:** Skip B2.3/B2.4/B3.1/B4.1 for any profile whose `remaining_fraction <= 0.05` (or mark `BLOCKED — quota floor`).

---

## Layer C — Native Tauri Desktop (Conditional)

Run **only** when `check-tauri-diff` exits `0` (`desktop/src-tauri/` changed) or `--layer-c` is explicitly requested.

| ID | Check | Command / Action | Expected Result |
| :--- | :--- | :--- | :--- |
| C1 | Build/boot native app | Linux: `xvfb-run -a pnpm --dir desktop tauri dev` (or compiled binary). Windows: launch `tauri dev` / built `.exe` | Window opens without panic; Tauri log shows managed Go sidecar started |
| C2 | Managed sidecar, UI & crash-tail | Verify `get_daemon_config` connects UI to managed sidecar (not stale `:8989`), `DevLogsPanel` loads, and `GET /api/v1/dev/logs?include_crash=1` responds cleanly | HTTP `200` on sidecar `/health` and `/api/v1/dev/logs`, 0 uncaught IPC errors |
| C3 | Clean shutdown | Close main window and inspect OS process list | Zero orphan `multigravity serve` sidecar processes left behind |

# E2E Execution Report (`multigravity-e2e`)

- **Date / Run ID:** `<YYYY-MM-DD HH:MM>` / `<run-id>`
- **OS / Binary:** `<linux|windows>` / `<path-to-multigravity>`
- **Git Ref / Layer C Trigger:** `<commit-sha>` / `check-tauri-diff` -> `<RUN|SKIPPED (no desktop/src-tauri changes)>`
- **QA Home (Layer B):** `<skipped | ~/AntigravityProfiles-E2E | %USERPROFILE%\AntigravityProfiles-E2E>`
- **Dev-Logs Ring Buffer Gate:** `dev-logs --since-id <cursor> --level warn --include-crash` -> `<CLEAN | UNEXPECTED ERRORS>` (`<run_dir>/evidence/dev-logs-summary.md`)
- **Sanitize Gate:** `sanitize-check --check` -> `<PASS (exit 0) | FAIL>`
- **Sandbox Cleanup:** `<CLEANED | RETAINED BY REQUEST>`

## Results Matrix

| Layer | ID | Scenario | Status | Evidence |
| :--- | :--- | :--- | :---: | :--- |
| A | A1 | Profile lifecycle, sentinels & prefix guard | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| A | A2 | Doctor, catalog redaction, IDE logs redaction, snapshots | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| A | A3 | Daemon REST, auth 401, dev-logs & CLI parity | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| A | A4 | Native MCP server (stdio + HTTP + `isError`) | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| A | A5 | Workspace & dispatch read-only sanity | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| A | A6 | Desktop Web UI (`pnpm dev` + `agent-browser`) | `PASS / FAIL / BLOCKED / SKIPPED` | `<screenshot paths>` |
| B | B1 | Live auth status (`e2e-a`, `e2e-b`, `e2e-unauth`), quota & alerts | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| B | B2 | Gateway `/v1/models`, 401 invariant, OpenAI & Anthropic probes | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| B | B3 | Isolated `headless` / `exec` fan-out | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| B | B4 | Dispatch ephemeral worktree & branch cleanup | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |
| C | C1–C3 | Native Tauri boot, managed sidecar & clean shutdown | `PASS / FAIL / BLOCKED / SKIPPED` | `<evidence path>` |

## Defects

| Severity | ID | Expected | Actual | Evidence (Sanitized) |
| :---: | :--- | :--- | :--- | :--- |
| `P0/P1/P2` | `<scenario id>` | `<expected>` | `<actual>` | `<sanitized path/excerpt>` |

*(If none: `None`.)*

## Verdict

`E2E passed` <!-- Replace with strictly one of: E2E passed | E2E failed | E2E blocked -->

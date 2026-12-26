# TASK.md — Tasks and Roadmap for Legacy Codebase

> Defines WHAT needs to be done. Detailed history lives in `git log` and `ARCHIVE.md`.
> Specifications for future backlog tasks live in `docs/adr/decisions.md`.

---

## Active Task

### [03.5] Swarm Efficiency Primitives & Deterministic Guardrails (`[Spec 06.2]`)
- Status: RUNNING
- Priority: P1
- Description: Port high-ROI efficiency primitives inspired by `ye-sandbox/dev-harness` into `multigravity-cli` (Wave A parallel disjoint packages, then Wave B swarm/guard/MCP wiring).

- [x] **[03.5.1]** `[APPROVED]` `[PARALLEL: WA]` Implement `ScopeGuardrail` (`porcelain -z -uall`, rename/copy pairs, fast-link skip, `.multigravity/swarms/` protection, revert) (`7407784`)
  - `Type:` `code`
  - `Read:` `internal/dispatch/workspace.go, internal/worktree/types.go`
  - `Paths:` `internal/dispatch/guardrail.go, internal/dispatch/guardrail_test.go`
  - `Verify:` `go test -v ./internal/dispatch -run 'Test.*Guardrail|Test.*Porcelain'`
- [x] **[03.5.2]** `[APPROVED]` `[PARALLEL: WA]` Implement `StripANSI`, `TruncateHeadTail`, `ParseCLIUsage` (+ `cached_tokens`), and `ParseSessionID` (`33b6497`)
  - `Type:` `code`
  - `Read:` `internal/dispatch/types.go`
  - `Paths:` `internal/dispatch/output_trim.go, internal/dispatch/output_trim_test.go`
  - `Verify:` `go test -v ./internal/dispatch -run 'Test.*ANSI|Test.*Truncate|Test.*CLIUsage|Test.*SessionID'`
- [x] **[03.5.3]** `[APPROVED]` `[PARALLEL: WA]` Implement swarm hard budget types, usage aggregation, and breach checker (`4922486`)
  - `Type:` `code`
  - `Read:` `internal/swarm/types.go`
  - `Paths:` `internal/swarm/budget.go, internal/swarm/budget_test.go`
  - `Verify:` `go test -v ./internal/swarm -run 'Test.*Budget'`
- [x] **[03.5.4]** `[APPROVED]` `[PARALLEL: WA]` Implement compact `Handoff` / `Verdict` / `Report` parser for swarm turns (`8316122`)
  - `Type:` `code`
  - `Read:` `internal/swarm/types.go`
  - `Paths:` `internal/swarm/handoff.go, internal/swarm/handoff_test.go`
  - `Verify:` `go test -v ./internal/swarm -run 'Test.*Handoff|Test.*Verdict|Test.*Report'`
- [ ] **[03.5.5]** `[APPROVED]` `[PARALLEL: WB]` Wire Wave A primitives into `internal/swarm/`, `internal/agent/guard.go`, and `internal/mcp/tools_swarm.go` (Wave B)
  - `[03.5.5a]` `internal/agent/guard.go` + `internal/agent/agent_test.go` (`RoleVerifier`/`RoleMonitor` read-only + `.multigravity/swarms/` mutation block)
  - `[03.5.5b]` `internal/mcp/tools_swarm.go` + `internal/mcp/tools_swarm_test.go` (live `Scheduler` bridge + `monitor` spoof guard)
  - `[03.5.5c]` `internal/swarm/{types,store,prompt,scheduler}.go` + tests (wire `ScopeGuardrail`, `StripANSI`/`TruncateHeadTail`, `ParseCLIUsage`/`ParseSessionID`, `Budget`, `Handoff`, author diff injection for `verifier`, skip-verifier option, spoof guard)

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
| [03.4] | Desktop Swarm View (Overview, Board, Members, Failover History, Apply) — Phase 4 | pending | 2026-12-26 |
| [03.3] | Swarm REST/SSE Routes, MCP Tools & CLI Subcommands — Phase 3 | 1c6bd82 | 2026-12-25 |
| [03.2] | Swarm Scheduler, Account-Free Failover, Prompt Synthesizer & Stall Detector — Phase 2 | 15f500d | 2026-12-25 |
| [03.1] | Account-Agnostic Swarm Core Package (`internal/swarm`) — Phase 1 | c5ddae6 | 2026-12-25 |
| [02.3] | Per-Profile Toolbelt Toggles, JSONC Catalog Parser, Sharing Fixes & Desktop Panel | uncommitted | 2026-12-25 |
| [02.2] | Add Cross-Platform `multigravity-e2e` Skill with Blind Vault & Dev-Logs Ring-Buffer Integration | — | 2026-12-25 |
| [02.1] | Add Sanitized Error Ring-Buffer, HTTP/MCP Dev Logs, Desktop Error Bridge & Capped Daemon Log | ba6b76d | 2026-12-24 |
| [01.2] | Remove macOS-Specific Build, CI, Docs & Runtime Support | d606ad0 | 2026-12-24 |
| [90.3] | Modularize Dispatch Workspace & Filesystem Isolation | a8e8dd2 | 2026-11-04 |
| [90.2] | Generic HTTP Request Binding & Error Helpers | c3d7a8d | 2026-11-04 |
| [90.1] | Typed MCP Tool Registration & Generic Args Decoder | 23aeed6 | 2026-11-04 |
| [01.1] | Milestone Planning & Architectural Triage | — | 2026-11-02 |

---

## Backlog (Upcoming, in priority order)

> Tag pre-approved tasks having strictly disjoint file scopes with `[PARALLEL: Wx]` and `Paths: ...` for concurrent `task-queue` execution.

- [ ] *(Queue empty — awaiting next planning cycle)*

---

## Release / Cycle Wrap-up (Not the next task)

Release/tag only with explicit human request. When triggered, the ID is `[99.1]`. Do not number feature, hygiene, or CI tasks as `99.x`. Do not calculate next task ID from this section.

- [ ] **[99.1]** Prepare Release (Git Tag) and Sanitize Context — Human permission required

---

## Future Backlog / Ideas (Unprioritized)

- [ ] *(Queue empty — awaiting next ideation)*

---

## How to Keep this File Lean

1. Detail only in the active task. When complete $\rightarrow$ log one line and promote the next task.
2. Backlog is a list of titles. Detailed design specifications live in `docs/adr/decisions.md`. Next ID = last ID in log (or active task).

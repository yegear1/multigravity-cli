# TASK.md — Tasks and Roadmap for Legacy Codebase

> Defines WHAT needs to be done. Detailed history lives in `git log` and `ARCHIVE.md`.
> Specifications for future backlog tasks live in `docs/adr/decisions.md`.

---

## Active Task

### [03.2] Swarm Scheduler, Account-Free Dispatch Failover & Built-in Stall Detector — Phase 2
- Status: RUNNING
- Priority: P1
- Spec: `docs/adr/decisions.md` (`[Spec 06.1]`)
- Scope: `internal/swarm/` only (`router.go`, `prompt.go`, `scheduler.go` + unit tests).
- [ ] Implement `internal/swarm/router.go` (account-free profile election & cooldown hooks for `auto`, `pool_round_robin`, `gateway`, `pinned`)
- [ ] Implement `internal/swarm/prompt.go` (bounded <= 15 KB account-free continuation prompt synthesizer)
- [ ] Implement `internal/swarm/scheduler.go` (wakeup queue, `TurnRunner` abstraction, `rate_limited` rotation, `verify_failed` escalation, events callback, built-in stall monitor)
- [ ] Add hermetic unit tests and verify `go test -race -v ./internal/swarm/... && go vet ./internal/swarm/... && git diff --check`

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
| [03.1] | Account-Agnostic Swarm Core Package (`internal/swarm`) — Phase 1 | pending | 2026-12-25 |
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

- [ ] **[03.3]** Swarm REST/SSE Routes, MCP Tools & CLI Subcommands — Phase 3 (`internal/server/routes_swarm.go`, `internal/mcp/tools_swarm.go`, `internal/cmd/swarm.go`)
- [ ] **[03.4]** Desktop Swarm View (Overview, Board, Members, Failover History, Apply) — Phase 4 (`desktop/`)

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

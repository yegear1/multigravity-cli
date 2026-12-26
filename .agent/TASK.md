# TASK.md — Tasks and Roadmap for Legacy Codebase

> Defines WHAT needs to be done. Detailed history lives in `git log` and `ARCHIVE.md`.
> Specifications for future backlog tasks live in `docs/adr/decisions.md`.

---

## Active Task

### [03.8] Live Multi-Account Swarm E2E Validation
- Status: READY FOR PLANNING
- Priority: P2
- Description: All 3 waves of `[Spec 06.2]` plus the REST endpoint (`GET /api/v1/swarms/{id}/metrics`) and Desktop Swarm Overview metrics panel are implemented, integrated, and verified. Next: live multi-account Swarm E2E validation.

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
| [03.7] | REST `GET /api/v1/swarms/{id}/metrics` & Desktop Swarm Efficiency Metrics UI | `0251dce`, `c8be91b`, `8917d86` | 2026-12-25 |
| [03.6] | Wave C — `spend_strong` 5h Promotion, Knowledge Cards & Swarm Metrics (`[Spec 06.2]`) | `23dd3e3`, `72c6d06` | 2026-12-25 |
| [03.5] | Swarm Efficiency Primitives & Deterministic Guardrails (`[Spec 06.2]` Wave A + Wave B) | `2cfa44b`, `f696aca` | 2026-12-25 |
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

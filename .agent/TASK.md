# TASK.md — Tasks and Roadmap for Legacy Codebase

> Defines WHAT needs to be done. Detailed history lives in `git log` and `ARCHIVE.md`.
> Specifications for future backlog tasks live in `docs/adr/decisions.md`.

---

## Active Task

### [03.6] Wave C — Quota Optimization, Knowledge Injection & Efficiency Metrics (`[Spec 06.2]`)
- Status: RUNNING
- Priority: P2
- Description: Implement `spend_strong` 5h-window promotion, high-confidence `.agent/knowledge/*.md` card injection, and swarm efficiency metrics (`first_pass_rate`, `self_heal_rate`, `cache_hit_rate`, `value_retention_rate`).

- [ ] **[03.6.1]** `[APPROVED]` `[PARALLEL: WC]` Implement `ShouldPromoteSpendStrong` for 5h quota windows near reset
  - `Type:` `code`
  - `Read:` `internal/quota/types.go, internal/quota/routing.go, internal/quota/tiers.go`
  - `Paths:` `internal/quota/spend_strong.go, internal/quota/spend_strong_test.go`
  - `Verify:` `go test -v ./internal/quota -run 'Test.*SpendStrong'`
- [ ] **[03.6.2]** `[APPROVED]` `[PARALLEL: WC]` Implement stdlib `.agent/knowledge/*.md` high-confidence card selector and renderer
  - `Type:` `code`
  - `Read:` `.agent/knowledge/000-schema.md, internal/swarm/prompt.go`
  - `Paths:` `internal/swarm/knowledge.go, internal/swarm/knowledge_test.go`
  - `Verify:` `go test -v ./internal/swarm -run 'Test.*Knowledge'`
- [ ] **[03.6.3]** `[APPROVED]` `[PARALLEL: WC]` Implement `ComputeSwarmMetrics` (`first_pass_rate`, `self_heal_rate`, `cache_hit_rate`, `value_retention_rate`)
  - `Type:` `code`
  - `Read:` `internal/swarm/types.go`
  - `Paths:` `internal/swarm/metrics.go, internal/swarm/metrics_test.go`
  - `Verify:` `go test -v ./internal/swarm -run 'Test.*Metrics'`
- [ ] **[03.6.4]** `[APPROVED]` Wire Wave C primitives into `AccountRouter`, `SynthesizeTurnPrompt`, and `routes_swarm` metrics endpoint
  - `Type:` `code`
  - `Read:` `internal/swarm/router.go, internal/swarm/prompt.go, internal/server/routes_swarm.go`
  - `Paths:` `internal/swarm/router.go, internal/swarm/router_test.go, internal/swarm/prompt.go, internal/swarm/prompt_test.go`
  - `Verify:` `go test ./internal/swarm ./internal/quota`

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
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

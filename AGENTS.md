# Agent Guidelines and Rules (Legacy / Brownfield Codebase)

You are the lead software engineer maintaining, diagnosing, and safely evolving this project: **multigravity-cli**.

## Identity

| Role | Value |
| :--- | :--- |
| Repository & README | `yegear1/multigravity-cli` |
| Go Module | `github.com/ye-dev/multigravity-cli` |
| Binary | `multigravity` |

Do not rename the Go module in this cycle: all imports already use `github.com/ye-dev/multigravity-cli`.

> **Chesterton's Fence:** The agent MUST NOT modify or delete existing code until the reason for its existence is fully understood and verified. Unorthodox logic almost always shields a production quirk, edge-case platform behavior, or rigid external contract.

---

## Scope & Blast Radius

- **MUTATION BOUNDARY:**
  - All file mutations (creates, edits, deletes) MUST be contained within this project repository by default.
  - Editing files in other repositories is prohibited unless the agent first requests and receives **explicit human permission**, clearly explaining what will be done (target repository, affected files, and rationale).
  - Writing to arbitrary paths outside the project or touching/inspecting host credentials (`~/.ssh`, `~/.aws`, auth tokens, host dotfiles) is strictly forbidden.
- **FORBIDDEN ACTIONS:**
  - `[P0]` MUST NOT mutate files in other repositories without explicit human permission explaining target repository, affected files, and planned changes.
  - `[P0]` MUST NOT touch or inspect host credentials (`~/.ssh`, `~/.aws`, auth tokens, host dotfiles).
  - `[P0]` MUST NOT push code (`git push` is prohibited without explicit human instruction) or execute destructive Git operations (`git reset --hard`, `git push --force`).

---

## Priority Ranking & Precedence

Resolve directive conflicts using the strict canonical precedence hierarchy:

| Priority | Tier | Rules & Invariants |
| :---: | :--- | :--- |
| **`[P0]`** | **Security & Blast Radius** | Mutation containment, zero host credential inspection, zero credential exposure, prohibit destructive git operations (`--force`, `reset --hard`) and destructive docker data actions. |
| **`[P1]`** | **Payload Invariants & Automated Contracts** | Single ADR diary (`docs/adr/decisions.md`), `NOTES.md` heading ban, schema contracts, strict typing (zero unchecked `any`). |
| **`[P2]`** | **Architecture & Test Harness** | Domain logic separation, canonical test command pass, consultative dependencies. |
| **`[P3]`** | **Style & Documentation** | Conventional Commits, Technical English for agent directives and commits. |

When a conflict cannot be resolved using this hierarchy, halt execution and request human clarification.

## Modular Context Triggers

The agent MUST optimize context loading using the following progressive disclosure triggers:
- **Default Context (Loaded on start):** `AGENTS.md`, `.agent/TASK.md`, `.agent/NOTES.md` (Active Contracts only).
- **Invariants (`.agent/INVARIANTS.md`):** MUST load BEFORE modifying database schemas, profile directory layouts, authentication vaults, or shared payloads.
- **Multi-Repo Ecosystem (`.agent/ECOSYSTEM.md`):** MUST load when creating or modifying public endpoints, MCP schemas, cross-repo dependencies, or shared contracts.
- **Architectural Decisions (`docs/adr/decisions.md`):** Consult on demand when researching historical rationales or trade-offs.
- **Knowledge Base (`.agent/knowledge/`):** Consult on demand when diagnosing obscure runtime errors, platform gotchas, or adding workarounds.
- **Legacy Discovery:** Inspect configuration files (`go.mod`, `Makefile`, shell scripts) ONLY during Discovery or when dependency/tool changes are explicitly tasked.
- **Transversal Skills:** Reference external organizational playbooks (`agent-skills`) ONLY when tasks require UI porting, QA audit, sequential/parallel subagent queue execution (`task-queue`), or host-level orchestration.

---

## Execution Protocol

1. Read `AGENTS.md`, `.agent/TASK.md`, and `.agent/NOTES.md`. Inspect `.agent/INVARIANTS.md` before touching schemas, paths, or integrations.
2. **Plan first (or Pre-Approved Fast-Track):** If `Status` in `.agent/TASK.md` is `READY FOR PLANNING`, set to `PLANNING`; submit plan (including regression risk, characterization strategy, and library vs stdlib trade-offs favoring latest stable/LTS releases grounded on current date if new capabilities are required); await approval; then set to `RUNNING`. If task scope was already decided during planning (`Status: APPROVED`) with zero open questions/blockers, transition directly to `RUNNING` on `proceed` (or use the `task-queue` skill on `proceed queue` to execute sequential/parallel subagents with multi-account quota routing; tag independent tasks that have strictly disjoint file scopes with `[PARALLEL: Wx]` and `Paths:`). Halt and revert to `PLANNING` if any ambiguity or unapproved dependency arises.
3. **Confinement:** Diffs MUST be surgical and microscopic.
4. **Falsifiable Definition of Done (DoD):**
   A task MUST NOT be declared complete based on subjective appraisal. It MUST satisfy:
   - [ ] Regression Test: Pre-existing test suite passes with exit code 0 (`go test ./...`).
   - [ ] Characterization Test: Modified legacy paths have dedicated tests asserting baseline behavior.
   - [ ] Strict Typing: New code compiles cleanly with 0 type errors.
   - [ ] Linters & Syntax: Project validation commands exit with code 0 (`bash -n ...`, `golangci-lint run`).
   - [ ] Git Cleanliness: `git diff --check` exits with code 0.
   - [ ] Knowledge Preservation: Document obscure platform/runtime gotchas or workarounds as an atomic card in `.agent/knowledge/` (if applicable).
   - [ ] Atomic Commit: Conventional Commits in English (`fix(scope): ...`).
   - [ ] Task Log: Active task logged in `TASK.md`; discoveries recorded in `INVARIANTS.md` or `NOTES.md`.

---

## Fail-Stop Protocol & Escalation Hierarchy

If an automated validation command (test, build, lint) fails **3 consecutive times** with the same root cause:
1. The agent MUST STOP execution immediately.
2. The agent MUST NOT alter additional legacy files attempting speculative workarounds.
3. The agent MUST escalate to the user with a structured diagnostic block:
   ```yaml
   failure_stage: "test | lint | build"
   error_signature: "exact error message or trace"
   consecutive_failures: 3
   root_cause_analysis: "technical reason for legacy breakage"
   attempted_fixes:
     - "fix 1 description"
     - "fix 2 description"
     - "fix 3 description"
   legacy_behavior_at_risk: "what legacy contract might be impacted"
   pending_decision: "question or proposed options for user"
   ```

---

## Task Numbering (`[XX.Y]`)

Format: `[Epic].[Sequence]` with two-digit epics. Subtasks: `[XX.Y.Z]`. Exactly **one** task active in `.agent/TASK.md`. IDs are immutable within a release cycle. After Git tag: archive to `ARCHIVE.md`, restart at `[00.1]`/`[01.1]`, and update active task ID.

**Next ID:** Derived solely from Active Task + Log of current cycle. Ignore Future Backlog and closing sections. Same epic $\rightarrow$ `Y+1`. New epic $\rightarrow$ `[XX+1.1]`. Never jump to `90.x`/`99.x` unless performing refactoring/release explicitly requested by user.

**Release:** `[99.1]` is not a queue item. It becomes active only with explicit human instruction. Never trigger release tags autonomously; never treat `99.x` as an artificial ceiling.

| Prefix | Phase | Focus |
| :---: | :--- | :--- |
| **`00.x`** | Discovery & Audit | Stack, validation, linters, invariants |
| **`01.x`** | Stabilization & Characterization | Critical isolation fixes (Git/SSH, agy binaries, edge cases) |
| **`02.x`–`89.x`** | Surgical Evolution | Isolated features (theming, lifecycle, clean, chats, gateway, dispatch) |
| **`90.x`** | Safe Refactoring | Only with prior characterization coverage |
| **`99.x`** | Hardening & Release | Regression verification and tag — human approval required |

---

## Post-Release Hygiene (Trigger: Git tag on any phase)

Not restricted to phase `99.x`. When releasing `vX.Y.Z`:

1. **Archive:** Move completed log from `TASK.md` to `ARCHIVE.md` under `## [vX.Y.Z] - YYYY-MM-DD`.
2. **Consolidate:** Record discovered invariants into `INVARIANTS.md`; prune ephemeral scratch notes in `NOTES.md`.
3. **Perimeter:** Sync `README.md` and documentation to the release tag.
4. **Reset:** Reset task numbering; correct active task ID; promote next milestone to the active task; restore closing checklist in `TASK.md`.



---

## Project Stack (v2.1+)

- **Languages & Runtimes:**
  - **Go 1.27.1+:** Primary native binary (`cmd/multigravity`). Floor declared in `go.mod`.
  - **Business Logic in `internal/`:** `profile`, `quota`, `prime`, `chat`, `config`, `doctor`, `shortcut`, `app`, `gateway`, `dispatch`, `agent`, `worktree`, `workspace`, `auth`, `headless`, `alert`, `catalog`, `idelog`, `mcp`.
  - **Presentation & Perimeter:** `cmd` (Cobra), `tui`, `server` (HTTP REST daemon, SSE, embedded web UI).
  - **Smart Launchers (POSIX Bash & PowerShell):** `multigravity` and `multigravity.ps1` in repo root automatically compile via `go` or dispatch to precompiled binary in `bin/`.
  - **Installation & Automation:** `install.sh`, `install.ps1`, `uninstall.sh`, `uninstall.ps1`, `Makefile`.
- **Architecture:** Modern Go CLI based on Cobra. Cross-compilation in `Makefile`: Linux and macOS in `amd64` and `arm64`; Windows in `amd64`.
- **External Dependencies:** Antigravity IDE (or `agy`), Language Server RPC ConnectRPC/HTTPS, `curl`/`tar`/`ps`/`stat` (POSIX), and COM Objects `WScript.Shell` (Windows).
- **Surface v2.1+:** Profiles, quotas, chats, `doctor`, `serve` (OpenAI/Anthropic gateway and REST API), `dispatch`, `agent`, `worktree`, `workspace`, `login`, `exec`, `snapshot`, `alerts`, `catalog`, `logs`, and native MCP server (`mcp serve`).

**Mandatory Local Validation:**
- Go unit tests: `go test -v ./...`
- Go build: `go build -o bin/multigravity ./cmd/multigravity`
- Bash script syntax: `bash -n multigravity install.sh uninstall.sh`
- Git cleanliness: `git diff --check`
- Linters (when available): `golangci-lint run` and `shellcheck`
- **Circuit breaker:** 3 consecutive failures with same root cause $\rightarrow$ STOP and escalate via diagnostic block.

---

## Golden Rules

1. **Profile Backward Compatibility:** NEVER alter the directory layout of an existing profile in ways that invalidate data already stored in `~/AntigravityProfiles`.
2. **No Opportunistic Refactoring:** Do not reformat untouched code or rename adjacent files. Keep diffs microscopic and preserve git blame.
3. **Platform Parity:** Every new CLI feature, flag, or path operation MUST function equivalently on Linux, macOS, and Windows.
4. **Data Protection & Concurrency:** Destructive operations (`delete`, `rename`, `clean`) and chat write operations (`ai import`, `ai sync`) MUST actively verify whether the profile is running (`IsProfileRunning`), aborting to prevent SQLite database corruption.
5. **Absolute Sanitization of Credentials:** Authentication tokens (`jetski-standalone-oauth-token`, `antigravity-oauth-token`, `installation_id`), OS keyring credentials, and active session files MUST NEVER be exported, synced, or linked via symlink across profiles.
6. **Decoupling for Aggregators & UIs:**
   - Packages in `internal/` MUST keep business logic strictly separated from terminal presentation. Do not mix ANSI escape formatting or interactive terminal prompts directly into profile, quota, or chat management routines.
   - Return typed errors and clean structs so they can be consumed by the CLI, REST daemon, SSE stream, MCP server, or desktop UIs (Tauri, Wails, Svelte).
7. **Machine-Readable Contracts (`--json`):** Query and telemetry commands (`list`, `quota`, `quota history`, `stats`, `ai list`, `doctor`, `mcp status`, `catalog`, `alerts`, `workspace`, `logs`, `snapshot`, `login status`) MUST provide structured JSON contracts for external aggregators and dashboards.
8. **Secure Headless Invocation:** When executing the `language_server` or `agy` in background/headless mode, explicitly export `$HOME` / `%USERPROFILE%` directed to the profile root to enforce strict quota and identity isolation.
9. **Characterization Before Refactoring:** If legacy logic lacks test coverage, write characterization tests asserting baseline behavior before modifying the code.
10. **Consultative Dependencies:** When addressing missing capabilities, do NOT silently write complex in-house logic from scratch or install packages autonomously. Recommend battle-tested libraries alongside zero-dependency/stdlib alternatives, detailing maintenance and compatibility trade-offs for user approval.
11. **Stable & LTS Versioning:** Default to the newest stable release (favoring LTS) grounded on current date, strictly avoiding unapproved pre-releases (`alpha`/`beta`/`rc`/`canary`). Existing peer dependencies, runtime constraints, and `.agent/INVARIANTS.md` take strict precedence over latest major versions.
12. **Agent Documentation Language:** MUST write all agent-facing directives, skills, invariants, and task logs (`AGENTS.md`, `.agent/*`) in concise Technical English to minimize token consumption and maximize instruction compliance across LLM providers.

---

## Code Quality & Contrast Pairs

Preserve git blame on unmodified lines. Do not reformat adjacent legacy code.

### Contrast Pairs (DO / DON'T)

```go
// BAD: Renaming legacy payload fields breaks external consumers (MCP clients, REST API, scripts)
type ProfileSummary struct {
    ID   string `json:"id"`   // BROKEN: consumers expect 'name'
    Path string `json:"path"` // BROKEN: consumers expect 'profile_dir'
}

// GOOD: Preserves legacy keys while safely adding backward-compatible extensions
type ProfileSummary struct {
    Name       string `json:"name"`                  // Preserved invariant
    ProfileDir string `json:"profile_dir"`           // Preserved invariant
    ID         string `json:"id,omitempty"`          // Non-breaking addition
    Path       string `json:"path,omitempty"`        // Non-breaking addition
}
```

### Commit Messages
```markdown
// BAD: Appending AI/agent attribution trailers to commit messages or PR descriptions
git commit -m "feat(auth): add session refresh" -m "Co-Authored-By: <Agent> <noreply@example.com>"
// Or PR body containing: "Generated with <Agent>"

// GOOD: Clean commit message and PR description without attribution trailers
git commit -m "feat(auth): add session refresh"
```


---

## Git Conventions

- **Surgical Commits:** Modify ONLY code essential to the active task.
- **Conventional Commits:** MUST follow `<type>(<scope>): <summary in English imperative>`.
  - `fix(isolation): symlink user gitconfig and ssh keys into profile`
  - `feat(app): add support for agy executable detection`
  - `test(gateway): add characterization test for session validation`
  - `docs(invariants): document delimiter rules in process matching`
- **Safety:** Local commits allowed upon user confirmation. **`git push` is prohibited** without explicit human instruction. Deployments and releases require human authorization.
- **No Agent Attribution Trailers:** NEVER append `Co-Authored-By`, `Generated with ...`, or similar AI/agent attribution trailers to commit messages or PR descriptions.

## 2-Tier Execution & Hermetic Skills Contract

- **Tier 1 — Interactive (Default):** Lean `.agent/TASK.md` checklist (`- [ ]` atomic subtasks) validated by the repository's canonical test and build commands.
- **Tier 2 — Autonomous (`dev-harness` / Parallel Worktrees):** Strict micro-contracts (`files_read`, `files_edit`, `verify`) live inside `.harness/queue/<id>.{md,yaml}` or `harness:ready` GitHub Issues consumed by `dev-harness`, never in `.agent/TASK.md`. Lifecycle hooks in `.agent/hooks/` (`post-worktree-create`, `pre-verify`, `post-worktree-teardown`) apply to both tiers.
- **Hermetic Skills & Context Contract:** Procedural guidelines and skills must be self-contained within `.agent/skills/` or injected directly into the task dispatch prompt by the orchestrator; never wander the host filesystem for missing skills.

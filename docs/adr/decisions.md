---
author_type: human
author: Architecture Team
reviewed_by: Human Lead
date: 2026-10-14
status: accepted
type: architectural-decision-log
---

# Architectural Decisions Log

> 🏛️ **Progressive Disclosure:** Historical and cumulative decisions live here so AI agents do not load them into working context on every interaction.
> Active runtime contracts stay in [`.agent/NOTES.md`](../../.agent/NOTES.md). Formal individual specs live in [`.agent/adr/`](../../.agent/adr/).

---

## How to Record Architectural Decisions

1. When a substantive design decision or trade-off is approved, append it here chronologically.
2. In `.agent/NOTES.md`, maintain only **Active Contracts** and link to this file for background rationale.
3. Keep specifications for future complex backlog items documented here to prevent bloating `.agent/TASK.md`.

---

## Cumulative Decisions

### 2026-12-25 [Account-Agnostic Multi-Profile Swarm Orchestrator (`internal/swarm`)]

- **Context:** Antigravity's native `/swarm` command provides parallel multi-agent collaboration over a shared message board, but has two structural constraints for multi-account workflows: (1) it is gated behind `disable-model-invocation: true` in the official App/CLI and is not exposed in ACP clients such as T3 Code, and (2) all workers spawn under the coordinator's single `$HOME`/profile, allowing model switching (`swarm{action:"model"}`) but never account/profile failover. Meanwhile, `multigravity-cli` already implements strict `$HOME` + `GEMINI_FORCE_FILE_STORAGE=true` isolation, model-bucket quota routing (`SelectEligibleProfilesForModel`), cross-profile cooldown persistence (`~/.multigravity/cooldown-pool.json`), worktree-isolated dispatch (`dispatch plan` / `dispatch wave`), retry classification (`rate_limited` vs `verify_failed`), and an OpenAI/Anthropic gateway (`multigravity serve`).
- **Decision:** Design an account-agnostic swarm layer (`internal/swarm`, **Spec 06.1** below) that decouples **logical member identity and shared memory** from **ephemeral account/profile assignment**:
  - Store all swarm state (`board.jsonl`, `members.json`, `plan.json`) under `<repo>/.multigravity/swarms/<swarm-id>/`, never inside any profile's `$HOME/.gemini/`.
  - Treat `board.jsonl` and the member's git worktree state as the sole continuation memory across turns so any worker can seamlessly rotate to another healthy profile on HTTP 429/`RESOURCE_EXHAUSTED` without copying OAuth tokens (`antigravity-oauth-token`, `jetski-standalone-oauth-token`), `installation_id`, or `conversations/*.db` across profiles.
  - Support two account-agnostic execution paths: (a) transparent mid-turn failover through `multigravity serve` (`/v1/chat/completions`, `/v1/messages`) for gateway-backed runners (`claude`, `opencode`, `aider`, `codex`), and (b) turn-boundary profile rotation via `quota.SelectEligibleProfilesForModel` + `dispatch` for native headless `agy`.
  - Expose dual-prefixed REST/SSE endpoints (`/api/v1/swarms*`, `/api/swarms*`, `GET /events`) for `desktop/` (Tauri + SvelteKit) and MCP `2024-11-05` tools (`swarm_*`) so any MCP-capable client (T3 Code, Cursor, Claude Code) can coordinate a multi-account swarm without relying on the native `/swarm` slash command.
  - Document the end-to-end orchestration process in [`docs/swarm-orchestration.md`](../swarm-orchestration.md).
- **Status:** Proposed (specification complete; implementation pending approval).

### 2026-11-01 [Subagent Wave Orchestration Hardening: Timeout Process Termination, Worktree .venv/PYTHONPATH Seeding, and Diagnostic Tails]

- **Context:** Real-world multi-account parallel wave execution (`multigravity dispatch plan` via `task-queue`) exposed five operational bottlenecks: (1) `agy -p` with `gemini-3.8-flash-medium` and unrestricted thinking generated ~20,000 thinking tokens in a single turn and ran redundant baseline tests before creating files, exceeding 3m timeouts; (2) when `ExecutePlan` hit `context.DeadlineExceeded`, `WaitForTask` detached without terminating the running child session, and subsequent cross-process `multigravity dispatch cancel` calls failed to kill `task.PID` when `m.agentMgr` had no in-memory session, leaving orphaned `agy` processes that later mutated the base working tree; (3) ephemeral git worktrees (`.multigravity/worktrees/<id>`) lacked access to the base repository's `.venv` and `node_modules`, and Python editable installs (`.pth`) inside `<repo>/.venv` shadowed `<worktree>/src` unless `PYTHONPATH` prioritized the worktree; (4) `SubtaskResult` omitted `VerificationOutput`, `VerificationExitCode`, and `LogTail`, forcing orchestrator agents to burn tokens inspecting raw logs; and (5) `multigravity route` model IDs needed alignment with current `agy models` CLI identifiers (`gemini-3.8-flash-low`, `gemini-3.8-flash-medium`, `gemini-3.8-flash-high`, `claude-sonnet-4-6`).
- **Decision:**
  - `internal/profile/env.go` & `internal/agent/env.go`: Introduce `PopulateWorktreeProjectEnv(envMap map[string]string, baseRepoPath, worktreePath string)` to automatically inject `UV_PROJECT_ENVIRONMENT`, `VIRTUAL_ENV`, `<baseRepo>/.venv/bin` into `PATH`, and `<worktree>/src:<worktree>` into `PYTHONPATH` (plus `NODE_PATH` and `<baseRepo>/node_modules/.bin` for Node projects) whenever an agent session runs inside an ephemeral worktree.
  - `internal/dispatch/plan.go` & `internal/dispatch/manager.go`: Ensure `ExecutePlan` forcibly cancels any still-running subtask (`m.CancelTask(repoRoot, taskID, true)`) when `planCtx` expires, add OS PID termination fallback in `CancelTask` for cross-process CLI invocations, and populate `VerificationExitCode`, bounded `VerificationOutput`, and bounded `LogTail` on `SubtaskResult`.
  - `internal/quota/routing.go`: Align `ModelForWeight` and route recommendations with live `agy` CLI model identifiers and expose a recommended `Effort` level (`low`, `medium`, `high`).
  - See [`.agent/knowledge/k-002-dispatch-plan-worktree-orphan-and-venv-isolation.md`](../../.agent/knowledge/k-002-dispatch-plan-worktree-orphan-and-venv-isolation.md).

### 2026-10-23 [Linux D-Bus Keyring Bypass in Antigravity `language_server`]

- **Context:** Antigravity's Go `language_server` (`codeassistclient.NewCompositeTokenStorage`) does not read `GEMINI_FORCE_FILE_STORAGE`. On Linux desktops with `gnome-keyring-daemon` (`org.freedesktop.secrets`), it stores OAuth tokens in the session-wide keyring under a single global service key (`"antigravity"`), causing any newly launched IDE profile to load the last account that signed in across the OS session.
- **Decision:**
  - Refresh `<profileDir>/.gemini/cache/antigravity-keyring-unavailable` during `EnsureProfileLayout` and headless startup (`keyringRecentlyUnavailable` check).
  - Export `GEMINI_FORCE_FILE_STORAGE=true` unconditionally for all isolated profile environments, and on Linux export `WSL_INTEROP=/dev/null` (when unset) so `wslDetector.Detect()` inside `language_server`'s `shouldBypassKeyring()` permanently forces file-based token storage (`<profileDir>/.gemini/jetski-standalone-oauth-token`) without disrupting D-Bus desktop portals (`xdg-open`, native file pickers).

### 2026-10-14 [Codex CLI Runner Integration]

- **Context:** Need to support OpenAI Codex CLI (`codex`) as a first-class runner alongside `agy` for headless autonomous tasks and interactive agent sessions.
- **Decision:**
  - `internal/agent`: `DetectAgentType` identifies `codex` binaries; `BuildAgentEnv` isolates `CODEX_HOME` in `<profileDir>/.codex` and injects `OPENAI_BASE_URL` pointing to the local multigravity gateway.
  - `internal/dispatch`: `ResolveAgentCommandWithCwd` synthesizes `codex exec -C <cwd> --sandbox workspace-write "<prompt>"` for autonomous tasks. Respects explicit user flags without duplication.
  - Worktree integration: ephemeral git worktree path is injected into `-C <worktreePath>` ensuring confinement.

### 2026-10-14 [ConnectRPC AI Archival & Project UUID Mapping]

- **Context:** Conversations unarchived or synchronized across profiles (`ai sync`) were not appearing in the Antigravity IDE UI because the Language Server maintains an in-memory cache and binary protobuf summaries (`agyhub_summaries_proto.pb`).
- **Decision:**
  - Archiving/unarchiving while the profile is running must invoke `POST /exa.language_server_pb.LanguageServerService/UpdateConversationAnnotations` over ConnectRPC using the local CSRF token.
  - Project ID in Antigravity conversation blobs is a 36-byte UUID v4 string. Direct byte-level replacement preserves protobuf wire integrity while matching the destination profile's workspace mapping.

### 2026-10-04 [Single Registration for Dual HTTP Route Prefixes]

- **Context:** Server routes were duplicated across `/api/v1/...` and `/api/...` (100+ manual registrations).
- **Decision:** Introduced `registerPair` helper in `internal/server/routes.go` to register both `/api/v1` and legacy `/api` aliases simultaneously. Canonical SSE events remain on `GET /events` and gateway completions on `/v1/chat/completions` and `/v1/messages`.

### 2026-09-27 [Native Stdio & HTTP MCP Server]

- **Context:** External agent tools (Claude Desktop, Cursor, Aider, Antigravity) needed native MCP protocol support for worktrees, tasks, quotas, and profile diagnostics.
- **Decision:** Built `internal/mcp` implementing JSON-RPC 2.0 with MCP specification `2024-11-05`. Stdio transport reserves `stdout` exclusively for single-line JSON-RPC messages and routes logs to `stderr`. HTTP transport supports both stateless `POST /mcp` and stateful SSE streams.

### 2026-09-26 [Headless Daemon & Vault Isolation]

- **Context:** Headless execution and multi-profile priming required running language servers and CLI prompts without graphical Electron windows and without altering OS keyrings.
- **Decision:** Built `internal/headless` manager. Direct OAuth2 PKCE login saves tokens in `<profileDir>/.gemini/antigravity-cli/antigravity-oauth-token` (0600 mode) and sets `GEMINI_FORCE_FILE_STORAGE=true`. The OS keychain/credential manager is never modified, enabling concurrent multi-profile execution.

---

## Architectural Roadmaps & Backlog Task Specifications

### [Spec 03.2] Dispatch Apply (`multigravity dispatch apply <task-id>`)
- **Objective:** Provide parity with `codex apply`, cleanly merging audited worktree diffs into the target base branch.
- **Mechanics:**
  1. Validate that the task status is `completed` and the diff is clean.
  2. Execute controlled patch application (`git apply` or cherry-pick) on the base repository working tree.
  3. Prune ephemeral worktree upon success (`multigravity worktree prune`).

### [Spec 03.3] Agent Process Sandboxing (`agent-guard wrap --repo`)
- **Objective:** Enforce filesystem and execution boundaries for runners lacking native sandbox flags.
- **Mechanics:**
  - Wrap agent execution with `agent-guard wrap --role developer --repo <path> -- <cmd>` when `--sandbox` or `--repo` is specified.
  - Intercept subshell commands attempting destructive mutations outside the repo tree.

### [Spec 03.4] Quota-Aware Route Recommendation (`multigravity route`)
- **Objective:** Provide deterministic profile and model recommendations based on measured quotas and reset windows.
- **Mechanics:**
  - CLI command `multigravity route [--weight light|medium|heavy] [--json]`.
  - Evaluates remaining fractions and reset times across active profiles.

### [Spec 03.5] Dispatch Post-Verification Hook (`--verify <cmd>`)
- **Objective:** Run validation commands (e.g. tests or linters) inside the worktree before marking a task ready.
- **Mechanics:**
  - Flag `--verify <cmd>` in `dispatch run`. If verification exits non-zero, mark task as `audit_failed` and capture output.

### [Spec 03.6] Governance Context Injection
- **Objective:** Automatically inject governance awareness (`AGENTS.md`, `.agent/TASK.md`) into agent prompts when dispatched into target repositories.

### [Spec 03.7] Task Retry with Verification Feedback Loop (`--retry <n>`)
- **Objective:** Automatically retry tasks when post-session verification commands fail, feeding verification failure output into subsequent prompt sessions without polluting branch history.
- **Mechanics:**
  - Flag `--retry <n>` in `dispatch run` and `Retry` in `DispatchOptions` / `Task`.
  - Reuses the existing ephemeral git worktree and branch in place across retry attempts.
  - Generates feedback prompts via `SynthesizeRetryPrompt` embedding the verification command, exit code, failure output, and original task instructions.
  - Updates `Task.RetryCount`, logs retry markers (`=== Retrying Task (attempt X/Y) ===`), and exposes live streaming across retry sessions.

### [Spec 05.2] Ephemeral Worktree Host Project Environment Seeding (`.venv`, `PYTHONPATH`, `NODE_PATH`)
- **Objective:** Eliminate manual `UV_PROJECT_ENVIRONMENT` and `PYTHONPATH` boilerplate in orchestrator `Verify:` commands when running Python (`uv`/`pytest`/`ruff`/`mypy`) or Node (`npm`/`vitest`) validation inside `.multigravity/worktrees/<id>`.
- **Mechanics:**
  1. Add `PopulateWorktreeProjectEnv(envMap map[string]string, baseRepoPath, worktreePath string)` in `internal/profile/env.go`.
  2. When `<baseRepoPath>/.venv` exists, set `UV_PROJECT_ENVIRONMENT` and `VIRTUAL_ENV` (if unset), prepend `<baseRepoPath>/.venv/bin` (or `Scripts` on Windows) to `PATH`, and prepend `<worktreePath>/src` (if present) and `<worktreePath>` to `PYTHONPATH` so worktree modules always precede editable `.pth` links in `<baseRepoPath>/.venv`.
  3. When `<baseRepoPath>/node_modules` exists, set `NODE_PATH=<baseRepoPath>/node_modules` (if unset) and prepend `<baseRepoPath>/node_modules/.bin` to `PATH`.
  4. Invoke `PopulateWorktreeProjectEnv` from `BuildAgentEnv` (`internal/agent/env.go`) when `opts.WorktreeID != ""` and `opts.Cwd` / `opts.RepoPath` resolve a worktree inside `<baseRepoPath>/.multigravity/worktrees/`.

### [Spec 05.3] Plan Timeout Process-Tree Termination, Cross-Process PID Cancellation & Diagnostic Tail (`SubtaskResult`)
- **Objective:** Prevent orphaned `agy` / `language_server` processes from surviving `multigravity dispatch plan --timeout` and surface compact failure diagnostics directly in `SubtaskResult` JSON.
- **Mechanics:**
  1. In `ExecutePlan` (`internal/dispatch/plan.go`), if `planCtx.Err() != nil` or `completedTask.Status == StatusRunning` after `WaitForTask`, call `m.CancelTask(repoRoot, taskID, true)` and still capture any partial worktree diff before returning.
  2. In `CancelTask` (`internal/dispatch/manager.go`), if `m.agentMgr.KillSession(task.SessionID)` or `StopSession` returns an error (e.g., cross-process CLI invocation where `m.agentMgr` has no in-memory session) and `task.PID > 0`, kill the OS process (`os.FindProcess(task.PID)`).
  3. In `defaultExecuteVerifyCommand` (`internal/dispatch/manager.go`), when `dir` is inside `<repoRoot>/.multigravity/worktrees/<id>`, inject `PopulateWorktreeProjectEnv` into `cmd.Env` so post-session `--verify` commands also resolve `.venv` and `PYTHONPATH` automatically.
  4. Extend `SubtaskResult` (`internal/dispatch/plan.go`) backward-compatibly with `VerificationExitCode int json:"verification_exit_code,omitempty"`, `VerificationOutput string json:"verification_output,omitempty"` (last 1000 bytes), and `LogTail string json:"log_tail,omitempty"` (last 1000 bytes on failure/timeout).

### [Spec 05.4] Route Model Identifier Alignment & Reasoning Effort Recommendation (`multigravity route`)
- **Objective:** Align `multigravity route` model recommendations with active `agy models` CLI identifiers and recommend `--effort` flags to prevent 20k-token thinking loops on micro-contract tasks.
- **Mechanics:**
  1. Update `ModelForWeight` in `internal/quota/routing.go`: `light` -> `gemini-3.8-flash-low`, `medium` -> `gemini-3.8-flash-medium`, `heavy` -> `gemini-3.8-flash-high`.
  2. Add `EffortForWeight(w RouteWeight) string` (`light` -> `low`, `medium` -> `medium`, `heavy` -> `high`) and include `RecommendedEffort string json:"recommended_effort,omitempty"` in `RouteRecommendation`.

### [Spec 05.5] Synchronize `multigravity-orchestrator` Skill with Micro-Contract & Zero-Diff-Bloat Wave Patterns
- **Objective:** Update `skills/multigravity-orchestrator/SKILL.md` to document `Read:/Paths:/Verify:` micro-contracts, `--effort low` / `gemini-3.8-flash-low` defaults for scoped subtasks, and bounded `verification_output`/`log_tail` inspection.

### [Spec 05.6] Immutable SHA `BaseCommit` Resolution & Path-Scoped `GitDiff` (`internal/worktree`)
- **Objective:** Prevent reverse-patch corruption during parallel wave commits when `BaseCommit` is passed as a symbolic branch name (e.g. `"main"`), and allow scoping worktree diffs strictly to declared `Paths`.
- **Mechanics:**
  1. In `CreateWorktree` (`internal/worktree/manager.go`), after `GitWorktreeAdd` creates the worktree at `absTargetDir`, if `headCommit != ""` set `wt.BaseCommit = headCommit` (the resolved immutable commit SHA) rather than storing a symbolic branch name like `"main"` that advances as sibling wave tasks commit.
  2. Extend `DiffOptions` (`internal/worktree/types.go`) with `Paths []string json:"paths,omitempty"`.
  3. Update `GitDiff` (`internal/worktree/git.go`) and `GetWorktreeDiff` (`internal/worktree/manager.go`) to accept optional `paths ...string` (or `opts.Paths`) so `git diff` and untracked file collection (`ls-files --others --exclude-standard`) filter strictly to matching paths when specified.

### [Spec 05.7] Secondary-Account Quota Auto-Selection (`SelectEligibleProfiles` in `internal/quota`)
- **Objective:** Enable `multigravity dispatch plan` to automatically route subtasks across secondary Antigravity accounts with $> 5\%$ quota while preserving the active IDE account's quota for human planning.
- **Mechanics:**
  1. Add `SelectEligibleProfiles(count int, weight RouteWeight, excludeProfiles ...string) ([]string, error)` (and testable `SelectEligibleProfilesFromCandidates(candidates []RouteCandidate, count int, excludeProfiles ...string) []string`) in `internal/quota/routing.go`.
  2. Partition eligible candidates (`Eligible == true`, i.e., `RemainingFraction > 0.05`) into non-excluded (secondary) profiles first, sorted by `RecommendRoute` score, followed by excluded profiles as a fallback only when fewer than `count` secondary profiles are eligible.

### [Spec 05.8] Model-Aware Quota Bucket Routing & Retry Profile Exclusion (`internal/quota`) — [Point 2.E]
- **Objective:** Prevent dispatching `gemini-4-argon-*` (`argon` bucket) or `claude-*`/`gpt-*` (`3p` bucket) tasks to profiles that only have quota in a different bucket, prevent `default_untouched = 1.0` false-positives when Cloud Code omits an entire model family group, and guarantee profile rotation on task retry.
- **Mechanics:**
  1. Add `BucketGroupForModel(model string) string` in `internal/quota/routing.go` mapping `gemini-4-argon-*` $\rightarrow$ `"argon"`, `claude-*` / `gpt-*` $\rightarrow$ `"3p"`, and `gemini-*` (or empty) $\rightarrow$ `"gemini"`.
  2. Add `ScoreServerForBucket(srv ServerStatus, bucketGroup string, weight RouteWeight, now time.Time) RouteCandidate`:
     - Extract weekly (`gemini-weekly`, `gemini-argon-wtu-weekly`, `3p-weekly`) and 5h (`gemini-5h`, `3p-5h`) fractions for the target `bucketGroup`.
     - If `srv.QuotaKnown` is true and `buckets` is non-empty, do NOT assume `1.0` for a missing target weekly bucket when only unrelated bucket families (`3p-weekly` vs `gemini-weekly`) are present and the target family group is completely absent.
  3. Add `SelectEligibleProfilesForModel(count int, model string, weight RouteWeight, excludeProfiles ...string) ([]string, error)` so `ExecutePlan` and retry loops can pass both the target `model` and any previously failed profile names in `excludeProfiles`.

### [Spec 05.9] `agy` `--model`/`--effort` Normalization & `no tests to run` Verify Guard (`internal/dispatch/manager.go`) — [Points 2.C & 2.D]
- **Objective:** Prevent `agy` CLI invocation failures when `--model <m>-medium` and `--effort low` are combined, and prevent `go test -run <Pattern>` false-positive `exit code 0` when zero tests match.
- **Mechanics:**
  1. In `ResolveAgentCommandWithCwd` (`internal/dispatch/manager.go`), add `normalizeAgyArgs(args []string) []string`: when runner is `agy` and `args` contain both `--model <m>` (or `--model=<m>`) ending in `-low`, `-medium`, or `-high` AND `--effort <e>` (or `--effort=<e>` where `<e>` is `low`, `medium`, or `high`), rewrite `<m>`'s suffix to `-<e>` and strip the redundant `--effort` flag.
  2. In `defaultExecuteVerifyCommand` (`internal/dispatch/manager.go`), inspect combined command output: if `exitCode == 0` and output contains `testing: warning: no tests to run`, override `exitCode = 1` and return an error (`verification matched zero tests ("testing: warning: no tests to run")`) so unimplemented test functions never pass verification.

### [Spec 05.10] Line-Ranged `Read:` Pre-Injection (`file:start-end`), Anti-Guessing Micro-Contracts, `empty_diff` `LogTail` Audit & Atomic Wave Commits (`internal/dispatch/plan.go`) — [Points 2.B, 2.C, 2.D, 2.E]
- **Objective:** Cut worker subagent token burn by 30–50% via pre-injected line-ranged `Read:` slices and `gemini-3.8-flash-low` defaults, prevent 20k thinking-token loops with a single-grep escape hatch, surface `LogTail` on `empty_diff`, and support `--apply-atomic` / `--omit-diff` directly in `ExecutePlan`.
- **Mechanics:**
  1. **Schema Extensions (`internal/dispatch/plan.go`):**
     - `SubtaskSpec`: add `Read []string json:"read,omitempty"`, `Paths []string json:"paths,omitempty"`, `CommitMessage string json:"commit_message,omitempty"`, `Model string json:"model,omitempty"`.
     - `PlanRequest`: add `DefaultModel string json:"default_model,omitempty"`, `ApplyAtomic bool json:"apply_atomic,omitempty"`, `OmitDiff bool json:"omit_diff,omitempty"`, `InlineRead bool json:"inline_read,omitempty"`.
     - `SubtaskResult`: add `Commit string json:"commit,omitempty"`, `RecoveredFromTimeout bool json:"recovered_from_timeout,omitempty"`, `Model string json:"model,omitempty"`.
  2. **Line-Ranged `Read:` Pre-Injection & Anti-Guessing Micro-Prompt (`SynthesizeSubtaskPromptWithRepo`):**
     - Parse `Read:` entries supporting optional `:start-end` line ranges (e.g. `internal/dispatch/manager.go:210-280`).
     - When `repoRoot != ""`, read the requested line slices (or files up to a 15 KB total inline budget) and embed them directly in `[PRE-LOADED READ CONTEXT]` inside the synthesized prompt so the worker skips initial `read_file` tool calls.
     - Include the anti-guessing guardrail: *"Read ONLY the specified files first. If a referenced type or constant is missing, you may run at most ONE targeted `grep` in that package instead of guessing. Do NOT run baseline tests before editing. Exit immediately once validation passes without writing a prose summary."*
     - Default `model` for micro-contract subtasks (`len(st.Read) > 0 || len(st.Paths) > 0`) to `gemini-3.8-flash-low` when `st.Model` and `req.DefaultModel` are empty.
  3. **`empty_diff` Audit & `LogTail` Guarantee:**
     - Always populate `res.LogTail` (last 1,000 bytes) whenever `res.Status != StatusCompleted || strings.TrimSpace(res.Diff) == ""`.
     - When `len(st.Paths) > 0` and `strings.TrimSpace(res.Diff) == ""`, mark `res.Status = StatusAuditFailed` with `res.Error = "empty_diff: subtask exited without modifying any allowed paths"`.
  4. **Model-Aware Auto-Profile Routing & Atomic Wave Execution (`--apply-atomic`, `--omit-diff`):**
     - Allow `st.Profile == ""` or `"auto"` in `ValidatePlan` and resolve profiles via `quota.SelectEligibleProfilesForModel`.
     - Pass `worktree.DiffOptions{Paths: st.Paths}` to `GetWorktreeDiff`, support Verify-on-Timeout recovery, apply verified patches to `repoRoot`, stage `st.Paths`, commit atomically (`res.Commit`), clean up worktrees, and clear `Diff`/`CombinedDiff` when `req.OmitDiff` is true.

### [Spec 05.11] Native `.agent/TASK.md` Wave Parser & Single-Command Wave Executor (`multigravity dispatch wave`) — [Point 2.A]
- **Objective:** Reduce orchestrator token overhead per wave from ~1,500 tokens (manual JSON heredoc + `TASK.md` edits + commit) to ~80 tokens via a native `multigravity dispatch wave` CLI command.
- **Mechanics:**
  1. Add `ParseTaskWave(taskFilePath, waveTag string) (*WaveSpec, error)` in `internal/dispatch/wave.go` to parse `.agent/TASK.md` backlog items (`- [ ] **[XX.Y]** [APPROVED] [PARALLEL: Wx | SEQ: Wx] <title>`) and their indented `- Read:`, `- Paths:`, `- Verify:`, and `- Model:` bullets. When `waveTag == ""`, automatically select the first uncompleted `[APPROVED]` wave in `.agent/TASK.md`.
  2. Add `ExecuteTaskWave(ctx context.Context, opts WaveOptions) (*WaveExecutionResult, error)` in `internal/dispatch/wave.go`:
     - Builds a `PlanRequest` with `ApplyAtomic: true`, `OmitDiff: true`, `InlineRead: true`, and executes `ExecutePlan`.
     - If any subtask fails verification on `gemini-3.8-flash-low`/`medium`, automatically retries once on `gemini-4-argon-medium` while excluding the failed profile (`excludeProfiles`).
     - When all wave tasks succeed and commit, updates `.agent/TASK.md` (`[ ]` $\rightarrow$ `[x]` with commit SHA, prepends row(s) to `Completed Tasks Log`, promotes the next backlog task into `## Active Task`) and commits `.agent/TASK.md`.
  3. In `internal/cmd/dispatch.go`, add `--apply-atomic` and `--omit-diff` flags to `multigravity dispatch plan` and register `multigravity dispatch wave [--wave Wx] [--file .agent/TASK.md] [--timeout 4m] [--no-retry] [--json]`.

### [Spec 05.12] Synchronize `multigravity-orchestrator` Skill with `dispatch wave`, Line-Ranged `Read:`, and `gemini-3.8-flash-low` Defaults
- **Objective:** Update `skills/multigravity-orchestrator/SKILL.md` to document single-command `multigravity dispatch wave --json`, line-ranged `Read: file.go:start-end` pre-injection, `gemini-3.8-flash-low` default for micro-contracts, and model-aware quota routing.

### [Spec 06.1] Account-Agnostic Multi-Profile Swarm Orchestrator (`internal/swarm`, REST/SSE, MCP, Desktop)
- **Status:** Proposed (Design Spec — no production code changes yet).
- **Objective:** Provide a native-swarm-style collaborative message board (`board.jsonl`, `members.json`, `plan.json`) backed by `multigravity`'s existing multi-account quota router, cooldown pool, worktree isolation, dispatch engine, and desktop UI, allowing workers and coordinators to rotate transparently across multiple Antigravity accounts without leaking credentials.
- **Process Guide:** See [`docs/swarm-orchestration.md`](../swarm-orchestration.md) for the operational workflow and orchestration diagrams.
- **Invariants & Hard Constraints:**
  1. MUST NOT copy, symlink, or export `antigravity-oauth-token`, `jetski-standalone-oauth-token`, `installation_id`, OS keyring entries, or `conversations/*.db` across profiles.
  2. MUST keep swarm state under `<repo>/.multigravity/swarms/<swarm-id>/` (ignored via `.git/info/exclude`), never inside `$HOME/.gemini/`.
  3. MUST preserve `GEMINI_FORCE_FILE_STORAGE=true` and `HOME` isolation on every worker execution (`internal/profile/env.go`).
  4. MUST route profiles strictly through `quota.SelectEligibleProfilesForModel`, respecting the 1% absolute floor (15% for Tier 2/3 complex tasks) and `~/.multigravity/cooldown-pool.json`.
  5. MUST serialize all writes to `board.jsonl` and `members.json` (mutex + atomic temp-rename for `members.json`/`plan.json`; append + fsync for `board.jsonl`).
  6. MUST enforce disjoint mutable `paths` for concurrent authors in `workspace:"inherit"` mode; overlapping authors MUST use `workspace:"worktree"` (or `"mirror"`).
- **1. On-Disk Storage Layout:**
  ```text
  <repo>/.multigravity/swarms/<swarm-id>/
  ├── board.jsonl    # Append-only message & control log (JSON Lines, LF-delimited)
  ├── members.json   # Atomic snapshot of logical roster, cursors, workspaces & account history
  ├── plan.json      # Coordinator-maintained Overview model (<= 64 KB)
  └── snapshots/     # Optional pruned summaries when board grows beyond tail compaction window
  ```
- **2. `board.jsonl` Line Schema (v1):**
  Each line is a self-contained JSON object (`seq` starts at 1, strictly monotonic):
  ```json
  {
    "seq": 12,
    "agent": "parser",
    "channel": "parser",
    "text": "@verifier [done] Fixed lexer edge case in internal/parser/lex.go; go test ./internal/parser passed.",
    "time": "2026-12-25T22:15:03Z",
    "kind": "post",
    "mentions": ["verifier"],
    "all": false,
    "channel_mentions": [],
    "control": null,
    "execution": {
      "task_id": "tsk-01jxyz",
      "profile": "dev-b",
      "model": "gemini-3.8-flash-low",
      "agent_type": "agy",
      "failover_from": "dev-a",
      "failover_reason": "rate_limited",
      "tokens_used": 4120,
      "duration_seconds": 18.4
    },
    "artifacts": [
      { "type": "screenshot", "path": "/abs/path/ui.png", "caption": "Updated header alignment" },
      { "type": "diff_ref", "task_id": "tsk-01jxyz", "files_changed": 1, "additions": 14, "deletions": 6 }
    ]
  }
  ```
  - `kind`: `"post"` (ordinary message), `"control"` (channel create/subscribe/unsubscribe/archive), `"system"` (failover notice, stall alert, completion marker).
  - `channel`: omitted or `"main"` means default channel; visible to everyone. Non-`main` channels match `^[a-z][a-z0-9-]{0,23}$` (reserved: `main`, `all`, `here`).
  - `control` (when `kind == "control"`): `{"op": "create|subscribe|unsubscribe|archive", "channel": "<name>", "topic": "<string>", "members": ["..."], "prev": {"<name>": [...]}, "next": {"<name>": [...]}}`.
  - `execution`: records which isolated profile and model actually executed the turn (and `failover_from` if a mid-turn/retry account rotation occurred). Contains zero tokens or CSRF values.
  - Completion convention: leading `[done]` after `@mention` (`@coordinator [done] ...`), or bare `[done] <summary>` by `coordinator` to silence the stall monitor.
- **3. `members.json` Schema (v1):**
  ```json
  {
    "version": 1,
    "id": "swm-20261225-a1b2c3",
    "title": "Parser rewrite and verifier pass",
    "repo_path": "/abs/path/to/repo",
    "base_commit": "0123456789abcdef0123456789abcdef01234567",
    "status": "active",
    "created_at": "2026-12-25T22:00:00Z",
    "updated_at": "2026-12-25T22:15:03Z",
    "channels": [
      { "name": "parser", "topic": "lexer and parser", "created_by": "coordinator", "archived": false }
    ],
    "default_model": "gemini-3.8-flash-low",
    "gateway_url": "http://127.0.0.1:8989",
    "members": {
      "coordinator": {
        "name": "coordinator",
        "role": "coordinator",
        "state": "waiting",
        "wake_mode": "mentions",
        "wait_since": 12,
        "last_read_seq": 12,
        "last_post_seq": 4,
        "channels": ["*"],
        "profile_policy": "gateway",
        "active_profile": "",
        "killed": false
      },
      "parser": {
        "name": "parser",
        "role": "worker",
        "brief_seq": 1,
        "state": "waiting",
        "wake_mode": "mentions",
        "wait_since": 12,
        "last_read_seq": 12,
        "last_post_seq": 12,
        "channels": ["parser"],
        "workspace_mode": "worktree",
        "worktree_id": "swm-parser-wt",
        "worktree_path": "/abs/path/to/repo/.multigravity/worktrees/swm-parser-wt",
        "branch": "multigravity/swm-a1b2c3-parser",
        "paths": ["internal/parser/lex.go", "internal/parser/lex_test.go"],
        "read": ["internal/parser/lex.go:1-120"],
        "verify": "go test ./internal/parser",
        "agent_type": "agy",
        "model": "gemini-3.8-flash-low",
        "profile_policy": "auto",
        "preferred_profiles": [],
        "exclude_profiles": ["dev-a"],
        "active_profile": "dev-b",
        "active_task_id": "",
        "retry_count": 1,
        "account_history": [
          { "seq": 1, "task_id": "tsk-01jxy0", "profile": "dev-a", "model": "gemini-3.8-flash-low", "outcome": "rate_limited", "at": "2026-12-25T22:08:11Z" },
          { "seq": 12, "task_id": "tsk-01jxyz", "profile": "dev-b", "model": "gemini-3.8-flash-low", "outcome": "completed", "at": "2026-12-25T22:15:03Z" }
        ],
        "failure": null,
        "killed": false
      }
    }
  }
  ```
  - `role`: `"coordinator" | "worker" | "verifier" | "monitor"`.
  - `state`: `"waiting" | "working" | "stopped" | "killed"` (plus derived `"stuck"` if `working` with no heartbeat/log delta > 10m).
  - `profile_policy`:
    - `"auto"` (default): dynamically calls `quota.SelectEligibleProfilesForModel(1, model, weight, exclude...)` before every turn/wakeup.
    - `"pool_round_robin"`: distributes concurrent wakeups evenly across eligible healthy profiles in the model's bucket (`gemini`, `argon`, `3p`).
    - `"gateway"`: delegates failover mid-turn to `multigravity serve` (`/v1/chat/completions` or `/v1/messages`) for OpenAI/Anthropic-compatible runners.
    - `"pinned"`: binds to `preferred_profiles[0]` unless cooldown triggers failover (explicit opt-in only).
  - `workspace_mode`: reuses `dispatch.WorkspaceMode` (`"worktree" | "mirror" | "inherit"`). Read-only roles (`verifier`, `monitor`) default to `"inherit"`.
  - `failure`: `null` or `{"kind": "rate_limited|verify_failed|empty_diff|timeout|quota|error", "message": "...", "at": "...", "task_id": "..."}`.
- **4. `plan.json` Schema (v1, <= 64 KB):**
  Mirrors the native Overview schema so `desktop/` renders progress cleanly without requiring a separate narrator LLM turn:
  ```json
  {
    "version": 1,
    "goal": { "title": "Rewrite parser lexer cleanly", "line": "Parallel fix, then cross-package verification." },
    "tasks": { "parser": "Fix lexer edge cases", "verifier": "Run full parser regression suite" },
    "threads": [
      { "id": "t-parser", "title": "Lexer fix", "goal": "Resolve edge cases without changing tests.", "tasks": ["parser", "verifier"] }
    ],
    "updated_at": "2026-12-25T22:15:03Z"
  }
  ```
- **5. REST & SSE Contracts (`internal/server/routes_swarm.go` via `registerPair`):**
  Registered on both `/api/v1` and `/api` prefixes:
  - `GET /api/v1/swarms?repo=<path>&status=<active|completed|cancelled>` — list swarms with head seq, member counts, and active profile summary.
  - `POST /api/v1/swarms` — create swarm (`title`, `repo_path`, `default_model`, `profile_policy`, optional `plan`, optional initial `members`). Returns `201 Created`.
  - `GET /api/v1/swarms/{id}?repo=<path>&since=<seq>&tail=<N>&channel=<name>&etag=<token>` — incremental poll (`unchanged: true`, or `delta: true` with only appended messages when prefix/roster match, matching `swarm_board` efficiency).
  - `PATCH /api/v1/swarms/{id}` — update `title`, `status`, or `plan` (`plan.json`).
  - `DELETE /api/v1/swarms/{id}?prune_worktrees=true` — archive/delete swarm (aborts if any member is `working` unless `force=true`).
  - `POST /api/v1/swarms/{id}/members` — add member (or sharded group via `n` or `tasks[]`). Posts the public brief as `@name <brief>` and schedules wakeup.
  - `PATCH /api/v1/swarms/{id}/members/{name}` — switch `model` (preserving member state/worktree), update `profile_policy` / `preferred_profiles`, or subscribe/unsubscribe channels.
  - `DELETE /api/v1/swarms/{id}/members/{name}?merge=false&prune_worktree=true` — permanently kill member (stops active `dispatch` task first; optional safe merge check).
  - `POST /api/v1/swarms/{id}/messages` — post message (`agent`, `channel`, `text`, optional `artifacts`). Triggers `@mention` / `@all` / `@#channel` wakeups.
  - `GET /api/v1/swarms/{id}/messages?before=<seq>&limit=<N>&channel=<name>` — lazy pagination for older history.
  - `POST /api/v1/swarms/{id}/channels` / `POST /api/v1/swarms/{id}/channels/{channel}/archive` — channel lifecycle controls.
  - `POST /api/v1/swarms/{id}/members/{name}/apply` — apply/verify member worktree diff into base repo via existing `dispatch.ApplyTask`.
  - `GET /api/v1/swarms/{id}/frame?path=<abs>` — serves allow-listed `png|jpg|jpeg|webp` artifacts (canonicalized via `realpath` inside repo or `.multigravity/swarms/`, <= 8 MB).
  - **SSE Events (existing `GET /events` broker):**
    - `swarm_board_post`: `{swarm_id, seq, agent, channel, mentions, all, failover_from?}`
    - `swarm_member_state`: `{swarm_id, name, state, active_profile, model, task_id, failure?}`
    - `swarm_failover`: `{swarm_id, name, from_profile, to_profile, reason, model, cooldown_ttl?}`
    - `swarm_plan_updated`: `{swarm_id, updated_at}`
    - `swarm_completed`: `{swarm_id, status, summary}`
- **6. MCP Tool Contracts (`internal/mcp/tools_swarm.go`, spec `2024-11-05`):**
  Allows T3 Code, Cursor, Claude Code, and Antigravity sessions to coordinate multi-account swarms without native `/swarm`:
  - `swarm_create`: `{title, repo_path?, default_model?, profile_policy?, with_monitor?}` -> `{swarm_id, dir, status}`
  - `swarm_status`: `{swarm_id, repo_path?}` -> `{id, title, status, head, channels, members[], active_profiles[], stalled[]}`
  - `swarm_add`: `{swarm_id, name, brief, role?, model?, agent_type?, profile_policy?, workspace_mode?, paths?, read?, verify?, channels?, n?, tasks?}` -> `{added[], brief_seq}`
  - `swarm_post`: `{swarm_id, text, agent?, channel?}` -> `{seq, woken[]}`
  - `swarm_read`: `{swarm_id, since?, channel?, limit?, include_status?}` -> `{head, messages[], members?}`
  - `swarm_wait`: `{swarm_id, since, member?, mentions_only?, timeout_seconds?}` -> `{head, woke_by, messages[], timed_out}` (blocks server-side with zero LLM token burn; defaults `timeout_seconds: 120`, capped at `300`)
  - `swarm_model`: `{swarm_id, name?, model, profile_policy?}` -> `{updated[], model, quota_bucket}`
  - `swarm_kill`: `{swarm_id, name, prune_worktree?}` -> `{killed[], pruned[]}`
  - `swarm_plan_update`: `{swarm_id, goal, tasks, threads}` -> `{updated_at}`
  - `swarm_apply`: `{swarm_id, name, dry_run?, no_prune?}` -> `dispatch.ApplyResult`
  - Error contract: execution errors return `CallToolResult{IsError: true}`, never breaking stdio JSON-RPC framing (`stdout` reserved strictly for JSON-RPC).
- **7. Scheduler, Failover & Stall Detection Mechanics:**
  - **Wakeup rule:** `@name` wakes a `waiting` or `stopped` member (or `<name>-1..k` group prefix); `@all` wakes all non-killed members; `@#channel` wakes subscribers of an active channel (`@#main` rejected). `@name` is a wakeup doorbell, never a CC.
  - **Profile election on wakeup:** before invoking `dispatch.Dispatch`, the scheduler maps `member.model` to its quota bucket (`gemini`, `argon`, `3p`) and calls `quota.SelectEligibleProfilesForModel`, excluding `member.exclude_profiles` and profiles active in `cooldown-pool.json`.
  - **Context synthesis (account-free continuation):** constructs a bounded prompt (<= 15 KB) containing: (a) the member's original `brief` (`#brief_seq`), (b) unread board delta relevant to the member (referencing earlier posts by `#seq`), (c) line-ranged `Read:` slices / AST outlines, (d) current `git status --short` + diff stat of the member's worktree, and (e) previous failure tail (`<= 1000` bytes) when retrying.
  - **Failure routing:**
    - `rate_limited`: parse reset TTL (`ParseQuotaResetDuration`), persist cooldown (`SourceCooldown`), append failed profile to `account_history`, re-elect a different healthy profile **without** escalating model tier, and retry the turn immediately.
    - `verify_failed`: call `quota.EscalateModel`, inject `SynthesizeCascadeRetryPrompt`, exclude failed profile, and retry (up to max retry budget).
    - `timeout` / `empty_diff`: attempt verify-on-timeout recovery; otherwise rotate profile once before surfacing `failure` to `@coordinator`.
  - **Built-in lightweight stall monitor (no LLM required by default):** Go ticker inside `internal/swarm` checks every 60 s whether all non-killed members are `waiting`/`stopped` with unread mentions or pending wakeups, or any `working` member exceeded 10 min without log/transcript growth, emitting a `kind:"system"` `[stall]` post to `@coordinator` and an SSE `swarm_member_state` event.
- **8. Phased Implementation Plan:**
  1. **Phase 1 — Core Package (`internal/swarm`):** types, atomic JSONL/JSON store, mention/channel parser (unit-tested with table-driven cases mirroring `channels.mjs`), and `plan.json` validator.
  2. **Phase 2 — Scheduler & Account-Free Dispatch Integration:** wakeup queue, `SelectEligibleProfilesForModel` routing, bounded prompt synthesis from `board.jsonl` + worktree state, `rate_limited` rotation, `verify_failed` escalation, and built-in stall detector.
  3. **Phase 3 — Perimeter (`internal/server/routes_swarm.go`, `internal/mcp/tools_swarm.go`, `internal/cmd/swarm.go`):** dual-prefix REST routes, SSE events, MCP tools, and CLI subcommands (`multigravity swarm ...`).
  4. **Phase 4 — Desktop UI (`desktop/`):** new Swarm view/tab subscribing to SSE, displaying Overview (`plan.json`), Board feed (`#seq` jumps, channel filters), Members roster (showing **active account + failover history badge** like `dev-a → 429 → dev-b`), and worktree diff/apply controls.

### [Spec 06.2] Swarm Efficiency Primitives & Deterministic Guardrails (Wave A / B / C)
- **Status:** Implemented (Wave A, Wave B, and Wave C integrated and verified).
- **Context:** Analysis of `ye-sandbox/dev-harness` and METR multi-agent audit takeaways showed that at our scale (solo/small team, multi-account pool, 3–10 concurrent workers), the highest-leverage improvements are deterministic guardrails, real token/cache telemetry, compact structured handoffs, head+tail failure trimming, and hard turn/token budgets — without porting `NativePatchEngine` (`HASHLINE`), `best_of` defaults, or full `docker`/`bwrap` sandboxing.
- **Wave A — Standalone Efficiency Primitives (disjoint new files, zero new deps):**
  1. **`[03.5.1]` Scope Guardrail (`internal/dispatch/guardrail.go`):**
     - `ParsePorcelainZ(raw string) []PorcelainEntry` parsing `git status --porcelain -z -uall` (handling `R`/`C` rename/copy pairs so both destination and origin are checked).
     - `EnforceScopeGuardrail(worktreeDir string, allowedPaths []string) ([]GuardrailViolation, error)` skipping untracked fast-link directory symlinks (`.venv`, `node_modules`), supporting exact paths, directory prefixes (`pkg/foo/`), and `filepath.Match` globs, ALWAYS forbidding `.multigravity/swarms/`, reverting tracked edits via `git reset -q HEAD -- <path>` + `git checkout -- <path>`, and deleting untracked/staged files strictly inside `worktreeDir`.
  2. **`[03.5.2]` Output Trim & CLI Usage Parser (`internal/dispatch/output_trim.go`):**
     - `StripANSI(s string) string` (CSI, OSC, two-byte escapes) and UTF-8-safe `TruncateHeadTail(s string, maxBytes int) string` preserving both head (root cause) and tail (summary).
     - `ExtractJSONDocuments(output string) []any`, `ParseCLIUsage(output string, accumulate bool) *CLIUsage` (normalizing `usage`/`usageMetadata`/`tokenUsage`/`token_usage` + Anthropic `cache_read_input_tokens`/`cache_creation_input_tokens`), and `ParseSessionID(output string) string` (`session_id`/`sessionID`/`sessionId`/`thread_id`/`threadId`/`thread.id`).
  3. **`[03.5.3]` Swarm Hard Budget (`internal/swarm/budget.go`):**
     - Constants `FailureBudgetExceeded = "budget_exceeded"` and `FailureScopeViolation = "scope_violation"`.
     - `BudgetConfig` (`MaxTurnsPerMember`, `MaxTotalTokens`, `MaxMembers`), `BudgetUsage` (`MemberTurns`, `TotalTokens`, `ActiveMembers`), `ComputeBudgetUsage(roster *Roster, msgs []BoardMessage) BudgetUsage`, and `CheckBudget(cfg BudgetConfig, usage BudgetUsage, memberName string) (breachKind, reason string)`.
  4. **`[03.5.4]` Compact Handoff Contract (`internal/swarm/handoff.go`):**
     - Constants `MaxSummaryBytes = 1500`, `MaxReportBytes = 6000`.
     - `HandoffStatus` (`DONE|DONE_WITH_CONCERNS|BLOCKED|NEEDS_CONTEXT|REJECTED`), `HandoffVerdict` (`CLEAR|CONFLICT|PASS|FAIL|NOT_PROVEN`), `Handoff`, `ExtractHandoff(output string) Handoff` (scans backwards after last `STATUS:` across JSON docs or raw text), `ExtractVerdict(output string) HandoffVerdict`, `ExtractReport(output string) string` (`<<<REPORT ... REPORT>>>` fallback to summary), and `HandoffFooterInstruction() string`.
- **Wave B — Wiring into Swarm, Guard & MCP (sequential after Wave A merges):**
  - Integrate `EnforceScopeGuardrail`, `StripANSI` + `TruncateHeadTail`, `ParseCLIUsage` (`TokensUsed` + `CachedTokens`), `ParseSessionID`, `CheckBudget` (no fallback after breach), and `ExtractHandoff` into `internal/swarm/scheduler.go`, `prompt.go`, `types.go`, and `store.go`.
  - Inject author worktree `git diff --stat`/bounded diff when waking `verifier`, add deterministic skip-LLM-verifier option for green micro-tasks, add `verifier`/`monitor` to `agent.IsReadOnlyRole`, block worker spoof of `coordinator`/`monitor` in `Store.PostMessage`, and bridge MCP `swarm_add`/`swarm_post` to live `Scheduler` when registered.
- **Wave C — Quota Optimization & Telemetry (active):**
  1. **`[03.6.1]` `spend_strong` Promotion (`internal/quota/spend_strong.go`):**
     - `SpendStrongConfig` (`Within`, `Min5hRemaining`, `MinWeeklyRemaining`), `SpendStrongDecision`, and pure `ShouldPromoteSpendStrong(model string, buckets map[string]QuotaBucket, cfg SpendStrongConfig, now time.Time) SpendStrongDecision`.
     - Promotes via `EscalateModel(model)` only when the relevant `Window5h` bucket has `RemainingFraction >= Min5hRemaining`, resets within `(0, Within]`, and weekly quota (if present) meets `MinWeeklyRemaining`.
  2. **`[03.6.2]` High-Confidence Knowledge Cards (`internal/swarm/knowledge.go`):**
     - Stdlib YAML frontmatter parser matching `.agent/knowledge/000-schema.md` (skips `000-schema.md` and `k-000-template.md`).
     - Deterministic ranking (`k-XXX` explicit ref = `1000`, `affected_components` overlap with `paths` = `100`, `symptoms` = `50`, `tags`/`title`/stem = `5`).
     - `SelectHighConfidenceCards` returns only `EXPLICIT`/`COMPONENT` matches; `RenderKnowledgeSection` renders compact `Approved Solution` + `What NEVER to Do` sections bounded UTF-8 safely to `maxBytes`.
  3. **`[03.6.3]` Swarm Efficiency Metrics (`internal/swarm/metrics.go`):**
     - `MemberMetrics`, `SwarmMetrics`, and pure `ComputeSwarmMetrics(roster *Roster, msgs []BoardMessage) SwarmMetrics` computing `FirstPassRate`, `SelfHealRate`, `CacheHitRate`, and `ValueRetentionRate` (`UsedTokens` vs `WastedTokens`).
  4. **`[03.6.4]` Wave C Wiring:** Integrate optional `SpendStrong` promotion hook into `AccountRouter`, high-confidence knowledge card injection inside `SynthesizeTurnPrompt`'s 15 KB budget, and `ComputeSwarmMetrics` helper test coverage.
  5. **`[03.7]` Metrics Perimeter:** Exposed `GET /api/v1/swarms/{id}/metrics` (and `/api/swarms/{id}/metrics` via `registerPair`) and rendered the efficiency metrics card + per-member breakdown table in Desktop `SwarmOverviewTab.svelte`.

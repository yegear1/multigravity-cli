package swarm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
	"github.com/ye-dev/multigravity-cli/internal/quota"
)

// EventType identifies a structured lifecycle event emitted by the swarm scheduler.
type EventType string

const (
	EventBoardPost   EventType = "swarm_board_post"
	EventMemberState EventType = "swarm_member_state"
	EventFailover    EventType = "swarm_failover"
	EventPlanUpdated EventType = "swarm_plan_updated"
	EventCompleted   EventType = "swarm_completed"
)

// Event carries non-sensitive telemetry emitted by the scheduler to SSE/UI subscribers.
// It MUST NEVER include OAuth tokens, CSRF secrets, or credentials.
type Event struct {
	Type    EventType      `json:"type"`
	SwarmID string         `json:"swarm_id"`
	At      time.Time      `json:"at"`
	Data    map[string]any `json:"data"`
}

// TurnRequest describes a single logical member turn execution handed to a TurnRunner.
type TurnRequest struct {
	SwarmID       string
	MemberName    string
	Role          MemberRole
	Profile       string
	Model         string
	AgentType     string
	Prompt        string
	WorkspaceDir  string
	WorkspaceMode WorkspaceMode
	Verify        string
	Paths         []string
	ReadOnly      bool
}

const maxSwarmLogReadBytes = 64 * 1024

// TurnResult captures the outcome and diagnostics of a single TurnRunner execution.
type TurnResult struct {
	TaskID          string
	Output          string
	VerifyOutput    string
	LogTail         string
	ExitCode        int
	VerifyExitCode  int
	TokensUsed      int
	CachedTokens    int
	SessionID       string
	Handoff         *Handoff
	DurationSeconds float64
	FilesChanged    int
	Additions       int
	Deletions       int
	Diff            string
	FailureKind     string
	Err             error
}

// TurnRunner executes a single member turn against an isolated profile and workspace.
type TurnRunner interface {
	RunTurn(ctx context.Context, req TurnRequest) (TurnResult, error)
}

// DispatchTurnRunner is the default TurnRunner backed by *dispatch.TaskManager.
type DispatchTurnRunner struct {
	mgr *dispatch.TaskManager
}

// NewDispatchTurnRunner wraps mgr (or dispatch.GetDefaultTaskManager() when nil).
func NewDispatchTurnRunner(mgr *dispatch.TaskManager) *DispatchTurnRunner {
	if mgr == nil {
		mgr = dispatch.GetDefaultTaskManager()
	}
	return &DispatchTurnRunner{mgr: mgr}
}

// RunTurn dispatches a task via dispatch.TaskManager, waits for completion (cancelling on ctx done),
// collects logs and diff stats, and classifies any failure.
func (r *DispatchTurnRunner) RunTurn(ctx context.Context, req TurnRequest) (TurnResult, error) {
	var args []string
	agentType := strings.ToLower(strings.TrimSpace(req.AgentType))
	if req.Model != "" {
		if req.Prompt != "" && (agentType == dispatch.AgentAgy || agentType == "claude") {
			args = append(args, "-p", req.Prompt)
		}
		if agentType == dispatch.AgentAgy {
			args = append(args, "--dangerously-skip-permissions", "--disable-slash-commands")
		}
		args = append(args, "--model", req.Model)
	}

	wsMode := string(req.WorkspaceMode)
	if wsMode == "" {
		if req.ReadOnly {
			wsMode = string(WorkspaceInherit)
		} else {
			wsMode = string(WorkspaceWorktree)
		}
	}

	dOpts := dispatch.DispatchOptions{
		Profile:           req.Profile,
		RepoPath:          req.WorkspaceDir,
		Prompt:            req.Prompt,
		AgentType:         req.AgentType,
		Args:              args,
		Role:              string(req.Role),
		ReadOnly:          req.ReadOnly,
		Sandbox:           req.ReadOnly,
		Workspace:         wsMode,
		NewWorktree:       wsMode == string(WorkspaceWorktree),
		Verify:            req.Verify,
		Detached:          true,
		AutoSpawnHeadless: agentType == dispatch.AgentAgy,
	}

	task, err := r.mgr.Dispatch(dOpts)
	if err != nil {
		kind := dispatch.ClassifySubtaskFailure(dispatch.SubtaskResult{
			Status: dispatch.StatusFailed,
			Error:  err.Error(),
		})
		if quota.IsQuotaExhaustionError(err, "") {
			kind = "rate_limited"
		}
		return TurnResult{
			ExitCode:    -1,
			FailureKind: kind,
			Err:         err,
		}, err
	}

	completed, waitErr := r.mgr.WaitForTask(ctx, req.WorkspaceDir, task.ID)
	if ctx.Err() != nil && (completed == nil || completed.Status == dispatch.StatusRunning) {
		_ = r.mgr.CancelTask(req.WorkspaceDir, task.ID, true)
		if refetched, gErr := r.mgr.GetTask(req.WorkspaceDir, task.ID); gErr == nil {
			completed = refetched
		}
	}

	res := TurnResult{
		TaskID:   task.ID,
		ExitCode: -1,
	}
	sub := dispatch.SubtaskResult{
		TaskID:   task.ID,
		Profile:  req.Profile,
		ExitCode: -1,
	}

	if completed != nil {
		res.ExitCode = completed.ExitCode
		res.VerifyExitCode = completed.VerificationExitCode
		res.VerifyOutput = dispatch.TruncateHeadTail(dispatch.StripANSI(completed.VerificationOutput), MaxFailureTailBytes)
		res.DurationSeconds = completed.DurationSeconds

		sub.Status = completed.Status
		sub.ExitCode = completed.ExitCode
		sub.VerificationExitCode = completed.VerificationExitCode
		sub.VerificationOutput = completed.VerificationOutput
		sub.Error = completed.Error
	}
	if waitErr != nil && sub.Error == "" {
		sub.Error = waitErr.Error()
	}

	var rawLog string
	if logs, lErr := r.mgr.GetTaskLogs(req.WorkspaceDir, task.ID, maxSwarmLogReadBytes); lErr == nil && len(logs) > 0 {
		rawLog = string(logs)
	}

	if rawDiff, dErr := r.mgr.GetTaskDiff(req.WorkspaceDir, task.ID, false); dErr == nil && strings.TrimSpace(rawDiff) != "" {
		res.Diff = rawDiff
		sub.Diff = rawDiff
		sd := dispatch.ParseUnifiedDiff(rawDiff)
		if sd != nil {
			res.FilesChanged = sd.Summary.FilesChanged
			res.Additions = sd.Summary.Additions
			res.Deletions = sd.Summary.Deletions
		}
	}

	applyTurnLogMetrics(&res, &sub, rawLog)

	combined := res.LogTail + "\n" + res.VerifyOutput
	if sub.Error != "" {
		res.Err = errors.New(sub.Error)
	} else if waitErr != nil {
		res.Err = waitErr
	}

	res.FailureKind = dispatch.ClassifySubtaskFailure(sub)
	if quota.IsQuotaExhaustionError(res.Err, combined) {
		res.FailureKind = "rate_limited"
	}

	if applyScopeGuardrail(&res, req, wsMode, completed) {
		return res, res.Err
	}

	finalizeTurnSuccessOutput(&res)
	return res, res.Err
}

func applyTurnLogMetrics(res *TurnResult, sub *dispatch.SubtaskResult, rawLog string) {
	if rawLog != "" {
		cleanRawLog := dispatch.StripANSI(rawLog)
		res.LogTail = dispatch.TruncateHeadTail(cleanRawLog, MaxFailureTailBytes)
		if sub != nil {
			sub.LogTail = res.LogTail
		}

		handoff := ExtractHandoff(cleanRawLog)
		if handoff.Status != "" || handoff.Summary != "" {
			res.Handoff = &handoff
		}
		res.SessionID = dispatch.ParseSessionID(rawLog)
	}

	if usage := dispatch.ParseCLIUsage(rawLog, true); usage != nil {
		res.TokensUsed = usage.Total()
		res.CachedTokens = usage.CachedTokens
	} else if rawLog != "" || res.Diff != "" {
		res.TokensUsed = quota.EstimateTokens(rawLog + res.Diff)
	}
}

func applyScopeGuardrail(res *TurnResult, req TurnRequest, wsMode string, completed *dispatch.Task) bool {
	if req.ReadOnly || len(req.Paths) == 0 {
		return false
	}
	if wsMode != string(WorkspaceWorktree) && wsMode != string(WorkspaceMirror) {
		return false
	}
	wtDir := req.WorkspaceDir
	if completed != nil && strings.TrimSpace(completed.WorktreePath) != "" {
		wtDir = completed.WorktreePath
	}
	if strings.TrimSpace(wtDir) == "" {
		return false
	}
	violations, gErr := dispatch.EnforceScopeGuardrail(wtDir, req.Paths)
	if len(violations) == 0 {
		return false
	}

	lines := make([]string, 0, len(violations))
	for _, v := range violations {
		lines = append(lines, fmt.Sprintf("- %s (%s): %s", v.Path, v.Status, v.Action))
	}
	detail := "Out-of-scope modifications reverted:\n" + strings.Join(lines, "\n")
	if gErr != nil {
		detail += "\n" + gErr.Error()
	}
	res.FailureKind = FailureScopeViolation
	res.VerifyOutput = dispatch.TruncateHeadTail(dispatch.StripANSI(detail), MaxFailureTailBytes)
	res.Err = fmt.Errorf("scope guardrail violation: %d out-of-scope file(s) reverted", len(violations))
	return true
}

func finalizeTurnSuccessOutput(res *TurnResult) {
	if res.Err != nil || res.FailureKind != "" {
		return
	}
	if res.LogTail != "" {
		res.Output = res.LogTail
	}
	if res.Handoff != nil && strings.TrimSpace(res.Handoff.Summary) != "" {
		summary := strings.TrimSpace(res.Handoff.Summary)
		if prefix := leadingMentionPrefix(res.Output); prefix != "" && !strings.HasPrefix(summary, "@") {
			res.Output = prefix + " " + summary
		} else {
			res.Output = summary
		}
	}
}

func leadingMentionPrefix(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "@") {
		return ""
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 || len(fields[0]) <= 1 {
		return ""
	}
	return fields[0]
}

// SchedulerConfig configures the swarm Scheduler, retry budgets, and stall monitor.
type SchedulerConfig struct {
	Store                     *Store
	Router                    *AccountRouter
	Runner                    TurnRunner
	OnEvent                   func(Event)
	MaxRateLimitRetries       int
	MaxVerifyRetries          int
	MaxTimeoutRetries         int
	SkipVerifierForMicroTasks bool
	StallCheckInterval        time.Duration
	StuckThreshold            time.Duration
	StallAlertCooldown        time.Duration
	MaxStallAlerts            int
	CooldownFallback          time.Duration
	Now                       func() time.Time
}

// Scheduler orchestrates member wakeups, account-free failover, prompt synthesis,
// and lightweight stall monitoring for a single swarm.
type Scheduler struct {
	cfg    SchedulerConfig
	store  *Store
	router *AccountRouter
	runner TurnRunner

	mu             sync.Mutex
	started        bool
	completed      bool
	queue          []string
	queued         map[string]bool
	running        map[string]bool
	lastActivity   map[string]time.Time
	stallSig       string
	stallAlerts    int
	lastStallAlert time.Time
	wakeCh         chan struct{}
	wg             sync.WaitGroup
}

// NewScheduler constructs a Scheduler with sane defaults for omitted fields.
func NewScheduler(cfg SchedulerConfig) (*Scheduler, error) {
	if cfg.Store == nil {
		return nil, errors.New("scheduler Store is required")
	}
	if cfg.Router == nil {
		cfg.Router = NewAccountRouter(QuotaProfileSelector{})
	}
	if cfg.Runner == nil {
		cfg.Runner = NewDispatchTurnRunner(nil)
	}
	if cfg.MaxRateLimitRetries <= 0 {
		cfg.MaxRateLimitRetries = 3
	}
	if cfg.MaxVerifyRetries <= 0 {
		cfg.MaxVerifyRetries = 2
	}
	if cfg.MaxTimeoutRetries <= 0 {
		cfg.MaxTimeoutRetries = 1
	}
	if cfg.StallCheckInterval <= 0 {
		cfg.StallCheckInterval = 60 * time.Second
	}
	if cfg.StuckThreshold <= 0 {
		cfg.StuckThreshold = 10 * time.Minute
	}
	if cfg.StallAlertCooldown <= 0 {
		cfg.StallAlertCooldown = 10 * time.Minute
	}
	if cfg.MaxStallAlerts <= 0 {
		cfg.MaxStallAlerts = 3
	}
	if cfg.CooldownFallback <= 0 {
		cfg.CooldownFallback = DefaultCooldownFallback
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}

	return &Scheduler{
		cfg:          cfg,
		store:        cfg.Store,
		router:       cfg.Router,
		runner:       cfg.Runner,
		queued:       make(map[string]bool),
		running:      make(map[string]bool),
		lastActivity: make(map[string]time.Time),
		wakeCh:       make(chan struct{}, 1),
	}, nil
}

func (s *Scheduler) now() time.Time {
	return s.cfg.Now().UTC()
}

func (s *Scheduler) emit(evType EventType, data map[string]any) {
	if s.cfg.OnEvent == nil {
		return
	}
	s.cfg.OnEvent(Event{
		Type:    evType,
		SwarmID: s.store.SwarmID(),
		At:      s.now(),
		Data:    data,
	})
}

func (s *Scheduler) touchActivity(name string, at time.Time) {
	s.mu.Lock()
	s.lastActivity[name] = at
	s.mu.Unlock()
}

// Start launches the background wakeup worker loop and stall monitor ticker.
// Both goroutines exit cleanly when ctx is cancelled; call Wait to block until exit.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg.Add(2)
	s.mu.Unlock()

	go s.runWakeLoop(ctx)
	go s.runStallLoop(ctx)
}

// Wait blocks until the wakeup loop, stall monitor, and all in-flight turns exit.
func (s *Scheduler) Wait() {
	s.wg.Wait()
}

func (s *Scheduler) runWakeLoop(ctx context.Context) {
	defer s.wg.Done()
	for {
		s.dispatchPending(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.wakeCh:
		}
	}
}

func (s *Scheduler) dispatchPending(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	var toStart []string
	s.mu.Lock()
	if s.completed {
		s.mu.Unlock()
		return
	}
	remaining := make([]string, 0, len(s.queue))
	for _, name := range s.queue {
		if s.running[name] {
			remaining = append(remaining, name)
			continue
		}
		delete(s.queued, name)
		s.running[name] = true
		toStart = append(toStart, name)
		s.wg.Add(1)
	}
	s.queue = remaining
	s.mu.Unlock()

	for _, name := range toStart {
		memberName := name
		go func() {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.running, memberName)
				s.mu.Unlock()
				s.signalWake()
			}()
			_ = s.RunMemberTurn(ctx, memberName)
		}()
	}
}

func (s *Scheduler) signalWake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *Scheduler) runStallLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.cfg.StallCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.CheckStallOnce(ctx)
		}
	}
}

// Enqueue schedules non-killed, non-coordinator members for execution, deduplicating pending entries.
func (s *Scheduler) Enqueue(memberNames ...string) {
	if len(memberNames) == 0 {
		return
	}
	roster, err := s.store.LoadRoster()
	if err != nil || roster.Status != SwarmStatusActive {
		return
	}

	added := false
	s.mu.Lock()
	if s.completed {
		s.mu.Unlock()
		return
	}
	for _, raw := range memberNames {
		name := strings.TrimSpace(raw)
		if name == "" || strings.EqualFold(name, "coordinator") {
			continue
		}
		m, ok := roster.Members[name]
		if !ok || m == nil || m.Killed || m.State == StateKilled || m.Role == RoleCoordinator {
			continue
		}
		if s.queued[name] {
			continue
		}
		s.queued[name] = true
		s.queue = append(s.queue, name)
		added = true
	}
	s.mu.Unlock()

	if added {
		s.signalWake()
	}
}

func isCoordinatorBareDone(agent, text string) bool {
	if !strings.EqualFold(strings.TrimSpace(agent), "coordinator") {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(text)), "[done]")
}

// PostAndWake appends a message via Store.PostMessage, emits swarm_board_post,
// handles coordinator bare [done] completion, and enqueues any woken members.
func (s *Scheduler) PostAndWake(opts PostMessageOptions) (*BoardMessage, []string, error) {
	msg, woken, err := s.store.PostMessage(opts)
	if err != nil {
		return nil, nil, err
	}

	s.touchActivity(msg.Agent, msg.Time)

	postData := map[string]any{
		"swarm_id": s.store.SwarmID(),
		"seq":      msg.Seq,
		"agent":    msg.Agent,
		"channel":  msg.Channel,
		"mentions": msg.Mentions,
		"all":      msg.All,
	}
	if msg.Execution != nil && msg.Execution.FailoverFrom != "" {
		postData["failover_from"] = msg.Execution.FailoverFrom
	}
	s.emit(EventBoardPost, postData)

	if msg.Kind == KindPost && isCoordinatorBareDone(msg.Agent, msg.Text) {
		summary := strings.TrimSpace(msg.Text)
		if roster, rErr := s.store.LoadRoster(); rErr == nil {
			roster.Status = SwarmStatusCompleted
			roster.UpdatedAt = s.now()
			_ = s.store.SaveRoster(roster)
		}
		s.mu.Lock()
		s.completed = true
		s.queue = nil
		clear(s.queued)
		s.mu.Unlock()

		s.emit(EventCompleted, map[string]any{
			"swarm_id": s.store.SwarmID(),
			"status":   string(SwarmStatusCompleted),
			"summary":  summary,
		})
		return msg, []string{}, nil
	}

	if len(woken) > 0 {
		s.Enqueue(woken...)
	}
	return msg, woken, nil
}

// RunMemberTurn executes a single logical turn for member name with account-free
// failover, model escalation on verify_failed, and bounded retry budgets.
func (s *Scheduler) RunMemberTurn(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	roster, err := s.store.LoadRoster()
	if err != nil {
		return err
	}
	if roster.Status != SwarmStatusActive {
		return nil
	}
	member, ok := roster.Members[name]
	if !ok || member == nil || member.Killed || member.State == StateKilled || member.Role == RoleCoordinator {
		return nil
	}

	readRes, err := s.store.ReadMessages(ReadOptions{Viewer: name})
	if err != nil {
		return err
	}
	boardHead := readRes.Head

	var brief *BoardMessage
	var unread []BoardMessage
	for i := range readRes.Messages {
		msg := readRes.Messages[i]
		if member.BriefSeq > 0 && msg.Seq == member.BriefSeq {
			copied := msg
			brief = &copied
			continue
		}
		if msg.Seq > member.LastReadSeq && CountsUnread(msg) && !strings.EqualFold(msg.Agent, name) {
			unread = append(unread, msg)
		}
	}

	currentModel := member.Model
	if currentModel == "" {
		currentModel = roster.DefaultModel
	}
	workspaceDir := member.WorktreePath
	if strings.TrimSpace(workspaceDir) == "" {
		workspaceDir = roster.RepoPath
	}
	readOnly := member.Role == RoleVerifier || member.Role == RoleMonitor
	replyChannel := defaultReplyChannel(member)
	authorWorktreeDir := findAuthorWorktreeDir(roster, member, unread)

	type pendingFailover struct {
		fromProfile string
		reason      string
		model       string
		cooldownTTL string
	}

	var (
		attemptExcluded  []string
		rateLimitRetries int
		verifyRetries    int
		timeoutRetries   int
		prevFailure      *MemberFailure
		prevVerifyOutput string
		prevLogTail      string
		prevModel        string
		failoverFrom     string
		failoverReason   string
		lastProfile      string
		pendingFO        *pendingFailover
	)

	s.touchActivity(name, s.now())

	for {
		if err := ctx.Err(); err != nil {
			_ = s.store.UpdateMemberState(name, StateWaiting, lastProfile, "", prevFailure)
			s.emit(EventMemberState, map[string]any{
				"swarm_id":       s.store.SwarmID(),
				"name":           name,
				"state":          string(StateWaiting),
				"active_profile": lastProfile,
				"model":          currentModel,
				"task_id":        "",
			})
			return err
		}

		if err := s.enforceBudgetGate(name, roster, readRes.Messages, lastProfile, currentModel); err != nil {
			return err
		}

		memberCopy := *member
		memberCopy.Model = currentModel

		profile, _, electErr := s.router.Elect(&memberCopy, attemptExcluded)
		if electErr != nil {
			mf := &MemberFailure{
				Kind:    "quota",
				Message: electErr.Error(),
				At:      s.now(),
			}
			_ = s.store.UpdateMemberState(name, StateWaiting, lastProfile, "", mf)
			s.emit(EventMemberState, map[string]any{
				"swarm_id":       s.store.SwarmID(),
				"name":           name,
				"state":          string(StateWaiting),
				"active_profile": lastProfile,
				"model":          currentModel,
				"task_id":        "",
				"failure":        mf,
			})
			s.postSystemNotice(fmt.Sprintf("@coordinator [failure] %s has no eligible profile: %s", name, tailBytes(electErr.Error(), 500)))
			return electErr
		}

		if pendingFO != nil {
			foData := map[string]any{
				"swarm_id":     s.store.SwarmID(),
				"name":         name,
				"from_profile": pendingFO.fromProfile,
				"to_profile":   profile,
				"reason":       pendingFO.reason,
				"model":        pendingFO.model,
			}
			if pendingFO.cooldownTTL != "" {
				foData["cooldown_ttl"] = pendingFO.cooldownTTL
			}
			s.emit(EventFailover, foData)
			pendingFO = nil
		}

		_ = s.store.UpdateMemberState(name, StateWorking, profile, "", nil)
		s.touchActivity(name, s.now())
		s.emit(EventMemberState, map[string]any{
			"swarm_id":       s.store.SwarmID(),
			"name":           name,
			"state":          string(StateWorking),
			"active_profile": profile,
			"model":          currentModel,
			"task_id":        "",
		})

		prompt := SynthesizeTurnPrompt(PromptInput{
			Member:            &memberCopy,
			Brief:             brief,
			Unread:            unread,
			RepoRoot:          roster.RepoPath,
			AuthorWorktreeDir: authorWorktreeDir,
			PrevFailure:       prevFailure,
			PrevVerifyOutput:  prevVerifyOutput,
			PrevLogTail:       prevLogTail,
			PrevModel:         prevModel,
		})

		req := TurnRequest{
			SwarmID:       s.store.SwarmID(),
			MemberName:    name,
			Role:          member.Role,
			Profile:       profile,
			Model:         currentModel,
			AgentType:     member.AgentType,
			Prompt:        prompt,
			WorkspaceDir:  workspaceDir,
			WorkspaceMode: member.WorkspaceMode,
			Verify:        member.Verify,
			Paths:         slices.Clone(member.Paths),
			ReadOnly:      readOnly,
		}

		res, runErr := s.runner.RunTurn(ctx, req)
		now := s.now()
		s.touchActivity(name, now)
		if profile != "" {
			lastProfile = profile
		}

		effErr := res.Err
		if effErr == nil {
			effErr = runErr
		}
		combined := strings.TrimSpace(strings.Join([]string{res.LogTail, res.VerifyOutput, res.Output}, "\n"))

		if effErr == nil && res.FailureKind == "" {
			replyText := strings.TrimSpace(res.Output)
			if replyText == "" {
				replyText = fmt.Sprintf("@coordinator [done] %s completed turn.", name)
			}

			execMeta := &ExecutionMeta{
				TaskID:          res.TaskID,
				Profile:         profile,
				Model:           currentModel,
				AgentType:       member.AgentType,
				FailoverFrom:    failoverFrom,
				FailoverReason:  failoverReason,
				TokensUsed:      res.TokensUsed,
				CachedTokens:    res.CachedTokens,
				SessionID:       res.SessionID,
				DurationSeconds: res.DurationSeconds,
			}

			var artifacts []ArtifactRef
			if res.FilesChanged > 0 {
				artifacts = []ArtifactRef{{
					Type:         "diff_ref",
					TaskID:       res.TaskID,
					FilesChanged: res.FilesChanged,
					Additions:    res.Additions,
					Deletions:    res.Deletions,
				}}
			}

			_ = s.store.MarkRead(name, boardHead)
			_ = s.store.UpdateMemberState(name, StateWaiting, profile, "", nil)
			posted, _, pErr := s.PostAndWake(PostMessageOptions{
				Agent:     name,
				Channel:   replyChannel,
				Text:      replyText,
				Kind:      KindPost,
				Execution: execMeta,
				Handoff:   res.Handoff,
				Artifacts: artifacts,
			})
			histSeq := boardHead
			if pErr == nil && posted != nil {
				histSeq = posted.Seq
			}
			_ = s.store.RecordAccountHistory(name, AccountHistoryEntry{
				Seq:     histSeq,
				TaskID:  res.TaskID,
				Profile: profile,
				Model:   currentModel,
				Outcome: "completed",
				At:      now,
			})
			s.emit(EventMemberState, map[string]any{
				"swarm_id":       s.store.SwarmID(),
				"name":           name,
				"state":          string(StateWaiting),
				"active_profile": profile,
				"model":          currentModel,
				"task_id":        res.TaskID,
			})
			return nil
		}

		kind := res.FailureKind
		if quota.IsQuotaExhaustionError(effErr, combined) {
			kind = "rate_limited"
		} else if kind == "" {
			kind = dispatch.ClassifySubtaskFailure(dispatch.SubtaskResult{
				TaskID:               res.TaskID,
				Profile:              profile,
				Status:               dispatch.StatusFailed,
				ExitCode:             res.ExitCode,
				VerificationExitCode: res.VerifyExitCode,
				VerificationOutput:   res.VerifyOutput,
				LogTail:              res.LogTail,
				Diff:                 res.Diff,
				Error:                errorString(effErr),
			})
		}

		_ = s.store.RecordAccountHistory(name, AccountHistoryEntry{
			Seq:     boardHead,
			TaskID:  res.TaskID,
			Profile: profile,
			Model:   currentModel,
			Outcome: kind,
			At:      now,
		})
		if kind != FailureScopeViolation && profile != "" && !slices.Contains(attemptExcluded, profile) {
			attemptExcluded = append(attemptExcluded, profile)
		}

		msg := formatFailureMessage(kind, effErr, res)
		mf := &MemberFailure{
			Kind:    kind,
			Message: msg,
			At:      now,
			TaskID:  res.TaskID,
		}

		switch kind {
		case "rate_limited":
			ttlText := combined
			if effErr != nil {
				ttlText += "\n" + effErr.Error()
			}
			ttl := quota.ParseQuotaResetDuration(ttlText, s.cfg.CooldownFallback)
			if profile != "" {
				s.router.RecordCooldown(profile, ttl)
			}
			if rateLimitRetries < s.cfg.MaxRateLimitRetries {
				rateLimitRetries++
				prevModel = currentModel
				prevFailure = mf
				prevVerifyOutput = res.VerifyOutput
				prevLogTail = res.LogTail
				failoverFrom = profile
				failoverReason = "rate_limited"
				// Do NOT escalate model tier on rate limit.
				pendingFO = &pendingFailover{
					fromProfile: profile,
					reason:      "rate_limited",
					model:       currentModel,
					cooldownTTL: ttl.String(),
				}
				continue
			}

		case "verify_failed":
			if verifyRetries < s.cfg.MaxVerifyRetries {
				verifyRetries++
				prevModel = currentModel
				prevFailure = mf
				prevVerifyOutput = res.VerifyOutput
				prevLogTail = res.LogTail
				failoverFrom = profile
				failoverReason = "verify_failed"
				if nextModel, escalated := quota.EscalateModel(currentModel); escalated {
					currentModel = nextModel
				}
				pendingFO = &pendingFailover{
					fromProfile: profile,
					reason:      "verify_failed",
					model:       currentModel,
				}
				continue
			}

		case FailureScopeViolation:
			if verifyRetries < s.cfg.MaxVerifyRetries {
				verifyRetries++
				prevModel = currentModel
				prevFailure = mf
				prevVerifyOutput = res.VerifyOutput
				prevLogTail = res.LogTail
				// Do NOT escalate model tier on scope violation.
				continue
			}

		case "timeout", "empty_diff":
			if timeoutRetries < s.cfg.MaxTimeoutRetries {
				timeoutRetries++
				prevModel = currentModel
				prevFailure = mf
				prevVerifyOutput = res.VerifyOutput
				prevLogTail = res.LogTail
				failoverFrom = profile
				failoverReason = kind
				pendingFO = &pendingFailover{
					fromProfile: profile,
					reason:      kind,
					model:       currentModel,
				}
				continue
			}
		}

		// Terminal failure for this turn: persist failure state and alert @coordinator.
		_ = s.store.UpdateMemberState(name, StateWaiting, lastProfile, "", mf)
		s.emit(EventMemberState, map[string]any{
			"swarm_id":       s.store.SwarmID(),
			"name":           name,
			"state":          string(StateWaiting),
			"active_profile": lastProfile,
			"model":          currentModel,
			"task_id":        res.TaskID,
			"failure":        mf,
		})
		s.postSystemNotice(fmt.Sprintf("@coordinator [failure] %s failed (%s): %s", name, kind, tailBytes(msg, 500)))
		if effErr != nil {
			return effErr
		}
		return fmt.Errorf("member %s turn failed (%s): %s", name, kind, msg)
	}
}

func (s *Scheduler) enforceBudgetGate(name string, roster *Roster, fallbackMsgs []BoardMessage, lastProfile, currentModel string) error {
	if roster == nil || roster.Budget == nil {
		return nil
	}
	budgetRoster := roster
	if freshRoster, err := s.store.LoadRoster(); err == nil && freshRoster.Budget != nil {
		budgetRoster = freshRoster
	}
	budgetMsgs := fallbackMsgs
	if allRes, err := s.store.ReadMessages(ReadOptions{}); err == nil {
		budgetMsgs = allRes.Messages
	}
	usage := ComputeBudgetUsage(budgetRoster, budgetMsgs)
	breachKind, reason := CheckBudget(*budgetRoster.Budget, usage, name)
	if breachKind == "" {
		return nil
	}

	mf := &MemberFailure{
		Kind:    FailureBudgetExceeded,
		Message: reason,
		At:      s.now(),
	}
	_ = s.store.UpdateMemberState(name, StateWaiting, lastProfile, "", mf)
	s.emit(EventMemberState, map[string]any{
		"swarm_id":       s.store.SwarmID(),
		"name":           name,
		"state":          string(StateWaiting),
		"active_profile": lastProfile,
		"model":          currentModel,
		"task_id":        "",
		"failure":        mf,
	})
	s.postSystemNotice(fmt.Sprintf("@coordinator [%s] %s stopped: %s", FailureBudgetExceeded, name, tailBytes(reason, 500)))
	return errors.New(reason)
}

func findAuthorWorktreeDir(roster *Roster, member *Member, unread []BoardMessage) string {
	if roster == nil || member == nil || member.Role != RoleVerifier {
		return ""
	}
	for i := len(unread) - 1; i >= 0; i-- {
		msg := unread[i]
		if msg.Kind != KindPost {
			continue
		}
		author, ok := roster.Members[msg.Agent]
		if !ok || author == nil {
			for k, m := range roster.Members {
				if strings.EqualFold(k, msg.Agent) {
					author = m
					ok = m != nil
					break
				}
			}
		}
		if !ok || author.Role == RoleVerifier {
			continue
		}
		if strings.TrimSpace(author.WorktreePath) != "" {
			return author.WorktreePath
		}
	}
	return ""
}

func (s *Scheduler) postSystemNotice(text string) {
	msg, _, err := s.store.PostMessage(PostMessageOptions{
		Agent:   "monitor",
		Channel: MainChannel,
		Text:    text,
		Kind:    KindSystem,
	})
	if err != nil {
		return
	}
	s.emit(EventBoardPost, map[string]any{
		"swarm_id": s.store.SwarmID(),
		"seq":      msg.Seq,
		"agent":    msg.Agent,
		"channel":  msg.Channel,
		"mentions": msg.Mentions,
		"all":      msg.All,
	})
}

func defaultReplyChannel(m *Member) string {
	for _, ch := range m.Channels {
		if ch != "" && ch != AllChannels && !strings.EqualFold(ch, MainChannel) {
			return ch
		}
	}
	return MainChannel
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func formatFailureMessage(kind string, err error, res TurnResult) string {
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		return strings.TrimSpace(err.Error())
	}
	if strings.TrimSpace(res.VerifyOutput) != "" {
		return tailBytes(strings.TrimSpace(res.VerifyOutput), MaxFailureTailBytes)
	}
	if strings.TrimSpace(res.LogTail) != "" {
		return tailBytes(strings.TrimSpace(res.LogTail), MaxFailureTailBytes)
	}
	return kind
}

func isMonitorSystemNotice(msg BoardMessage) bool {
	return msg.Kind == KindSystem && (strings.EqualFold(msg.Agent, "monitor") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(msg.Text)), "@coordinator [stall]"))
}

// CheckStallOnce inspects roster and board state for stuck workers (> StuckThreshold)
// or collective stalls (all non-killed members waiting/stopped with unread or pending wakeups).
// It posts a KindSystem [stall] alert to @coordinator while honoring StallAlertCooldown and MaxStallAlerts.
func (s *Scheduler) CheckStallOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	if s.completed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	roster, err := s.store.LoadRoster()
	if err != nil || roster.Status != SwarmStatusActive {
		return
	}

	readRes, err := s.store.ReadMessages(ReadOptions{})
	if err != nil {
		return
	}

	// Filter out monitor system alerts so posting an alert never changes the stall signature
	// or creates phantom unread messages for waiting workers.
	msgs := make([]BoardMessage, 0, len(readRes.Messages))
	nonStallHead := 0
	for _, msg := range readRes.Messages {
		if msg.Kind == KindPost && isCoordinatorBareDone(msg.Agent, msg.Text) {
			s.mu.Lock()
			s.completed = true
			s.mu.Unlock()
			return
		}
		if isMonitorSystemNotice(msg) {
			continue
		}
		msgs = append(msgs, msg)
		if msg.Seq > nonStallHead {
			nonStallHead = msg.Seq
		}
	}

	registry := ChannelRegistry(msgs)
	if len(registry) == 0 && len(roster.Channels) > 0 {
		registry = roster.Channels
	}

	now := s.now()
	s.mu.Lock()
	activitySnap := make(map[string]time.Time, len(s.lastActivity))
	for k, v := range s.lastActivity {
		activitySnap[k] = v
	}
	queuedSnap := make(map[string]bool, len(s.queued))
	for k, v := range s.queued {
		queuedSnap[k] = v
	}
	s.mu.Unlock()

	var stuckMembers []string
	var stalledMembers []string
	anyWorking := false

	for _, m := range roster.Members {
		if m == nil || m.Killed || m.State == StateKilled {
			continue
		}
		if m.State == StateWorking {
			anyWorking = true
			last := activitySnap[m.Name]
			if last.IsZero() {
				last = roster.UpdatedAt
			}
			if !last.IsZero() && now.Sub(last) > s.cfg.StuckThreshold {
				stuckMembers = append(stuckMembers, m.Name)
			}
			continue
		}
		if m.Role == RoleCoordinator {
			continue
		}
		unread := VisibleUnreadCount(m.Name, m.Role, m.Channels, msgs, m.LastReadSeq, registry)
		if unread > 0 || queuedSnap[m.Name] {
			stalledMembers = append(stalledMembers, m.Name)
		}
	}

	collectiveStall := !anyWorking && len(stalledMembers) > 0
	if len(stuckMembers) == 0 && !collectiveStall {
		s.mu.Lock()
		s.stallSig = ""
		s.stallAlerts = 0
		s.lastStallAlert = time.Time{}
		s.mu.Unlock()
		return
	}

	sort.Strings(stuckMembers)
	sort.Strings(stalledMembers)
	sig := fmt.Sprintf("head=%d|stuck=%s|stalled=%s", nonStallHead, strings.Join(stuckMembers, ","), strings.Join(stalledMembers, ","))

	s.mu.Lock()
	if sig != s.stallSig {
		s.stallSig = sig
		s.stallAlerts = 0
		s.lastStallAlert = time.Time{}
	}
	if s.stallAlerts >= s.cfg.MaxStallAlerts {
		s.mu.Unlock()
		return
	}
	if !s.lastStallAlert.IsZero() && now.Sub(s.lastStallAlert) < s.cfg.StallAlertCooldown {
		s.mu.Unlock()
		return
	}
	s.stallAlerts++
	alertNum := s.stallAlerts
	s.lastStallAlert = now
	s.mu.Unlock()

	var reasons []string
	if len(stuckMembers) > 0 {
		reasons = append(reasons, fmt.Sprintf("stuck workers (> %s): %s", s.cfg.StuckThreshold, strings.Join(stuckMembers, ", ")))
	}
	if collectiveStall {
		reasons = append(reasons, fmt.Sprintf("collective stall with unread/pending wakeups: %s", strings.Join(stalledMembers, ", ")))
	}
	reason := strings.Join(reasons, "; ")

	s.postSystemNotice(fmt.Sprintf("@coordinator [stall] (%d/%d) %s", alertNum, s.cfg.MaxStallAlerts, reason))

	if len(stuckMembers) > 0 {
		for _, mName := range stuckMembers {
			m := roster.Members[mName]
			s.emit(EventMemberState, map[string]any{
				"swarm_id":       s.store.SwarmID(),
				"name":           mName,
				"state":          "stuck",
				"active_profile": m.ActiveProfile,
				"model":          m.Model,
				"task_id":        m.ActiveTaskID,
				"reason":         reason,
			})
		}
	} else {
		s.emit(EventMemberState, map[string]any{
			"swarm_id":        s.store.SwarmID(),
			"name":            "coordinator",
			"state":           "stalled",
			"stalled_members": stalledMembers,
			"reason":          reason,
		})
	}
}

package swarm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
)

type fakeTurnRunner struct {
	mu    sync.Mutex
	calls []TurnRequest
	fn    func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error)
}

func (r *fakeTurnRunner) RunTurn(ctx context.Context, req TurnRequest) (TurnResult, error) {
	r.mu.Lock()
	idx := len(r.calls)
	r.calls = append(r.calls, req)
	fn := r.fn
	r.mu.Unlock()
	return fn(ctx, req, idx)
}

func (r *fakeTurnRunner) getCalls() []TurnRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]TurnRequest, len(r.calls))
	copy(out, r.calls)
	return out
}

func setupTestSwarm(t *testing.T) (*Store, string) {
	t.Helper()
	repoDir := t.TempDir()
	roster, err := Create(CreateSwarmOptions{
		ID:           "swm-test-sched",
		Title:        "Scheduler Test",
		RepoPath:     repoDir,
		DefaultModel: "gemini-3.8-flash-low",
	})
	if err != nil {
		t.Fatalf("Create swarm: %v", err)
	}
	store, err := Open(repoDir, roster.ID)
	if err != nil {
		t.Fatalf("Open swarm: %v", err)
	}
	return store, repoDir
}

func TestScheduler_RateLimitFailoverSameModel(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:          "parser",
		Role:          RoleWorker,
		Brief:         "Fix parser bug",
		Model:         "gemini-3.8-flash-low",
		ProfilePolicy: PolicyAuto,
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	sel := newFakeProfileSelector("dev-a", "dev-b")
	router := NewAccountRouter(sel)
	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			if req.Profile == "dev-a" {
				return TurnResult{
					TaskID:      "tsk-a",
					ExitCode:    1,
					LogTail:     "HTTP 429 RESOURCE_EXHAUSTED. Resets in 2m",
					FailureKind: "rate_limited",
					Err:         errors.New("rate limited"),
				}, errors.New("rate limited")
			}
			return TurnResult{
				TaskID:          "tsk-b",
				Output:          "@coordinator [done] Fixed parser bug.",
				ExitCode:        0,
				DurationSeconds: 1.5,
			}, nil
		},
	}

	var eventsMu sync.Mutex
	var events []Event
	sched, err := NewScheduler(SchedulerConfig{
		Store:  store,
		Router: router,
		Runner: runner,
		OnEvent: func(ev Event) {
			eventsMu.Lock()
			events = append(events, ev)
			eventsMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	if err := sched.RunMemberTurn(context.Background(), "parser"); err != nil {
		t.Fatalf("RunMemberTurn failed: %v", err)
	}

	// Verify cooldown recorded with parsed TTL (2m) for dev-a.
	sel.mu.Lock()
	cd := sel.cooldown["dev-a"]
	sel.mu.Unlock()
	if cd != 2*time.Minute {
		t.Fatalf("expected dev-a cooldown 2m, got %v", cd)
	}

	calls := runner.getCalls()
	if len(calls) != 2 {
		t.Fatalf("expected 2 turn attempts, got %d", len(calls))
	}
	if calls[0].Profile != "dev-a" || calls[1].Profile != "dev-b" {
		t.Fatalf("expected profiles [dev-a, dev-b], got [%s, %s]", calls[0].Profile, calls[1].Profile)
	}
	if calls[0].Model != "gemini-3.8-flash-low" || calls[1].Model != "gemini-3.8-flash-low" {
		t.Fatalf("expected NO model escalation on rate limit, got [%s, %s]", calls[0].Model, calls[1].Model)
	}

	// Verify board message carries ExecutionMeta with FailoverFrom == "dev-a".
	msgs, err := store.ReadMessages(ReadOptions{})
	if err != nil {
		t.Fatalf("ReadMessages: %v", err)
	}
	var foundReply *BoardMessage
	for i := range msgs.Messages {
		if msgs.Messages[i].Agent == "parser" {
			foundReply = &msgs.Messages[i]
		}
	}
	if foundReply == nil || foundReply.Execution == nil {
		t.Fatalf("expected parser reply with ExecutionMeta")
	}
	if foundReply.Execution.FailoverFrom != "dev-a" {
		t.Fatalf("expected FailoverFrom=dev-a, got %q", foundReply.Execution.FailoverFrom)
	}
	if foundReply.Execution.FailoverReason != "rate_limited" {
		t.Fatalf("expected FailoverReason=rate_limited, got %q", foundReply.Execution.FailoverReason)
	}

	// Verify swarm_failover event emitted.
	eventsMu.Lock()
	sawFailover := false
	for _, ev := range events {
		if ev.Type == EventFailover && ev.Data["from_profile"] == "dev-a" && ev.Data["to_profile"] == "dev-b" {
			sawFailover = true
		}
	}
	eventsMu.Unlock()
	if !sawFailover {
		t.Fatalf("expected swarm_failover event dev-a -> dev-b, got %+v", events)
	}

	// Verify account_history records both attempts.
	roster, err := store.LoadRoster()
	if err != nil {
		t.Fatalf("LoadRoster: %v", err)
	}
	hist := roster.Members["parser"].AccountHistory
	if len(hist) != 2 {
		t.Fatalf("expected 2 account_history entries, got %d (%+v)", len(hist), hist)
	}
	if hist[0].Profile != "dev-a" || hist[0].Outcome != "rate_limited" {
		t.Fatalf("unexpected hist[0]: %+v", hist[0])
	}
	if hist[1].Profile != "dev-b" || hist[1].Outcome != "completed" {
		t.Fatalf("unexpected hist[1]: %+v", hist[1])
	}
}

func TestScheduler_VerifyFailureEscalatesModel(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:   "fixer",
		Role:   RoleWorker,
		Brief:  "Fix failing test",
		Model:  "gemini-3.8-flash-low",
		Verify: "go test ./...",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	sel := newFakeProfileSelector("dev-a", "dev-b")
	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			if callIdx == 0 {
				return TurnResult{
					TaskID:         "tsk-v1",
					ExitCode:       0,
					VerifyExitCode: 1,
					VerifyOutput:   "FAIL TestWidget: expected 42 got 0",
					FailureKind:    "verify_failed",
					Err:            errors.New("verification failed"),
				}, errors.New("verification failed")
			}
			return TurnResult{
				TaskID:   "tsk-v2",
				Output:   "@coordinator [done] Tests pass.",
				ExitCode: 0,
			}, nil
		},
	}

	sched, err := NewScheduler(SchedulerConfig{
		Store:  store,
		Router: NewAccountRouter(sel),
		Runner: runner,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	if err := sched.RunMemberTurn(context.Background(), "fixer"); err != nil {
		t.Fatalf("RunMemberTurn failed: %v", err)
	}

	calls := runner.getCalls()
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(calls))
	}
	if calls[0].Model != "gemini-3.8-flash-low" {
		t.Fatalf("expected initial model gemini-3.8-flash-low, got %q", calls[0].Model)
	}
	if calls[1].Model != "gemini-3.8-flash-medium" {
		t.Fatalf("expected escalated model gemini-3.8-flash-medium, got %q", calls[1].Model)
	}
	if !strings.Contains(calls[1].Prompt, "FAIL TestWidget: expected 42 got 0") {
		t.Fatalf("expected prior verify output in retry prompt:\n%s", calls[1].Prompt)
	}
	if calls[1].Profile != "dev-b" {
		t.Fatalf("expected failed profile excluded on verify retry, got %q", calls[1].Profile)
	}
}

func TestScheduler_TimeoutExhaustionNotifiesCoordinator(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "slow",
		Role:  RoleWorker,
		Brief: "Do work",
		Model: "gemini-3.8-flash-low",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	sel := newFakeProfileSelector("dev-a", "dev-b", "dev-c")
	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			return TurnResult{
				TaskID:      "tsk-to",
				FailureKind: "timeout",
				LogTail:     "context deadline exceeded",
				Err:         errors.New("context deadline exceeded"),
			}, errors.New("context deadline exceeded")
		},
	}

	sched, err := NewScheduler(SchedulerConfig{
		Store:             store,
		Router:            NewAccountRouter(sel),
		Runner:            runner,
		MaxTimeoutRetries: 1,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	err = sched.RunMemberTurn(context.Background(), "slow")
	if err == nil {
		t.Fatalf("expected error after timeout retry exhaustion")
	}

	if got := len(runner.getCalls()); got != 2 {
		t.Fatalf("expected 2 attempts (initial + 1 retry), got %d", got)
	}

	roster, _ := store.LoadRoster()
	m := roster.Members["slow"]
	if m.Failure == nil || m.Failure.Kind != "timeout" {
		t.Fatalf("expected recorded timeout failure, got %+v", m.Failure)
	}
	if m.State != StateWaiting {
		t.Fatalf("expected member state waiting after failure, got %q", m.State)
	}

	msgs, _ := store.ReadMessages(ReadOptions{})
	foundNotice := false
	for _, msg := range msgs.Messages {
		if msg.Kind == KindSystem && strings.Contains(msg.Text, "@coordinator [failure]") && strings.Contains(msg.Text, "timeout") {
			foundNotice = true
		}
	}
	if !foundNotice {
		t.Fatalf("expected system failure notice addressed to @coordinator")
	}
}

func TestScheduler_StallDetectorCollectiveCooldownCapResetAndDone(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "alpha",
		Role:  RoleWorker,
		Brief: "Initial brief",
		Model: "gemini-3.8-flash-low",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	now := time.Date(2026, 12, 25, 22, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}

	sched, err := NewScheduler(SchedulerConfig{
		Store:              store,
		Router:             NewAccountRouter(newFakeProfileSelector("dev-a")),
		Runner:             &fakeTurnRunner{fn: func(context.Context, TurnRequest, int) (TurnResult, error) { return TurnResult{}, nil }},
		StallAlertCooldown: 10 * time.Minute,
		MaxStallAlerts:     3,
		Now:                clock,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	countStallAlerts := func() int {
		res, _ := store.ReadMessages(ReadOptions{})
		n := 0
		for _, msg := range res.Messages {
			if msg.Kind == KindSystem && strings.Contains(msg.Text, "@coordinator [stall]") {
				n++
			}
		}
		return n
	}

	// First check detects collective stall (alpha has unread brief #1).
	sched.CheckStallOnce(context.Background())
	if c := countStallAlerts(); c != 1 {
		t.Fatalf("expected 1 stall alert, got %d", c)
	}

	// Within cooldown: no second alert.
	advance(5 * time.Minute)
	sched.CheckStallOnce(context.Background())
	if c := countStallAlerts(); c != 1 {
		t.Fatalf("expected cooldown to suppress alert, got %d", c)
	}

	// Emit up to MaxStallAlerts = 3.
	advance(6 * time.Minute)
	sched.CheckStallOnce(context.Background())
	advance(11 * time.Minute)
	sched.CheckStallOnce(context.Background())
	if c := countStallAlerts(); c != 3 {
		t.Fatalf("expected 3 stall alerts, got %d", c)
	}

	// Fourth check capped at 3.
	advance(11 * time.Minute)
	sched.CheckStallOnce(context.Background())
	if c := countStallAlerts(); c != 3 {
		t.Fatalf("expected MaxStallAlerts cap at 3, got %d", c)
	}

	// Progress (new non-system message) resets stall counter and allows alerting again.
	if _, _, err := store.PostMessage(PostMessageOptions{Agent: "coordinator", Text: "@alpha ping"}); err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	sched.CheckStallOnce(context.Background())
	if c := countStallAlerts(); c != 4 {
		t.Fatalf("expected stall counter reset on board progress, got %d", c)
	}

	// Bare [done] from coordinator marks swarm completed and silences stall monitor.
	if _, _, err := sched.PostAndWake(PostMessageOptions{Agent: "coordinator", Text: "[done] all finished"}); err != nil {
		t.Fatalf("PostAndWake done: %v", err)
	}
	advance(20 * time.Minute)
	sched.CheckStallOnce(context.Background())
	if c := countStallAlerts(); c != 4 {
		t.Fatalf("expected stall monitor silent after bare [done], got %d", c)
	}
}

func TestScheduler_StallDetectorStuckWorker(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "busy",
		Role:  RoleWorker,
		Brief: "Long task",
		Model: "gemini-3.8-flash-low",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	base := time.Date(2026, 12, 25, 22, 0, 0, 0, time.UTC)
	now := base
	sched, err := NewScheduler(SchedulerConfig{
		Store:          store,
		Router:         NewAccountRouter(newFakeProfileSelector("dev-a")),
		Runner:         &fakeTurnRunner{fn: func(context.Context, TurnRequest, int) (TurnResult, error) { return TurnResult{}, nil }},
		StuckThreshold: 10 * time.Minute,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	if err := store.UpdateMemberState("busy", StateWorking, "dev-a", "tsk-1", nil); err != nil {
		t.Fatalf("UpdateMemberState: %v", err)
	}
	sched.touchActivity("busy", base)

	// Not stuck yet at +5m.
	now = base.Add(5 * time.Minute)
	sched.CheckStallOnce(context.Background())
	res, _ := store.ReadMessages(ReadOptions{})
	for _, m := range res.Messages {
		if m.Kind == KindSystem && strings.Contains(m.Text, "[stall]") {
			t.Fatalf("did not expect stuck alert at +5m: %s", m.Text)
		}
	}

	// Stuck at +11m.
	now = base.Add(11 * time.Minute)
	sched.CheckStallOnce(context.Background())
	res, _ = store.ReadMessages(ReadOptions{})
	found := false
	for _, m := range res.Messages {
		if m.Kind == KindSystem && strings.Contains(m.Text, "stuck workers") && strings.Contains(m.Text, "busy") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected stuck worker alert for busy")
	}
}

func TestScheduler_ConcurrentWakeupsAndCleanCancel(t *testing.T) {
	store, _ := setupTestSwarm(t)
	for _, name := range []string{"w1", "w2", "w3"} {
		if _, _, err := store.AddMember(AddMemberOptions{
			Name:          name,
			Role:          RoleWorker,
			Brief:         "Work on slice",
			Model:         "gemini-3.8-flash-low",
			ProfilePolicy: PolicyPoolRoundRobin,
		}); err != nil {
			t.Fatalf("AddMember %s: %v", name, err)
		}
	}

	var ran atomic.Int32
	done := make(chan struct{})
	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			if ran.Add(1) == 3 {
				close(done)
			}
			return TurnResult{
				TaskID:   "tsk-" + req.MemberName,
				Output:   "@coordinator [done] finished " + req.MemberName,
				ExitCode: 0,
			}, nil
		},
	}

	sched, err := NewScheduler(SchedulerConfig{
		Store:              store,
		Router:             NewAccountRouter(newFakeProfileSelector("p1", "p2", "p3")),
		Runner:             runner,
		StallCheckInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sched.Start(ctx)

	// Duplicate enqueue calls + coordinator should be deduplicated/ignored.
	sched.Enqueue("w1", "w2", "coordinator", "w1", "w3", "w2")

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for concurrent workers (ran=%d)", ran.Load())
	}

	cancel()
	sched.Wait()

	if got := ran.Load(); got != 3 {
		t.Fatalf("expected each worker to run once (3 total), got %d", got)
	}
}

func TestScheduler_BudgetBreachHaltsBeforeRunner(t *testing.T) {
	repoDir := t.TempDir()
	roster, err := Create(CreateSwarmOptions{
		ID:           "swm-budget-halt",
		Title:        "Budget Gate Test",
		RepoPath:     repoDir,
		DefaultModel: "gemini-3.8-flash-low",
		Budget: &BudgetConfig{
			MaxTotalTokens:    100,
			MaxTurnsPerMember: 2,
		},
	})
	if err != nil {
		t.Fatalf("Create swarm: %v", err)
	}
	store, err := Open(repoDir, roster.ID)
	if err != nil {
		t.Fatalf("Open swarm: %v", err)
	}
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "worker-1",
		Role:  RoleWorker,
		Brief: "Do bounded work",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	// Prior post already consumed >= MaxTotalTokens.
	if _, _, err := store.PostMessage(PostMessageOptions{
		Agent: "worker-1",
		Text:  "first attempt",
		Execution: &ExecutionMeta{
			TokensUsed: 120,
		},
	}); err != nil {
		t.Fatalf("PostMessage: %v", err)
	}

	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			t.Fatalf("runner should not be called when budget is already breached")
			return TurnResult{}, nil
		},
	}

	var eventsMu sync.Mutex
	var events []Event
	sched, err := NewScheduler(SchedulerConfig{
		Store:  store,
		Router: NewAccountRouter(newFakeProfileSelector("dev-a", "dev-b")),
		Runner: runner,
		OnEvent: func(ev Event) {
			eventsMu.Lock()
			events = append(events, ev)
			eventsMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	err = sched.RunMemberTurn(context.Background(), "worker-1")
	if err == nil {
		t.Fatalf("expected budget breach error")
	}
	if got := len(runner.getCalls()); got != 0 {
		t.Fatalf("expected 0 runner calls on budget breach, got %d", got)
	}

	loaded, err := store.LoadRoster()
	if err != nil {
		t.Fatalf("LoadRoster: %v", err)
	}
	mf := loaded.Members["worker-1"].Failure
	if mf == nil || mf.Kind != FailureBudgetExceeded {
		t.Fatalf("expected MemberFailure kind=%q, got %+v", FailureBudgetExceeded, mf)
	}

	eventsMu.Lock()
	sawFailover := false
	sawBudgetFailureEvent := false
	for _, ev := range events {
		if ev.Type == EventFailover {
			sawFailover = true
		}
		if ev.Type == EventMemberState && ev.Data["name"] == "worker-1" {
			if f, ok := ev.Data["failure"].(*MemberFailure); ok && f != nil && f.Kind == FailureBudgetExceeded {
				sawBudgetFailureEvent = true
			}
		}
	}
	eventsMu.Unlock()

	if sawFailover {
		t.Fatalf("expected no failover event on budget breach")
	}
	if !sawBudgetFailureEvent {
		t.Fatalf("expected EventMemberState with FailureBudgetExceeded, got %+v", events)
	}

	msgs, err := store.ReadMessages(ReadOptions{})
	if err != nil {
		t.Fatalf("ReadMessages: %v", err)
	}
	foundNotice := false
	for _, msg := range msgs.Messages {
		if msg.Kind == KindSystem && strings.Contains(msg.Text, "@coordinator [budget_exceeded]") {
			foundNotice = true
		}
	}
	if !foundNotice {
		t.Fatalf("expected system notice @coordinator [budget_exceeded], got %+v", msgs.Messages)
	}
}

func TestScheduler_BudgetBreachHaltsBeforeRetry(t *testing.T) {
	repoDir := t.TempDir()
	roster, err := Create(CreateSwarmOptions{
		ID:           "swm-budget-retry",
		Title:        "Budget Retry Gate Test",
		RepoPath:     repoDir,
		DefaultModel: "gemini-3.8-flash-low",
		Budget: &BudgetConfig{
			MaxTotalTokens: 100,
		},
	})
	if err != nil {
		t.Fatalf("Create swarm: %v", err)
	}
	store, err := Open(repoDir, roster.ID)
	if err != nil {
		t.Fatalf("Open swarm: %v", err)
	}
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "worker-1",
		Role:  RoleWorker,
		Brief: "Do work",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			if callIdx == 0 {
				// Simulate sibling posting token usage while worker-1 was running.
				if _, _, err := store.PostMessage(PostMessageOptions{
					Agent:     "worker-2",
					Text:      "completed sibling slice",
					Execution: &ExecutionMeta{TokensUsed: 150},
				}); err != nil {
					t.Fatalf("PostMessage sibling: %v", err)
				}
				return TurnResult{
					TaskID:      "tsk-1",
					FailureKind: "rate_limited",
					LogTail:     "HTTP 429 rate limit",
					Err:         errors.New("rate limited"),
				}, errors.New("rate limited")
			}
			t.Fatalf("runner should not retry once budget is breached")
			return TurnResult{}, nil
		},
	}

	var eventsMu sync.Mutex
	var events []Event
	sched, err := NewScheduler(SchedulerConfig{
		Store:  store,
		Router: NewAccountRouter(newFakeProfileSelector("dev-a", "dev-b")),
		Runner: runner,
		OnEvent: func(ev Event) {
			eventsMu.Lock()
			events = append(events, ev)
			eventsMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	err = sched.RunMemberTurn(context.Background(), "worker-1")
	if err == nil {
		t.Fatalf("expected budget breach error before retry")
	}
	if got := len(runner.getCalls()); got != 1 {
		t.Fatalf("expected exactly 1 runner call before retry halt, got %d", got)
	}

	eventsMu.Lock()
	for _, ev := range events {
		if ev.Type == EventFailover {
			t.Fatalf("expected no failover event when budget halts retry")
		}
	}
	eventsMu.Unlock()
}

func TestScheduler_ScopeViolationRetriesWithoutEscalatingModel(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "scoped",
		Role:  RoleWorker,
		Brief: "Edit only allowed file",
		Model: "gemini-3.8-flash-low",
		Paths: []string{"allowed.go"},
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	sel := newFakeProfileSelector("dev-a")
	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			if callIdx == 0 {
				return TurnResult{
					TaskID:       "tsk-s1",
					ExitCode:     0,
					VerifyOutput: "Out-of-scope modifications reverted:\n- secret.txt (??): deleted",
					FailureKind:  FailureScopeViolation,
					Err:          errors.New("scope guardrail violation: 1 out-of-scope file(s) reverted"),
				}, errors.New("scope guardrail violation")
			}
			return TurnResult{
				TaskID: "tsk-s2",
				Output: "@coordinator [done] Edited only allowed.go.",
			}, nil
		},
	}

	sched, err := NewScheduler(SchedulerConfig{
		Store:            store,
		Router:           NewAccountRouter(sel),
		Runner:           runner,
		MaxVerifyRetries: 2,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	if err := sched.RunMemberTurn(context.Background(), "scoped"); err != nil {
		t.Fatalf("RunMemberTurn failed: %v", err)
	}

	calls := runner.getCalls()
	if len(calls) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(calls))
	}
	if calls[0].Model != "gemini-3.8-flash-low" || calls[1].Model != "gemini-3.8-flash-low" {
		t.Fatalf("expected NO model escalation on scope violation, got [%s, %s]", calls[0].Model, calls[1].Model)
	}
	if !strings.Contains(calls[1].Prompt, "secret.txt (??): deleted") {
		t.Fatalf("expected scope violation feedback in retry prompt:\n%s", calls[1].Prompt)
	}
}

func TestScheduler_PersistsCachedTokensSessionIDAndHandoff(t *testing.T) {
	store, _ := setupTestSwarm(t)
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "writer",
		Role:  RoleWorker,
		Brief: "Write feature",
		Model: "gemini-3.8-flash-low",
	}); err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			return TurnResult{
				TaskID:       "tsk-h1",
				Output:       "@coordinator [done] Implemented feature cleanly.",
				TokensUsed:   420,
				CachedTokens: 180,
				SessionID:    "sess-xyz-99",
				Handoff: &Handoff{
					Status:  HandoffDone,
					Verdict: VerdictPass,
					Summary: "Implemented feature cleanly.",
				},
				DurationSeconds: 2.3,
			}, nil
		},
	}

	sched, err := NewScheduler(SchedulerConfig{
		Store:  store,
		Router: NewAccountRouter(newFakeProfileSelector("dev-a")),
		Runner: runner,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	if err := sched.RunMemberTurn(context.Background(), "writer"); err != nil {
		t.Fatalf("RunMemberTurn failed: %v", err)
	}

	res, err := store.ReadMessages(ReadOptions{})
	if err != nil {
		t.Fatalf("ReadMessages: %v", err)
	}
	var posted *BoardMessage
	for i := range res.Messages {
		if res.Messages[i].Agent == "writer" {
			posted = &res.Messages[i]
		}
	}
	if posted == nil {
		t.Fatalf("expected board message from writer")
	}
	if posted.Execution == nil {
		t.Fatalf("expected ExecutionMeta on board post")
	}
	if posted.Execution.CachedTokens != 180 || posted.Execution.SessionID != "sess-xyz-99" || posted.Execution.TokensUsed != 420 {
		t.Fatalf("unexpected ExecutionMeta: %+v", posted.Execution)
	}
	if posted.Handoff == nil || posted.Handoff.Status != HandoffDone || posted.Handoff.Verdict != VerdictPass || posted.Handoff.Summary != "Implemented feature cleanly." {
		t.Fatalf("unexpected persisted Handoff: %+v", posted.Handoff)
	}
}

func TestScheduler_VerifierReceivesAuthorWorktreeDiff(t *testing.T) {
	store, _ := setupTestSwarm(t)
	authorWT := t.TempDir()
	initTestGitRepoWithFile(t, authorWT, "main.go", "package main\nfunc v() int { return 1 }\n")
	if err := os.WriteFile(filepath.Join(authorWT, "main.go"), []byte("package main\nfunc v() int { return 2 }\n"), 0o644); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}

	if _, _, err := store.AddMember(AddMemberOptions{
		Name:          "author",
		Role:          RoleWorker,
		Brief:         "Update v()",
		WorkspaceMode: WorkspaceWorktree,
		WorktreePath:  authorWT,
	}); err != nil {
		t.Fatalf("AddMember author: %v", err)
	}
	if _, _, err := store.AddMember(AddMemberOptions{
		Name:  "verifier",
		Role:  RoleVerifier,
		Brief: "Review author diff",
	}); err != nil {
		t.Fatalf("AddMember verifier: %v", err)
	}

	if _, _, err := store.PostMessage(PostMessageOptions{
		Agent: "author",
		Text:  "@verifier [done] updated v()",
	}); err != nil {
		t.Fatalf("PostMessage author: %v", err)
	}

	runner := &fakeTurnRunner{
		fn: func(ctx context.Context, req TurnRequest, callIdx int) (TurnResult, error) {
			return TurnResult{
				TaskID: "tsk-ver",
				Output: "@coordinator [done] verified.",
			}, nil
		},
	}
	sched, err := NewScheduler(SchedulerConfig{
		Store:  store,
		Router: NewAccountRouter(newFakeProfileSelector("dev-a")),
		Runner: runner,
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	if err := sched.RunMemberTurn(context.Background(), "verifier"); err != nil {
		t.Fatalf("RunMemberTurn verifier: %v", err)
	}

	calls := runner.getCalls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 verifier call, got %d", len(calls))
	}
	if !strings.Contains(calls[0].Prompt, "[AUTHOR WORKTREE DIFF]") {
		t.Fatalf("expected [AUTHOR WORKTREE DIFF] in verifier prompt:\n%s", calls[0].Prompt)
	}
	if !strings.Contains(calls[0].Prompt, "return 2") {
		t.Fatalf("expected author diff content in verifier prompt:\n%s", calls[0].Prompt)
	}
}

func TestDispatchTurnHelpers_LogsUsageHandoffAndScopeGuardrail(t *testing.T) {
	// Usage, cached tokens, session ID, ANSI stripping, and handoff summary preservation.
	rawLog := "\x1b[32m@verifier\x1b[0m starting work...\n" +
		`{"session_id":"sess-abc","usage":{"prompt_tokens":100,"completion_tokens":50,"cached_tokens":40}}` + "\n" +
		"STATUS: DONE\nSUMMARY: Updated parser edge case."
	var res TurnResult
	var sub dispatch.SubtaskResult
	applyTurnLogMetrics(&res, &sub, rawLog)
	finalizeTurnSuccessOutput(&res)

	if res.TokensUsed != 150 || res.CachedTokens != 40 || res.SessionID != "sess-abc" {
		t.Fatalf("unexpected usage/session: %+v", res)
	}
	if res.Handoff == nil || res.Handoff.Status != HandoffDone {
		t.Fatalf("expected handoff parsed, got %+v", res.Handoff)
	}
	if res.Output != "@verifier Updated parser edge case." {
		t.Fatalf("expected @mention preserved with concise summary, got %q", res.Output)
	}
	if strings.Contains(res.LogTail, "\x1b[") {
		t.Fatalf("expected ANSI stripped from LogTail: %q", res.LogTail)
	}

	// Token estimation fallback when CLI reports no usage.
	var fallbackRes TurnResult
	applyTurnLogMetrics(&fallbackRes, nil, "plain text log output without json usage")
	if fallbackRes.TokensUsed <= 0 {
		t.Fatalf("expected positive fallback token estimate, got %d", fallbackRes.TokensUsed)
	}

	// Scope guardrail enforcement remediates out-of-scope file and sets FailureScopeViolation.
	wtDir := t.TempDir()
	initTestGitRepoWithFile(t, wtDir, "allowed.txt", "ok\n")
	if err := os.WriteFile(filepath.Join(wtDir, "allowed.txt"), []byte("updated\n"), 0o644); err != nil {
		t.Fatalf("write allowed.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "rogue.txt"), []byte("bad\n"), 0o644); err != nil {
		t.Fatalf("write rogue.txt: %v", err)
	}

	var guardRes TurnResult
	violated := applyScopeGuardrail(&guardRes, TurnRequest{
		WorkspaceDir: wtDir,
		Paths:        []string{"allowed.txt"},
	}, string(WorkspaceWorktree), nil)
	if !violated {
		t.Fatalf("expected scope violation to be detected")
	}
	if guardRes.FailureKind != FailureScopeViolation || guardRes.Err == nil {
		t.Fatalf("expected FailureScopeViolation and error, got %+v", guardRes)
	}
	if !strings.Contains(guardRes.VerifyOutput, "rogue.txt") {
		t.Fatalf("expected rogue.txt in VerifyOutput, got %q", guardRes.VerifyOutput)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "rogue.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected rogue.txt deleted by guardrail")
	}
}

func initTestGitRepoWithFile(t *testing.T, dir, filename, content string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, filename), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", filename, err)
	}
	run("add", filename)
	run("commit", "-m", "init")
}

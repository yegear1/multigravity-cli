package swarm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestValidationHelpers(t *testing.T) {
	t.Run("ValidateSwarmID", func(t *testing.T) {
		valid := []string{"swm-20261225-a1b2c3", "a", "test_swarm.1"}
		for _, id := range valid {
			if err := ValidateSwarmID(id); err != nil {
				t.Errorf("expected valid swarm ID %q, got error: %v", id, err)
			}
		}
		invalid := []string{"", "../evil", "a/b", `a\b`, "a..b", "UPPER", "-leading", ".hidden"}
		for _, id := range invalid {
			if err := ValidateSwarmID(id); err == nil {
				t.Errorf("expected invalid swarm ID %q to fail", id)
			}
		}
	})

	t.Run("ValidateChannelName", func(t *testing.T) {
		valid := []string{"parser", "ui-v2", "a", "backend-123"}
		for _, ch := range valid {
			if err := ValidateChannelName(ch); err != nil {
				t.Errorf("expected valid channel %q, got error: %v", ch, err)
			}
		}
		invalid := []string{"", "main", "all", "here", "Parser", "1abc", "has_under", "a-very-long-channel-name-exceeding-24"}
		for _, ch := range invalid {
			if err := ValidateChannelName(ch); err == nil {
				t.Errorf("expected invalid channel %q to fail", ch)
			}
		}
	})

	t.Run("ValidateMemberNameForRole", func(t *testing.T) {
		if err := ValidateMemberNameForRole("coordinator", RoleCoordinator); err != nil {
			t.Errorf("coordinator should be allowed for RoleCoordinator: %v", err)
		}
		if err := ValidateMemberNameForRole("parser-1", RoleWorker); err != nil {
			t.Errorf("parser-1 should be allowed: %v", err)
		}
		if err := ValidateMemberNameForRole("0worker_a", RoleWorker); err != nil {
			t.Errorf("0worker_a should be allowed: %v", err)
		}
		for _, reserved := range []string{"all", "coordinator", "coordinator-1"} {
			if !IsReservedWorkerName(reserved) {
				t.Errorf("expected %q to be reserved", reserved)
			}
			if err := ValidateMemberNameForRole(reserved, RoleWorker); err == nil {
				t.Errorf("expected %q to fail for worker role", reserved)
			}
		}
		if err := ValidateMemberNameForRole("BadName", RoleWorker); err == nil {
			t.Errorf("uppercase member name should fail")
		}
		if err := ValidateMemberNameForRole("name_with_length_over_24_chars", RoleWorker); err == nil {
			t.Errorf("member name > 24 chars should fail")
		}
	})

	t.Run("ValidateWorkspaceMode", func(t *testing.T) {
		for _, mode := range []WorkspaceMode{"", WorkspaceWorktree, WorkspaceMirror, WorkspaceInherit} {
			if err := ValidateWorkspaceMode(mode); err != nil {
				t.Errorf("expected mode %q valid: %v", mode, err)
			}
		}
		if err := ValidateWorkspaceMode("invalid"); err == nil {
			t.Errorf("expected invalid workspace mode to fail")
		}
	})
}

func TestStoreLifecycleAndPagination(t *testing.T) {
	repoDir := t.TempDir()
	roster, err := Create(CreateSwarmOptions{
		Title:        "Parser rewrite",
		RepoPath:     repoDir,
		DefaultModel: "gemini-3.8-flash-low",
		Plan: &Plan{
			Goal:  PlanGoal{Title: "Rewrite lexer", Line: "Parallel fix then verify."},
			Tasks: map[string]string{"parser": "Fix lexer", "verifier": "Run tests"},
			Threads: []PlanThread{
				{ID: "t1", Title: "Core", Goal: "Keep tests green", Tasks: []string{"parser", "verifier"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !strings.HasPrefix(roster.ID, "swm-") {
		t.Errorf("unexpected swarm ID format: %q", roster.ID)
	}
	if _, ok := roster.Members["coordinator"]; !ok {
		t.Fatalf("coordinator member missing")
	}
	if !reflect.DeepEqual(roster.Members["coordinator"].Channels, []string{AllChannels}) {
		t.Errorf("coordinator channels = %v, want [*]", roster.Members["coordinator"].Channels)
	}

	// Duplicate Create with same ID must fail.
	if _, err := Create(CreateSwarmOptions{ID: roster.ID, Title: "Dup", RepoPath: repoDir}); err == nil {
		t.Fatalf("expected duplicate Create to fail")
	}

	// ListSwarms & Open.
	list, err := ListSwarms(repoDir)
	if err != nil {
		t.Fatalf("ListSwarms failed: %v", err)
	}
	if len(list) != 1 || list[0].ID != roster.ID {
		t.Fatalf("unexpected ListSwarms result: %+v", list)
	}

	store, err := Open(repoDir, roster.ID)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Open with traversal ID must fail.
	if _, err := Open(repoDir, "../escape"); err == nil {
		t.Fatalf("expected traversal Open to fail")
	}

	// LoadPlan round-trip.
	plan, err := store.LoadPlan()
	if err != nil {
		t.Fatalf("LoadPlan failed: %v", err)
	}
	if plan.Version != SchemaVersion || plan.Goal.Title != "Rewrite lexer" {
		t.Fatalf("unexpected plan: %+v", plan)
	}

	// Channel lifecycle.
	if _, err := store.CreateChannel("coordinator", "parser", "lexer work"); err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}
	if _, err := store.CreateChannel("coordinator", "parser", "dup"); err == nil {
		t.Fatalf("expected duplicate CreateChannel to fail")
	}
	if _, err := store.CreateChannel("coordinator", "main", "bad"); err == nil {
		t.Fatalf("expected reserved channel create to fail")
	}

	// Add members.
	m1, brief1, err := store.AddMember(AddMemberOptions{
		Name:          "parser-1",
		Role:          RoleWorker,
		Brief:         "Fix lexer edge cases.",
		Channels:      []string{"parser"},
		WorkspaceMode: WorkspaceWorktree,
		Paths:         []string{"internal/parser/lex.go"},
	})
	if err != nil {
		t.Fatalf("AddMember parser-1 failed: %v", err)
	}
	if m1.BriefSeq != brief1.Seq || brief1.Text != "@parser-1 Fix lexer edge cases." {
		t.Fatalf("unexpected brief: member=%+v msg=%+v", m1, brief1)
	}
	if m1.Model != "gemini-3.8-flash-low" {
		t.Errorf("expected inherited default model, got %q", m1.Model)
	}

	// Duplicate member rejected.
	if _, _, err := store.AddMember(AddMemberOptions{Name: "parser-1", Brief: "dup"}); err == nil {
		t.Fatalf("expected duplicate AddMember to fail")
	}

	m2, _, err := store.AddMember(AddMemberOptions{
		Name:  "verifier",
		Role:  RoleVerifier,
		Brief: "Verify parser changes.",
	})
	if err != nil {
		t.Fatalf("AddMember verifier failed: %v", err)
	}
	if len(m2.Channels) != 0 {
		t.Errorf("verifier default channels = %v, want []", m2.Channels)
	}

	// Post before verifier subscribes to #parser.
	p1, woken1, err := store.PostMessage(PostMessageOptions{
		Agent:   "parser-1",
		Channel: "parser",
		Text:    "private parser note",
	})
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	if len(woken1) != 0 {
		t.Errorf("unexpected wake targets: %v", woken1)
	}

	// Subscribe verifier to #parser.
	if _, err := store.SetChannelSubscription("coordinator", "verifier", "parser", true); err != nil {
		t.Fatalf("subscribe failed: %v", err)
	}

	// Post after verifier subscribes, mentioning @#parser.
	p2, woken2, err := store.PostMessage(PostMessageOptions{
		Agent:   "parser-1",
		Channel: "parser",
		Text:    "@#parser ready for review",
	})
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	if !reflect.DeepEqual(woken2, []string{"verifier"}) {
		t.Errorf("woken2 = %v, want [verifier]", woken2)
	}

	// Post on main mentioning @parser (prefix match wakes parser-1).
	p3, woken3, err := store.PostMessage(PostMessageOptions{
		Agent: "coordinator",
		Text:  "@parser status?",
	})
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	if !reflect.DeepEqual(woken3, []string{"parser-1"}) {
		t.Errorf("woken3 = %v, want [parser-1]", woken3)
	}

	// Unsubscribe verifier and archive #parser.
	if _, err := store.SetChannelSubscription("coordinator", "verifier", "parser", false); err != nil {
		t.Fatalf("unsubscribe failed: %v", err)
	}
	if _, err := store.ArchiveChannel("coordinator", "parser"); err != nil {
		t.Fatalf("ArchiveChannel failed: %v", err)
	}
	if _, err := store.SetChannelSubscription("coordinator", "verifier", "parser", true); err == nil {
		t.Fatalf("expected subscribe to archived channel to fail")
	}

	// Viewer filtering for verifier: must NOT see p1 (before subscribe), MUST see p2 (while subscribed).
	resVerifier, err := store.ReadMessages(ReadOptions{Viewer: "verifier", Channel: "parser"})
	if err != nil {
		t.Fatalf("ReadMessages(verifier) failed: %v", err)
	}
	if len(resVerifier.Messages) != 1 || resVerifier.Messages[0].Seq != p2.Seq {
		t.Fatalf("verifier saw %+v, want only seq %d (not %d)", resVerifier.Messages, p2.Seq, p1.Seq)
	}

	// Incremental Since + Limit.
	sinceRes, err := store.ReadMessages(ReadOptions{Since: p1.Seq, Limit: 2})
	if err != nil {
		t.Fatalf("ReadMessages(since) failed: %v", err)
	}
	if len(sinceRes.Messages) != 2 || sinceRes.Messages[0].Seq <= p1.Seq {
		t.Fatalf("unexpected since result: %+v", sinceRes)
	}

	// Backward Before + Limit.
	beforeRes, err := store.ReadMessages(ReadOptions{Before: p3.Seq, Limit: 2})
	if err != nil {
		t.Fatalf("ReadMessages(before) failed: %v", err)
	}
	if len(beforeRes.Messages) != 2 || beforeRes.Messages[1].Seq >= p3.Seq {
		t.Fatalf("unexpected before result: %+v", beforeRes)
	}

	// MarkRead monotonicity.
	if err := store.MarkRead("verifier", 5); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}
	if err := store.MarkRead("verifier", 2); err != nil {
		t.Fatalf("MarkRead regress call failed: %v", err)
	}
	rAfter, _ := store.LoadRoster()
	if rAfter.Members["verifier"].LastReadSeq != 5 {
		t.Errorf("LastReadSeq = %d, want 5", rAfter.Members["verifier"].LastReadSeq)
	}

	// RecordAccountHistory & SwitchMemberModel preserve state & history.
	if err := store.UpdateMemberState("parser-1", StateWorking, "dev-a", "tsk-1", nil); err != nil {
		t.Fatalf("UpdateMemberState failed: %v", err)
	}
	if err := store.RecordAccountHistory("parser-1", AccountHistoryEntry{
		Seq:     p2.Seq,
		TaskID:  "tsk-1",
		Profile: "dev-a",
		Model:   "gemini-3.8-flash-low",
		Outcome: "rate_limited",
	}); err != nil {
		t.Fatalf("RecordAccountHistory failed: %v", err)
	}
	if err := store.SwitchMemberModel("parser-1", "gemini-4-argon-medium", PolicyPoolRoundRobin); err != nil {
		t.Fatalf("SwitchMemberModel failed: %v", err)
	}
	rModel, _ := store.LoadRoster()
	mp := rModel.Members["parser-1"]
	if mp.Model != "gemini-4-argon-medium" || mp.ProfilePolicy != PolicyPoolRoundRobin || mp.State != StateWorking || mp.ActiveProfile != "dev-a" || len(mp.AccountHistory) != 1 {
		t.Fatalf("SwitchMemberModel lost state or history: %+v", mp)
	}

	// KillMember prevents reuse and state updates.
	if err := store.KillMember("parser-1"); err != nil {
		t.Fatalf("KillMember failed: %v", err)
	}
	if _, _, err := store.AddMember(AddMemberOptions{Name: "parser-1", Brief: "revive"}); err == nil {
		t.Fatalf("expected killed-name reuse to fail")
	}
	if err := store.UpdateMemberState("parser-1", StateWaiting, "", "", nil); err == nil {
		t.Fatalf("expected state update on killed member to fail")
	}
	if err := store.SwitchMemberModel("parser-1", "gemini-3.8-flash-low", ""); err == nil {
		t.Fatalf("expected model switch on killed member to fail")
	}
}

func TestPlanValidationAndSizeCap(t *testing.T) {
	repoDir := t.TempDir()
	r, err := Create(CreateSwarmOptions{Title: "Plan test", RepoPath: repoDir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	store, err := Open(repoDir, r.ID)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Invalid thread reference.
	badRef := &Plan{
		Goal:    PlanGoal{Title: "T", Line: "L"},
		Tasks:   map[string]string{"a": "task a"},
		Threads: []PlanThread{{ID: "t1", Title: "Thread", Tasks: []string{"missing"}}},
	}
	if err := store.SavePlan(badRef); err == nil {
		t.Fatalf("expected unknown task ref error")
	}

	// Oversized plan (> 64 KiB).
	huge := &Plan{
		Goal:  PlanGoal{Title: "T", Line: "L"},
		Tasks: map[string]string{"a": strings.Repeat("x", MaxPlanBytes+1)},
	}
	if err := store.SavePlan(huge); err == nil {
		t.Fatalf("expected oversized plan rejection")
	}

	// Valid plan succeeds.
	okPlan := &Plan{
		Goal:      PlanGoal{Title: "Goal", Line: "Line"},
		Tasks:     map[string]string{"a": "do a"},
		UpdatedAt: time.Now().UTC(),
	}
	if err := store.SavePlan(okPlan); err != nil {
		t.Fatalf("SavePlan failed: %v", err)
	}
}

func TestTornTrailingBoardLineTolerance(t *testing.T) {
	repoDir := t.TempDir()
	r, err := Create(CreateSwarmOptions{Title: "Torn line test", RepoPath: repoDir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	store, err := Open(repoDir, r.ID)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if _, _, err := store.PostMessage(PostMessageOptions{Agent: "coordinator", Text: "first"}); err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	boardFile := filepath.Join(store.Dir(), BoardFileName)
	f, err := os.OpenFile(boardFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open board failed: %v", err)
	}
	_, _ = f.WriteString("\n   \n{\"seq\":2,\"agent\":\"broken")
	_ = f.Close()

	res, err := store.ReadMessages(ReadOptions{})
	if err != nil {
		t.Fatalf("ReadMessages failed on torn trailing line: %v", err)
	}
	if res.Head != 1 || len(res.Messages) != 1 || res.Messages[0].Text != "first" {
		t.Fatalf("unexpected messages: %+v", res)
	}
}

func TestEnsureSwarmGitExcludeIdempotent(t *testing.T) {
	repoDir := t.TempDir()
	cmd := exec.Command("git", "init", repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v (%s)", err, string(out))
	}

	if err := EnsureSwarmGitExclude(repoDir); err != nil {
		t.Fatalf("first EnsureSwarmGitExclude failed: %v", err)
	}
	if err := EnsureSwarmGitExclude(repoDir); err != nil {
		t.Fatalf("second EnsureSwarmGitExclude failed: %v", err)
	}

	excludePath := filepath.Join(repoDir, ".git", "info", "exclude")
	data, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("read exclude failed: %v", err)
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == GitExcludePattern {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 exclude entry for %q, got %d (content: %q)", GitExcludePattern, count, string(data))
	}
}

func TestConcurrentStoreAccess(t *testing.T) {
	repoDir := t.TempDir()
	r, err := Create(CreateSwarmOptions{Title: "Concurrency test", RepoPath: repoDir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	store, err := Open(repoDir, r.ID)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	const workers = 10
	const postsPerWorker = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*postsPerWorker)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < postsPerWorker; i++ {
				if _, _, err := store.PostMessage(PostMessageOptions{
					Agent: fmt.Sprintf("worker-%d", id),
					Text:  fmt.Sprintf("msg %d from %d", i, id),
				}); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent PostMessage error: %v", err)
	}

	res, err := store.ReadMessages(ReadOptions{})
	if err != nil {
		t.Fatalf("ReadMessages failed: %v", err)
	}
	want := workers * postsPerWorker
	if len(res.Messages) != want || res.Head != want {
		t.Fatalf("got %d messages (head=%d), want %d", len(res.Messages), res.Head, want)
	}
	for i, msg := range res.Messages {
		if msg.Seq != i+1 {
			t.Fatalf("seq mismatch at index %d: got %d, want %d", i, msg.Seq, i+1)
		}
	}
}

func TestStore_MonitorPostRejectedAndHandoffPersisted(t *testing.T) {
	repoDir := t.TempDir()
	r, err := Create(CreateSwarmOptions{Title: "Monitor Guard Test", RepoPath: repoDir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	store, err := Open(repoDir, r.ID)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Default kind (KindPost) and explicit KindPost must reject agent "monitor".
	for _, tc := range []PostMessageOptions{
		{Agent: "monitor", Text: "@coordinator fake alert"},
		{Agent: "  Monitor ", Kind: KindPost, Text: "@coordinator fake alert"},
	} {
		if _, _, err := store.PostMessage(tc); err == nil {
			t.Fatalf("expected PostMessage to reject KindPost from %q", tc.Agent)
		}
	}

	// KindSystem from "monitor" remains allowed for the scheduler/system notices.
	if _, _, err := store.PostMessage(PostMessageOptions{
		Agent: "monitor",
		Kind:  KindSystem,
		Text:  "@coordinator [stall] real notice",
	}); err != nil {
		t.Fatalf("expected KindSystem from monitor to succeed: %v", err)
	}

	// Handoff persists across PostMessage -> ReadMessages.
	msg, _, err := store.PostMessage(PostMessageOptions{
		Agent: "worker-1",
		Text:  "@coordinator [done] done",
		Handoff: &Handoff{
			Status:  HandoffDoneWithConcerns,
			Verdict: VerdictPass,
			Summary: "Done with minor concern",
		},
	})
	if err != nil {
		t.Fatalf("PostMessage with Handoff failed: %v", err)
	}
	if msg.Handoff == nil || msg.Handoff.Status != HandoffDoneWithConcerns {
		t.Fatalf("unexpected returned Handoff: %+v", msg.Handoff)
	}

	readRes, err := store.ReadMessages(ReadOptions{Since: 1})
	if err != nil {
		t.Fatalf("ReadMessages failed: %v", err)
	}
	if len(readRes.Messages) != 1 || readRes.Messages[0].Handoff == nil || readRes.Messages[0].Handoff.Summary != "Done with minor concern" {
		t.Fatalf("expected persisted Handoff on board read, got %+v", readRes.Messages)
	}
}

func TestStore_BudgetCopiedAndAddMemberEnforcesMaxMembers(t *testing.T) {
	repoDir := t.TempDir()
	r, err := Create(CreateSwarmOptions{
		Title:    "MaxMembers Test",
		RepoPath: repoDir,
		Budget: &BudgetConfig{
			MaxMembers: 2,
		},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if r.Budget == nil || r.Budget.MaxMembers != 2 {
		t.Fatalf("expected Budget copied onto Roster, got %+v", r.Budget)
	}

	store, err := Open(repoDir, r.ID)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	if _, _, err := store.AddMember(AddMemberOptions{Name: "w1", Role: RoleWorker, Brief: "slice 1"}); err != nil {
		t.Fatalf("AddMember w1 failed: %v", err)
	}
	if _, _, err := store.AddMember(AddMemberOptions{Name: "v1", Role: RoleVerifier, Brief: "verify"}); err != nil {
		t.Fatalf("AddMember v1 failed: %v", err)
	}
	// 3rd worker/verifier exceeds MaxMembers=2.
	if _, _, err := store.AddMember(AddMemberOptions{Name: "w2", Role: RoleWorker, Brief: "slice 2"}); err == nil {
		t.Fatalf("expected AddMember w2 to fail due to MaxMembers=2")
	}

	// RoleMonitor is exempt from MaxMembers limit.
	if _, _, err := store.AddMember(AddMemberOptions{Name: "mon", Role: RoleMonitor, Brief: "watch"}); err != nil {
		t.Fatalf("expected RoleMonitor to bypass MaxMembers, got %v", err)
	}
}

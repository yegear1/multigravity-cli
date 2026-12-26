package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/quota"
	"github.com/ye-dev/multigravity-cli/internal/swarm"
)

func callMCPTool(t *testing.T, srv *Server, name string, args map[string]any) (*CallToolResult, map[string]any) {
	t.Helper()
	rawArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args for %s: %v", name, err)
	}
	paramsRaw, err := json.Marshal(map[string]any{
		"name":      name,
		"arguments": json.RawMessage(rawArgs),
	})
	if err != nil {
		t.Fatalf("marshal params for %s: %v", name, err)
	}
	resp := srv.HandleRequest(context.Background(), &JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  paramsRaw,
	})
	if resp.Error != nil {
		t.Fatalf("RPC error for %s: %+v", name, resp.Error)
	}
	res, ok := resp.Result.(*CallToolResult)
	if !ok {
		t.Fatalf("unexpected result type for %s: %T", name, resp.Result)
	}
	var parsed map[string]any
	if !res.IsError && len(res.Content) > 0 {
		_ = json.Unmarshal([]byte(res.Content[0].Text), &parsed)
	}
	return res, parsed
}

func TestSwarmMCPToolsLifecycle(t *testing.T) {
	repo := t.TempDir()
	srv := NewDefaultServer()

	// 1. swarm_create with monitor.
	res, created := callMCPTool(t, srv, "swarm_create", map[string]any{
		"title":         "MCP Swarm",
		"repo_path":     repo,
		"default_model": "gemini-3.8-flash-low",
		"with_monitor":  true,
	})
	if res.IsError {
		t.Fatalf("swarm_create failed: %s", res.Content[0].Text)
	}
	swarmID, _ := created["swarm_id"].(string)
	if swarmID == "" || created["status"] != "active" {
		t.Fatalf("unexpected swarm_create result: %v", created)
	}

	// 2. swarm_add (sharded tasks + single worker).
	res, added := callMCPTool(t, srv, "swarm_add", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"name":      "worker",
		"brief":     "Implement slice",
		"tasks":     []string{"slice-a", "slice-b"},
		"paths":     []string{"internal/a.go"},
	})
	if res.IsError {
		t.Fatalf("swarm_add failed: %s", res.Content[0].Text)
	}
	if raw, _ := json.Marshal(added["added"]); string(raw) != `["worker-1","worker-2"]` {
		t.Fatalf("unexpected added: %s", raw)
	}

	// 3. swarm_status includes coordinator, monitor, worker-1, worker-2.
	res, status := callMCPTool(t, srv, "swarm_status", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
	})
	if res.IsError {
		t.Fatalf("swarm_status failed: %s", res.Content[0].Text)
	}
	rawMembers, _ := json.Marshal(status["members"])
	var members []swarm.Member
	if err := json.Unmarshal(rawMembers, &members); err != nil {
		t.Fatalf("decode members: %v", err)
	}
	if len(members) != 4 {
		t.Fatalf("expected 4 members, got %d", len(members))
	}

	// 4. swarm_post wakes worker-1 and worker-2 on prefix mention.
	res, posted := callMCPTool(t, srv, "swarm_post", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"agent":     "coordinator",
		"text":      "@worker please report status",
	})
	if res.IsError {
		t.Fatalf("swarm_post failed: %s", res.Content[0].Text)
	}
	rawWoken, _ := json.Marshal(posted["woken"])
	var woken []string
	_ = json.Unmarshal(rawWoken, &woken)
	if !slices.Contains(woken, "worker-1") || !slices.Contains(woken, "worker-2") {
		t.Fatalf("expected worker-1 and worker-2 woken, got %v", woken)
	}
	postSeq := int(posted["seq"].(float64))

	// 5. swarm_read with include_status.
	res, readRes := callMCPTool(t, srv, "swarm_read", map[string]any{
		"swarm_id":       swarmID,
		"repo_path":      repo,
		"since":          postSeq - 1,
		"include_status": true,
	})
	if res.IsError {
		t.Fatalf("swarm_read failed: %s", res.Content[0].Text)
	}
	if readRes["members"] == nil || int(readRes["head"].(float64)) != postSeq {
		t.Fatalf("unexpected swarm_read: %v", readRes)
	}

	// 6. swarm_model switches group prefix "worker".
	res, modelRes := callMCPTool(t, srv, "swarm_model", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"name":      "worker",
		"model":     "gemini-3.8-pro-high",
	})
	if res.IsError {
		t.Fatalf("swarm_model failed: %s", res.Content[0].Text)
	}
	if modelRes["quota_bucket"] == "" {
		t.Fatalf("expected quota_bucket, got: %v", modelRes)
	}
	if raw, _ := json.Marshal(modelRes["updated"]); string(raw) != `["worker-1","worker-2"]` {
		t.Fatalf("unexpected updated members: %s", raw)
	}

	// 7. swarm_plan_update valid + invalid returns isError: true.
	res, planRes := callMCPTool(t, srv, "swarm_plan_update", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"goal":      map[string]any{"title": "Ship MCP", "line": "Complete Phase 3"},
		"tasks":     map[string]string{"mcp": "Implement MCP swarm tools"},
		"threads": []map[string]any{
			{"id": "t-mcp", "title": "MCP", "goal": "Tools", "tasks": []string{"mcp"}},
		},
	})
	if res.IsError || planRes["updated_at"] == "" {
		t.Fatalf("swarm_plan_update failed: %+v", res)
	}

	res, _ = callMCPTool(t, srv, "swarm_plan_update", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"goal":      map[string]any{"title": "", "line": ""},
		"tasks":     map[string]string{},
	})
	if !res.IsError {
		t.Fatalf("expected isError: true for invalid plan")
	}

	// 8. swarm_apply without task/worktree returns isError: true.
	res, _ = callMCPTool(t, srv, "swarm_apply", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"name":      "worker-1",
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "no task") {
		t.Fatalf("expected explicit isError for swarm_apply without task, got: %+v", res)
	}

	// 9. swarm_kill group prefix.
	res, killRes := callMCPTool(t, srv, "swarm_kill", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"name":      "worker",
	})
	if res.IsError {
		t.Fatalf("swarm_kill failed: %s", res.Content[0].Text)
	}
	if raw, _ := json.Marshal(killRes["killed"]); string(raw) != `["worker-1","worker-2"]` {
		t.Fatalf("unexpected killed: %s", raw)
	}
}

func TestSwarmWaitWakesAndTimesOut(t *testing.T) {
	repo := t.TempDir()
	srv := NewDefaultServer()

	res, created := callMCPTool(t, srv, "swarm_create", map[string]any{
		"title":     "Wait Test",
		"repo_path": repo,
	})
	if res.IsError {
		t.Fatalf("swarm_create failed: %s", res.Content[0].Text)
	}
	swarmID := created["swarm_id"].(string)

	callMCPTool(t, srv, "swarm_add", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"name":      "alpha",
		"brief":     "wait for ping",
	})

	// Timeout case.
	start := time.Now()
	res, waitOut := callMCPTool(t, srv, "swarm_wait", map[string]any{
		"swarm_id":        swarmID,
		"repo_path":       repo,
		"since":           1,
		"member":          "alpha",
		"timeout_seconds": 1,
	})
	if res.IsError {
		t.Fatalf("swarm_wait timeout errored: %s", res.Content[0].Text)
	}
	if waitOut["timed_out"] != true || time.Since(start) < 800*time.Millisecond {
		t.Fatalf("expected timed_out=true after ~1s, got %v in %v", waitOut, time.Since(start))
	}

	// Concurrent wakeup case (ignores non-mention, wakes on @alpha).
	store, err := swarm.Open(repo, swarmID)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		_, _, _ = store.PostMessage(swarm.PostMessageOptions{
			Agent: "coordinator",
			Text:  "unrelated chatter",
		})
		time.Sleep(250 * time.Millisecond)
		_, _, _ = store.PostMessage(swarm.PostMessageOptions{
			Agent: "coordinator",
			Text:  "@alpha wake up now",
		})
	}()

	res, wakeOut := callMCPTool(t, srv, "swarm_wait", map[string]any{
		"swarm_id":        swarmID,
		"repo_path":       repo,
		"since":           1,
		"member":          "alpha",
		"mentions_only":   true,
		"timeout_seconds": 5,
	})
	if res.IsError {
		t.Fatalf("swarm_wait wake errored: %s", res.Content[0].Text)
	}
	if wakeOut["timed_out"] != false || wakeOut["woke_by"] != "coordinator" {
		t.Fatalf("expected immediate wake by coordinator, got: %v", wakeOut)
	}
	rawMsgs, _ := json.Marshal(wakeOut["messages"])
	var msgs []swarm.BoardMessage
	_ = json.Unmarshal(rawMsgs, &msgs)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Text, "@alpha") {
		t.Fatalf("expected only the @alpha message, got: %+v", msgs)
	}
}

type stubSwarmTurnRunner struct {
	turns chan string
}

func (r *stubSwarmTurnRunner) RunTurn(_ context.Context, req swarm.TurnRequest) (swarm.TurnResult, error) {
	if r.turns != nil {
		select {
		case r.turns <- req.MemberName:
		default:
		}
	}
	return swarm.TurnResult{Output: "ok"}, nil
}

type stubSwarmProfileSelector struct {
	profiles []string
}

func (s *stubSwarmProfileSelector) SelectProfiles(_ string, _ quota.RouteWeight, _ []string) ([]string, error) {
	return s.profiles, nil
}

func (s *stubSwarmProfileSelector) IsOnCooldown(_ string) bool                  { return false }
func (s *stubSwarmProfileSelector) RecordCooldown(_ string, _ time.Duration)    {}

func TestSwarmPostRejectsMonitorSpoof(t *testing.T) {
	repo := t.TempDir()
	srv := NewDefaultServer()

	res, created := callMCPTool(t, srv, "swarm_create", map[string]any{
		"title":     "Spoof Guard Test",
		"repo_path": repo,
	})
	if res.IsError {
		t.Fatalf("swarm_create failed: %s", res.Content[0].Text)
	}
	swarmID := created["swarm_id"].(string)

	for _, spoof := range []string{"monitor", "Monitor", "MONITOR", " monitor "} {
		res, _ = callMCPTool(t, srv, "swarm_post", map[string]any{
			"swarm_id":  swarmID,
			"repo_path": repo,
			"agent":     spoof,
			"text":      "fake alert",
		})
		if !res.IsError {
			t.Fatalf("expected error for spoofed agent %q, got success", spoof)
		}
		if !strings.Contains(strings.ToLower(res.Content[0].Text), "reserved") {
			t.Fatalf("expected reserved error for %q, got: %s", spoof, res.Content[0].Text)
		}
	}
}

func TestSwarmPostSchedulerBridgeAndFallback(t *testing.T) {
	repo := t.TempDir()
	srv := NewDefaultServer()
	t.Cleanup(func() { SetSwarmSchedulerResolver(nil) })

	res, created := callMCPTool(t, srv, "swarm_create", map[string]any{
		"title":     "Bridge Post Test",
		"repo_path": repo,
	})
	if res.IsError {
		t.Fatalf("swarm_create failed: %s", res.Content[0].Text)
	}
	swarmID := created["swarm_id"].(string)

	store, err := swarm.Open(repo, swarmID)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var events []swarm.Event
	sched, err := swarm.NewScheduler(swarm.SchedulerConfig{
		Store:  store,
		Runner: &stubSwarmTurnRunner{},
		OnEvent: func(ev swarm.Event) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	SetSwarmSchedulerResolver(func(rp, id string) *swarm.Scheduler {
		if rp == store.RepoPath() && id == swarmID {
			return sched
		}
		return nil
	})

	// With resolver registered, swarm_post uses sched.PostAndWake and emits swarm_board_post.
	res, posted := callMCPTool(t, srv, "swarm_post", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"agent":     "coordinator",
		"text":      "hello live scheduler",
	})
	if res.IsError {
		t.Fatalf("swarm_post with scheduler failed: %s", res.Content[0].Text)
	}
	postSeq := int(posted["seq"].(float64))

	mu.Lock()
	eventCount := len(events)
	var boardEvent *swarm.Event
	for i := range events {
		if events[i].Type == swarm.EventBoardPost {
			boardEvent = &events[i]
		}
	}
	mu.Unlock()
	if boardEvent == nil {
		t.Fatalf("expected swarm_board_post event from PostAndWake, got %d events: %+v", eventCount, events)
	}
	if int(boardEvent.Data["seq"].(int)) != postSeq {
		t.Fatalf("expected event seq %d, got %v", postSeq, boardEvent.Data["seq"])
	}

	// Without resolver, swarm_post falls back cleanly to store.PostMessage with no scheduler event.
	SetSwarmSchedulerResolver(nil)
	res, fallbackPosted := callMCPTool(t, srv, "swarm_post", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"agent":     "coordinator",
		"text":      "fallback direct post",
	})
	if res.IsError {
		t.Fatalf("swarm_post fallback failed: %s", res.Content[0].Text)
	}
	fallbackSeq := int(fallbackPosted["seq"].(float64))
	if fallbackSeq != postSeq+1 {
		t.Fatalf("expected fallback seq %d, got %d", postSeq+1, fallbackSeq)
	}

	mu.Lock()
	afterFallback := len(events)
	mu.Unlock()
	if afterFallback != eventCount {
		t.Fatalf("expected no scheduler events after unsetting resolver, got %d -> %d", eventCount, afterFallback)
	}
}

func TestSwarmAddWakesScheduler(t *testing.T) {
	repo := t.TempDir()
	srv := NewDefaultServer()
	t.Cleanup(func() { SetSwarmSchedulerResolver(nil) })

	res, created := callMCPTool(t, srv, "swarm_create", map[string]any{
		"title":     "Bridge Add Test",
		"repo_path": repo,
	})
	if res.IsError {
		t.Fatalf("swarm_create failed: %s", res.Content[0].Text)
	}
	swarmID := created["swarm_id"].(string)

	store, err := swarm.Open(repo, swarmID)
	if err != nil {
		t.Fatal(err)
	}

	turns := make(chan string, 4)
	sched, err := swarm.NewScheduler(swarm.SchedulerConfig{
		Store:              store,
		Router:             swarm.NewAccountRouter(&stubSwarmProfileSelector{profiles: []string{"test-profile"}}),
		Runner:             &stubSwarmTurnRunner{turns: turns},
		StallCheckInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	sched.Start(ctx)
	t.Cleanup(func() {
		cancel()
		sched.Wait()
	})

	SetSwarmSchedulerResolver(func(rp, id string) *swarm.Scheduler {
		if rp == store.RepoPath() && id == swarmID {
			return sched
		}
		return nil
	})

	res, added := callMCPTool(t, srv, "swarm_add", map[string]any{
		"swarm_id":  swarmID,
		"repo_path": repo,
		"name":      "builder",
		"brief":     "Build feature",
	})
	if res.IsError {
		t.Fatalf("swarm_add failed: %s", res.Content[0].Text)
	}
	if raw, _ := json.Marshal(added["added"]); string(raw) != `["builder"]` {
		t.Fatalf("unexpected added: %s", raw)
	}

	select {
	case member := <-turns:
		if member != "builder" {
			t.Fatalf("expected turn for builder, got %q", member)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for live scheduler to run turn for newly added member")
	}
}

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/swarm"
)

func newTestSwarmServer(t *testing.T) (*Server, chan SSEEvent, func()) {
	t.Helper()
	srv := NewServer(Config{AllowEphemeralPort: true, Port: 0})
	ch := make(chan SSEEvent, 64)
	srv.broker.Register(ch)
	cleanup := func() {
		srv.broker.Unregister(ch)
		_ = srv.Shutdown(context.Background())
	}
	return srv, ch, cleanup
}

func doSwarmReq(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	return rr
}

func decodeAPIEnvelope(t *testing.T, rr *httptest.ResponseRecorder) (APIResponse, map[string]any) {
	t.Helper()
	var env APIResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode APIResponse (status=%d, body=%s): %v", rr.Code, rr.Body.String(), err)
	}
	var dataMap map[string]any
	if env.Data != nil {
		raw, _ := json.Marshal(env.Data)
		_ = json.Unmarshal(raw, &dataMap)
	}
	return env, dataMap
}

func drainSSEEvents(ch chan SSEEvent) []SSEEvent {
	var events []SSEEvent
	for {
		select {
		case ev := <-ch:
			events = append(events, ev)
		default:
			return events
		}
	}
}

func TestSwarmRESTLifecycleAndPolling(t *testing.T) {
	repo := t.TempDir()
	srv, sseCh, cleanup := newTestSwarmServer(t)
	defer cleanup()

	// Create swarm with initial plan and sharded member group.
	rr := doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms", map[string]any{
		"title":         "Parser Rewrite",
		"repo_path":     repo,
		"default_model": "gemini-3.8-flash-low",
		"plan": map[string]any{
			"goal":  map[string]any{"title": "Rewrite parser", "line": "Parallel workers then verify."},
			"tasks": map[string]string{"lexer": "Fix lexer edge cases", "verify": "Run tests"},
			"threads": []map[string]any{
				{"id": "t1", "title": "Core", "goal": "Lexer", "tasks": []string{"lexer", "verify"}},
			},
		},
		"members": []map[string]any{
			{"name": "parser", "brief": "Work on lexer", "tasks": []string{"tokenize", "literals"}},
		},
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /swarms status = %d, want 201: %s", rr.Code, rr.Body.String())
	}
	_, created := decodeAPIEnvelope(t, rr)
	swarmID, _ := created["id"].(string)
	if swarmID == "" {
		t.Fatalf("missing swarm id in response: %v", created)
	}

	// Verify SSE events emitted on create.
	events := drainSSEEvents(sseCh)
	var seenPlan, seenMember bool
	for _, ev := range events {
		if ev.Event == string(swarm.EventPlanUpdated) {
			seenPlan = true
		}
		if ev.Event == string(swarm.EventMemberState) {
			seenMember = true
		}
	}
	if !seenPlan || !seenMember {
		t.Fatalf("expected plan_updated & member_state SSE events, got: %+v", events)
	}

	// List swarms via /api twin.
	qRepo := url.QueryEscape(repo)
	rr = doSwarmReq(t, srv, http.MethodGet, "/api/swarms?repo="+qRepo+"&status=active", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/swarms status = %d: %s", rr.Code, rr.Body.String())
	}
	listEnv, _ := decodeAPIEnvelope(t, rr)
	rawList, _ := json.Marshal(listEnv.Data)
	var summaries []swarmSummary
	if err := json.Unmarshal(rawList, &summaries); err != nil {
		t.Fatalf("unmarshal summaries: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != swarmID || summaries[0].Head != 2 || summaries[0].MemberCounts["total"] != 3 {
		t.Fatalf("unexpected summaries: %+v", summaries)
	}

	// GET swarm full + ETag unchanged check.
	rr = doSwarmReq(t, srv, http.MethodGet, "/api/v1/swarms/"+swarmID+"?repo="+qRepo, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /swarms/{id} status = %d: %s", rr.Code, rr.Body.String())
	}
	_, getMap := decodeAPIEnvelope(t, rr)
	etag, _ := getMap["etag"].(string)
	if etag == "" || getMap["unchanged"] != false {
		t.Fatalf("unexpected get response: %v", getMap)
	}

	rr = doSwarmReq(t, srv, http.MethodGet, "/api/v1/swarms/"+swarmID+"?repo="+qRepo+"&etag="+etag, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /swarms/{id} etag status = %d: %s", rr.Code, rr.Body.String())
	}
	_, etagMap := decodeAPIEnvelope(t, rr)
	if etagMap["unchanged"] != true || etagMap["etag"] != etag {
		t.Fatalf("expected unchanged=true with matching etag, got: %v", etagMap)
	}

	// Add sharded group via n=2.
	rr = doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms/"+swarmID+"/members?repo="+qRepo, map[string]any{
		"name":  "verifier",
		"brief": "Verify changes",
		"role":  "verifier",
		"n":     2,
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /members status = %d: %s", rr.Code, rr.Body.String())
	}
	_, addMap := decodeAPIEnvelope(t, rr)
	if got, _ := json.Marshal(addMap["added"]); string(got) != `["verifier-1","verifier-2"]` {
		t.Fatalf("unexpected added members: %s", got)
	}

	// Create channel, subscribe parser-1, post message, archive channel.
	rr = doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms/"+swarmID+"/channels?repo="+qRepo, map[string]any{
		"actor": "coordinator",
		"name":  "lexer",
		"topic": "lexer changes",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /channels status = %d: %s", rr.Code, rr.Body.String())
	}

	rr = doSwarmReq(t, srv, http.MethodPatch, "/api/v1/swarms/"+swarmID+"/members/parser-1?repo="+qRepo, map[string]any{
		"model":              "gemini-3.8-pro-high",
		"profile_policy":     "pinned",
		"preferred_profiles": []string{"dev-a"},
		"subscribe_channels": []string{"lexer"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH /members/parser-1 status = %d: %s", rr.Code, rr.Body.String())
	}
	_, patchMemberMap := decodeAPIEnvelope(t, rr)
	if patchMemberMap["quota_bucket"] == "" {
		t.Fatalf("expected quota_bucket in response: %v", patchMemberMap)
	}

	// Unsubscribe then re-subscribe.
	rr = doSwarmReq(t, srv, http.MethodPatch, "/api/v1/swarms/"+swarmID+"/members/parser-1?repo="+qRepo, map[string]any{
		"unsubscribe_channels": []string{"lexer"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH unsubscribe status = %d: %s", rr.Code, rr.Body.String())
	}
	rr = doSwarmReq(t, srv, http.MethodPatch, "/api/v1/swarms/"+swarmID+"/members/parser-1?repo="+qRepo, map[string]any{
		"subscribe_channels": []string{"lexer"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH re-subscribe status = %d: %s", rr.Code, rr.Body.String())
	}

	// Post message mentioning @#lexer.
	drainSSEEvents(sseCh)
	rr = doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms/"+swarmID+"/messages?repo="+qRepo, map[string]any{
		"agent":   "coordinator",
		"channel": "lexer",
		"text":    "Check @#lexer status",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /messages status = %d: %s", rr.Code, rr.Body.String())
	}
	_, postMap := decodeAPIEnvelope(t, rr)
	rawWoken, _ := json.Marshal(postMap["woken"])
	var woken []string
	_ = json.Unmarshal(rawWoken, &woken)
	if !slices.Contains(woken, "parser-1") {
		t.Fatalf("expected parser-1 in woken, got: %v", woken)
	}
	postEvents := drainSSEEvents(sseCh)
	if len(postEvents) == 0 || postEvents[0].Event != string(swarm.EventBoardPost) {
		t.Fatalf("expected swarm_board_post SSE event, got: %+v", postEvents)
	}

	// Delta read via GET /swarms/{id}?since=4.
	rr = doSwarmReq(t, srv, http.MethodGet, "/api/v1/swarms/"+swarmID+"?repo="+qRepo+"&since=4", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /swarms/{id}?since=4 status = %d: %s", rr.Code, rr.Body.String())
	}
	_, deltaMap := decodeAPIEnvelope(t, rr)
	if deltaMap["delta"] != true {
		t.Fatalf("expected delta=true, got: %v", deltaMap)
	}

	// Paginated older history via GET /swarms/{id}/messages?before=4&limit=2.
	rr = doSwarmReq(t, srv, http.MethodGet, "/api/v1/swarms/"+swarmID+"/messages?repo="+qRepo+"&before=4&limit=2", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /messages status = %d: %s", rr.Code, rr.Body.String())
	}
	_, msgMap := decodeAPIEnvelope(t, rr)
	rawMsgs, _ := json.Marshal(msgMap["messages"])
	var paged []swarm.BoardMessage
	_ = json.Unmarshal(rawMsgs, &paged)
	if len(paged) != 2 {
		t.Fatalf("expected 2 paginated messages, got %d: %+v", len(paged), paged)
	}

	// Archive channel.
	rr = doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms/"+swarmID+"/channels/lexer/archive?repo="+qRepo, map[string]any{
		"actor": "coordinator",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /channels/lexer/archive status = %d: %s", rr.Code, rr.Body.String())
	}

	// Apply on member with no task/worktree returns 404.
	rr = doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms/"+swarmID+"/members/parser-1/apply?repo="+qRepo, map[string]any{"dry_run": true})
	if rr.Code != http.StatusNotFound {
		t.Fatalf("POST /apply without task status = %d, want 404: %s", rr.Code, rr.Body.String())
	}

	// Mark parser-1 working and confirm DELETE returns 409 unless force=true.
	store, err := swarm.Open(repo, swarmID)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := store.UpdateMemberState("parser-1", swarm.StateWorking, "dev-a", "", nil); err != nil {
		t.Fatalf("set working: %v", err)
	}
	rr = doSwarmReq(t, srv, http.MethodDelete, "/api/v1/swarms/"+swarmID+"?repo="+qRepo, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("DELETE active working swarm status = %d, want 409: %s", rr.Code, rr.Body.String())
	}

	// PATCH swarm to completed emits swarm_completed.
	drainSSEEvents(sseCh)
	rr = doSwarmReq(t, srv, http.MethodPatch, "/api/v1/swarms/"+swarmID+"?repo="+qRepo, map[string]any{
		"title":  "Parser Rewrite Done",
		"status": "completed",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH /swarms/{id} status = %d: %s", rr.Code, rr.Body.String())
	}
	compEvents := drainSSEEvents(sseCh)
	if len(compEvents) == 0 || compEvents[0].Event != string(swarm.EventCompleted) {
		t.Fatalf("expected swarm_completed SSE event, got: %+v", compEvents)
	}

	// Kill member.
	rr = doSwarmReq(t, srv, http.MethodDelete, "/api/v1/swarms/"+swarmID+"/members/parser-2?repo="+qRepo, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE /members/parser-2 status = %d: %s", rr.Code, rr.Body.String())
	}

	// Force delete swarm succeeds.
	rr = doSwarmReq(t, srv, http.MethodDelete, "/api/v1/swarms/"+swarmID+"?repo="+qRepo+"&force=true", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE /swarms/{id}?force=true status = %d: %s", rr.Code, rr.Body.String())
	}
	if _, err := os.Stat(store.Dir()); !os.IsNotExist(err) {
		t.Fatalf("expected swarm dir removed, stat err = %v", err)
	}
}

func TestSwarmFrameSecurity(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	srv, _, cleanup := newTestSwarmServer(t)
	defer cleanup()

	roster, err := swarm.Create(swarm.CreateSwarmOptions{
		Title:    "Frame Test",
		RepoPath: repo,
	})
	if err != nil {
		t.Fatalf("swarm.Create: %v", err)
	}
	store, err := swarm.Open(repo, roster.ID)
	if err != nil {
		t.Fatalf("swarm.Open: %v", err)
	}

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}

	// Valid PNG inside swarm dir (allowed even without board reference).
	swarmPNG := filepath.Join(store.Dir(), "shots", "ok.png")
	if err := os.MkdirAll(filepath.Dir(swarmPNG), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(swarmPNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid PNG inside repo root referenced on board.jsonl.
	repoRefPNG := filepath.Join(repo, "ui.png")
	if err := os.WriteFile(repoRefPNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.PostMessage(swarm.PostMessageOptions{
		Agent: "coordinator",
		Text:  "screenshot attached",
		Artifacts: []swarm.ArtifactRef{
			{Type: "screenshot", Path: repoRefPNG, Caption: "UI"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Unreferenced PNG in repo root (must be 404).
	repoUnrefPNG := filepath.Join(repo, "secret.png")
	if err := os.WriteFile(repoUnrefPNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Bad extension inside swarm dir.
	badExt := filepath.Join(store.Dir(), "notes.txt")
	if err := os.WriteFile(badExt, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Outside PNG + symlink escape.
	outsidePNG := filepath.Join(outside, "escape.png")
	if err := os.WriteFile(outsidePNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkEscape := filepath.Join(store.Dir(), "symlink.png")
	_ = os.Symlink(outsidePNG, symlinkEscape)

	// Disguised symlink to non-image file inside repo.
	secretTxt := filepath.Join(repo, "secret.txt")
	if err := os.WriteFile(secretTxt, []byte("token"), 0o644); err != nil {
		t.Fatal(err)
	}
	disguisedLink := filepath.Join(store.Dir(), "fake.png")
	_ = os.Symlink(secretTxt, disguisedLink)

	// Oversized file (> 8 MiB).
	bigPNG := filepath.Join(store.Dir(), "big.png")
	if f, err := os.Create(bigPNG); err == nil {
		_ = f.Truncate(maxSwarmFrameBytes + 1)
		_ = f.Close()
	}

	qRepo := url.QueryEscape(repo)
	cases := []struct {
		name       string
		path       string
		wantStatus int
		wantCT     string
	}{
		{"swarm_png", swarmPNG, http.StatusOK, "image/png"},
		{"repo_referenced_png", repoRefPNG, http.StatusOK, "image/png"},
		{"repo_unreferenced_png", repoUnrefPNG, http.StatusNotFound, ""},
		{"bad_extension", badExt, http.StatusNotFound, ""},
		{"outside_file", outsidePNG, http.StatusNotFound, ""},
		{"relative_path", "shots/ok.png", http.StatusNotFound, ""},
		{"symlink_escape", symlinkEscape, http.StatusNotFound, ""},
		{"disguised_symlink", disguisedLink, http.StatusNotFound, ""},
		{"oversized", bigPNG, http.StatusRequestEntityTooLarge, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := "/api/v1/swarms/" + roster.ID + "/frame?repo=" + qRepo + "&path=" + url.QueryEscape(tc.path)
			rr := doSwarmReq(t, srv, http.MethodGet, target, nil)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rr.Code, tc.wantStatus, rr.Body.String())
			}
			if tc.wantCT != "" {
				if got := rr.Header().Get("Content-Type"); got != tc.wantCT {
					t.Fatalf("Content-Type = %q, want %q", got, tc.wantCT)
				}
				if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
					t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
				}
			}
		})
	}
}

func TestSwarmSSEBridgeFromScheduler(t *testing.T) {
	repo := t.TempDir()
	srv, sseCh, cleanup := newTestSwarmServer(t)
	defer cleanup()

	roster, err := swarm.Create(swarm.CreateSwarmOptions{
		Title:    "SSE Bridge",
		RepoPath: repo,
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := swarm.Open(repo, roster.ID)
	if err != nil {
		t.Fatal(err)
	}

	sched, err := swarm.NewScheduler(swarm.SchedulerConfig{
		Store:   store,
		OnEvent: srv.emitSwarmEvent,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.RegisterSwarmScheduler(store.Dir(), sched)

	// Coordinator bare [done] via REST should route through Scheduler.PostAndWake and emit board_post + completed.
	rr := doSwarmReq(t, srv, http.MethodPost, "/api/v1/swarms/"+roster.ID+"/messages?repo="+url.QueryEscape(repo), map[string]any{
		"agent": "coordinator",
		"text":  "[done] All tasks finished",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /messages status = %d: %s", rr.Code, rr.Body.String())
	}

	deadline := time.After(2 * time.Second)
	var gotBoardPost, gotCompleted bool
	for !(gotBoardPost && gotCompleted) {
		select {
		case ev := <-sseCh:
			data, _ := ev.Data.(map[string]any)
			if data["swarm_id"] != roster.ID || data["timestamp"] == "" {
				t.Fatalf("event missing swarm_id or timestamp: %+v", ev)
			}
			if ev.Event == string(swarm.EventBoardPost) {
				gotBoardPost = true
			}
			if ev.Event == string(swarm.EventCompleted) {
				gotCompleted = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE events (board_post=%v, completed=%v)", gotBoardPost, gotCompleted)
		}
	}
}

func TestSwarmMetricsEndpoint(t *testing.T) {
	repo := t.TempDir()
	srv, _, cleanup := newTestSwarmServer(t)
	defer cleanup()

	roster, err := swarm.Create(swarm.CreateSwarmOptions{
		Title:    "Metrics Test",
		RepoPath: repo,
	})
	if err != nil {
		t.Fatalf("swarm.Create: %v", err)
	}
	store, err := swarm.Open(repo, roster.ID)
	if err != nil {
		t.Fatalf("swarm.Open: %v", err)
	}

	if _, _, err := store.AddMember(swarm.AddMemberOptions{Name: "worker-a", Brief: "Task A"}); err != nil {
		t.Fatalf("AddMember worker-a: %v", err)
	}
	if _, _, err := store.AddMember(swarm.AddMemberOptions{Name: "worker-b", Brief: "Task B"}); err != nil {
		t.Fatalf("AddMember worker-b: %v", err)
	}

	loaded, err := store.LoadRoster()
	if err != nil {
		t.Fatalf("LoadRoster: %v", err)
	}
	loaded.Members["worker-a"].AccountHistory = []swarm.AccountHistoryEntry{
		{Profile: "prof-1", Outcome: "completed"},
	}
	loaded.Members["worker-b"].AccountHistory = []swarm.AccountHistoryEntry{
		{Profile: "prof-1", Outcome: "failed"},
		{Profile: "prof-2", Outcome: "completed"},
	}
	if err := store.SaveRoster(loaded); err != nil {
		t.Fatalf("SaveRoster: %v", err)
	}

	if _, _, err := store.PostMessage(swarm.PostMessageOptions{
		Agent: "worker-a",
		Kind:  swarm.KindPost,
		Text:  "done A",
		Execution: &swarm.ExecutionMeta{
			TokensUsed:   1000,
			CachedTokens: 400,
		},
		Artifacts: []swarm.ArtifactRef{
			{Type: "diff_ref", Additions: 30, Deletions: 5},
		},
	}); err != nil {
		t.Fatalf("PostMessage worker-a: %v", err)
	}
	if _, _, err := store.PostMessage(swarm.PostMessageOptions{
		Agent: "worker-b",
		Kind:  swarm.KindPost,
		Text:  "done B",
		Execution: &swarm.ExecutionMeta{
			TokensUsed:   2000,
			CachedTokens: 500,
		},
		Artifacts: []swarm.ArtifactRef{
			{Type: "diff_ref", Additions: 25, Deletions: 7},
		},
	}); err != nil {
		t.Fatalf("PostMessage worker-b: %v", err)
	}

	qRepo := url.QueryEscape(repo)
	for _, prefix := range []string{"/api/v1", "/api"} {
		t.Run("ok_"+prefix, func(t *testing.T) {
			rr := doSwarmReq(t, srv, http.MethodGet, prefix+"/swarms/"+roster.ID+"/metrics?repo="+qRepo, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s/swarms/%s/metrics status = %d, want 200: %s", prefix, roster.ID, rr.Code, rr.Body.String())
			}
			env, _ := decodeAPIEnvelope(t, rr)
			raw, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("marshal env.Data: %v", err)
			}
			var got swarm.SwarmMetrics
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal SwarmMetrics: %v", err)
			}

			if got.SwarmID != roster.ID {
				t.Fatalf("swarm_id = %q, want %q", got.SwarmID, roster.ID)
			}
			if got.TotalTurns != 3 {
				t.Fatalf("total_turns = %d, want 3", got.TotalTurns)
			}
			if got.TotalTokens != 3000 {
				t.Fatalf("total_tokens = %d, want 3000", got.TotalTokens)
			}
			if got.CachedTokens != 900 {
				t.Fatalf("cached_tokens = %d, want 900", got.CachedTokens)
			}
			if got.FirstPassRate == nil || *got.FirstPassRate != 0.5 {
				t.Fatalf("first_pass_rate = %v, want 0.5", got.FirstPassRate)
			}
			if got.SelfHealRate == nil || *got.SelfHealRate != 1.0 {
				t.Fatalf("self_heal_rate = %v, want 1.0", got.SelfHealRate)
			}
			if got.CacheHitRate == nil || *got.CacheHitRate != 0.3 {
				t.Fatalf("cache_hit_rate = %v, want 0.3", got.CacheHitRate)
			}
			if got.ValueRetentionRate == nil || *got.ValueRetentionRate != 1.0 {
				t.Fatalf("value_retention_rate = %v, want 1.0", got.ValueRetentionRate)
			}
			if got.TotalAdditions != 55 {
				t.Fatalf("total_additions = %d, want 55", got.TotalAdditions)
			}
			if got.TotalDeletions != 12 {
				t.Fatalf("total_deletions = %d, want 12", got.TotalDeletions)
			}
			if len(got.Members) != 2 || got.Members[0].Name != "worker-a" || got.Members[1].Name != "worker-b" {
				t.Fatalf("unexpected members: %+v", got.Members)
			}
		})

		t.Run("not_found_"+prefix, func(t *testing.T) {
			rr := doSwarmReq(t, srv, http.MethodGet, prefix+"/swarms/does-not-exist/metrics?repo="+qRepo, nil)
			if rr.Code != http.StatusNotFound {
				t.Fatalf("GET unknown swarm status = %d, want 404: %s", rr.Code, rr.Body.String())
			}
		})
	}
}

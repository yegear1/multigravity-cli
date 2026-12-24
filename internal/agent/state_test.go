package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStripANSI(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{
			name: "empty",
			in:   nil,
			want: "",
		},
		{
			name: "sgr colors",
			in:   []byte("\x1b[1;32mHello\x1b[0m \x1b[38;5;196mWorld\x1b[0m"),
			want: "Hello World",
		},
		{
			name: "osc title bel",
			in:   []byte("\x1b]0;Antigravity Session\x07> Type your message"),
			want: "> Type your message",
		},
		{
			name: "osc hyperlink st",
			in:   []byte("\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\"),
			want: "link",
		},
		{
			name: "cr overwrite spinner",
			in:   []byte("⠋ Thinking...\r✓ Done"),
			want: "✓ Done",
		},
		{
			name: "crlf preserved as newline",
			in:   []byte("line 1\r\nline 2\r\n"),
			want: "line 1\nline 2",
		},
		{
			name: "trailing cr does not erase line",
			in:   []byte("ready\r"),
			want: "ready",
		},
		{
			name: "erase line csi 2K",
			in:   []byte("stale text\x1b[2K> prompt"),
			want: "> prompt",
		},
		{
			name: "cursor move splits lines",
			in:   []byte("header\x1b[24;1H> "),
			want: "header\n>",
		},
		{
			name: "multiple cr overwrites",
			in:   []byte("⠋ step 1\r⠙ step 2\r⠹ step 3"),
			want: "⠹ step 3",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := StripANSI(tc.in)
			if got != tc.want {
				t.Errorf("StripANSI(%q) = %q, want %q", string(tc.in), got, tc.want)
			}
		})
	}
}

func TestStateClassifier_PrioritiesAndTransitions(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	c := NewStateClassifier(func() time.Time { return now })

	if c.State() != AttentionIdle {
		t.Fatalf("expected initial state idle, got %s", c.State())
	}

	// Working via spinner + esc to cancel
	tr := c.Classify([]byte("\x1b[36m⠋ Thinking...\x1b[0m\nesc to cancel"))
	if !tr.Changed || tr.State != AttentionWorking {
		t.Fatalf("expected transition to working, got %+v", tr)
	}

	// Working wins over stale prompt above it
	tr = c.Classify([]byte("> old prompt\nctrl+c to cancel"))
	if tr.State != AttentionWorking {
		t.Fatalf("expected working to win over earlier prompt, got %+v", tr)
	}

	// Working (strong) wins over /? for help footer
	tr = c.Classify([]byte("⠋ Generating\nesc to cancel\n/? for help"))
	if tr.State != AttentionWorking {
		t.Fatalf("expected working to win over help footer, got %+v", tr)
	}

	// Blocked overrides working
	tr = c.Classify([]byte("Thinking...\nAllow once   Always allow\n↑/↓ to navigate • enter to select"))
	if !tr.Changed || tr.State != AttentionBlocked {
		t.Fatalf("expected transition to blocked, got %+v", tr)
	}

	// Quota exhausted overrides blocked and working
	tr = c.Classify([]byte("Allow once\nError: RESOURCE_EXHAUSTED (429 Too Many Requests)"))
	if !tr.Changed || tr.State != AttentionQuotaExhausted {
		t.Fatalf("expected transition to quota_exhausted, got %+v", tr)
	}

	// Explicit prompt chrome clears quota_exhausted back to idle
	tr = c.Classify([]byte("Ask Antigravity"))
	if !tr.Changed || tr.State != AttentionIdle {
		t.Fatalf("expected transition to idle on prompt chrome, got %+v", tr)
	}

	// Other blocked patterns
	blockedSamples := []string{
		"Do you trust the authors of this folder?",
		"Proceed? [y/N]",
		"Approve this command [Y/n]",
		"Press Enter to confirm",
		"Select an option",
		"↑/↓ to navigate  enter to select",
	}
	for _, sample := range blockedSamples {
		sc := NewStateClassifier(func() time.Time { return now })
		got := sc.Classify([]byte(sample))
		if got.State != AttentionBlocked {
			t.Errorf("sample %q: got state %s, want blocked", sample, got.State)
		}
	}

	// Other quota patterns
	quotaSamples := []string{
		"API error: quota exceeded",
		"You are out of quota for today",
		"rate limit exceeded, try again later",
		"quota limit reached",
		"HTTP 429 received",
	}
	for _, sample := range quotaSamples {
		sc := NewStateClassifier(func() time.Time { return now })
		got := sc.Classify([]byte(sample))
		if got.State != AttentionQuotaExhausted {
			t.Errorf("sample %q: got state %s, want quota_exhausted", sample, got.State)
		}
	}

	// Prose "Thinking" above an explicit "> " prompt transitions working -> done
	c2 := NewStateClassifier(func() time.Time { return now })
	c2.Classify([]byte("Working..."))
	if c2.State() != AttentionWorking {
		t.Fatalf("expected working, got %s", c2.State())
	}
	tr = c2.Classify([]byte("Thinking about the fix...\nAll done!\n> Type your message"))
	if !tr.Changed || tr.State != AttentionDone {
		t.Fatalf("expected immediate working -> done on explicit prompt chrome, got %+v", tr)
	}

	// Exited is sticky
	tr = c2.MarkExited()
	if !tr.Changed || tr.State != AttentionExited {
		t.Fatalf("expected exited, got %+v", tr)
	}
	tr = c2.Classify([]byte("⠋ Thinking...\nesc to cancel"))
	if tr.Changed || tr.State != AttentionExited {
		t.Fatalf("expected exited to remain sticky, got %+v", tr)
	}
}

func TestStateClassifier_IdleHysteresis(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	c := NewStateClassifier(func() time.Time { return now })

	// Enter working state
	tr := c.Classify([]byte("Working..."))
	if !tr.Changed || tr.State != AttentionWorking {
		t.Fatalf("expected working, got %+v", tr)
	}

	// Tick 1 (no prompt chrome, 100ms elapsed): hold in working
	now = now.Add(100 * time.Millisecond)
	tr = c.Classify([]byte("some intermediate output"))
	if tr.Changed || tr.State != AttentionWorking {
		t.Fatalf("tick 1 should stay working, got %+v", tr)
	}
	if !c.PendingIdleConfirmation() {
		t.Fatal("expected PendingIdleConfirmation=true on tick 1")
	}

	// Tick 2 (no prompt chrome, 200ms elapsed): still hold
	now = now.Add(100 * time.Millisecond)
	tr = c.Classify([]byte("more neutral output"))
	if tr.Changed || tr.State != AttentionWorking {
		t.Fatalf("tick 2 should stay working, got %+v", tr)
	}
	if !c.PendingIdleConfirmation() {
		t.Fatal("expected PendingIdleConfirmation=true on tick 2")
	}

	// Tick 3 (300ms elapsed): confirmed via 3 consecutive ticks -> done
	now = now.Add(100 * time.Millisecond)
	tr = c.Classify([]byte("final neutral line"))
	if !tr.Changed || tr.State != AttentionDone {
		t.Fatalf("tick 3 should confirm done, got %+v", tr)
	}
	if c.PendingIdleConfirmation() {
		t.Fatal("expected PendingIdleConfirmation=false after transition")
	}

	// Also verify duration-based confirmation (>= 500ms on first idle observation)
	cDur := NewStateClassifier(func() time.Time { return now })
	cDur.Classify([]byte("Running tests"))
	now = now.Add(500 * time.Millisecond)
	tr = cDur.Classify([]byte("output complete"))
	if !tr.Changed || tr.State != AttentionDone {
		t.Fatalf("expected >=500ms silence to confirm done, got %+v", tr)
	}

	// Working signal resets pending idle counter
	cReset := NewStateClassifier(func() time.Time { return now })
	cReset.Classify([]byte("Working..."))
	now = now.Add(50 * time.Millisecond)
	cReset.Classify([]byte("neutral 1"))
	cReset.Classify([]byte("neutral 2"))
	if !cReset.PendingIdleConfirmation() {
		t.Fatal("expected pending idle before reset")
	}
	cReset.Classify([]byte("⠸ Still working"))
	if cReset.PendingIdleConfirmation() {
		t.Fatal("expected working signal to reset PendingIdleConfirmation")
	}
	cReset.Classify([]byte("neutral after reset 1"))
	tr = cReset.Classify([]byte("neutral after reset 2"))
	if tr.State != AttentionWorking {
		t.Fatalf("expected counter to have reset, got %+v", tr)
	}
}

func TestEnsureAgyPreInvocationHook_IdempotentAndPreservesExisting(t *testing.T) {
	profileDir := t.TempDir()
	configDir := filepath.Join(profileDir, ".gemini", "config")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}

	// Pre-populate hooks.json with another event and another PreInvocation hook.
	existing := map[string]any{
		"PostInvocation": []any{
			map[string]any{"type": "command", "command": "/usr/local/bin/other-post.sh"},
		},
		"PreInvocation": []any{
			map[string]any{"type": "command", "command": "/usr/local/bin/existing-pre.sh"},
		},
	}
	raw, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		t.Fatalf("marshal existing hooks: %v", err)
	}
	hooksJSONPath := filepath.Join(configDir, "hooks.json")
	if err := os.WriteFile(hooksJSONPath, raw, 0644); err != nil {
		t.Fatalf("write existing hooks.json: %v", err)
	}

	// First install
	scriptPath, err := EnsureAgyPreInvocationHook(profileDir)
	if err != nil {
		t.Fatalf("first EnsureAgyPreInvocationHook failed: %v", err)
	}
	expectedScript := filepath.Join(profileDir, ".multigravity", "hooks", "report-session.sh")
	if scriptPath != expectedScript {
		t.Errorf("scriptPath = %q, want %q", scriptPath, expectedScript)
	}

	info, err := os.Stat(scriptPath)
	if err != nil {
		t.Fatalf("stat script: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		t.Errorf("expected script to be executable, got mode %v", info.Mode().Perm())
	}

	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("read script: %v", err)
	}
	scriptText := string(scriptBytes)
	for _, needle := range []string{"MG_SESSION_ID", "MG_DAEMON_URL", "MG_API_TOKEN", "report-session", "conversation_id", "transcript_path"} {
		if !strings.Contains(scriptText, needle) {
			t.Errorf("hook script missing %q", needle)
		}
	}

	// Second install must be idempotent
	scriptPath2, err := EnsureAgyPreInvocationHook(profileDir)
	if err != nil {
		t.Fatalf("second EnsureAgyPreInvocationHook failed: %v", err)
	}
	if scriptPath2 != scriptPath {
		t.Errorf("second call returned %q, want %q", scriptPath2, scriptPath)
	}

	mergedRaw, err := os.ReadFile(hooksJSONPath)
	if err != nil {
		t.Fatalf("read merged hooks.json: %v", err)
	}
	var merged map[string]any
	if err := json.Unmarshal(mergedRaw, &merged); err != nil {
		t.Fatalf("unmarshal merged hooks.json: %v", err)
	}

	postHooks, ok := merged["PostInvocation"].([]any)
	if !ok || len(postHooks) != 1 {
		t.Fatalf("expected PostInvocation to be preserved with 1 entry, got %#v", merged["PostInvocation"])
	}

	preHooks, ok := merged["PreInvocation"].([]any)
	if !ok || len(preHooks) != 2 {
		t.Fatalf("expected PreInvocation to have 2 entries (existing + ours, no duplicate), got %#v", merged["PreInvocation"])
	}
}

func TestBuildAgentEnv_HygieneAndDaemonVars(t *testing.T) {
	tempHome := t.TempDir()
	profDir := filepath.Join(tempHome, "AntigravityProfiles", "hygiene-prof")
	if err := os.MkdirAll(profDir, 0755); err != nil {
		t.Fatalf("mkdir profile dir: %v", err)
	}

	t.Setenv("MULTIGRAVITY_HOME", filepath.Join(tempHome, "AntigravityProfiles"))
	t.Setenv("REAL_HOME", tempHome)

	// Leak all prohibited parent env vars
	leaked := []string{
		"ELECTRON_RUN_AS_NODE",
		"CLAUDECODE",
		"CLAUDE_CODE_CHILD_SESSION",
		"CLAUDE_CODE_SESSION_ID",
		"CLAUDE_CODE_MESSAGING_TOKEN",
		"CODEX_THREAD_ID",
		"TMUX",
		"TMUX_PANE",
		"STY",
		"ZELLIJ",
		"ZELLIJ_SESSION_NAME",
	}
	for _, k := range leaked {
		t.Setenv(k, "leaked-value")
	}
	// Clear TERM / COLORTERM to ensure defaults are populated
	t.Setenv("TERM", "")
	t.Setenv("COLORTERM", "")

	env, err := BuildAgentEnv(CreateSessionOptions{
		Profile:   "hygiene-prof",
		Command:   "agy",
		DaemonURL: "http://127.0.0.1:9090/",
		APIToken:  "tok-123",
	})
	if err != nil {
		t.Fatalf("BuildAgentEnv failed: %v", err)
	}

	envMap := make(map[string]string, len(env))
	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	for _, k := range leaked {
		if val, exists := envMap[k]; exists {
			t.Errorf("expected leaked env var %q to be stripped, got %q", k, val)
		}
	}

	if envMap["TERM"] != "xterm-256color" {
		t.Errorf("expected TERM=xterm-256color, got %q", envMap["TERM"])
	}
	if envMap["COLORTERM"] != "truecolor" {
		t.Errorf("expected COLORTERM=truecolor, got %q", envMap["COLORTERM"])
	}
	if envMap["MG_PROFILE"] != "hygiene-prof" {
		t.Errorf("expected MG_PROFILE=hygiene-prof, got %q", envMap["MG_PROFILE"])
	}
	if envMap["MG_DAEMON_URL"] != "http://127.0.0.1:9090" {
		t.Errorf("expected MG_DAEMON_URL=http://127.0.0.1:9090, got %q", envMap["MG_DAEMON_URL"])
	}
	if envMap["MG_API_TOKEN"] != "tok-123" {
		t.Errorf("expected MG_API_TOKEN=tok-123, got %q", envMap["MG_API_TOKEN"])
	}
}

func TestManager_StateCallbacksAndSessionMetadata(t *testing.T) {
	mgr := NewManager()

	var (
		mu     sync.Mutex
		events []Session
	)
	doneCh := make(chan struct{}, 16)
	mgr.SetOnStateChange(func(s Session) {
		mu.Lock()
		events = append(events, s)
		mu.Unlock()
		select {
		case doneCh <- struct{}{}:
		default:
		}
	})

	cmdName := "sh"
	cmdArgs := []string{"-c", "echo \"SID=$MG_SESSION_ID\"; printf '⠋ Working...\\r'; sleep 0.05; printf '> Type your message\\n'"}
	if runtime.GOOS == "windows" {
		cmdName = "cmd"
		cmdArgs = []string{"/c", "echo SID=%MG_SESSION_ID% & echo Working..."}
	}

	inst, err := mgr.StartSession(CreateSessionOptions{
		Command: cmdName,
		Args:    cmdArgs,
		Label:   "primary-agy",
		DeckID:  "deck-1",
		GroupID: "group-a",
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	info := inst.GetInfo()
	if info.Label != "primary-agy" || info.DeckID != "deck-1" || info.GroupID != "group-a" {
		t.Errorf("metadata mismatch: label=%q deck=%q group=%q", info.Label, info.DeckID, info.GroupID)
	}

	// Metrics refresh should succeed cleanly (and on Linux return > 0 for live process or >= 0 generally)
	mgr.RefreshSessionMetrics(info.ID)
	if runtime.GOOS == "linux" {
		mem, _ := ReadProcessMetrics(os.Getpid())
		if mem == 0 {
			t.Errorf("expected non-zero RSS memory for current process on Linux")
		}
	}

	// ReportConversation updates fields and emits state change callback
	if err := mgr.ReportSessionConversation(info.ID, "conv-42", "/tmp/transcript.jsonl"); err != nil {
		t.Fatalf("ReportSessionConversation failed: %v", err)
	}
	updated := inst.GetInfo()
	if updated.ConversationID != "conv-42" || updated.TranscriptPath != "/tmp/transcript.jsonl" {
		t.Errorf("unexpected conversation metadata: %+v", updated)
	}

	// Simulate done -> MarkSessionSeen transitions done -> idle and clears UnseenDone
	inst.mu.Lock()
	inst.info.AttentionState = AttentionDone
	inst.info.UnseenDone = true
	inst.classifier.state = AttentionDone
	inst.classifier.seen = false
	inst.mu.Unlock()

	if err := mgr.MarkSessionSeen(info.ID); err != nil {
		t.Fatalf("MarkSessionSeen failed: %v", err)
	}
	seenInfo := inst.GetInfo()
	if seenInfo.UnseenDone {
		t.Errorf("expected UnseenDone=false after MarkSessionSeen")
	}
	if seenInfo.AttentionState != AttentionIdle {
		t.Errorf("expected AttentionState=idle after MarkSessionSeen, got %s", seenInfo.AttentionState)
	}

	// Wait for process to finish and verify MG_SESSION_ID was injected + AttentionExited reached
	if !inst.Wait(5 * time.Second) {
		t.Fatal("session did not exit in time")
	}
	time.Sleep(50 * time.Millisecond)

	out := string(inst.GetOutput(0))
	expectedSID := "SID=" + info.ID
	if !strings.Contains(out, expectedSID) {
		t.Errorf("expected output to contain %q, got %q", expectedSID, out)
	}

	finalInfo := inst.GetInfo()
	if finalInfo.AttentionState != AttentionExited {
		t.Errorf("expected final AttentionState=exited, got %s", finalInfo.AttentionState)
	}

	// Verify state change callbacks fired for conversation, idle, and exited
	deadline := time.After(2 * time.Second)
	var sawConv, sawIdle, sawExited bool
	for !(sawConv && sawIdle && sawExited) {
		mu.Lock()
		for _, ev := range events {
			if ev.ConversationID == "conv-42" {
				sawConv = true
			}
			if ev.AttentionState == AttentionIdle {
				sawIdle = true
			}
			if ev.AttentionState == AttentionExited {
				sawExited = true
			}
		}
		mu.Unlock()
		if sawConv && sawIdle && sawExited {
			break
		}
		select {
		case <-doneCh:
		case <-deadline:
			t.Fatalf("timed out waiting for callbacks: sawConv=%v sawIdle=%v sawExited=%v events=%d", sawConv, sawIdle, sawExited, len(events))
		}
	}
}

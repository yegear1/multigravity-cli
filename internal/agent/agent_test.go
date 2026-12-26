package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetectAgentType(t *testing.T) {
	tests := []struct {
		cmd      string
		expected string
	}{
		{"claude", "claude"},
		{"/usr/local/bin/claude", "claude"},
		{"claude.exe", "claude"},
		{"aider", "aider"},
		{"python -m aider", "custom"},
		{"opencode", "opencode"},
		{"open-code", "opencode"},
		{"agy", "agy"},
		{"antigravity", "agy"},
		{"codex", "codex"},
		{"/usr/local/bin/codex", "codex"},
		{"codex.exe", "codex"},
		{"bash", "custom"},
		{"sh", "custom"},
	}

	for _, tc := range tests {
		got := DetectAgentType(tc.cmd)
		if got != tc.expected {
			t.Errorf("DetectAgentType(%q) = %q; want %q", tc.cmd, got, tc.expected)
		}
	}
}

func TestBuildAgentEnv(t *testing.T) {
	tempHome := t.TempDir()
	profDir := filepath.Join(tempHome, "AntigravityProfiles", "test-agent-prof")
	if err := os.MkdirAll(profDir, 0755); err != nil {
		t.Fatalf("failed to create profile dir: %v", err)
	}

	t.Setenv("MULTIGRAVITY_HOME", filepath.Join(tempHome, "AntigravityProfiles"))
	t.Setenv("REAL_HOME", tempHome)

	opts := CreateSessionOptions{
		Profile:    "test-agent-prof",
		Command:    "claude",
		GatewayURL: "http://127.0.0.1:8080",
		GatewayKey: "secret-test-key",
		WorktreeID: "wt-agent-123",
		Env: map[string]string{
			"CUSTOM_VAR": "custom_val",
		},
	}

	env, err := BuildAgentEnv(opts)
	if err != nil {
		t.Fatalf("BuildAgentEnv failed: %v", err)
	}

	envMap := make(map[string]string)
	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	// Verify HOME / USERPROFILE isolation
	if envMap["HOME"] != profDir && envMap["USERPROFILE"] != profDir {
		t.Errorf("expected HOME or USERPROFILE to be %q, got HOME=%q USERPROFILE=%q", profDir, envMap["HOME"], envMap["USERPROFILE"])
	}

	// Verify Gateway URL injection
	if envMap["ANTHROPIC_BASE_URL"] != "http://127.0.0.1:8080/v1" {
		t.Errorf("expected ANTHROPIC_BASE_URL=http://127.0.0.1:8080/v1, got %q", envMap["ANTHROPIC_BASE_URL"])
	}
	if envMap["ANTHROPIC_API_KEY"] != "secret-test-key" {
		t.Errorf("expected ANTHROPIC_API_KEY=secret-test-key, got %q", envMap["ANTHROPIC_API_KEY"])
	}

	// Verify Custom vars & Multigravity metadata
	if envMap["CUSTOM_VAR"] != "custom_val" {
		t.Errorf("expected CUSTOM_VAR=custom_val, got %q", envMap["CUSTOM_VAR"])
	}
	if envMap["MULTIGRAVITY_PROFILE"] != "test-agent-prof" {
		t.Errorf("expected MULTIGRAVITY_PROFILE=test-agent-prof, got %q", envMap["MULTIGRAVITY_PROFILE"])
	}
	if envMap["MULTIGRAVITY_WORKTREE"] != "wt-agent-123" {
		t.Errorf("expected MULTIGRAVITY_WORKTREE=wt-agent-123, got %q", envMap["MULTIGRAVITY_WORKTREE"])
	}
	if envMap["MULTIGRAVITY_AGENT_TYPE"] != "claude" {
		t.Errorf("expected MULTIGRAVITY_AGENT_TYPE=claude, got %q", envMap["MULTIGRAVITY_AGENT_TYPE"])
	}
}

func TestBuildAgentEnv_Codex(t *testing.T) {
	tempHome := t.TempDir()
	profDir := filepath.Join(tempHome, "AntigravityProfiles", "test-codex-prof")
	if err := os.MkdirAll(profDir, 0755); err != nil {
		t.Fatalf("failed to create profile dir: %v", err)
	}

	t.Setenv("MULTIGRAVITY_HOME", filepath.Join(tempHome, "AntigravityProfiles"))
	t.Setenv("REAL_HOME", tempHome)

	opts := CreateSessionOptions{
		Profile:    "test-codex-prof",
		AgentType:  "codex",
		Command:    "codex",
		GatewayURL: "http://127.0.0.1:8080",
		GatewayKey: "codex-test-key",
	}

	env, err := BuildAgentEnv(opts)
	if err != nil {
		t.Fatalf("BuildAgentEnv failed: %v", err)
	}

	envMap := make(map[string]string)
	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	// Verify CODEX_HOME isolation to profile dir
	expectedCodexHome := filepath.Join(profDir, ".codex")
	if envMap["CODEX_HOME"] != expectedCodexHome {
		t.Errorf("expected CODEX_HOME=%q, got %q", expectedCodexHome, envMap["CODEX_HOME"])
	}

	// Verify Gateway URL injection for Codex (OpenAI-compatible)
	if envMap["OPENAI_BASE_URL"] != "http://127.0.0.1:8080/v1" {
		t.Errorf("expected OPENAI_BASE_URL=http://127.0.0.1:8080/v1, got %q", envMap["OPENAI_BASE_URL"])
	}
	if envMap["OPENAI_API_BASE"] != "http://127.0.0.1:8080/v1" {
		t.Errorf("expected OPENAI_API_BASE=http://127.0.0.1:8080/v1, got %q", envMap["OPENAI_API_BASE"])
	}
	if envMap["OPENAI_API_KEY"] != "codex-test-key" {
		t.Errorf("expected OPENAI_API_KEY=codex-test-key, got %q", envMap["OPENAI_API_KEY"])
	}

	// Verify Multigravity metadata
	if envMap["MULTIGRAVITY_AGENT_TYPE"] != "codex" {
		t.Errorf("expected MULTIGRAVITY_AGENT_TYPE=codex, got %q", envMap["MULTIGRAVITY_AGENT_TYPE"])
	}
}

func TestManagerSessionLifecycle(t *testing.T) {
	mgr := NewManager()

	cmdName := "sh"
	cmdArgs := []string{"-c", "echo 'hello from pty'; read line; echo \"got: $line\""}
	if os.PathSeparator == '\\' {
		cmdName = "cmd"
		cmdArgs = []string{"/c", "echo hello from pty& set /p line=& call echo got: %line%"}
	}

	opts := CreateSessionOptions{
		Command: cmdName,
		Args:    cmdArgs,
		Rows:    24,
		Cols:    80,
	}

	inst, err := mgr.StartSession(opts)
	if err != nil {
		t.Fatalf("failed to start session: %v", err)
	}

	info := inst.GetInfo()
	if info.Status != StatusRunning {
		t.Fatalf("expected session status running, got %s", info.Status)
	}
	if info.PID <= 0 {
		t.Fatalf("expected valid PID > 0, got %d", info.PID)
	}

	// Subscribe to output
	ch, unsub, err := mgr.SubscribeSession(info.ID)
	if err != nil {
		t.Fatalf("failed to subscribe: %v", err)
	}
	defer unsub()

	// Wait for initial echo output
	gotInitial := false
	timeout := time.After(3 * time.Second)
waitEcho:
	for {
		select {
		case chunk, ok := <-ch:
			if !ok {
				break waitEcho
			}
			if strings.Contains(chunk.Data, "hello from pty") {
				gotInitial = true
				break waitEcho
			}
		case <-timeout:
			break waitEcho
		}
	}

	if !gotInitial {
		// Also check GetOutput
		out, _ := mgr.GetSessionOutput(info.ID, 0)
		if !strings.Contains(string(out), "hello from pty") {
			t.Fatalf("did not receive expected initial output, got: %q", string(out))
		}
	}

	// Test Resize
	if err := mgr.ResizeSession(info.ID, 30, 100); err != nil {
		t.Errorf("failed to resize session: %v", err)
	}
	info = inst.GetInfo()
	if info.Rows != 30 || info.Cols != 100 {
		t.Errorf("expected rows=30, cols=100, got rows=%d, cols=%d", info.Rows, info.Cols)
	}

	// Write input to session
	if err := mgr.WriteSessionInput(info.ID, []byte("interactive input\r\n")); err != nil {
		t.Fatalf("failed to write input: %v", err)
	}

	// Wait for response or completion
	inst.Wait(5 * time.Second)
	time.Sleep(50 * time.Millisecond)

	info = inst.GetInfo()
	if info.Status != StatusExited {
		t.Errorf("expected session to exit, got %s", info.Status)
	}
	if info.ExitCode != 0 {
		t.Errorf("expected exit code 0, got %d", info.ExitCode)
	}

	// Verify complete output
	out, err := mgr.GetSessionOutput(info.ID, 0)
	if err != nil {
		t.Fatalf("failed to get session output: %v", err)
	}
	outStr := string(out)
	if !strings.Contains(outStr, "got: interactive input") {
		t.Errorf("expected output to contain 'got: interactive input', got %q", outStr)
	}

	// Test ListSessions
	sessions := mgr.ListSessions(SessionFilter{})
	if len(sessions) != 1 {
		t.Errorf("expected 1 session in list, got %d", len(sessions))
	}

	// Test PruneSessions
	pruned := mgr.PruneSessions(1 * time.Nanosecond)
	if pruned != 1 {
		t.Errorf("expected 1 session pruned, got %d", pruned)
	}
	sessions = mgr.ListSessions(SessionFilter{})
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions after prune, got %d", len(sessions))
	}
}

func TestSupportsNativeSandbox(t *testing.T) {
	if !SupportsNativeSandbox("codex") {
		t.Error("expected codex to support native sandbox")
	}
	if !SupportsNativeSandbox("Codex") {
		t.Error("expected Codex (case-insensitive) to support native sandbox")
	}
	for _, runner := range []string{"claude", "aider", "opencode", "agy", "custom", "bash"} {
		if SupportsNativeSandbox(runner) {
			t.Errorf("expected runner %q to not support native sandbox", runner)
		}
	}
}

func TestWrapWithAgentGuard(t *testing.T) {
	// Standard wrapping with default role
	cmd, args := WrapWithAgentGuard("claude", []string{"-p", "fix bug"}, "/repo/path", "")
	if cmd != "agent-guard" {
		t.Errorf("expected cmd 'agent-guard', got %q", cmd)
	}
	expectedArgs := []string{"wrap", "--role", "developer", "--repo", "/repo/path", "--", "claude", "-p", "fix bug"}
	if len(args) != len(expectedArgs) {
		t.Fatalf("expected %d args, got %d: %v", len(expectedArgs), len(args), args)
	}
	for i, a := range expectedArgs {
		if args[i] != a {
			t.Errorf("args[%d] = %q, want %q", i, args[i], a)
		}
	}

	// Custom role
	cmd, args = WrapWithAgentGuard("aider", []string{"--message", "hi"}, "/repo/path", "auditor")
	if cmd != "agent-guard" || args[2] != "auditor" {
		t.Errorf("expected custom role 'auditor', got: %v", args)
	}

	// Idempotent wrapping (do not wrap twice)
	cmd2, args2 := WrapWithAgentGuard(cmd, args, "/repo/path", "developer")
	if cmd2 != cmd || len(args2) != len(args) {
		t.Errorf("expected idempotent wrap, got %s %v", cmd2, args2)
	}
}

func TestValidatePathWithinRepo(t *testing.T) {
	repoDir := "/home/user/project"

	// Paths inside repo
	validPaths := []string{
		"file.txt",
		"src/main.go",
		"./src/main.go",
		"/home/user/project/file.txt",
		"/home/user/project/sub/dir/nested.go",
	}
	for _, p := range validPaths {
		if err := ValidatePathWithinRepo(repoDir, p); err != nil {
			t.Errorf("expected path %q to be valid inside %q, got err: %v", p, repoDir, err)
		}
	}

	// Paths outside repo
	invalidPaths := []string{
		"../outside.txt",
		"../../etc/passwd",
		"/etc/passwd",
		"/home/user/other-project",
		"/home/user/project/../../escape",
	}
	for _, p := range invalidPaths {
		if err := ValidatePathWithinRepo(repoDir, p); err == nil {
			t.Errorf("expected path %q to fail validation against %q, but got nil", p, repoDir)
		}
	}
}

func TestInterceptSubshellMutation(t *testing.T) {
	repoDir := "/home/user/project"

	// Valid subshell operations within repository root
	validCmds := []string{
		"echo hello",
		"cat README.md",
		"touch file.txt",
		"touch src/main.go",
		"echo 'data' > output.log",
		"echo 'more' >> logs/run.log",
		"rm -rf ./build",
		"cp src/a.go src/b.go",
		"mv old.txt new.txt",
		"mkdir -p internal/foo",
		"git status",
		"git -C ./submodule status",
		"sed -i 's/a/b/' file.txt",
	}
	for _, cmd := range validCmds {
		if err := InterceptSubshellMutation(repoDir, cmd); err != nil {
			t.Errorf("expected subshell command %q to be allowed, got: %v", cmd, err)
		}
	}

	// Blocked subshell mutations attempting writes outside repository root
	blockedCmds := []struct {
		cmd  string
		desc string
	}{
		{"touch /tmp/evil.txt", "absolute path mutation outside repo"},
		{"touch ../outside.txt", "relative traversal mutation outside repo"},
		{"rm -rf /var/log", "destructive rm outside repo"},
		{"rm ../file.txt", "destructive rm via path traversal"},
		{"cp file.txt /etc/hosts", "copying outside repo"},
		{"mv file.txt ../stolen.txt", "moving outside repo"},
		{"mkdir -p /root/secret", "creating directory outside repo"},
		{"echo 'hack' > /etc/shadow", "output redirection outside repo"},
		{"echo 'bad' >> ../other.log", "append redirection outside repo"},
		{"git -C /other/repo commit -m 'oops'", "git targeting outside repo"},
		{"git --git-dir=/other/repo/.git commit", "git dir outside repo"},
		{"sed -i 's/a/b/' ../outside.txt", "sed in-place outside repo"},
		{"echo OK; rm -rf /etc", "chained command containing mutation outside repo"},
		{"ls && touch /tmp/bad", "&& chained mutation outside repo"},
	}

	for _, tc := range blockedCmds {
		if err := InterceptSubshellMutation(repoDir, tc.cmd); err == nil {
			t.Errorf("expected command %q (%s) to be intercepted and blocked, but got nil", tc.cmd, tc.desc)
		}
	}
}

func TestWrapWithAgentGuardWithOptions_Roles(t *testing.T) {
	// 1. Researcher persona auto-activates --read-only
	cmd, args := WrapWithAgentGuardWithOptions("claude", []string{"-p", "audit"}, GuardOptions{
		RepoPath: "/repo/path",
		Role:     RoleResearcher,
	})
	if cmd != "agent-guard" {
		t.Fatalf("expected agent-guard, got %q", cmd)
	}
	expectedResearcher := []string{"wrap", "--role", "researcher", "--repo", "/repo/path", "--read-only", "--", "claude", "-p", "audit"}
	if strings.Join(args, " ") != strings.Join(expectedResearcher, " ") {
		t.Errorf("got %v, want %v", args, expectedResearcher)
	}

	// 2. Verifier persona without read-only
	cmd, args = WrapWithAgentGuardWithOptions("agy", []string{"-p", "verify"}, GuardOptions{
		RepoPath: "/repo/path",
		Role:     RoleVerifier,
	})
	expectedVerifier := []string{"wrap", "--role", "verifier", "--repo", "/repo/path", "--", "agy", "-p", "verify"}
	if strings.Join(args, " ") != strings.Join(expectedVerifier, " ") {
		t.Errorf("got %v, want %v", args, expectedVerifier)
	}

	// 3. Developer with explicit read-only
	cmd, args = WrapWithAgentGuardWithOptions("claude", []string{"-p", "inspect"}, GuardOptions{
		RepoPath: "/repo/path",
		Role:     RoleDeveloper,
		ReadOnly: true,
	})
	expectedDevReadOnly := []string{"wrap", "--role", "developer", "--repo", "/repo/path", "--read-only", "--", "claude", "-p", "inspect"}
	if strings.Join(args, " ") != strings.Join(expectedDevReadOnly, " ") {
		t.Errorf("got %v, want %v", args, expectedDevReadOnly)
	}
}

func TestInterceptSubshellMutationWithRole_Personas(t *testing.T) {
	repoDir := "/home/user/project"

	// 1. Researcher role (strictly read-only)
	allowedResearcher := []string{
		"cat README.md",
		"grep -r 'func' .",
		"git status",
		"git diff",
		"git log -n 5",
		"echo 'discard' > /dev/null",
	}
	for _, cmd := range allowedResearcher {
		if err := InterceptSubshellMutationWithRole(repoDir, cmd, RoleResearcher, false); err != nil {
			t.Errorf("expected researcher command %q to be allowed, got: %v", cmd, err)
		}
	}

	blockedResearcher := []string{
		"touch newfile.txt",
		"rm file.txt",
		"mkdir -p temp",
		"echo 'data' > output.log",
		"echo 'data' >> output.log",
		"git commit -m 'write'",
		"git push origin main",
		"git reset --hard HEAD",
		"git checkout -b feature",
		"sed -i 's/a/b/' file.txt",
	}
	for _, cmd := range blockedResearcher {
		if err := InterceptSubshellMutationWithRole(repoDir, cmd, RoleResearcher, false); err == nil {
			t.Errorf("expected researcher command %q to be blocked, but was allowed", cmd)
		}
	}

	// 2. Verifier role (allowed test execution, blocked code/repo mutations)
	allowedVerifier := []string{
		"go test ./...",
		"cargo test",
		"pytest",
		"golangci-lint run",
		"git diff",
		"git status",
		"go test -v ./... > test.log 2>&1",
		"go test ./... > /dev/null",
	}
	for _, cmd := range allowedVerifier {
		if err := InterceptSubshellMutationWithRole(repoDir, cmd, RoleVerifier, false); err != nil {
			t.Errorf("expected verifier command %q to be allowed, got: %v", cmd, err)
		}
	}

	blockedVerifier := []string{
		"touch main.go",
		"rm -rf src/",
		"echo 'package bad' > main.go",
		"git commit -m 'test fix'",
		"git push origin main",
		"sed -i 's/foo/bar/' main.go",
	}
	for _, cmd := range blockedVerifier {
		if err := InterceptSubshellMutationWithRole(repoDir, cmd, RoleVerifier, false); err == nil {
			t.Errorf("expected verifier command %q to be blocked, but was allowed", cmd)
		}
	}

	// 3. Developer role with ReadOnly = true
	blockedDevReadOnly := []string{
		"touch main.go",
		"echo 'hello' > out.txt",
		"rm file.txt",
		"git commit -m 'fail'",
	}
	for _, cmd := range blockedDevReadOnly {
		if err := InterceptSubshellMutationWithRole(repoDir, cmd, RoleDeveloper, true); err == nil {
			t.Errorf("expected developer read-only command %q to be blocked, but was allowed", cmd)
		}
	}
}

func TestStartSession_SandboxWrapping(t *testing.T) {
	mgr := NewManager()
	testRepo := t.TempDir()

	var capturedOpts CreateSessionOptions
	cleanup := SetTestHooks(func(opts CreateSessionOptions) *exec.Cmd {
		capturedOpts = opts
		return exec.Command("sh", "-c", "echo 'dummy'")
	})
	defer cleanup()

	// 1. Non-native runner (claude) with Sandbox: true gets wrapped with agent-guard
	inst, err := mgr.StartSession(CreateSessionOptions{
		AgentType: "claude",
		Command:   "claude",
		Args:      []string{"-p", "hello"},
		Cwd:       testRepo,
		RepoPath:  testRepo,
		Sandbox:   true,
	})
	if err != nil {
		t.Fatalf("failed to start session: %v", err)
	}

	info := inst.GetInfo()
	if info.Command != "agent-guard" {
		t.Errorf("expected command 'agent-guard', got %q", info.Command)
	}
	expectedArgs := []string{"wrap", "--role", "developer", "--repo", testRepo, "--", "claude", "-p", "hello"}
	if len(info.Args) != len(expectedArgs) {
		t.Fatalf("expected %d args, got %d: %v", len(expectedArgs), len(info.Args), info.Args)
	}
	for i, a := range expectedArgs {
		if info.Args[i] != a {
			t.Errorf("info.Args[%d] = %q, want %q", i, info.Args[i], a)
		}
	}
	if capturedOpts.Command != "agent-guard" {
		t.Errorf("expected captured Command to be 'agent-guard', got %q", capturedOpts.Command)
	}

	// 2. Native runner (codex) with Sandbox: true does NOT get wrapped with agent-guard
	instCodex, err := mgr.StartSession(CreateSessionOptions{
		AgentType: "codex",
		Command:   "codex",
		Args:      []string{"exec", "--sandbox", "workspace-write", "fix bug"},
		Cwd:       testRepo,
		RepoPath:  testRepo,
		Sandbox:   true,
	})
	if err != nil {
		t.Fatalf("failed to start codex session: %v", err)
	}

	infoCodex := instCodex.GetInfo()
	if infoCodex.Command != "codex" {
		t.Errorf("expected codex command to NOT be wrapped with agent-guard, got %q", infoCodex.Command)
	}
	if capturedOpts.Command != "codex" {
		t.Errorf("expected captured Command to be 'codex', got %q", capturedOpts.Command)
	}
}

func TestSessionMultipleSubscribersAndResize(t *testing.T) {
	mgr := NewManager()

	cmdName := "sh"
	cmdArgs := []string{"-c", "echo 'multiplex-start'; read l; echo 'multiplex-end'"}
	if os.PathSeparator == '\\' {
		cmdName = "cmd"
		cmdArgs = []string{"/c", "echo multiplex-start& set /p l=& echo multiplex-end"}
	}

	inst, err := mgr.StartSession(CreateSessionOptions{
		Command: cmdName,
		Args:    cmdArgs,
		Rows:    24,
		Cols:    80,
	})
	if err != nil {
		t.Fatalf("failed to start session: %v", err)
	}

	sub1, unsub1, err := mgr.SubscribeSession(inst.GetInfo().ID)
	if err != nil {
		t.Fatalf("sub1 failed: %v", err)
	}
	defer unsub1()

	sub2, unsub2, err := mgr.SubscribeSession(inst.GetInfo().ID)
	if err != nil {
		t.Fatalf("sub2 failed: %v", err)
	}
	defer unsub2()

	// Both subscribers should receive the initial chunk
	received1, received2 := false, false
	timeout := time.After(3 * time.Second)

waitLoop:
	for !received1 || !received2 {
		select {
		case chunk, ok := <-sub1:
			if ok && strings.Contains(chunk.Data, "multiplex-start") {
				received1 = true
			}
		case chunk, ok := <-sub2:
			if ok && strings.Contains(chunk.Data, "multiplex-start") {
				received2 = true
			}
		case <-timeout:
			break waitLoop
		}
	}

	if !received1 || !received2 {
		t.Errorf("expected both subscribers to receive output, sub1=%v sub2=%v", received1, received2)
	}

	// Test Resize across manager
	if err := mgr.ResizeSession(inst.GetInfo().ID, 50, 150); err != nil {
		t.Errorf("resize failed: %v", err)
	}
	if inst.GetInfo().Rows != 50 || inst.GetInfo().Cols != 150 {
		t.Errorf("expected rows=50 cols=150, got rows=%d cols=%d", inst.GetInfo().Rows, inst.GetInfo().Cols)
	}

	// Write input to finish
	_ = mgr.WriteSessionInput(inst.GetInfo().ID, []byte("ok\r\n"))
	inst.Wait(3 * time.Second)
}

func TestBuildAgentEnvTraceID(t *testing.T) {
	// 1. Explicit TraceID in CreateSessionOptions
	opts := CreateSessionOptions{
		Command: "echo",
		TraceID: "tr-session-abc",
	}
	env, err := BuildAgentEnv(opts)
	if err != nil {
		t.Fatalf("BuildAgentEnv failed: %v", err)
	}

	foundMaestri := false
	foundMg := false
	for _, e := range env {
		if e == "MAESTRI_TRACE_ID=tr-session-abc" {
			foundMaestri = true
		}
		if e == "MULTIGRAVITY_TRACE_ID=tr-session-abc" {
			foundMg = true
		}
	}
	if !foundMaestri {
		t.Errorf("expected MAESTRI_TRACE_ID=tr-session-abc in env, got: %v", env)
	}
	if !foundMg {
		t.Errorf("expected MULTIGRAVITY_TRACE_ID=tr-session-abc in env, got: %v", env)
	}

	// 2. Ingest from host environment fallback
	t.Setenv("MAESTRI_TRACE_ID", "tr-host-env-xyz")
	opts2 := CreateSessionOptions{
		Command: "echo",
	}
	env2, err := BuildAgentEnv(opts2)
	if err != nil {
		t.Fatalf("BuildAgentEnv failed: %v", err)
	}
	foundFallback := false
	for _, e := range env2 {
		if e == "MAESTRI_TRACE_ID=tr-host-env-xyz" {
			foundFallback = true
		}
	}
	if !foundFallback {
		t.Errorf("expected MAESTRI_TRACE_ID=tr-host-env-xyz in env from host, got: %v", env2)
	}
}

func TestBuildAgentEnv_Worktree(t *testing.T) {
	tempHome := t.TempDir()
	baseRepo := filepath.Join(tempHome, "repos", "sample-project")
	worktreeDir := filepath.Join(baseRepo, ".multigravity", "worktrees", "wave-42-task-01")
	worktreeSrc := filepath.Join(worktreeDir, "src")

	binName := "bin"
	if os.PathSeparator == '\\' {
		binName = "Scripts"
	}
	venvBin := filepath.Join(baseRepo, ".venv", binName)
	nodeBin := filepath.Join(baseRepo, "node_modules", ".bin")

	for _, d := range []string{venvBin, nodeBin, worktreeSrc} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatalf("failed to create directory %s: %v", d, err)
		}
	}

	// Case 1: WorktreeID and explicit RepoPath
	opts := CreateSessionOptions{
		Command:    "echo",
		WorktreeID: "wave-42-task-01",
		RepoPath:   baseRepo,
		Cwd:        worktreeDir,
	}

	env, err := BuildAgentEnv(opts)
	if err != nil {
		t.Fatalf("BuildAgentEnv failed: %v", err)
	}

	envMap := make(map[string]string)
	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	expectedVenv := filepath.Join(baseRepo, ".venv")
	if envMap["UV_PROJECT_ENVIRONMENT"] != expectedVenv {
		t.Errorf("expected UV_PROJECT_ENVIRONMENT=%q, got %q", expectedVenv, envMap["UV_PROJECT_ENVIRONMENT"])
	}
	if envMap["VIRTUAL_ENV"] != expectedVenv {
		t.Errorf("expected VIRTUAL_ENV=%q, got %q", expectedVenv, envMap["VIRTUAL_ENV"])
	}

	expectedNodeModules := filepath.Join(baseRepo, "node_modules")
	if envMap["NODE_PATH"] != expectedNodeModules {
		t.Errorf("expected NODE_PATH=%q, got %q", expectedNodeModules, envMap["NODE_PATH"])
	}

	sep := string(os.PathListSeparator)
	expectedPythonPath := worktreeSrc + sep + worktreeDir
	if envMap["PYTHONPATH"] != expectedPythonPath {
		t.Errorf("expected PYTHONPATH=%q, got %q", expectedPythonPath, envMap["PYTHONPATH"])
	}

	if !strings.Contains(envMap["PATH"], venvBin) {
		t.Errorf("expected PATH to contain venv bin %q, got: %s", venvBin, envMap["PATH"])
	}
	if !strings.Contains(envMap["PATH"], nodeBin) {
		t.Errorf("expected PATH to contain node_modules bin %q, got: %s", nodeBin, envMap["PATH"])
	}

	// Case 2: Inferred baseRepoPath from Cwd containing .multigravity/worktrees/ without RepoPath
	optsInferred := CreateSessionOptions{
		Command: "echo",
		Cwd:     worktreeDir,
	}

	envInferred, err := BuildAgentEnv(optsInferred)
	if err != nil {
		t.Fatalf("BuildAgentEnv (inferred) failed: %v", err)
	}

	envMapInferred := make(map[string]string)
	for _, e := range envInferred {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMapInferred[parts[0]] = parts[1]
		}
	}

	if envMapInferred["UV_PROJECT_ENVIRONMENT"] != expectedVenv {
		t.Errorf("inferred: expected UV_PROJECT_ENVIRONMENT=%q, got %q", expectedVenv, envMapInferred["UV_PROJECT_ENVIRONMENT"])
	}
	if envMapInferred["NODE_PATH"] != expectedNodeModules {
		t.Errorf("inferred: expected NODE_PATH=%q, got %q", expectedNodeModules, envMapInferred["NODE_PATH"])
	}
	if envMapInferred["PYTHONPATH"] != expectedPythonPath {
		t.Errorf("inferred: expected PYTHONPATH=%q, got %q", expectedPythonPath, envMapInferred["PYTHONPATH"])
	}
}

func TestIsReadOnlyRole_MonitorAndVerifier(t *testing.T) {
	if !IsReadOnlyRole(RoleMonitor) {
		t.Errorf("expected IsReadOnlyRole(%q) == true", RoleMonitor)
	}
	if IsReadOnlyRole(RoleVerifier) {
		t.Errorf("expected IsReadOnlyRole(%q) == false", RoleVerifier)
	}
}

func TestIsProtectedControlPath(t *testing.T) {
	repoDir := "/home/user/project"

	protected := []string{
		".multigravity/swarms",
		".multigravity/swarms/swm-1/board.jsonl",
		"./.multigravity/swarms/foo",
		".multigravity/swarms/../swarms/bar",
		".multigravity\\swarms\\swm-1\\board.jsonl",
		filepath.Join(repoDir, ".multigravity", "swarms"),
		filepath.Join(repoDir, ".multigravity", "swarms", "swm-1", "board.jsonl"),
	}
	for _, p := range protected {
		if !IsProtectedControlPath(repoDir, p) {
			t.Errorf("expected IsProtectedControlPath(%q, %q) == true", repoDir, p)
		}
	}

	allowed := []string{
		"",
		".multigravity/worktrees/wt-1/main.go",
		".multigravity/swarms-backup/board.jsonl",
		".multigravity/swarms/../worktrees/wt-1/main.go",
		"src/main.go",
		"/other/repo/.multigravity/swarms/swm-1/board.jsonl",
	}
	for _, p := range allowed {
		if IsProtectedControlPath(repoDir, p) {
			t.Errorf("expected IsProtectedControlPath(%q, %q) == false", repoDir, p)
		}
	}
}

func TestInterceptSubshellMutationWithRole_ProtectedControlPaths(t *testing.T) {
	repoDir := "/home/user/project"

	blocked := []string{
		"echo 'fake' > .multigravity/swarms/swm-1/board.jsonl",
		"echo 'fake' >> ./.multigravity/swarms/swm-1/board.jsonl",
		"touch .multigravity/swarms/new-file",
		"rm -rf .multigravity/swarms/swm-1",
		"mv .multigravity/swarms/swm-1/board.jsonl tmp.jsonl",
		"mv tmp.jsonl .multigravity/swarms/swm-1/board.jsonl",
		"sed -i 's/a/b/' .multigravity/swarms/swm-1/board.jsonl",
	}
	for _, cmd := range blocked {
		err := InterceptSubshellMutationWithRole(repoDir, cmd, RoleDeveloper, false)
		if err == nil {
			t.Errorf("expected RoleDeveloper command %q to be blocked, got nil", cmd)
		} else if !strings.Contains(err.Error(), "protected swarm control path") {
			t.Errorf("expected protected swarm control path error for %q, got: %v", cmd, err)
		}
	}

	// Normal worktree file mutation remains allowed for RoleDeveloper.
	if err := InterceptSubshellMutationWithRole(repoDir, "touch .multigravity/worktrees/wt-1/main.go", RoleDeveloper, false); err != nil {
		t.Errorf("expected worktree mutation to be allowed for RoleDeveloper, got: %v", err)
	}
}

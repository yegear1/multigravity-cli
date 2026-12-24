package chat

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setupHandoffProfile(t *testing.T, baseHome, name string) string {
	t.Helper()
	dir := filepath.Join(baseHome, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeFileMkdir(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func TestBuildContextHandoffPrompt_ExtractsRedactsAndSummarizesGit(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tmpHome)

	srcDir := setupHandoffProfile(t, tmpHome, "acct-src")
	convID := "11111111-2222-4333-8444-555555555555"

	// Create transcript with secret tokens and user/assistant turns.
	transcriptPath := filepath.Join(srcDir, ".gemini", "antigravity", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
	lines := []string{
		`{"role":"user","content":"<USER_REQUEST>Fix auth header handling --csrf_token deadbeef1234</USER_REQUEST>"}`,
		`{"role":"system","content":"internal noise should be skipped"}`,
		`{"role":"assistant","content":"Found token ya29.a0AfH6SMBxSecretTokenValue and key sk-proj-1234567890abcdefghijklmnop in config."}`,
		`{"role":"user","content":"Also check {\"refresh_token\":\"1//0eSecretRefreshToken1234567890\"} and continue."}`,
	}
	writeFileMkdir(t, transcriptPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600)

	// Create markdown artifacts and a credential file that must be ignored.
	brainDir := filepath.Join(srcDir, ".gemini", "antigravity", "brain", convID)
	writeFileMkdir(t, filepath.Join(brainDir, "implementation_plan.md"), []byte("# Plan"), 0o644)
	writeFileMkdir(t, filepath.Join(brainDir, "notes", "summary.md"), []byte("# Summary"), 0o644)
	writeFileMkdir(t, filepath.Join(brainDir, "oauth-token.md"), []byte("secret"), 0o600)

	// Create a real temp git repo with a modified file.
	repoDir := t.TempDir()
	runCmd := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runCmd("init")
	runCmd("config", "user.email", "test@example.com")
	runCmd("config", "user.name", "Test")
	writeFileMkdir(t, filepath.Join(repoDir, "main.go"), []byte("package main\n"), 0o644)
	runCmd("add", "main.go")
	runCmd("commit", "-m", "init")
	writeFileMkdir(t, filepath.Join(repoDir, "main.go"), []byte("package main\n// edited\n"), 0o644)

	res, err := BuildContextHandoffPrompt(ContextHandoffOptions{
		SourceProfile:  "acct-src",
		TargetProfile:  "acct-dst",
		ConversationID: convID,
		Cwd:            repoDir,
		ExtraNote:      "Resume with Authorization: Bearer supersecretbearertoken123456",
		MaxBytes:       4000,
	})
	if err != nil {
		t.Fatalf("BuildContextHandoffPrompt error: %v", err)
	}

	if res.TranscriptTurns != 3 {
		t.Errorf("expected 3 user/assistant turns (system skipped), got %d", res.TranscriptTurns)
	}
	if len(res.Artifacts) != 2 || res.Artifacts[0] != "implementation_plan.md" || res.Artifacts[1] != "notes/summary.md" {
		t.Errorf("unexpected artifacts list: %+v", res.Artifacts)
	}
	if !strings.Contains(res.GitSummary, "main.go") {
		t.Errorf("expected git summary to mention main.go, got %q", res.GitSummary)
	}
	for _, secret := range []string{
		"deadbeef1234",
		"ya29.a0AfH6SMBxSecretTokenValue",
		"sk-proj-1234567890abcdefghijklmnop",
		"1//0eSecretRefreshToken1234567890",
		"supersecretbearertoken123456",
	} {
		if strings.Contains(res.Prompt, secret) {
			t.Fatalf("handoff prompt leaked secret %q:\n%s", secret, res.Prompt)
		}
	}
	if !strings.Contains(res.Prompt, "[redacted]") {
		t.Errorf("expected [redacted] marker in prompt:\n%s", res.Prompt)
	}
	if len(res.Prompt) > 4000 {
		t.Errorf("prompt exceeded MaxBytes (4000): len=%d", len(res.Prompt))
	}
	if res.Preview == "" {
		t.Errorf("expected non-empty preview")
	}
}

func TestBuildContextHandoffPrompt_RespectsMaxBytesBudget(t *testing.T) {
	tmpHome := t.TempDir()
	transcript := filepath.Join(tmpHome, "transcript.jsonl")
	big := strings.Repeat("word ", 500)
	lines := []string{
		`{"role":"user","content":"` + big + `"}`,
		`{"role":"assistant","content":"` + big + `"}`,
		`{"role":"user","content":"final turn keep me"}`,
	}
	writeFileMkdir(t, transcript, []byte(strings.Join(lines, "\n")), 0o600)

	res, err := BuildContextHandoffPrompt(ContextHandoffOptions{
		TranscriptPath: transcript,
		MaxBytes:       600,
	})
	if err != nil {
		t.Fatalf("BuildContextHandoffPrompt error: %v", err)
	}
	if len(res.Prompt) > 600 {
		t.Fatalf("prompt exceeded budget: len=%d > 600", len(res.Prompt))
	}
	if !strings.Contains(res.Prompt, "final turn keep me") {
		t.Errorf("expected newest turn to survive truncation:\n%s", res.Prompt)
	}
}

func TestTransferTrajectory_CopiesArtifactsSkipsCredentialsAndRewritesProjectUUID(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tmpHome)

	srcDir := setupHandoffProfile(t, tmpHome, "prof-a")
	dstDir := setupHandoffProfile(t, tmpHome, "prof-b")

	repoDir := filepath.Join(tmpHome, "repo-worktree")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	convID := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	srcProjUUID := "12345678-1111-4111-8111-111111111111"
	dstProjUUID := "87654321-2222-4222-8222-222222222222"

	// Seed project JSONs for automatic discovery matching Cwd.
	projJSON := func(id string) []byte {
		return []byte(`{"id":"` + id + `","name":"repo","projectResources":{"resources":[{"gitFolder":{"folderUri":"file://` + filepath.ToSlash(repoDir) + `","defaultBranch":"main"}}]}}`)
	}
	writeFileMkdir(t, filepath.Join(srcDir, ".gemini", "config", "projects", srcProjUUID+".json"), projJSON(srcProjUUID), 0o644)
	writeFileMkdir(t, filepath.Join(dstDir, ".gemini", "config", "projects", dstProjUUID+".json"), projJSON(dstProjUUID), 0o644)

	// Seed conversation in both antigravity and antigravity-cli.
	rawDB := []byte("\x08\x01\x12$" + srcProjUUID + "\x1a\x03end")
	rawAnnot := []byte("title: \"Handoff Test\"\nproject_id: \"" + srcProjUUID + "\"\n")

	writeFileMkdir(t, filepath.Join(srcDir, ".gemini", "antigravity", "conversations", convID+".db"), rawDB, 0o600)
	writeFileMkdir(t, filepath.Join(srcDir, ".gemini", "antigravity", "annotations", convID+".pbtxt"), rawAnnot, 0o644)
	writeFileMkdir(t, filepath.Join(srcDir, ".gemini", "antigravity", "brain", convID, "plan.md"), []byte("# Plan"), 0o644)
	writeFileMkdir(t, filepath.Join(srcDir, ".gemini", "antigravity", "brain", convID, "antigravity-oauth-token"), []byte("NEVER-COPY"), 0o600)
	writeFileMkdir(t, filepath.Join(srcDir, ".gemini", "antigravity-cli", "conversations", convID+".db"), rawDB, 0o600)

	res, err := TransferTrajectory(TrajectoryTransferOptions{
		SourceProfile:  "prof-a",
		TargetProfile:  "prof-b",
		ConversationID: convID,
		Cwd:            repoDir,
	})
	if err != nil {
		t.Fatalf("TransferTrajectory failed: %v", err)
	}

	if !res.ProjectIDRewritten {
		t.Fatalf("expected ProjectIDRewritten=true")
	}
	if len(res.CopiedFiles) != 4 {
		t.Fatalf("expected 4 copied files (credential skipped), got %d: %+v", len(res.CopiedFiles), res.CopiedFiles)
	}

	// Verify 36-byte UUID rewrite preserves exact byte length (INVARIANTS.md §15).
	dstDBPath := filepath.Join(dstDir, ".gemini", "antigravity", "conversations", convID+".db")
	dstDB, err := os.ReadFile(dstDBPath)
	if err != nil {
		t.Fatalf("read dst db: %v", err)
	}
	if len(dstDB) != len(rawDB) {
		t.Fatalf("db byte length changed: want %d, got %d", len(rawDB), len(dstDB))
	}
	if bytes.Contains(dstDB, []byte(srcProjUUID)) || !bytes.Contains(dstDB, []byte(dstProjUUID)) {
		t.Fatalf("expected db to replace %s with %s, got %q", srcProjUUID, dstProjUUID, dstDB)
	}

	dstAnnot, err := os.ReadFile(filepath.Join(dstDir, ".gemini", "antigravity", "annotations", convID+".pbtxt"))
	if err != nil {
		t.Fatalf("read dst annot: %v", err)
	}
	if !bytes.Contains(dstAnnot, []byte(dstProjUUID)) || bytes.Contains(dstAnnot, []byte(srcProjUUID)) {
		t.Fatalf("annotation project id was not rewritten: %q", string(dstAnnot))
	}

	// Verify CLI db was also copied and rewritten.
	dstCLIDB, err := os.ReadFile(filepath.Join(dstDir, ".gemini", "antigravity-cli", "conversations", convID+".db"))
	if err != nil {
		t.Fatalf("read dst cli db: %v", err)
	}
	if !bytes.Contains(dstCLIDB, []byte(dstProjUUID)) {
		t.Fatalf("cli db project id was not rewritten")
	}

	// Verify credential file was NOT copied.
	if _, err := os.Stat(filepath.Join(dstDir, ".gemini", "antigravity", "brain", convID, "antigravity-oauth-token")); !os.IsNotExist(err) {
		t.Fatalf("credential file must never be copied during trajectory transfer")
	}

	// Verify source files remain untouched.
	srcCheck, _ := os.ReadFile(filepath.Join(srcDir, ".gemini", "antigravity", "conversations", convID+".db"))
	if !bytes.Contains(srcCheck, []byte(srcProjUUID)) {
		t.Fatalf("source db was modified in place")
	}
}

func TestTransferTrajectory_AbortsWhenConversationOpenUnlessForced(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tmpHome)

	srcDir := setupHandoffProfile(t, tmpHome, "open-src")
	setupHandoffProfile(t, tmpHome, "open-dst")

	convID := "99999999-8888-4777-8666-555555555555"
	dbPath := filepath.Join(srcDir, ".gemini", "antigravity", "conversations", convID+".db")
	writeFileMkdir(t, dbPath, []byte("sqlite-bytes"), 0o600)

	// Hold an open file handle to simulate an active IDE/CLI session on Linux /proc/fd.
	f, err := os.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer f.Close()

	_, err = TransferTrajectory(TrajectoryTransferOptions{
		SourceProfile:  "open-src",
		TargetProfile:  "open-dst",
		ConversationID: convID,
	})
	if err == nil {
		t.Fatalf("expected error when source conversation is open")
	}
	if !errors.Is(err, ErrConversationOpen) {
		t.Fatalf("expected ErrConversationOpen, got %v", err)
	}

	// Force=true bypasses the open-handle guard.
	res, err := TransferTrajectory(TrajectoryTransferOptions{
		SourceProfile:  "open-src",
		TargetProfile:  "open-dst",
		ConversationID: convID,
		Force:          true,
	})
	if err != nil {
		t.Fatalf("expected Force=true transfer to succeed, got %v", err)
	}
	if len(res.CopiedFiles) != 1 {
		t.Fatalf("expected 1 copied file, got %v", res.CopiedFiles)
	}
}

func TestTransferTrajectory_ValidationErrors(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tmpHome)
	setupHandoffProfile(t, tmpHome, "src-only")
	setupHandoffProfile(t, tmpHome, "dst-only")

	cases := []TrajectoryTransferOptions{
		{SourceProfile: "bad name", TargetProfile: "dst-only", ConversationID: "abc"},
		{SourceProfile: "src-only", TargetProfile: "src-only", ConversationID: "abc"},
		{SourceProfile: "src-only", TargetProfile: "dst-only", ConversationID: "../escape"},
		{SourceProfile: "src-only", TargetProfile: "dst-only", ConversationID: "missing-conv"},
	}
	for _, tc := range cases {
		if _, err := TransferTrajectory(tc); err == nil {
			t.Errorf("expected error for %+v", tc)
		}
	}
}

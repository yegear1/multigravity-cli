package swarm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSynthesizeTurnPrompt_BudgetEnforced(t *testing.T) {
	unread := make([]BoardMessage, 0, 80)
	for i := 1; i <= 80; i++ {
		unread = append(unread, BoardMessage{
			Seq:     i + 1,
			Agent:   "peer",
			Channel: MainChannel,
			Text:    fmt.Sprintf("Message %d: %s", i, strings.Repeat("x", 350)),
		})
	}

	prompt := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{
			Name:          "parser",
			Role:          RoleWorker,
			WorkspaceMode: WorkspaceWorktree,
			Paths:         []string{"internal/parser/lex.go"},
			Verify:        "go test ./internal/parser",
		},
		Brief: &BoardMessage{
			Seq:   1,
			Agent: "coordinator",
			Text:  "@parser Fix lexer edge case.",
		},
		Unread: unread,
	})

	if len(prompt) > MaxPromptBytes {
		t.Fatalf("prompt exceeded MaxPromptBytes: got %d > %d", len(prompt), MaxPromptBytes)
	}
	if !utf8.ValidString(prompt) {
		t.Fatalf("prompt is not valid UTF-8")
	}
	if !strings.Contains(prompt, "[BRIEF #1 from @coordinator]") {
		t.Fatalf("expected brief to be preserved in prompt")
	}
	if !strings.Contains(prompt, "Message 80:") {
		t.Fatalf("expected newest unread message to be preserved")
	}
}

func TestTailBytes_UTF8Safe(t *testing.T) {
	// Each 'é' is 2 bytes; each '🚀' is 4 bytes.
	input := "prefix-" + strings.Repeat("é", 10) + "-" + strings.Repeat("🚀", 5)
	for limit := 1; limit <= len(input)+2; limit++ {
		got := tailBytes(input, limit)
		if len(got) > limit {
			t.Fatalf("tailBytes(limit=%d) len=%d > limit", limit, len(got))
		}
		if !utf8.ValidString(got) {
			t.Fatalf("tailBytes(limit=%d) produced invalid UTF-8: %q", limit, got)
		}
		if !strings.HasSuffix(input, got) {
			t.Fatalf("tailBytes(limit=%d) is not a suffix of input", limit)
		}
	}
}

func TestSynthesizeTurnPrompt_ReadLineRangeAndPathTraversal(t *testing.T) {
	dir := t.TempDir()
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, fmt.Sprintf("line-%02d", i))
	}
	target := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatalf("write sample.txt: %v", err)
	}

	// Secret outside workspace root.
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("TOP_SECRET_VALUE"), 0o644); err != nil {
		t.Fatalf("write secret.txt: %v", err)
	}
	relTraversal, err := filepath.Rel(dir, secretFile)
	if err != nil {
		t.Fatalf("rel path: %v", err)
	}

	// Symlink escape inside workspace.
	symPath := filepath.Join(dir, "escape_link.txt")
	_ = os.Symlink(secretFile, symPath)

	prompt := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{
			Name: "worker",
			Role: RoleWorker,
			Read: []string{
				"sample.txt:5-8",
				relTraversal,
				"escape_link.txt",
				secretFile,
			},
		},
		RepoRoot: dir,
	})

	for _, want := range []string{"line-05", "line-08"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected ranged content %q in prompt:\n%s", want, prompt)
		}
	}
	for _, unwanted := range []string{"line-04", "line-09", "TOP_SECRET_VALUE"} {
		if strings.Contains(prompt, unwanted) {
			t.Fatalf("unexpected content %q leaked into prompt:\n%s", unwanted, prompt)
		}
	}
}

func TestSynthesizeTurnPrompt_ASTOutlineForLargeGoFile(t *testing.T) {
	dir := t.TempDir()
	var sb strings.Builder
	sb.WriteString("package demo\n\n")
	sb.WriteString("type Widget struct {\n\tID int\n}\n\n")
	for i := 0; i < 30; i++ {
		sb.WriteString(fmt.Sprintf("func Helper%d(x int) int {\n", i))
		for j := 0; j < 5; j++ {
			sb.WriteString(fmt.Sprintf("\tx += %d // UNIQUE_BODY_SENTINEL_%d_%d\n", j, i, j))
		}
		sb.WriteString("\treturn x\n}\n\n")
	}
	goFile := filepath.Join(dir, "big.go")
	if err := os.WriteFile(goFile, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("write big.go: %v", err)
	}

	prompt := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{
			Name: "worker",
			Role: RoleWorker,
			Read: []string{"big.go"},
		},
		RepoRoot: dir,
	})

	if !strings.Contains(prompt, "(AST Outline)") {
		t.Fatalf("expected AST Outline header in prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "func Helper0(x int) int") || !strings.Contains(prompt, "type Widget struct") {
		t.Fatalf("expected signatures/types in outline:\n%s", prompt)
	}
	if strings.Contains(prompt, "UNIQUE_BODY_SENTINEL") {
		t.Fatalf("expected function bodies stripped from AST outline")
	}
}

func TestSynthesizeTurnPrompt_FailureTailBounded(t *testing.T) {
	hugeErr := strings.Repeat("A", 500) + strings.Repeat("é", 600) + "TAIL_MARKER"
	promptVerify := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{
			Name:   "worker",
			Role:   RoleWorker,
			Verify: "go test ./...",
		},
		PrevModel:        "gemini-3.8-flash-low",
		PrevVerifyOutput: hugeErr,
		PrevFailure: &MemberFailure{
			Kind:    "verify_failed",
			Message: "verify failed",
		},
	})

	if !strings.Contains(promptVerify, "TAIL_MARKER") {
		t.Fatalf("expected tail marker preserved in verify failure section")
	}
	if !strings.Contains(promptVerify, "PREVIOUS ATTEMPT FAILED ON MODEL gemini-3.8-flash-low") {
		t.Fatalf("expected dispatch.SynthesizeCascadeRetryPrompt format in prompt:\n%s", promptVerify)
	}
	if !utf8.ValidString(promptVerify) {
		t.Fatalf("verify prompt invalid UTF-8")
	}

	// Verify buildFailureSection directly respects MaxFailureTailBytes.
	sec := buildFailureSection(&MemberFailure{Kind: "verify_failed"}, "gemini-3.8-flash-low", hugeErr, "")
	if len(sec) > MaxFailureTailBytes {
		t.Fatalf("failure section exceeded MaxFailureTailBytes: got %d > %d", len(sec), MaxFailureTailBytes)
	}
	secOther := buildFailureSection(&MemberFailure{Kind: "timeout", Message: hugeErr}, "gemini-3.8-flash-low", "", hugeErr)
	if len(secOther) > MaxFailureTailBytes {
		t.Fatalf("non-verify failure section exceeded MaxFailureTailBytes: got %d > %d", len(secOther), MaxFailureTailBytes)
	}
}

func TestSynthesizeTurnPrompt_FailureStripsANSIAndPreservesHeadTail(t *testing.T) {
	ansiDiag := "\x1b[31mROOT_CAUSE_HEAD\x1b[0m\n" + strings.Repeat("middle-line\n", 150) + "\x1b[33mSUMMARY_TAIL\x1b[0m"
	secVerify := buildFailureSection(&MemberFailure{Kind: "verify_failed"}, "gemini-3.8-flash-low", ansiDiag, "")
	if strings.Contains(secVerify, "\x1b[") {
		t.Fatalf("expected ANSI stripped in verify failure section: %q", secVerify)
	}
	if !strings.Contains(secVerify, "ROOT_CAUSE_HEAD") || !strings.Contains(secVerify, "SUMMARY_TAIL") {
		t.Fatalf("expected both head and tail preserved in verify failure section:\n%s", secVerify)
	}
	if len(secVerify) > MaxFailureTailBytes {
		t.Fatalf("verify failure section exceeded MaxFailureTailBytes: %d", len(secVerify))
	}

	secOther := buildFailureSection(&MemberFailure{Kind: "agent_error", Message: ansiDiag}, "gemini-3.8-flash-low", "", "")
	if strings.Contains(secOther, "\x1b[") {
		t.Fatalf("expected ANSI stripped in non-verify failure section: %q", secOther)
	}
	if !strings.Contains(secOther, "ROOT_CAUSE_HEAD") || !strings.Contains(secOther, "SUMMARY_TAIL") {
		t.Fatalf("expected both head and tail preserved in non-verify failure section:\n%s", secOther)
	}
	if len(secOther) > MaxFailureTailBytes {
		t.Fatalf("non-verify failure section exceeded MaxFailureTailBytes: %d", len(secOther))
	}
}

func TestSynthesizeTurnPrompt_GuardrailHandoffFooterByRole(t *testing.T) {
	for _, role := range []MemberRole{RoleWorker, RoleVerifier} {
		prompt := SynthesizeTurnPrompt(PromptInput{
			Member: &Member{Name: "m", Role: role},
		})
		if !strings.Contains(prompt, "STATUS: <DONE|DONE_WITH_CONCERNS|BLOCKED|NEEDS_CONTEXT|REJECTED>") {
			t.Fatalf("expected HandoffFooterInstruction for role %s:\n%s", role, prompt)
		}
	}

	monPrompt := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{Name: "mon", Role: RoleMonitor},
	})
	if strings.Contains(monPrompt, "STATUS: <DONE|DONE_WITH_CONCERNS|BLOCKED|NEEDS_CONTEXT|REJECTED>") {
		t.Fatalf("did not expect HandoffFooterInstruction for RoleMonitor:\n%s", monPrompt)
	}
}

func TestSynthesizeTurnPrompt_AuthorWorktreeDiffInjectedAndBounded(t *testing.T) {
	wtDir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", wtDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	target := filepath.Join(wtDir, "widget.go")
	if err := os.WriteFile(target, []byte("package widget\nfunc Answer() int { return 1 }\n"), 0o644); err != nil {
		t.Fatalf("write widget.go: %v", err)
	}
	runGit("add", "widget.go")
	runGit("commit", "-m", "init")

	var bigChange strings.Builder
	bigChange.WriteString("package widget\nfunc Answer() int { return 42 }\n")
	for i := 0; i < 200; i++ {
		bigChange.WriteString(fmt.Sprintf("// filler line %d %s\n", i, strings.Repeat("z", 40)))
	}
	if err := os.WriteFile(target, []byte(bigChange.String()), 0o644); err != nil {
		t.Fatalf("modify widget.go: %v", err)
	}

	prompt := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{
			Name: "verifier",
			Role: RoleVerifier,
		},
		Brief: &BoardMessage{
			Seq:   1,
			Agent: "coordinator",
			Text:  "@verifier Verify widget changes",
		},
		AuthorWorktreeDir: wtDir,
	})

	if len(prompt) > MaxPromptBytes {
		t.Fatalf("prompt exceeded MaxPromptBytes: %d > %d", len(prompt), MaxPromptBytes)
	}
	if !strings.Contains(prompt, "[AUTHOR WORKTREE DIFF]") {
		t.Fatalf("expected [AUTHOR WORKTREE DIFF] in prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "widget.go") || !strings.Contains(prompt, "return 42") {
		t.Fatalf("expected author diff details in prompt:\n%s", prompt)
	}
}

func TestSynthesizeTurnPrompt_InjectsHighConfidenceKnowledgeCard(t *testing.T) {
	repoDir := t.TempDir()
	kDir := filepath.Join(repoDir, ".agent", "knowledge")
	if err := os.MkdirAll(kDir, 0o755); err != nil {
		t.Fatalf("mkdir knowledge: %v", err)
	}
	card := `---
id: "k-007"
title: "Preserve UTF-8 rune boundaries"
severity: "high"
affected_components:
  - "internal/swarm/prompt.go"
tags:
  - "utf8"
symptoms:
  - "invalid rune"
---

## Approved Solution
Always use headBytes or TruncateHeadTail for byte slicing.

## What NEVER to Do
Never slice Go strings directly at raw byte offsets.
`
	if err := os.WriteFile(filepath.Join(kDir, "k-007-utf8.md"), []byte(card), 0o644); err != nil {
		t.Fatalf("write card: %v", err)
	}

	prompt := SynthesizeTurnPrompt(PromptInput{
		Member: &Member{
			Name:  "worker",
			Role:  RoleWorker,
			Paths: []string{"internal/swarm/prompt.go"},
		},
		Brief: &BoardMessage{
			Seq:   1,
			Agent: "coordinator",
			Text:  "@worker Update truncation helper",
		},
		RepoRoot: repoDir,
	})

	if !strings.Contains(prompt, "[PROJECT KNOWLEDGE]") {
		t.Fatalf("expected [PROJECT KNOWLEDGE] section in prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "k-007") || !strings.Contains(prompt, "TruncateHeadTail") {
		t.Fatalf("expected k-007 guidance in prompt:\n%s", prompt)
	}
	if len(prompt) > MaxPromptBytes {
		t.Fatalf("prompt exceeded MaxPromptBytes: %d > %d", len(prompt), MaxPromptBytes)
	}
}

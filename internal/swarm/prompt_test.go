package swarm

import (
	"fmt"
	"os"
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

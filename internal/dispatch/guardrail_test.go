package dispatch

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParsePorcelainZ(t *testing.T) {
	raw := " M pkg/a.go\x00" +
		"?? new file with spaces.txt\x00" +
		"R  dest/new name.go\x00origin/old name.go\x00" +
		"C  copy/dst.go\x00copy/src.go\x00"

	got := ParsePorcelainZ(raw)
	want := []PorcelainEntry{
		{Status: " M", Path: "pkg/a.go"},
		{Status: "??", Path: "new file with spaces.txt"},
		{Status: "R ", Path: "dest/new name.go"},
		{Status: "R ", Path: "origin/old name.go"},
		{Status: "C ", Path: "copy/dst.go"},
		{Status: "C ", Path: "copy/src.go"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParsePorcelainZ mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	if empty := ParsePorcelainZ(""); len(empty) != 0 {
		t.Fatalf("expected empty result for empty input, got %#v", empty)
	}
}

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	cmds := [][]string{
		{"git", "-C", dir, "init"},
		{"git", "-C", dir, "config", "user.email", "test@example.com"},
		{"git", "-C", dir, "config", "user.name", "Test User"},
	}
	for _, args := range cmds {
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v: %s", args, err, string(out))
		}
	}

	writeTestFile(t, dir, "allowed.txt", "initial allowed\n")
	writeTestFile(t, dir, "tracked.txt", "initial tracked\n")
	writeTestFile(t, dir, "pkg/sub/ok.go", "package sub\n")

	commitTestGit(t, dir, "initial commit")
	return dir
}

func writeTestFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func commitTestGit(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{
		{"git", "-C", dir, "add", "-A"},
		{"git", "-C", dir, "commit", "-m", msg},
	} {
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v: %s", args, err, string(out))
		}
	}
}

func TestEnforceScopeGuardrail_AllowedEditPasses(t *testing.T) {
	dir := initTestGitRepo(t)

	writeTestFile(t, dir, "allowed.txt", "updated allowed\n")
	writeTestFile(t, dir, "pkg/sub/new.go", "package sub\n// new\n")

	violations, err := EnforceScopeGuardrail(dir, []string{"./allowed.txt", "pkg/sub/"})
	if err != nil {
		t.Fatalf("EnforceScopeGuardrail error: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations, got %#v", violations)
	}
}

func TestEnforceScopeGuardrail_RestoresModifiedTrackedFile(t *testing.T) {
	dir := initTestGitRepo(t)

	writeTestFile(t, dir, "tracked.txt", "mutated\n")

	violations, err := EnforceScopeGuardrail(dir, []string{"allowed.txt"})
	if err != nil {
		t.Fatalf("EnforceScopeGuardrail error: %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %#v", violations)
	}
	if violations[0].Path != "tracked.txt" || violations[0].Action != "restored" {
		t.Fatalf("unexpected violation: %#v", violations[0])
	}

	data, err := os.ReadFile(filepath.Join(dir, "tracked.txt"))
	if err != nil {
		t.Fatalf("read tracked.txt: %v", err)
	}
	if string(data) != "initial tracked\n" {
		t.Fatalf("expected tracked.txt restored, got %q", string(data))
	}
}

func TestEnforceScopeGuardrail_DeletesUntrackedFile(t *testing.T) {
	dir := initTestGitRepo(t)

	writeTestFile(t, dir, "untracked.tmp", "junk\n")

	violations, err := EnforceScopeGuardrail(dir, []string{"allowed.txt"})
	if err != nil {
		t.Fatalf("EnforceScopeGuardrail error: %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %#v", violations)
	}
	if violations[0].Path != "untracked.tmp" || violations[0].Action != "deleted" {
		t.Fatalf("unexpected violation: %#v", violations[0])
	}

	if _, err := os.Stat(filepath.Join(dir, "untracked.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected untracked.tmp deleted, stat err=%v", err)
	}
}

func TestEnforceScopeGuardrail_UnstagesAndDeletesStagedFile(t *testing.T) {
	dir := initTestGitRepo(t)

	writeTestFile(t, dir, "staged.txt", "staged addition\n")
	if out, err := exec.Command("git", "-C", dir, "add", "staged.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add failed: %v: %s", err, string(out))
	}

	violations, err := EnforceScopeGuardrail(dir, []string{"allowed.txt"})
	if err != nil {
		t.Fatalf("EnforceScopeGuardrail error: %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %#v", violations)
	}
	if violations[0].Path != "staged.txt" || violations[0].Action != "deleted" {
		t.Fatalf("unexpected violation: %#v", violations[0])
	}

	if _, err := os.Stat(filepath.Join(dir, "staged.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected staged.txt deleted, stat err=%v", err)
	}
	statusOut, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		t.Fatalf("git status failed: %v", err)
	}
	if len(statusOut) != 0 {
		t.Fatalf("expected clean repo after guardrail, got %q", string(statusOut))
	}
}

func TestEnforceScopeGuardrail_CatchesRenameSmuggling(t *testing.T) {
	dir := initTestGitRepo(t)

	if out, err := exec.Command("git", "-C", dir, "mv", "tracked.txt", "allowed_renamed.txt").CombinedOutput(); err != nil {
		t.Fatalf("git mv failed: %v: %s", err, string(out))
	}

	violations, err := EnforceScopeGuardrail(dir, []string{"allowed_renamed.txt"})
	if err != nil {
		t.Fatalf("EnforceScopeGuardrail error: %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation for out-of-scope origin, got %#v", violations)
	}
	if violations[0].Path != "tracked.txt" || violations[0].Action != "restored" {
		t.Fatalf("unexpected violation: %#v", violations[0])
	}

	data, err := os.ReadFile(filepath.Join(dir, "tracked.txt"))
	if err != nil {
		t.Fatalf("read restored tracked.txt: %v", err)
	}
	if string(data) != "initial tracked\n" {
		t.Fatalf("expected tracked.txt restored, got %q", string(data))
	}
}

func TestEnforceScopeGuardrail_SkipsFastLinkVenvSymlink(t *testing.T) {
	dir := initTestGitRepo(t)
	extVenv := t.TempDir()
	marker := filepath.Join(extVenv, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	linkPath := filepath.Join(dir, ".venv")
	if err := os.Symlink(extVenv, linkPath); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}

	violations, err := EnforceScopeGuardrail(dir, []string{"allowed.txt"})
	if err != nil {
		t.Fatalf("EnforceScopeGuardrail error: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected fast-link .venv symlink to be skipped, got %#v", violations)
	}

	if _, err := os.Lstat(linkPath); err != nil {
		t.Fatalf("expected .venv symlink to remain intact, err=%v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected external venv content intact, err=%v", err)
	}
}

func TestEnforceScopeGuardrail_AlwaysForbidsSwarmState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		allowed []string
	}{
		{name: "wildcard", allowed: []string{"*"}},
		{name: "multigravity_glob", allowed: []string{".multigravity/**"}},
		{name: "exact_path", allowed: []string{".multigravity/swarms/swm-1/board.jsonl"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := initTestGitRepo(t)
			swarmFile := ".multigravity/swarms/swm-1/board.jsonl"
			writeTestFile(t, dir, swarmFile, "{\"seq\":1}\n")

			violations, err := EnforceScopeGuardrail(dir, tc.allowed)
			if err != nil {
				t.Fatalf("EnforceScopeGuardrail error: %v", err)
			}
			if len(violations) != 1 {
				t.Fatalf("expected 1 violation for swarm state, got %#v", violations)
			}
			if violations[0].Path != swarmFile || violations[0].Action != "deleted" {
				t.Fatalf("unexpected violation: %#v", violations[0])
			}
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(swarmFile))); !os.IsNotExist(err) {
				t.Fatalf("expected swarm state file deleted, stat err=%v", err)
			}
		})
	}
}

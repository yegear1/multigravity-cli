package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// RawWorktreeInfo contains the raw fields parsed from `git worktree list --porcelain`.
type RawWorktreeInfo struct {
	Worktree string
	HEAD     string
	Branch   string
	Bare     bool
	Detached bool
	Locked   bool
	Prunable string
}

// runGit executes a git command in the specified directory and returns combined stdout.
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), errMsg)
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

// ErrNotGitRepo is returned when a directory is not inside a Git repository.
var ErrNotGitRepo = errors.New("not a git repository (or any parent up to mount point)")

// FindRepoRoot determines the top-level directory of the Git repository for the given dir.
func FindRepoRoot(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotGitRepo, err)
	}
	return filepath.Clean(out), nil
}

// GetGitCommonDir returns the absolute path to the common .git directory.
func GetGitCommonDir(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(out) {
		return filepath.Clean(out), nil
	}
	return filepath.Clean(filepath.Join(dir, out)), nil
}

// GetHeadCommit returns the commit hash at HEAD for the given directory.
func GetHeadCommit(dir string) (string, error) {
	return runGit(dir, "rev-parse", "HEAD")
}

// GitRevParseHead resolves the commit hash at HEAD for the given directory.
func GitRevParseHead(dir string) (string, error) {
	return runGit(dir, "rev-parse", "HEAD")
}

// GetCurrentBranch returns the active branch name or "HEAD" if detached.
func GetCurrentBranch(dir string) (string, error) {
	branch, err := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return branch, nil
}

// BranchExists checks whether a local branch exists in the repository.
func BranchExists(repoRoot, branch string) bool {
	_, err := runGit(repoRoot, "rev-parse", "--verify", "refs/heads/"+branch)
	return err == nil
}

// EnsureGitExclude ensures the given pattern exists in .git/info/exclude.
func EnsureGitExclude(repoRoot, pattern string) error {
	commonDir, err := GetGitCommonDir(repoRoot)
	if err != nil {
		return err
	}
	excludePath := filepath.Join(commonDir, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0755); err != nil {
		return fmt.Errorf("failed to create info dir: %w", err)
	}

	content, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to read exclude file: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	for _, l := range lines {
		if strings.TrimSpace(l) == pattern {
			return nil // already present
		}
	}

	f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open exclude file for writing: %w", err)
	}
	defer f.Close()

	prefix := ""
	if len(content) > 0 && !strings.HasSuffix(string(content), "\n") {
		prefix = "\n"
	}
	_, err = f.WriteString(prefix + pattern + "\n")
	return err
}

// GitWorktreeAdd adds a worktree at targetDir.
// If the branch already exists, it checks it out. Otherwise, it creates it starting at baseCommit.
func GitWorktreeAdd(repoRoot, targetDir, branch, baseCommit string) error {
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}

	if BranchExists(repoRoot, branch) {
		_, err = runGit(repoRoot, "worktree", "add", absTarget, branch)
	} else {
		args := []string{"worktree", "add", "-b", branch, absTarget}
		if baseCommit != "" {
			args = append(args, baseCommit)
		}
		_, err = runGit(repoRoot, args...)
	}
	return err
}

// GitWorktreeRemove removes the worktree at targetDir.
func GitWorktreeRemove(repoRoot, targetDir string, force bool) error {
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, absTarget)
	_, err = runGit(repoRoot, args...)
	return err
}

// GitWorktreePrune prunes stale worktree entries.
func GitWorktreePrune(repoRoot string) error {
	_, err := runGit(repoRoot, "worktree", "prune")
	return err
}

// GitWorktreeList parses the output of `git worktree list --porcelain`.
func GitWorktreeList(repoRoot string) ([]RawWorktreeInfo, error) {
	out, err := runGit(repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}

	var results []RawWorktreeInfo
	blocks := strings.Split(out, "\n\n")

	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}

		info := RawWorktreeInfo{}
		lines := strings.Split(block, "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "worktree ") {
				info.Worktree = strings.TrimPrefix(line, "worktree ")
			} else if strings.HasPrefix(line, "HEAD ") {
				info.HEAD = strings.TrimPrefix(line, "HEAD ")
			} else if strings.HasPrefix(line, "branch ") {
				ref := strings.TrimPrefix(line, "branch ")
				info.Branch = strings.TrimPrefix(ref, "refs/heads/")
			} else if line == "bare" {
				info.Bare = true
			} else if line == "detached" {
				info.Detached = true
			} else if strings.HasPrefix(line, "locked") {
				info.Locked = true
			} else if strings.HasPrefix(line, "prunable ") {
				info.Prunable = strings.TrimPrefix(line, "prunable ")
			}
		}

		if info.Worktree != "" {
			results = append(results, info)
		}
	}

	return results, nil
}

// GitBranchDelete deletes the specified branch in the repository.
func GitBranchDelete(repoRoot, branch string, force bool) error {
	branch = strings.TrimPrefix(branch, "refs/heads/")
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := runGit(repoRoot, "branch", flag, branch)
	return err
}

// GitListBranches returns all local branch names matching prefix (or all local branches if prefix is empty).
func GitListBranches(repoRoot, prefix string) ([]string, error) {
	prefix = strings.TrimPrefix(prefix, "refs/heads/")
	refPattern := "refs/heads/" + prefix
	out, err := runGit(repoRoot, "for-each-ref", "--format=%(refname:short)", refPattern)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	var branches []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			branches = append(branches, line)
		}
	}
	return branches, nil
}

// GitStatusPorcelain checks whether the worktree is clean and lists modified and untracked files.
func GitStatusPorcelain(worktreeDir string) (isClean bool, modified, untracked []string, err error) {
	out, err := runGit(worktreeDir, "status", "--porcelain")
	if err != nil {
		return false, nil, nil, err
	}

	if strings.TrimSpace(out) == "" {
		return true, nil, nil, nil
	}

	lines := strings.Split(out, "\n")
	for _, l := range lines {
		l = strings.TrimRight(l, "\r")
		if len(l) < 3 {
			continue
		}
		status := l[:2]
		file := strings.TrimSpace(l[2:])
		if status == "??" {
			untracked = append(untracked, file)
		} else {
			modified = append(modified, file)
		}
	}

	isClean = len(modified) == 0 && len(untracked) == 0
	return isClean, modified, untracked, nil
}

// diffNoIndex runs `git diff --no-index [--stat] -- <os.DevNull> <path>` in dir.
// Git returns exit code 1 when differences are found, which is expected.
func diffNoIndex(dir, path string, statOnly bool) (string, error) {
	args := []string{"diff", "--no-index"}
	if statOnly {
		args = append(args, "--stat")
	}
	args = append(args, "--", os.DevNull, path)

	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			// Exit code 1 means differences found; stdout contains the patch
			if exitErr.ExitCode() == 1 {
				return strings.TrimRight(stdout.String(), "\r\n"), nil
			}
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), errMsg)
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

// GitDiff executes git diff in the worktree directory.
// When cached is false, untracked files are also included in the unified diff
// by diffing each untracked file against os.DevNull.
func GitDiff(worktreeDir, base string, statOnly, cached bool, paths ...string) (string, error) {
	args := []string{"diff"}
	if statOnly {
		args = append(args, "--stat")
	}
	if cached {
		args = append(args, "--cached")
	}
	if base != "" {
		args = append(args, base)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	baseDiff, err := runGit(worktreeDir, args...)
	if err != nil {
		return "", err
	}
	if cached {
		return baseDiff, nil
	}

	// List untracked files respecting .gitignore
	lsArgs := []string{"ls-files", "--others", "--exclude-standard"}
	if len(paths) > 0 {
		lsArgs = append(lsArgs, "--")
		lsArgs = append(lsArgs, paths...)
	}
	out, err := runGit(worktreeDir, lsArgs...)
	if err != nil {
		return baseDiff, nil
	}

	var untracked []string
	if strings.TrimSpace(out) != "" {
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimRight(line, "\r")
			line = strings.TrimSpace(line)
			if line != "" {
				untracked = append(untracked, line)
			}
		}
	}

	if len(untracked) == 0 {
		return baseDiff, nil
	}

	var diffBuilder strings.Builder
	if baseDiff != "" {
		diffBuilder.WriteString(baseDiff)
		diffBuilder.WriteString("\n")
	}

	for _, file := range untracked {
		patch, err := diffNoIndex(worktreeDir, file, statOnly)
		if err != nil {
			return "", err
		}
		if patch != "" {
			diffBuilder.WriteString(patch)
			diffBuilder.WriteString("\n")
		}
	}

	return strings.TrimRight(diffBuilder.String(), "\r\n"), nil
}

// GitCommitCount returns the number of commits ahead and behind between two refs.
func GitCommitCount(repoRoot, from, to string) (ahead, behind int, err error) {
	if from == "" || to == "" {
		return 0, 0, nil
	}
	out, err := runGit(repoRoot, "rev-list", "--left-right", "--count", from+"..."+to)
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(out)
	if len(fields) >= 2 {
		left, _ := strconv.Atoi(fields[0])
		right, _ := strconv.Atoi(fields[1])
		return right, left, nil // 'right' is commits ahead in 'to' relative to 'from'
	}
	return 0, 0, nil
}

// GitApply applies a unified diff patch to the working tree of repoDir.
// If checkOnly is true, it verifies whether the patch can be applied cleanly without modifying files.
func GitApply(repoDir string, patch string, checkOnly, threeWay bool) error {
	if strings.TrimSpace(patch) == "" {
		return nil
	}
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}
	args := []string{"apply", "--whitespace=nowarn"}
	if checkOnly {
		args = append(args, "--check")
	}
	if threeWay {
		args = append(args, "-3")
	}
	args = append(args, "-")

	cmd := exec.Command("git", args...)
	if repoDir != "" {
		cmd.Dir = repoDir
	}
	cmd.Stdin = strings.NewReader(patch)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		return fmt.Errorf("git %s: %s", strings.Join(args, " "), errMsg)
	}
	return nil
}

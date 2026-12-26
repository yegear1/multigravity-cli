package dispatch

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

const swarmStatePrefix = ".multigravity/swarms"

// PorcelainEntry represents a single status and path record parsed from
// `git status --porcelain -z -uall`.
type PorcelainEntry struct {
	Status string
	Path   string
}

// GuardrailViolation describes an out-of-scope change detected and remediated
// by EnforceScopeGuardrail.
type GuardrailViolation struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Action string `json:"action"`
}

// ParsePorcelainZ parses `git status --porcelain -z -uall` output.
// For rename/copy records (status containing 'R' or 'C'), both the destination
// path and the origin path (the next NUL-delimited field) are emitted so a
// rename or copy cannot smuggle an out-of-scope file.
func ParsePorcelainZ(raw string) []PorcelainEntry {
	if raw == "" {
		return nil
	}

	fields := strings.Split(raw, "\x00")
	var entries []PorcelainEntry

	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if len(field) < 3 {
			continue
		}

		status := field[:2]
		p := field[3:]
		if field[2] != ' ' {
			p = strings.TrimLeft(field[2:], " ")
		}

		entries = append(entries, PorcelainEntry{
			Status: status,
			Path:   p,
		})

		if strings.ContainsAny(status, "RC") && i+1 < len(fields) {
			origin := fields[i+1]
			i++
			if origin != "" {
				entries = append(entries, PorcelainEntry{
					Status: status,
					Path:   origin,
				})
			}
		}
	}

	return entries
}

// EnforceScopeGuardrail checks `git status --porcelain -z -uall` inside
// worktreeDir and reverts or deletes any file outside allowedPaths.
// Paths under `.multigravity/swarms/` are always treated as out-of-scope even
// if explicitly listed or matched by a glob in allowedPaths.
// Untracked fast-link directory symlinks (`.venv`, `node_modules`) are skipped.
func EnforceScopeGuardrail(worktreeDir string, allowedPaths []string) ([]GuardrailViolation, error) {
	absRoot, err := filepath.Abs(worktreeDir)
	if err != nil {
		return nil, fmt.Errorf("resolve worktree dir: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		resolvedRoot = absRoot
	}

	out, err := runGit(worktreeDir, "status", "--porcelain", "-z", "-uall")
	if err != nil {
		return nil, fmt.Errorf("git status failed: %w", err)
	}

	entries := ParsePorcelainZ(string(out))
	if len(entries) == 0 {
		return nil, nil
	}

	normalizedAllowed := make([]string, 0, len(allowedPaths))
	for _, ap := range allowedPaths {
		norm := normalizeGuardrailPath(ap)
		if norm != "" {
			normalizedAllowed = append(normalizedAllowed, norm)
		}
	}

	seen := make(map[string]struct{}, len(entries))
	var violations []GuardrailViolation

	for _, entry := range entries {
		normPath := normalizeGuardrailPath(entry.Path)
		if normPath == "" {
			continue
		}
		if _, dup := seen[normPath]; dup {
			continue
		}

		// Swarm state is unconditionally forbidden before any allowlist or symlink skip.
		forbiddenSwarm := isForbiddenSwarmPath(normPath)
		if !forbiddenSwarm && entry.Status == "??" && isFastLinkDirSymlink(resolvedRoot, normPath) {
			continue
		}

		if !forbiddenSwarm && isPathAllowed(normPath, normalizedAllowed) {
			continue
		}

		seen[normPath] = struct{}{}

		action, remErr := remediateViolation(worktreeDir, resolvedRoot, normPath, entry.Status)
		if remErr != nil {
			return violations, fmt.Errorf("remediate %s (%s): %w", normPath, entry.Status, remErr)
		}

		violations = append(violations, GuardrailViolation{
			Path:   normPath,
			Status: entry.Status,
			Action: action,
		})
	}

	return violations, nil
}

func normalizeGuardrailPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	trailingSlash := strings.HasSuffix(p, "/") || strings.HasSuffix(p, "\\")
	p = filepath.ToSlash(p)
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	if p == "" || p == "." {
		return ""
	}
	cleaned := path.Clean(p)
	if cleaned == "." {
		return ""
	}
	if trailingSlash && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned
}

func isForbiddenSwarmPath(normPath string) bool {
	return normPath == swarmStatePrefix || strings.HasPrefix(normPath, swarmStatePrefix+"/")
}

func isPathAllowed(normPath string, normalizedAllowed []string) bool {
	if isForbiddenSwarmPath(normPath) {
		return false
	}

	for _, pattern := range normalizedAllowed {
		if normPath == pattern {
			return true
		}
		if strings.HasSuffix(pattern, "/") && strings.HasPrefix(normPath, pattern) {
			return true
		}
		if !strings.ContainsAny(pattern, "*?[]") && strings.HasPrefix(normPath, pattern+"/") {
			return true
		}
		if strings.HasSuffix(pattern, "/**") {
			prefix := strings.TrimSuffix(pattern, "/**")
			if normPath == prefix || strings.HasPrefix(normPath, prefix+"/") {
				return true
			}
		}
		if matched, err := path.Match(pattern, normPath); err == nil && matched {
			return true
		}
		if matched, err := filepath.Match(filepath.FromSlash(pattern), filepath.FromSlash(normPath)); err == nil && matched {
			return true
		}
	}

	return false
}

func isFastLinkDirSymlink(resolvedRoot, normPath string) bool {
	base := path.Base(normPath)
	if base != ".venv" && base != "node_modules" {
		return false
	}

	fullPath := filepath.Join(resolvedRoot, filepath.FromSlash(normPath))
	linfo, err := os.Lstat(fullPath)
	if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
		return false
	}

	info, err := os.Stat(fullPath)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func remediateViolation(worktreeDir, resolvedRoot, normPath, status string) (string, error) {
	if status == "??" {
		if err := safeRemoveInWorktree(resolvedRoot, normPath); err != nil {
			return "", err
		}
		return "deleted", nil
	}

	tracked, err := isTrackedInHEAD(worktreeDir, normPath)
	if err != nil {
		return "", err
	}

	if tracked {
		if _, err := runGit(worktreeDir, "reset", "-q", "HEAD", "--", normPath); err != nil {
			return "", fmt.Errorf("git reset failed: %w", err)
		}
		if _, err := runGit(worktreeDir, "checkout", "--", normPath); err != nil {
			return "", fmt.Errorf("git checkout failed: %w", err)
		}
		return "restored", nil
	}

	if _, err := runGit(worktreeDir, "reset", "-q", "HEAD", "--", normPath); err != nil {
		return "", fmt.Errorf("git reset failed: %w", err)
	}
	if err := safeRemoveInWorktree(resolvedRoot, normPath); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return "deleted", nil
}

func isTrackedInHEAD(worktreeDir, normPath string) (bool, error) {
	cmd := exec.Command("git", "-C", worktreeDir, "ls-tree", "--name-only", "HEAD", "--", normPath)
	out, err := cmd.Output()
	if err != nil {
		// Unborn HEAD (no commits yet) means nothing is tracked in HEAD.
		if _, revErr := runGit(worktreeDir, "rev-parse", "--verify", "HEAD"); revErr != nil {
			return false, nil
		}
		return false, fmt.Errorf("git ls-tree failed: %w", err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

func safeRemoveInWorktree(resolvedRoot, normPath string) error {
	relOS := filepath.FromSlash(normPath)
	if filepath.IsAbs(relOS) {
		return fmt.Errorf("refusing to delete absolute path outside worktree: %s", normPath)
	}

	target := filepath.Join(resolvedRoot, relOS)
	rel, err := filepath.Rel(resolvedRoot, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("refusing to delete path outside worktree: %s", normPath)
	}

	parent := filepath.Dir(target)
	if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
		parentRel, relErr := filepath.Rel(resolvedRoot, resolvedParent)
		if relErr != nil || parentRel == ".." || strings.HasPrefix(parentRel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("refusing to delete through symlink outside worktree: %s", normPath)
		}
	}

	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return nil
}

func runGit(dir string, args ...string) ([]byte, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

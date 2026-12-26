package swarm

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
)

const (
	// MaxPromptBytes is the strict upper bound on synthesized turn prompts (15 KiB).
	MaxPromptBytes = 15 * 1024
	// MaxFailureTailBytes is the strict upper bound on failure diagnostic tails.
	MaxFailureTailBytes = 1000
	// MaxInlineFileBytes is the per-file byte limit for pre-injected Read context (5 KiB).
	MaxInlineFileBytes = 5 * 1024
	// MaxInlineFileLines is the line threshold above which non-ranged files trigger outline/truncation.
	MaxInlineFileLines = 150

	maxGitSummaryBytes = 1500
	maxAuthorDiffBytes = 4096
	gitCmdTimeout      = 2 * time.Second
)

// PromptInput supplies the context needed to synthesize a bounded, account-free turn prompt.
type PromptInput struct {
	Member            *Member
	Brief             *BoardMessage
	Unread            []BoardMessage
	RepoRoot          string
	AuthorWorktreeDir string
	PrevFailure       *MemberFailure
	PrevVerifyOutput  string
	PrevLogTail       string
	PrevModel         string
}

// SynthesizeTurnPrompt constructs a UTF-8 safe prompt bounded to MaxPromptBytes.
// Structural header, brief, failure diagnostics (<= MaxFailureTailBytes), and guardrails
// are prioritized before git status, unread board messages, and pre-injected Read slices.
func SynthesizeTurnPrompt(in PromptInput) string {
	var header string
	var briefSec string
	var failureSec string
	var guardrail string

	if in.Member != nil {
		header = buildHeaderSection(in.Member)
		guardrail = buildGuardrailSection(in.Member)
	} else {
		header = "[SWARM TURN]\n"
		guardrail = "Guardrails:\n- Post your final reply starting with `@coordinator [done]`.\n"
	}

	if in.Brief != nil {
		briefSec = fmt.Sprintf("\n[BRIEF #%d from @%s]\n%s\n", in.Brief.Seq, in.Brief.Agent, strings.TrimSpace(in.Brief.Text))
	}

	failureSec = buildFailureSection(in.PrevFailure, in.PrevModel, in.PrevVerifyOutput, in.PrevLogTail)

	// Always preserve header, guardrail, and failure tail first.
	coreFixed := len(header) + len(guardrail)
	if len(failureSec) > 0 {
		coreFixed += len(failureSec) + 2
	}
	if coreFixed+len(briefSec) > MaxPromptBytes {
		availBrief := MaxPromptBytes - coreFixed
		if availBrief < 0 {
			availBrief = 0
		}
		briefSec = headBytes(briefSec, availBrief)
	}

	var core strings.Builder
	core.WriteString(header)
	core.WriteString(briefSec)
	if failureSec != "" {
		core.WriteString("\n")
		core.WriteString(failureSec)
		core.WriteString("\n")
	}

	baseLen := core.Len() + len(guardrail) + 1
	remaining := MaxPromptBytes - baseLen
	if remaining < 0 {
		remaining = 0
	}

	// Best-effort git status & diff stat summary.
	var gitSec string
	baseDir := resolvePromptWorkspaceDir(in.Member, in.RepoRoot)
	if baseDir != "" && remaining > 64 {
		gitSec = buildGitSummarySection(baseDir)
		if len(gitSec) > remaining/4 && remaining > 512 {
			gitSec = headBytes(gitSec, remaining/4)
		} else if len(gitSec) > remaining {
			gitSec = headBytes(gitSec, remaining)
		}
		remaining -= len(gitSec)
	}

	// Best-effort high-confidence project knowledge cards (.agent/knowledge/*.md).
	var knowledgeSec string
	if in.RepoRoot != "" && in.Member != nil && remaining > 64 {
		briefText := ""
		if in.Brief != nil {
			briefText = in.Brief.Text
		}
		if matches := SelectHighConfidenceCards(in.RepoRoot, in.Member.Paths, in.Member.Read, briefText); len(matches) > 0 {
			knowledgeBudget := min(remaining/3, 2048)
			if knowledgeBudget < 128 && remaining >= 128 {
				knowledgeBudget = 128
			}
			knowledgeSec = RenderKnowledgeSection(matches, knowledgeBudget)
			remaining -= len(knowledgeSec)
		}
	}

	// Best-effort author worktree diff when waking a verifier.
	var authorDiffSec string
	if strings.TrimSpace(in.AuthorWorktreeDir) != "" && remaining > 64 {
		authorBudget := min(remaining/2, maxAuthorDiffBytes)
		if authorBudget < 256 && remaining >= 256 {
			authorBudget = 256
		}
		authorDiffSec = buildAuthorWorktreeDiffSection(in.AuthorWorktreeDir, authorBudget)
		remaining -= len(authorDiffSec)
	}

	// Unread board delta (keep newest messages first if truncated, emit oldest -> newest).
	var unreadSec string
	if len(in.Unread) > 0 && remaining > 32 {
		unreadSec = buildUnreadSection(in.Unread, remaining)
		remaining -= len(unreadSec)
	}

	// Pre-injected Read: entries (AST outline for large supported source files).
	var readSec string
	if in.Member != nil && len(in.Member.Read) > 0 && baseDir != "" && remaining > 32 {
		readSec = buildReadContextSection(baseDir, in.Member.Read, remaining)
		remaining -= len(readSec)
	}

	var out strings.Builder
	out.WriteString(core.String())
	if knowledgeSec != "" {
		out.WriteString(knowledgeSec)
	}
	if unreadSec != "" {
		out.WriteString(unreadSec)
	}
	if authorDiffSec != "" {
		out.WriteString(authorDiffSec)
	}
	if readSec != "" {
		out.WriteString(readSec)
	}
	if gitSec != "" {
		out.WriteString(gitSec)
	}
	out.WriteString("\n")
	out.WriteString(guardrail)

	result := out.String()
	if len(result) > MaxPromptBytes {
		result = headBytes(result, MaxPromptBytes)
	}
	return result
}

func buildHeaderSection(m *Member) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[SWARM MEMBER @%s | role=%s", m.Name, m.Role))
	if m.WorkspaceMode != "" {
		sb.WriteString(fmt.Sprintf(" | workspace=%s", m.WorkspaceMode))
	}
	if m.Model != "" {
		sb.WriteString(fmt.Sprintf(" | model=%s", m.Model))
	}
	sb.WriteString("]\n")
	if len(m.Paths) > 0 {
		sb.WriteString("Allowed paths: " + strings.Join(m.Paths, ", ") + "\n")
	}
	if strings.TrimSpace(m.Verify) != "" {
		sb.WriteString("Verify: " + strings.TrimSpace(m.Verify) + "\n")
	}
	return sb.String()
}

func buildGuardrailSection(m *Member) string {
	var sb strings.Builder
	sb.WriteString("Guardrails:\n")
	if len(m.Paths) > 0 {
		sb.WriteString("- Edit ONLY the allowed paths listed above.\n")
	}
	if strings.TrimSpace(m.Verify) != "" {
		sb.WriteString("- Run the verify command before completing.\n")
	}
	sb.WriteString("- Post your final reply starting with `@<next> [done]` (or `@coordinator [done]`).\n")
	if m.Role == RoleWorker || m.Role == RoleVerifier {
		sb.WriteString("\n")
		sb.WriteString(HandoffFooterInstruction())
		sb.WriteString("\n")
	}
	return sb.String()
}

func buildFailureSection(f *MemberFailure, prevModel, verifyOutput, logTail string) string {
	cleanVerify := strings.TrimSpace(dispatch.StripANSI(verifyOutput))
	cleanLog := strings.TrimSpace(dispatch.StripANSI(logTail))
	cleanMsg := ""
	if f != nil {
		cleanMsg = strings.TrimSpace(dispatch.StripANSI(f.Message))
	}
	hasVerify := cleanVerify != ""
	hasLog := cleanLog != ""
	if f == nil && !hasVerify && !hasLog {
		return ""
	}

	if f != nil && f.Kind == "verify_failed" {
		vSrc := cleanVerify
		lSrc := cleanLog
		if vSrc == "" && lSrc == "" && cleanMsg != "" {
			vSrc = cleanMsg
		}
		vDiag := dispatch.TruncateHeadTail(vSrc, MaxFailureTailBytes)
		lDiag := dispatch.TruncateHeadTail(lSrc, MaxFailureTailBytes)
		rendered := strings.TrimSpace(dispatch.SynthesizeCascadeRetryPrompt("", prevModel, vDiag, lDiag))
		if len(rendered) > MaxFailureTailBytes {
			chosenLen := len(vDiag)
			if chosenLen == 0 {
				chosenLen = len(lDiag)
			}
			overhead := len(rendered) - chosenLen
			if overhead < 0 {
				overhead = 0
			}
			innerBudget := MaxFailureTailBytes - overhead
			if innerBudget < 64 {
				return dispatch.TruncateHeadTail(rendered, MaxFailureTailBytes)
			}
			if vSrc != "" {
				vDiag = dispatch.TruncateHeadTail(vSrc, innerBudget)
			}
			if lSrc != "" {
				lDiag = dispatch.TruncateHeadTail(lSrc, innerBudget)
			}
			rendered = strings.TrimSpace(dispatch.SynthesizeCascadeRetryPrompt("", prevModel, vDiag, lDiag))
		}
		return dispatch.TruncateHeadTail(rendered, MaxFailureTailBytes)
	}

	var parts []string
	kind := "error"
	if f != nil && f.Kind != "" {
		kind = f.Kind
	}
	header := fmt.Sprintf("[PREVIOUS ATTEMPT FAILED (%s)", kind)
	if strings.TrimSpace(prevModel) != "" {
		header += " on " + strings.TrimSpace(prevModel)
	}
	header += "]"
	parts = append(parts, header)

	if cleanMsg != "" {
		parts = append(parts, cleanMsg)
	}
	if hasVerify {
		parts = append(parts, cleanVerify)
	} else if hasLog {
		parts = append(parts, cleanLog)
	}
	joined := strings.Join(parts, "\n")
	if len(joined) <= MaxFailureTailBytes {
		return joined
	}
	// Preserve failure header while taking UTF-8 safe head+tail of diagnostics.
	headLine := header + "\n"
	if len(headLine) >= MaxFailureTailBytes {
		return headBytes(headLine, MaxFailureTailBytes)
	}
	diagBody := strings.Join(parts[1:], "\n")
	return headLine + dispatch.TruncateHeadTail(diagBody, MaxFailureTailBytes-len(headLine))
}

func buildUnreadSection(unread []BoardMessage, budget int) string {
	const header = "\n[UNREAD BOARD DELTA]\n"
	if budget <= len(header) {
		return ""
	}
	avail := budget - len(header)

	formatted := make([]string, len(unread))
	for i, msg := range unread {
		ch := ""
		if msg.Channel != "" && !strings.EqualFold(msg.Channel, MainChannel) {
			ch = fmt.Sprintf(" [#%s]", msg.Channel)
		}
		formatted[i] = fmt.Sprintf("#%d%s @%s: %s\n", msg.Seq, ch, msg.Agent, strings.TrimSpace(msg.Text))
	}

	// Keep the most recent messages that fit within avail.
	used := 0
	startIdx := len(formatted)
	for i := len(formatted) - 1; i >= 0; i-- {
		lineLen := len(formatted[i])
		if used+lineLen > avail {
			break
		}
		used += lineLen
		startIdx = i
	}

	var sb strings.Builder
	sb.WriteString(header)
	if startIdx == len(formatted) {
		// Even the single newest message exceeds avail: truncate it.
		sb.WriteString(headBytes(formatted[len(formatted)-1], avail))
		return sb.String()
	}
	if startIdx > 0 {
		note := fmt.Sprintf("... (%d older unread messages omitted)\n", startIdx)
		if used+len(note) <= avail {
			sb.WriteString(note)
		}
	}
	for i := startIdx; i < len(formatted); i++ {
		sb.WriteString(formatted[i])
	}
	return sb.String()
}

func resolvePromptWorkspaceDir(m *Member, repoRoot string) string {
	if m != nil && strings.TrimSpace(m.WorktreePath) != "" {
		if info, err := os.Stat(m.WorktreePath); err == nil && info.IsDir() {
			return m.WorktreePath
		}
	}
	if strings.TrimSpace(repoRoot) != "" {
		if info, err := os.Stat(repoRoot); err == nil && info.IsDir() {
			return repoRoot
		}
	}
	return ""
}

func buildReadContextSection(baseDir string, entries []string, budget int) string {
	const header = "\n[PRE-LOADED READ CONTEXT]\n"
	if budget <= len(header) {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(header)
	used := len(header)
	added := 0

	for _, entry := range entries {
		if used >= budget {
			break
		}
		snippet := loadReadSnippet(baseDir, entry)
		if snippet == "" {
			continue
		}
		if used+len(snippet) > budget {
			rem := budget - used
			if rem > 32 {
				sb.WriteString(headBytes(snippet, rem))
				added++
			}
			break
		}
		sb.WriteString(snippet)
		used += len(snippet)
		added++
	}
	if added == 0 {
		return ""
	}
	return sb.String()
}

func parseReadSpec(entry string) (relPath string, startLine, endLine int) {
	relPath = strings.TrimSpace(entry)
	if idx := strings.LastIndex(relPath, ":"); idx != -1 {
		linePart := relPath[idx+1:]
		parts := strings.Split(linePart, "-")
		if len(parts) == 2 {
			s, err1 := strconv.Atoi(parts[0])
			e, err2 := strconv.Atoi(parts[1])
			if err1 == nil && err2 == nil && s > 0 && e >= s {
				return relPath[:idx], s, e
			}
		}
	}
	return relPath, 0, 0
}

func safeResolveWorkspaceFile(baseDir, relPath string) (string, bool) {
	if relPath == "" || filepath.IsAbs(relPath) {
		return "", false
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(absBase, filepath.Clean(relPath)))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	// Resolve symlinks to block escape via symlinked files or directories.
	realBase, errBase := filepath.EvalSymlinks(absBase)
	realTarget, errTarget := filepath.EvalSymlinks(absTarget)
	if errBase == nil && errTarget == nil {
		realRel, relErr := filepath.Rel(realBase, realTarget)
		if relErr != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
			return "", false
		}
		return realTarget, true
	}
	return absTarget, true
}

func isASTOutlineExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs":
		return true
	default:
		return false
	}
}

func loadReadSnippet(baseDir, entry string) string {
	relPath, startLine, endLine := parseReadSpec(entry)
	fullPath, ok := safeResolveWorkspaceFile(baseDir, relPath)
	if !ok {
		return ""
	}
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return ""
	}

	if startLine == 0 && endLine == 0 {
		rawBytes, err := os.ReadFile(fullPath)
		if err != nil {
			return ""
		}
		lineCount := bytes.Count(rawBytes, []byte{'\n'}) + 1
		if lineCount > MaxInlineFileLines || len(rawBytes) > MaxInlineFileBytes {
			ext := strings.ToLower(filepath.Ext(relPath))
			if isASTOutlineExt(ext) {
				outlineName := relPath
				if ext == ".mjs" {
					outlineName = strings.TrimSuffix(relPath, filepath.Ext(relPath)) + ".js"
				}
				if outline, oErr := dispatch.ExtractASTOutline(outlineName, rawBytes); oErr == nil && strings.TrimSpace(outline) != "" {
					if len(outline) > MaxInlineFileBytes {
						outline = headBytes(outline, MaxInlineFileBytes)
					}
					return fmt.Sprintf("--- %s (AST Outline) ---\n%s\n", entry, outline)
				}
			}
			// Fallback to first MaxInlineFileLines lines bounded to MaxInlineFileBytes.
			content := takeFirstLines(string(rawBytes), MaxInlineFileLines)
			if len(content) > MaxInlineFileBytes {
				content = headBytes(content, MaxInlineFileBytes)
			}
			return fmt.Sprintf("--- %s ---\n%s\n", entry, content)
		}
		content := string(rawBytes)
		if len(content) > MaxInlineFileBytes {
			content = headBytes(content, MaxInlineFileBytes)
		}
		return fmt.Sprintf("--- %s ---\n%s\n", entry, content)
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var lines []string
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if lineNo < startLine {
			continue
		}
		if lineNo > endLine {
			break
		}
		lines = append(lines, scanner.Text())
	}
	if len(lines) == 0 {
		return ""
	}
	content := strings.Join(lines, "\n")
	if len(content) > MaxInlineFileBytes {
		content = headBytes(content, MaxInlineFileBytes)
	}
	return fmt.Sprintf("--- %s ---\n%s\n", entry, content)
}

func takeFirstLines(s string, maxLines int) string {
	if maxLines <= 0 {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return strings.Join(lines, "\n")
}

func buildGitSummarySection(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()

	statusOut, err := exec.CommandContext(ctx, "git", "-C", dir, "status", "--short").Output()
	if err != nil {
		return ""
	}
	diffOut, _ := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--stat").Output()

	statusText := strings.TrimSpace(string(statusOut))
	diffText := strings.TrimSpace(string(diffOut))
	if statusText == "" && diffText == "" {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\n[GIT WORKTREE STATE]\n")
	if statusText != "" {
		sb.WriteString("status:\n")
		sb.WriteString(headBytes(statusText, maxGitSummaryBytes/2))
		sb.WriteString("\n")
	}
	if diffText != "" {
		sb.WriteString("diff --stat:\n")
		sb.WriteString(headBytes(diffText, maxGitSummaryBytes/2))
		sb.WriteString("\n")
	}
	return sb.String()
}

func buildAuthorWorktreeDiffSection(dir string, budget int) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || budget <= 64 {
		return ""
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()

	statusOut, err := exec.CommandContext(ctx, "git", "-C", dir, "status", "--short").Output()
	if err != nil {
		return ""
	}
	statOut, _ := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--stat").Output()
	diffOut, _ := exec.CommandContext(ctx, "git", "-C", dir, "diff").Output()

	statusText := strings.TrimSpace(dispatch.StripANSI(string(statusOut)))
	statText := strings.TrimSpace(dispatch.StripANSI(string(statOut)))
	diffText := strings.TrimSpace(dispatch.StripANSI(string(diffOut)))

	if diffText == "" && statusText != "" {
		if statText == "" {
			if cachedStat, cErr := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--cached", "--stat").Output(); cErr == nil {
				statText = strings.TrimSpace(dispatch.StripANSI(string(cachedStat)))
			}
		}
		if cachedDiff, cErr := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--cached").Output(); cErr == nil {
			diffText = strings.TrimSpace(dispatch.StripANSI(string(cachedDiff)))
		}
	}

	if statusText == "" && statText == "" && diffText == "" {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\n[AUTHOR WORKTREE DIFF]\n")
	if statusText != "" {
		sb.WriteString("status:\n")
		sb.WriteString(headBytes(statusText, min(maxGitSummaryBytes/2, budget/3)))
		sb.WriteString("\n")
	}
	if statText != "" && sb.Len() < budget-64 {
		sb.WriteString("diff --stat:\n")
		sb.WriteString(headBytes(statText, min(maxGitSummaryBytes/2, (budget-sb.Len())/2)))
		sb.WriteString("\n")
	}
	if diffText != "" {
		const diffPrefix = "diff:\n"
		rem := budget - sb.Len() - len(diffPrefix) - 1
		if rem > 64 {
			sb.WriteString(diffPrefix)
			sb.WriteString(dispatch.TruncateHeadTail(diffText, rem))
			sb.WriteString("\n")
		}
	}

	out := sb.String()
	if len(out) > budget {
		out = headBytes(out, budget)
	}
	return out
}

// tailBytes returns the last maxBytes bytes of s without splitting a multi-byte UTF-8 rune.
func tailBytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

// headBytes returns the first maxBytes bytes of s without splitting a multi-byte UTF-8 rune.
func headBytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

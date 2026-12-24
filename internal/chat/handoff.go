package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/profile"
	"github.com/ye-dev/multigravity-cli/internal/workspace"
)

const (
	defaultHandoffMaxBytes = 12000
	transcriptTailMaxBytes = 256 * 1024
	maxHandoffTurns        = 12
	maxSingleTurnBytes     = 2000
	handoffPreviewBytes    = 280
	gitSummaryTimeout      = 3 * time.Second
)

var (
	// ErrConversationOpen is returned by TransferTrajectory when the source conversation
	// currently has an active OS handle and Force is false.
	ErrConversationOpen = errors.New("source conversation is currently open")

	uuidV4Regex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	handoffAppDataDirs = []string{"antigravity-cli", "antigravity"}

	secretRedactionRules = []struct {
		re   *regexp.Regexp
		repl string
	}{
		{regexp.MustCompile(`(?i)(--(?:csrf_token|host_bridge_token)[= ])\S+`), `${1}[redacted]`},
		{regexp.MustCompile(`(?i)(Authorization:\s*Bearer\s+)\S+`), `${1}[redacted]`},
		{regexp.MustCompile(`\bBearer\s+[A-Za-z0-9._\-]{16,}`), `Bearer [redacted]`},
		{regexp.MustCompile(`\bya29\.[A-Za-z0-9._\-]+`), `[redacted]`},
		{regexp.MustCompile(`\b1//[A-Za-z0-9._\-]{16,}`), `[redacted]`},
		{regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{16,}`), `[redacted]`},
		{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}`), `[redacted]`},
		{regexp.MustCompile(`\bAIza[0-9A-Za-z\-_]{20,}`), `[redacted]`},
		{regexp.MustCompile(`(?i)("(?:access_token|refresh_token|csrf_token|id_token|api_key|client_secret|password)"\s*:\s*)"[^"]+"`), `${1}"[redacted]"`},
		{regexp.MustCompile(`(?i)((?:access_token|refresh_token|csrf_token|id_token|api_key|client_secret)=)[^\s&"']+`), `${1}[redacted]`},
	}
)

// ConversationOpenError is returned when attempting to transfer an actively open conversation without Force.
type ConversationOpenError struct {
	Profile        string
	ConversationID string
}

func (e *ConversationOpenError) Error() string {
	return fmt.Sprintf("conversation %q in profile %q is currently open — close it first or pass force=true", e.ConversationID, e.Profile)
}

func (e *ConversationOpenError) Unwrap() error {
	return ErrConversationOpen
}

// ContextHandoffOptions configures BuildContextHandoffPrompt.
type ContextHandoffOptions struct {
	SourceProfile  string `json:"source_profile"`
	TargetProfile  string `json:"target_profile,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	TranscriptPath string `json:"transcript_path,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	ExtraNote      string `json:"extra_note,omitempty"`
	MaxBytes       int    `json:"max_bytes,omitempty"`
}

// ContextHandoffResult holds the synthesized continuation prompt and metadata.
type ContextHandoffResult struct {
	Prompt          string   `json:"prompt"`
	Preview         string   `json:"preview"`
	TranscriptTurns int      `json:"transcript_turns"`
	Artifacts       []string `json:"artifacts"`
	GitSummary      string   `json:"git_summary,omitempty"`
}

// TrajectoryTransferOptions configures TransferTrajectory.
type TrajectoryTransferOptions struct {
	SourceProfile   string `json:"source_profile"`
	TargetProfile   string `json:"target_profile"`
	ConversationID  string `json:"conversation_id"`
	SourceProjectID string `json:"source_project_id,omitempty"`
	TargetProjectID string `json:"target_project_id,omitempty"`
	Cwd             string `json:"cwd,omitempty"`
	Force           bool   `json:"force,omitempty"`
}

// TrajectoryTransferResult describes the result of a warm trajectory transfer.
type TrajectoryTransferResult struct {
	ConversationID     string   `json:"conversation_id"`
	TargetProfile      string   `json:"target_profile"`
	CopiedFiles        []string `json:"copied_files"`
	ProjectIDRewritten bool     `json:"project_id_rewritten"`
}

type transcriptTurn struct {
	Role string
	Text string
}

// BuildContextHandoffPrompt creates a redacted, bounded continuation prompt so a target account
// can immediately resume work on the exact same repository/worktree.
func BuildContextHandoffPrompt(opts ContextHandoffOptions) (*ContextHandoffResult, error) {
	if opts.SourceProfile != "" {
		if err := config.ValidateProfileName(opts.SourceProfile); err != nil {
			return nil, fmt.Errorf("invalid source profile: %w", err)
		}
	}
	if opts.TargetProfile != "" {
		if err := config.ValidateProfileName(opts.TargetProfile); err != nil {
			return nil, fmt.Errorf("invalid target profile: %w", err)
		}
	}

	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultHandoffMaxBytes
	}

	transcriptPath := resolveTranscriptPath(opts)
	var turns []transcriptTurn
	if transcriptPath != "" {
		turns = readRecentTranscriptTurns(transcriptPath, maxHandoffTurns)
	}

	artifacts := listConversationArtifacts(opts.SourceProfile, opts.ConversationID)
	if artifacts == nil {
		artifacts = []string{}
	}

	var gitSummary string
	if strings.TrimSpace(opts.Cwd) != "" {
		gitSummary = collectGitSummary(opts.Cwd)
	}

	result := &ContextHandoffResult{
		TranscriptTurns: len(turns),
		Artifacts:       artifacts,
		GitSummary:      gitSummary,
	}

	prompt := formatHandoffPrompt(opts, turns, artifacts, gitSummary)
	if len(prompt) > maxBytes {
		prompt = fitPromptToBudget(opts, turns, artifacts, gitSummary, maxBytes)
	}

	result.Prompt = prompt
	result.Preview = buildPreview(prompt, handoffPreviewBytes)
	return result, nil
}

// IsConversationOpen reports whether conversationID currently has an open OS handle
// in either antigravity or antigravity-cli conversation directories of profileName.
func IsConversationOpen(profileName, conversationID string) (bool, error) {
	if err := config.ValidateProfileName(profileName); err != nil {
		return false, err
	}
	if err := validateConversationID(conversationID); err != nil {
		return false, err
	}
	if !profile.ProfileExists(profileName) {
		return false, fmt.Errorf("profile %q does not exist", profileName)
	}

	pDir := config.GetProfileDir(profileName)
	for _, appDir := range handoffAppDataDirs {
		convDir := filepath.Join(pDir, ".gemini", appDir, "conversations")
		if !dirExists(convDir) {
			continue
		}
		openMap, err := getOpenConversationsOS(convDir)
		if err != nil {
			continue
		}
		if openMap[conversationID] {
			return true, nil
		}
	}
	return false, nil
}

// TransferTrajectory copies conversation artifacts (.db, .pbtxt, brain/) between profiles
// atomically, skipping credential files and optionally performing exact 36-byte project UUID
// replacement in copied .db/.pbtxt blobs (INVARIANTS.md §15).
func TransferTrajectory(opts TrajectoryTransferOptions) (*TrajectoryTransferResult, error) {
	if err := config.ValidateProfileName(opts.SourceProfile); err != nil {
		return nil, fmt.Errorf("invalid source profile: %w", err)
	}
	if err := config.ValidateProfileName(opts.TargetProfile); err != nil {
		return nil, fmt.Errorf("invalid target profile: %w", err)
	}
	if opts.SourceProfile == opts.TargetProfile {
		return nil, fmt.Errorf("source and target profiles cannot be the same")
	}
	if err := validateConversationID(opts.ConversationID); err != nil {
		return nil, err
	}
	if !profile.ProfileExists(opts.SourceProfile) {
		return nil, fmt.Errorf("profile %q does not exist", opts.SourceProfile)
	}
	if !profile.ProfileExists(opts.TargetProfile) {
		return nil, fmt.Errorf("profile %q does not exist", opts.TargetProfile)
	}

	if !opts.Force {
		open, err := IsConversationOpen(opts.SourceProfile, opts.ConversationID)
		if err != nil {
			return nil, err
		}
		if open {
			return nil, &ConversationOpenError{
				Profile:        opts.SourceProfile,
				ConversationID: opts.ConversationID,
			}
		}
	}

	srcDir := config.GetProfileDir(opts.SourceProfile)
	dstDir := config.GetProfileDir(opts.TargetProfile)

	srcProjectID := strings.TrimSpace(opts.SourceProjectID)
	dstProjectID := strings.TrimSpace(opts.TargetProjectID)
	if opts.Cwd != "" {
		if srcProjectID == "" {
			srcProjectID = discoverProjectIDForCwd(srcDir, opts.Cwd)
		}
		if dstProjectID == "" {
			dstProjectID = discoverProjectIDForCwd(dstDir, opts.Cwd)
		}
	}

	rewriteProjectID := isValidUUID(srcProjectID) &&
		isValidUUID(dstProjectID) &&
		!strings.EqualFold(srcProjectID, dstProjectID)

	result := &TrajectoryTransferResult{
		ConversationID: opts.ConversationID,
		TargetProfile:  opts.TargetProfile,
		CopiedFiles:    []string{},
	}

	foundAny := false
	for _, appDir := range handoffAppDataDirs {
		srcBase := filepath.Join(srcDir, ".gemini", appDir)
		dstBase := filepath.Join(dstDir, ".gemini", appDir)

		// 1. conversations/<id>.db
		srcDB := filepath.Join(srcBase, "conversations", opts.ConversationID+".db")
		if fileExists(srcDB) {
			foundAny = true
			dstDB := filepath.Join(dstBase, "conversations", opts.ConversationID+".db")
			rewritten, err := copyFileAtomicWithProjectRewrite(srcDB, dstDB, srcProjectID, dstProjectID, rewriteProjectID)
			if err != nil {
				return nil, fmt.Errorf("failed to copy conversation db: %w", err)
			}
			if rewritten {
				result.ProjectIDRewritten = true
			}
			if rel, err := filepath.Rel(dstDir, dstDB); err == nil {
				result.CopiedFiles = append(result.CopiedFiles, filepath.ToSlash(rel))
			}
		}

		// 2. annotations/<id>.pbtxt
		srcAnnot := filepath.Join(srcBase, "annotations", opts.ConversationID+".pbtxt")
		if fileExists(srcAnnot) {
			foundAny = true
			dstAnnot := filepath.Join(dstBase, "annotations", opts.ConversationID+".pbtxt")
			rewritten, err := copyFileAtomicWithProjectRewrite(srcAnnot, dstAnnot, srcProjectID, dstProjectID, rewriteProjectID)
			if err != nil {
				return nil, fmt.Errorf("failed to copy annotation file: %w", err)
			}
			if rewritten {
				result.ProjectIDRewritten = true
			}
			if rel, err := filepath.Rel(dstDir, dstAnnot); err == nil {
				result.CopiedFiles = append(result.CopiedFiles, filepath.ToSlash(rel))
			}
		}

		// 3. brain/<id>/
		srcBrain := filepath.Join(srcBase, "brain", opts.ConversationID)
		if dirExists(srcBrain) {
			foundAny = true
			dstBrain := filepath.Join(dstBase, "brain", opts.ConversationID)
			err := filepath.Walk(srcBrain, func(path string, info os.FileInfo, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if isCredentialFile(info.Name()) {
					if info.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				relToBrain, err := filepath.Rel(srcBrain, path)
				if err != nil {
					return err
				}
				targetPath := filepath.Join(dstBrain, relToBrain)
				if info.IsDir() {
					return os.MkdirAll(targetPath, 0o755)
				}
				if !info.Mode().IsRegular() {
					return nil
				}
				if err := copyFileAtomic(path, targetPath, info.Mode().Perm()); err != nil {
					return err
				}
				if rel, err := filepath.Rel(dstDir, targetPath); err == nil {
					result.CopiedFiles = append(result.CopiedFiles, filepath.ToSlash(rel))
				}
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("failed to copy brain directory: %w", err)
			}
		}
	}

	if !foundAny {
		return nil, fmt.Errorf("conversation %q not found in profile %q", opts.ConversationID, opts.SourceProfile)
	}

	sort.Strings(result.CopiedFiles)
	return result, nil
}

func validateConversationID(id string) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return fmt.Errorf("invalid conversation id %q", id)
	}
	if strings.ContainsAny(trimmed, `/\`) || filepath.Base(trimmed) != trimmed {
		return fmt.Errorf("invalid conversation id %q: path separators are not allowed", id)
	}
	return nil
}

func isValidUUID(s string) bool {
	return len(s) == 36 && uuidV4Regex.MatchString(s)
}

func resolveTranscriptPath(opts ContextHandoffOptions) string {
	if p := strings.TrimSpace(opts.TranscriptPath); p != "" {
		if fileExists(p) {
			return p
		}
		return ""
	}
	if opts.SourceProfile == "" || opts.ConversationID == "" {
		return ""
	}
	if validateConversationID(opts.ConversationID) != nil {
		return ""
	}
	pDir := config.GetProfileDir(opts.SourceProfile)
	for _, appDir := range []string{"antigravity", "antigravity-cli"} {
		candidate := filepath.Join(pDir, ".gemini", appDir, "brain", opts.ConversationID, ".system_generated", "logs", "transcript.jsonl")
		if fileExists(candidate) {
			return candidate
		}
	}
	return ""
}

func readRecentTranscriptTurns(path string, maxTurns int) []transcriptTurn {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil
	}

	skippedPartial := false
	if info.Size() > transcriptTailMaxBytes {
		if _, err := f.Seek(-transcriptTailMaxBytes, io.SeekEnd); err == nil {
			skippedPartial = true
		}
	}

	raw, err := io.ReadAll(f)
	if err != nil || len(raw) == 0 {
		return nil
	}

	if skippedPartial {
		if idx := bytes.IndexByte(raw, '\n'); idx >= 0 && idx+1 < len(raw) {
			raw = raw[idx+1:]
		}
	}

	lines := bytes.Split(raw, []byte("\n"))
	var turns []transcriptTurn
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil {
			continue
		}

		role := extractStringField(obj, "role", "type", "speaker", "author")
		roleLower := strings.ToLower(strings.TrimSpace(role))
		switch roleLower {
		case "user", "human", "user_request":
			role = "User"
		case "assistant", "model", "agent", "ai":
			role = "Assistant"
		case "":
			role = "Message"
		default:
			// Skip internal system/tool metadata entries unless they carry explicit user/assistant roles.
			if strings.Contains(roleLower, "system") || strings.Contains(roleLower, "tool") {
				continue
			}
			role = strings.ToUpper(roleLower[:1]) + roleLower[1:]
		}

		text := extractStringField(obj, "content", "text", "message")
		text = cleanTranscriptText(text)
		text = redactSecrets(text)
		if text == "" {
			continue
		}
		if len(text) > maxSingleTurnBytes {
			text = truncateUTF8(text, maxSingleTurnBytes) + " ..."
		}
		turns = append(turns, transcriptTurn{Role: role, Text: text})
	}

	if maxTurns > 0 && len(turns) > maxTurns {
		turns = turns[len(turns)-maxTurns:]
	}
	return turns
}

func extractStringField(obj map[string]any, keys ...string) string {
	for _, k := range keys {
		val, ok := obj[k]
		if !ok || val == nil {
			continue
		}
		if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func cleanTranscriptText(text string) string {
	if idx := strings.Index(text, "<USER_REQUEST>"); idx != -1 {
		text = text[idx+len("<USER_REQUEST>"):]
	}
	if idx := strings.Index(text, "</USER_REQUEST>"); idx != -1 {
		text = text[:idx]
	}
	text = tagStripRegex.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}

func redactSecrets(text string) string {
	out := text
	for _, rule := range secretRedactionRules {
		out = rule.re.ReplaceAllString(out, rule.repl)
	}
	return out
}

func listConversationArtifacts(sourceProfile, conversationID string) []string {
	if sourceProfile == "" || conversationID == "" {
		return []string{}
	}
	if config.ValidateProfileName(sourceProfile) != nil || validateConversationID(conversationID) != nil {
		return []string{}
	}
	pDir := config.GetProfileDir(sourceProfile)
	seen := make(map[string]bool)
	var artifacts []string

	for _, appDir := range []string{"antigravity", "antigravity-cli"} {
		brainDir := filepath.Join(pDir, ".gemini", appDir, "brain", conversationID)
		if !dirExists(brainDir) {
			continue
		}
		_ = filepath.Walk(brainDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			name := info.Name()
			if info.IsDir() {
				if name == ".system_generated" || isCredentialFile(name) {
					return filepath.SkipDir
				}
				return nil
			}
			if isCredentialFile(name) || !strings.HasSuffix(strings.ToLower(name), ".md") {
				return nil
			}
			rel, err := filepath.Rel(brainDir, path)
			if err != nil {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if !seen[relSlash] {
				seen[relSlash] = true
				artifacts = append(artifacts, relSlash)
			}
			return nil
		})
	}

	sort.Strings(artifacts)
	return artifacts
}

func collectGitSummary(cwd string) string {
	if !dirExists(cwd) {
		return ""
	}
	statusOut, err := runGitBounded(cwd, "status", "--short")
	if err != nil {
		return ""
	}
	diffOut, _ := runGitBounded(cwd, "diff", "--stat")

	var parts []string
	if s := strings.TrimSpace(statusOut); s != "" {
		parts = append(parts, "status:\n"+redactSecrets(s))
	}
	if d := strings.TrimSpace(diffOut); d != "" {
		parts = append(parts, "diff --stat:\n"+redactSecrets(d))
	}
	return strings.Join(parts, "\n\n")
}

func runGitBounded(cwd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitSummaryTimeout)
	defer cancel()

	cmdArgs := append([]string{"-C", cwd}, args...)
	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	const maxGitBytes = 2048
	s := string(out)
	if len(s) > maxGitBytes {
		s = truncateUTF8(s, maxGitBytes) + "\n...(truncated)"
	}
	return s, nil
}

func formatHandoffPrompt(opts ContextHandoffOptions, turns []transcriptTurn, artifacts []string, gitSummary string) string {
	var b strings.Builder
	b.WriteString("## Account Handoff Context\n\n")
	if opts.SourceProfile != "" && opts.TargetProfile != "" {
		fmt.Fprintf(&b, "- Transfer: `%s` -> `%s`\n", opts.SourceProfile, opts.TargetProfile)
	} else if opts.SourceProfile != "" {
		fmt.Fprintf(&b, "- Source profile: `%s`\n", opts.SourceProfile)
	}
	if opts.ConversationID != "" {
		fmt.Fprintf(&b, "- Conversation ID: `%s`\n", opts.ConversationID)
	}
	if opts.Cwd != "" {
		fmt.Fprintf(&b, "- Working directory: `%s`\n", opts.Cwd)
	}

	if note := strings.TrimSpace(redactSecrets(opts.ExtraNote)); note != "" {
		b.WriteString("\n### Handoff Note\n")
		b.WriteString(note)
		b.WriteString("\n")
	}

	if len(artifacts) > 0 {
		b.WriteString("\n### Artifacts\n")
		for _, a := range artifacts {
			fmt.Fprintf(&b, "- `%s`\n", a)
		}
	}

	if strings.TrimSpace(gitSummary) != "" {
		b.WriteString("\n### Workspace Git Summary\n```\n")
		b.WriteString(strings.TrimSpace(gitSummary))
		b.WriteString("\n```\n")
	}

	if len(turns) > 0 {
		b.WriteString("\n### Recent Conversation Exchanges\n")
		for _, t := range turns {
			fmt.Fprintf(&b, "**%s:** %s\n\n", t.Role, t.Text)
		}
	}

	b.WriteString("### Next Step\n")
	b.WriteString("Continue this exact task immediately from the current workspace state above without redoing completed work. Inspect modified files only as needed and proceed to completion.\n")
	return b.String()
}

func fitPromptToBudget(opts ContextHandoffOptions, turns []transcriptTurn, artifacts []string, gitSummary string, maxBytes int) string {
	// Drop oldest turns progressively until the prompt fits cleanly inside maxBytes.
	for start := 1; start < len(turns); start++ {
		candidate := formatHandoffPrompt(opts, turns[start:], artifacts, gitSummary)
		if len(candidate) <= maxBytes {
			return candidate
		}
	}
	// If still too large, try without transcript turns.
	candidate := formatHandoffPrompt(opts, nil, artifacts, gitSummary)
	if len(candidate) <= maxBytes {
		return candidate
	}
	return truncateUTF8(candidate, maxBytes)
}

func buildPreview(s string, maxBytes int) string {
	collapsed := strings.Join(strings.Fields(s), " ")
	if len(collapsed) <= maxBytes {
		return collapsed
	}
	return truncateUTF8(collapsed, maxBytes) + "..."
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	if end == 0 && !utf8.ValidString(s[:maxBytes]) {
		return ""
	}
	return s[:end]
}

func discoverProjectIDForCwd(profileDir, cwd string) string {
	cleanCwd := filepath.Clean(cwd)
	projectsDir := filepath.Join(profileDir, ".gemini", "config", "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return ""
	}

	type rawProj struct {
		ID               string `json:"id"`
		ProjectResources struct {
			Resources []struct {
				GitFolder *struct {
					FolderURI string `json:"folderUri"`
				} `json:"gitFolder,omitempty"`
				FolderURI string `json:"folderUri,omitempty"`
			} `json:"resources"`
		} `json:"projectResources"`
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(projectsDir, entry.Name()))
		if err != nil {
			continue
		}
		var raw rawProj
		if err := json.Unmarshal(data, &raw); err != nil {
			continue
		}
		if !isValidUUID(raw.ID) {
			continue
		}
		for _, res := range raw.ProjectResources.Resources {
			uri := res.FolderURI
			if res.GitFolder != nil && res.GitFolder.FolderURI != "" {
				uri = res.GitFolder.FolderURI
			}
			if uri == "" {
				continue
			}
			localPath := filepath.Clean(workspace.FileURIToPath(uri))
			if localPath != "" && localPath == cleanCwd {
				return raw.ID
			}
		}
	}
	return ""
}

func copyFileAtomicWithProjectRewrite(src, dst, srcProjectID, dstProjectID string, rewrite bool) (bool, error) {
	info, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	mode := info.Mode().Perm()
	if !rewrite {
		return false, copyFileAtomic(src, dst, mode)
	}

	data, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}

	rewritten := false
	if bytes.Contains(data, []byte(srcProjectID)) {
		data = bytes.ReplaceAll(data, []byte(srcProjectID), []byte(dstProjectID))
		rewritten = true
	}
	srcLower := strings.ToLower(srcProjectID)
	if srcLower != srcProjectID && bytes.Contains(data, []byte(srcLower)) {
		data = bytes.ReplaceAll(data, []byte(srcLower), []byte(strings.ToLower(dstProjectID)))
		rewritten = true
	}

	return rewritten, writeFileAtomic(dst, data, mode)
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".handoff-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeFileAtomic(dst string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".handoff-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

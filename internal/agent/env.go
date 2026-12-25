package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/profile"
)

// leakedParentEnvVars lists parent multiplexer and agent session variables that
// must not leak into spawned child agent sessions.
var leakedParentEnvVars = []string{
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

// DetectAgentType infers the agent type from the command name if not explicitly set.
func DetectAgentType(command string) string {
	base := strings.ToLower(filepath.Base(command))
	base = strings.TrimSuffix(base, filepath.Ext(base))
	fields := strings.Fields(base)
	target := base
	if len(fields) > 0 {
		target = fields[0]
	}

	switch {
	case strings.Contains(target, "claude"):
		return "claude"
	case strings.Contains(target, "aider"):
		return "aider"
	case strings.Contains(target, "opencode") || strings.Contains(target, "open-code"):
		return "opencode"
	case strings.Contains(target, "agy") || strings.Contains(target, "antigravity"):
		return "agy"
	case strings.Contains(target, "codex"):
		return "codex"
	default:
		return "custom"
	}
}

// BuildAgentEnv constructs the environment variables array for an isolated agent process.
func BuildAgentEnv(opts CreateSessionOptions) ([]string, error) {
	userHome, _ := os.UserHomeDir()
	realHome := os.Getenv("REAL_HOME")
	if realHome == "" {
		realHome = userHome
	}

	profileDir := ""
	if opts.Profile != "" {
		if err := config.ValidateProfileName(opts.Profile); err != nil {
			return nil, err
		}
		profileDir = config.GetProfileDir(opts.Profile)
		if _, err := os.Stat(profileDir); os.IsNotExist(err) {
			return nil, fmt.Errorf("profile %q does not exist", opts.Profile)
		}
		_ = profile.EnsureProfileLayout(profileDir)
	} else {
		profileDir = realHome
	}

	// Copy base environment and strip leaked parent multiplexer/agent variables.
	envMap := make(map[string]string)
	for _, env := range os.Environ() {
		parts := strings.SplitN(env, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}
	for _, key := range leakedParentEnvVars {
		delete(envMap, key)
	}

	// Ensure rich terminal color capabilities when absent.
	if envMap["TERM"] == "" {
		envMap["TERM"] = "xterm-256color"
	}
	if envMap["COLORTERM"] == "" {
		envMap["COLORTERM"] = "truecolor"
	}

	// 1. Identity & Filesystem Isolation
	enrichedPATH := profile.BuildEnrichedPATHForProfile(os.Getenv("PATH"), realHome, opts.Profile)
	envMap["PATH"] = enrichedPATH
	envMap["REAL_HOME"] = realHome
	envMap["HOME"] = profileDir
	envMap["CODEX_HOME"] = filepath.Join(profileDir, ".codex")
	delete(envMap, "GEMINI_FORCE_FILE_STORAGE")
	if opts.Profile != "" {
		envMap["GEMINI_FORCE_FILE_STORAGE"] = "true"
		if runtime.GOOS == "linux" && envMap["WSL_INTEROP"] == "" && envMap["WSL_DISTRO_NAME"] == "" {
			envMap["WSL_INTEROP"] = "/dev/null"
		}
	}
	profile.PopulateToolchainEnv(envMap, realHome)

	if runtime.GOOS == "windows" {
		envMap["REAL_USERPROFILE"] = realHome
		envMap["USERPROFILE"] = profileDir
		envMap["APPDATA"] = filepath.Join(profileDir, "AppData", "Roaming")
		envMap["LOCALAPPDATA"] = filepath.Join(profileDir, "AppData", "Local")
	} else {
		envMap["XDG_CONFIG_HOME"] = filepath.Join(profileDir, ".config")
		envMap["XDG_CACHE_HOME"] = filepath.Join(profileDir, ".cache")
		envMap["XDG_DATA_HOME"] = filepath.Join(profileDir, ".local", "share")
		envMap["XDG_STATE_HOME"] = filepath.Join(profileDir, ".local", "state")
	}

	// 2. Gateway Environment Injection
	agentType := opts.AgentType
	if agentType == "" {
		agentType = DetectAgentType(opts.Command)
	}

	gatewayURL := strings.TrimRight(opts.GatewayURL, "/")
	gatewayKey := opts.GatewayKey
	if gatewayKey == "" {
		gatewayKey = "multigravity-key"
	}

	if gatewayURL != "" {
		// Ensure v1 endpoint format
		apiBase := gatewayURL
		if !strings.HasSuffix(apiBase, "/v1") {
			apiBase = apiBase + "/v1"
		}

		switch agentType {
		case "claude":
			envMap["ANTHROPIC_BASE_URL"] = apiBase
			envMap["ANTHROPIC_API_KEY"] = gatewayKey
		case "aider":
			envMap["OPENAI_BASE_URL"] = apiBase
			envMap["OPENAI_API_BASE"] = apiBase
			envMap["OPENAI_API_KEY"] = gatewayKey
		case "opencode":
			envMap["OPENAI_BASE_URL"] = apiBase
			envMap["OPENAI_API_KEY"] = gatewayKey
		case "codex":
			envMap["OPENAI_BASE_URL"] = apiBase
			envMap["OPENAI_API_BASE"] = apiBase
			envMap["OPENAI_API_KEY"] = gatewayKey
		default:
			// For generic/custom agents, inject both Anthropic and OpenAI compatible URLs
			envMap["ANTHROPIC_BASE_URL"] = apiBase
			envMap["ANTHROPIC_API_KEY"] = gatewayKey
			envMap["OPENAI_BASE_URL"] = apiBase
			envMap["OPENAI_API_BASE"] = apiBase
			envMap["OPENAI_API_KEY"] = gatewayKey
		}
	}

	// 3. Multigravity specific metadata
	envMap["MULTIGRAVITY_PROFILE"] = opts.Profile
	envMap["MULTIGRAVITY_AGENT_TYPE"] = agentType
	if opts.Profile != "" {
		envMap["MG_PROFILE"] = opts.Profile
	}
	if opts.DaemonURL != "" {
		envMap["MG_DAEMON_URL"] = strings.TrimRight(opts.DaemonURL, "/")
	}
	if opts.APIToken != "" {
		envMap["MG_API_TOKEN"] = opts.APIToken
	}
	if opts.WorktreeID != "" {
		envMap["MULTIGRAVITY_WORKTREE"] = opts.WorktreeID
	}

	traceID := strings.TrimSpace(opts.TraceID)
	if traceID == "" && opts.Env != nil {
		traceID = strings.TrimSpace(opts.Env["MAESTRI_TRACE_ID"])
		if traceID == "" {
			traceID = strings.TrimSpace(opts.Env["MULTIGRAVITY_TRACE_ID"])
		}
	}
	if traceID == "" {
		traceID = strings.TrimSpace(os.Getenv("MAESTRI_TRACE_ID"))
	}
	if traceID == "" {
		traceID = strings.TrimSpace(os.Getenv("MULTIGRAVITY_TRACE_ID"))
	}
	if traceID != "" {
		envMap["MAESTRI_TRACE_ID"] = traceID
		envMap["MULTIGRAVITY_TRACE_ID"] = traceID
	}

	// Worktree project runtime environment enrichment
	isWorktree := opts.WorktreeID != "" ||
		strings.Contains(opts.Cwd, ".multigravity/worktrees/") ||
		strings.Contains(opts.Cwd, ".multigravity\\worktrees\\")

	if isWorktree {
		baseRepoPath := strings.TrimSpace(opts.RepoPath)
		if baseRepoPath == "" && opts.Cwd != "" {
			slashCwd := filepath.ToSlash(opts.Cwd)
			const marker = ".multigravity/worktrees"
			if idx := strings.Index(slashCwd, marker); idx >= 0 {
				parent := strings.TrimRight(opts.Cwd[:idx], "/\\")
				if parent != "" {
					baseRepoPath = filepath.Clean(parent)
				}
			}
		}
		worktreePath := opts.Cwd
		profile.PopulateWorktreeProjectEnv(envMap, baseRepoPath, worktreePath)
	}

	// 4. Custom user-supplied overrides
	for k, v := range opts.Env {
		envMap[k] = v
	}

	var finalEnv []string
	for k, v := range envMap {
		finalEnv = append(finalEnv, fmt.Sprintf("%s=%s", k, v))
	}

	return finalEnv, nil
}

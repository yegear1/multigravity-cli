package profile

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/ye-dev/multigravity-cli/internal/config"
)

// EnsureProfileLayout creates the directory hierarchy and symlinks default shared assets
func EnsureProfileLayout(profileDir string) error {
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		return err
	}
	userHome, _ := os.UserHomeDir()
	realHome := os.Getenv("REAL_HOME")
	if realHome == "" {
		realHome = userHome
	}

	isAuthOnly := hasSentinel(profileDir, config.SentinelAuthOnly) || hasSentinel(profileDir, config.SentinelShared)
	if isAuthOnly {
		LinkHostExtensions(profileDir, realHome)
		LinkUserSettings(profileDir, realHome)
	} else {
		if err := os.MkdirAll(config.GetExtensionsDir(profileDir), 0755); err != nil {
			return err
		}
	}

	switch runtime.GOOS {
	case "windows":
		_ = os.MkdirAll(filepath.Join(profileDir, "AppData", "Roaming", "Antigravity"), 0755)
		_ = os.MkdirAll(filepath.Join(profileDir, "AppData", "Local"), 0755)
	default: // linux, etc.
		_ = os.MkdirAll(filepath.Join(profileDir, ".config", "Antigravity"), 0755)
		_ = os.MkdirAll(filepath.Join(profileDir, ".cache"), 0755)
		_ = os.MkdirAll(filepath.Join(profileDir, ".local", "share"), 0755)
		_ = os.MkdirAll(filepath.Join(profileDir, ".local", "state"), 0755)
	}

	LinkDevDotfiles(profileDir, realHome)
	LinkMCPConfig(profileDir, realHome)
	LinkSkillsConfig(profileDir, realHome)
	LinkUserConfig(profileDir, realHome)
	LinkGHConfig(profileDir, realHome)

	// Force language_server CompositeTokenStorage to bypass the global OS keyring
	// and persist OAuth tokens in <profileDir>/.gemini/jetski-standalone-oauth-token.
	keyringMarker := filepath.Join(profileDir, ".gemini", "cache", "antigravity-keyring-unavailable")
	if err := os.MkdirAll(filepath.Dir(keyringMarker), 0700); err == nil {
		_ = os.WriteFile(keyringMarker, []byte("1\n"), 0600)
	}

	return nil
}

// LinkHostExtensions symlinks the host extensions directory for auth-only profiles
func LinkHostExtensions(profileDir, hostHome string) {
	hostExt := config.GetExtensionsDir(hostHome)
	targetExt := config.GetExtensionsDir(profileDir)

	if fi, err := os.Stat(hostExt); err == nil && fi.IsDir() {
		if lfi, err := os.Lstat(targetExt); err == nil {
			if lfi.Mode()&os.ModeSymlink != 0 {
				return // Already a symlink
			}
			if entries, err := os.ReadDir(targetExt); err == nil && len(entries) == 0 {
				_ = os.Remove(targetExt)
			} else {
				return // Non-empty directory, preserve existing files
			}
		}

		if err := os.MkdirAll(filepath.Dir(targetExt), 0755); err == nil {
			_ = os.Symlink(hostExt, targetExt)
		}
	} else {
		_ = os.MkdirAll(targetExt, 0755)
	}
}

// LinkUserSettings symlinks host settings.json, keybindings.json, and snippets for auth-only profiles
func LinkUserSettings(profileDir, hostHome string) {
	hostUserDataDir := config.GetUserDataDir(hostHome)
	profileUserDataDir := config.GetUserDataDir(profileDir)

	hostUserDir := filepath.Join(hostUserDataDir, "User")
	profileUserDir := filepath.Join(profileUserDataDir, "User")

	_ = os.MkdirAll(profileUserDir, 0755)

	items := []string{"settings.json", "keybindings.json", "snippets"}
	for _, item := range items {
		src := filepath.Join(hostUserDir, item)
		dest := filepath.Join(profileUserDir, item)
		symlinkIfMissing(src, dest)
	}
}

// LinkDevDotfiles symlinks .gitconfig, .ssh, .gnupg, and .git-credentials if not isolated
func LinkDevDotfiles(profileDir, hostHome string) {
	if hasSentinel(profileDir, config.SentinelIsolatedDotfiles) {
		return
	}

	symlinkIfMissing(filepath.Join(hostHome, ".gitconfig"), filepath.Join(profileDir, ".gitconfig"))
	symlinkIfMissing(filepath.Join(hostHome, ".ssh"), filepath.Join(profileDir, ".ssh"))
	symlinkIfMissing(filepath.Join(hostHome, ".gnupg"), filepath.Join(profileDir, ".gnupg"))
	symlinkIfMissing(filepath.Join(hostHome, ".git-credentials"), filepath.Join(profileDir, ".git-credentials"))
}

// LinkMCPConfig symlinks host mcp_config.json and antigravity/mcp schemas if not isolated.
// When disabled_mcp entries are configured, mcp_config.json is materialized with those keys omitted.
func LinkMCPConfig(profileDir, hostHome string) {
	if hasSentinel(profileDir, config.SentinelIsolatedMCP) {
		return
	}

	hostSchemas := filepath.Join(hostHome, ".gemini", "antigravity", "mcp")
	targetSchemas := filepath.Join(profileDir, ".gemini", "antigravity", "mcp")
	symlinkIfMissing(hostSchemas, targetSchemas)

	if cfg, err := LoadToolbeltConfig(profileDir); err == nil {
		if err := syncMCPToolbelt(profileDir, hostHome, cfg.DisabledMCP); err == nil {
			return
		}
	}

	hostMCP := filepath.Join(hostHome, ".gemini", "config", "mcp_config.json")
	targetMCP := filepath.Join(profileDir, ".gemini", "config", "mcp_config.json")
	symlinkIfMissing(hostMCP, targetMCP)
}

// LinkSkillsConfig symlinks host skills and plugins if not isolated.
// When disabled_skills or disabled_plugins are configured, the corresponding directory
// uses managed per-entry symlinks omitting disabled items.
func LinkSkillsConfig(profileDir, hostHome string) {
	if hasSentinel(profileDir, config.SentinelIsolatedSkills) {
		return
	}

	if cfg, err := LoadToolbeltConfig(profileDir); err == nil {
		if err := syncDirToolbelt(profileDir, hostHome, "skills", cfg.DisabledSkills); err != nil {
			hostSkills := filepath.Join(hostHome, ".gemini", "config", "skills")
			targetSkills := filepath.Join(profileDir, ".gemini", "config", "skills")
			symlinkIfMissing(hostSkills, targetSkills)
		}
		if err := syncDirToolbelt(profileDir, hostHome, "plugins", cfg.DisabledPlugins); err != nil {
			hostPlugins := filepath.Join(hostHome, ".gemini", "config", "plugins")
			targetPlugins := filepath.Join(profileDir, ".gemini", "config", "plugins")
			symlinkIfMissing(hostPlugins, targetPlugins)
		}
		return
	}

	hostSkills := filepath.Join(hostHome, ".gemini", "config", "skills")
	targetSkills := filepath.Join(profileDir, ".gemini", "config", "skills")
	symlinkIfMissing(hostSkills, targetSkills)

	hostPlugins := filepath.Join(hostHome, ".gemini", "config", "plugins")
	targetPlugins := filepath.Join(profileDir, ".gemini", "config", "plugins")
	symlinkIfMissing(hostPlugins, targetPlugins)
}

// LinkUserConfig symlinks host config.json if not isolated
func LinkUserConfig(profileDir, hostHome string) {
	targetCfg := filepath.Join(profileDir, ".gemini", "config", "config.json")
	hostCfg := filepath.Join(hostHome, ".gemini", "config", "config.json")

	if hasSentinel(profileDir, config.SentinelIsolatedConfig) {
		_, _ = SeedDefaultPermissions(targetCfg)
		return
	}

	_, _ = SeedDefaultPermissions(hostCfg)
	symlinkIfMissing(hostCfg, targetCfg)
}

// LinkGHConfig symlinks host GitHub CLI configuration if not isolated
func LinkGHConfig(profileDir, hostHome string) {
	if hasSentinel(profileDir, config.SentinelIsolatedGH) || hasSentinel(profileDir, config.SentinelIsolatedDotfiles) {
		return
	}

	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		hostGH := filepath.Join(appData, "GitHub CLI")
		targetGH := filepath.Join(profileDir, "AppData", "Roaming", "GitHub CLI")
		symlinkIfMissing(hostGH, targetGH)
	} else {
		hostGH := filepath.Join(hostHome, ".config", "gh")
		targetGH := filepath.Join(profileDir, ".config", "gh")
		symlinkIfMissing(hostGH, targetGH)
	}
}

func hasSentinel(profileDir, sentinel string) bool {
	_, err := os.Stat(filepath.Join(profileDir, sentinel))
	return err == nil
}

func symlinkIfMissing(src, dest string) {
	if _, err := os.Stat(src); err != nil {
		return // Source does not exist on host
	}
	if _, err := os.Lstat(dest); err == nil {
		return // Destination already exists (symlink or file)
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return
	}

	_ = os.Symlink(src, dest)
}

package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ye-dev/multigravity-cli/internal/config"
)

const (
	// ToolbeltConfigRelPath stores per-profile disabled toolbelt item lists.
	ToolbeltConfigRelPath = ".multigravity/toolbelt.json"
	// ManagedMCPMarkerRelPath marks a profile mcp_config.json as generated from host.
	ManagedMCPMarkerRelPath = ".multigravity/.managed_mcp"
	// ToolbeltManagedMarker marks a skills/ or plugins/ dir as managed per-entry symlinks.
	ToolbeltManagedMarker = ".multigravity_managed"
)

// ToolbeltConfig records per-profile disabled MCP servers, skills, and plugins.
type ToolbeltConfig struct {
	DisabledMCP     []string `json:"disabled_mcp,omitempty"`
	DisabledSkills  []string `json:"disabled_skills,omitempty"`
	DisabledPlugins []string `json:"disabled_plugins,omitempty"`
}

func (c *ToolbeltConfig) normalize() {
	c.DisabledMCP = normalizeStringList(c.DisabledMCP)
	c.DisabledSkills = normalizeStringList(c.DisabledSkills)
	c.DisabledPlugins = normalizeStringList(c.DisabledPlugins)
}

func (c *ToolbeltConfig) isEmpty() bool {
	return len(c.DisabledMCP) == 0 && len(c.DisabledSkills) == 0 && len(c.DisabledPlugins) == 0
}

func normalizeStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

func toSet(items []string) map[string]struct{} {
	s := make(map[string]struct{}, len(items))
	for _, item := range items {
		s[item] = struct{}{}
	}
	return s
}

func normalizeToolbeltKind(kind string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "mcp", "mcps", "server", "servers":
		return "mcp", nil
	case "skill", "skills":
		return "skills", nil
	case "plugin", "plugins":
		return "plugins", nil
	default:
		return "", fmt.Errorf("invalid toolbelt kind %q: must be mcp, skills, or plugins", kind)
	}
}

func validateToolbeltItemName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("item name cannot be empty")
	}
	if strings.ContainsAny(trimmed, `/\`) || trimmed == "." || trimmed == ".." || trimmed == ToolbeltManagedMarker {
		return "", fmt.Errorf("invalid item name %q", name)
	}
	return trimmed, nil
}

func toolbeltConfigPath(profileDir string) string {
	return filepath.Join(profileDir, filepath.FromSlash(ToolbeltConfigRelPath))
}

func managedMCPMarkerPath(profileDir string) string {
	return filepath.Join(profileDir, filepath.FromSlash(ManagedMCPMarkerRelPath))
}

func isManagedMCP(profileDir string) bool {
	_, err := os.Stat(managedMCPMarkerPath(profileDir))
	return err == nil
}

func isManagedDir(dir string) bool {
	if isSymlink(dir) || !isDir(dir) {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, ToolbeltManagedMarker))
	return err == nil
}

// LoadToolbeltConfig reads a profile's toolbelt overrides. A missing file returns an empty config.
func LoadToolbeltConfig(profileDir string) (*ToolbeltConfig, error) {
	path := toolbeltConfigPath(profileDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &ToolbeltConfig{}, nil
		}
		return nil, fmt.Errorf("failed to read toolbelt config: %w", err)
	}
	var cfg ToolbeltConfig
	if err := ParseJSONC(raw, &cfg); err != nil {
		if errors.Is(err, ErrEmptyJSON) {
			return &ToolbeltConfig{}, nil
		}
		return nil, fmt.Errorf("failed to parse toolbelt config: %s", SanitizeJSONError(raw, err))
	}
	cfg.normalize()
	return &cfg, nil
}

// SaveToolbeltConfig persists toolbelt overrides. Empty configs remove the file.
func SaveToolbeltConfig(profileDir string, cfg *ToolbeltConfig) error {
	path := toolbeltConfigPath(profileDir)
	if cfg == nil {
		cfg = &ToolbeltConfig{}
	}
	cfg.normalize()
	if cfg.isEmpty() {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove empty toolbelt config: %w", err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("failed to create toolbelt config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal toolbelt config: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data, 0600)
}

func updateStringList(list []string, item string, enabled bool) []string {
	filtered := make([]string, 0, len(list)+1)
	for _, existing := range list {
		if existing != item {
			filtered = append(filtered, existing)
		}
	}
	if !enabled {
		filtered = append(filtered, item)
	}
	return normalizeStringList(filtered)
}

// SetToolbeltItemEnabled enables or disables one MCP server, skill, or plugin
// for the given profile, persists the override, and reconciles profile links.
func SetToolbeltItemEnabled(profileName, kind, itemName string, enabled bool) (*ToolbeltConfig, error) {
	if err := config.ValidateProfileName(profileName); err != nil {
		return nil, err
	}
	normKind, err := normalizeToolbeltKind(kind)
	if err != nil {
		return nil, err
	}
	cleanName, err := validateToolbeltItemName(itemName)
	if err != nil {
		return nil, err
	}
	profileDir := config.GetProfileDir(profileName)
	if _, err := os.Stat(profileDir); os.IsNotExist(err) {
		return nil, fmt.Errorf("profile %q does not exist", profileName)
	}

	cfg, err := LoadToolbeltConfig(profileDir)
	if err != nil {
		return nil, err
	}
	switch normKind {
	case "mcp":
		cfg.DisabledMCP = updateStringList(cfg.DisabledMCP, cleanName, enabled)
	case "skills":
		cfg.DisabledSkills = updateStringList(cfg.DisabledSkills, cleanName, enabled)
	case "plugins":
		cfg.DisabledPlugins = updateStringList(cfg.DisabledPlugins, cleanName, enabled)
	}

	if err := SaveToolbeltConfig(profileDir, cfg); err != nil {
		return nil, err
	}
	hostHome := getHostHome()
	var syncErr error
	switch normKind {
	case "mcp":
		syncErr = syncMCPToolbelt(profileDir, hostHome, cfg.DisabledMCP)
	case "skills":
		syncErr = syncDirToolbelt(profileDir, hostHome, "skills", cfg.DisabledSkills)
	case "plugins":
		syncErr = syncDirToolbelt(profileDir, hostHome, "plugins", cfg.DisabledPlugins)
	}
	if syncErr != nil {
		return cfg, syncErr
	}
	return cfg, nil
}

// SyncProfileToolbelt reconciles a profile's MCP, skills, and plugins links
// with its per-profile disabled lists while honoring .isolated_mcp and .isolated_skills.
func SyncProfileToolbelt(profileDir, hostHome string) error {
	cfg, err := LoadToolbeltConfig(profileDir)
	if err != nil {
		return err
	}
	var errs []error
	if err := syncMCPToolbelt(profileDir, hostHome, cfg.DisabledMCP); err != nil {
		errs = append(errs, err)
	}
	if err := syncDirToolbelt(profileDir, hostHome, "skills", cfg.DisabledSkills); err != nil {
		errs = append(errs, err)
	}
	if err := syncDirToolbelt(profileDir, hostHome, "plugins", cfg.DisabledPlugins); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func syncMCPToolbelt(profileDir, hostHome string, disabled []string) error {
	if hasSentinel(profileDir, config.SentinelIsolatedMCP) {
		return nil
	}

	hostMCP := filepath.Join(hostHome, ".gemini", "config", "mcp_config.json")
	targetMCP := filepath.Join(profileDir, ".gemini", "config", "mcp_config.json")
	marker := managedMCPMarkerPath(profileDir)

	if len(disabled) == 0 {
		if isManagedMCP(profileDir) {
			if !isSymlink(targetMCP) {
				_ = os.Remove(targetMCP)
			}
			_ = os.Remove(marker)
		}
		symlinkIfMissing(hostMCP, targetMCP)
		return nil
	}

	raw, err := os.ReadFile(hostMCP)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read host mcp_config.json: %w", err)
	}

	cleaned := StripJSONC(raw)
	if len(strings.TrimSpace(string(cleaned))) == 0 {
		return nil
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(cleaned, &top); err != nil {
		return fmt.Errorf("host mcp_config.json has %s", SanitizeJSONError(raw, err))
	}
	if top == nil {
		top = map[string]json.RawMessage{}
	}

	servers := map[string]json.RawMessage{}
	if rawServers, ok := top["mcpServers"]; ok {
		if err := json.Unmarshal(rawServers, &servers); err != nil {
			return fmt.Errorf("host mcp_config.json mcpServers has %s", SanitizeJSONError(rawServers, err))
		}
		if servers == nil {
			servers = map[string]json.RawMessage{}
		}
	}

	for _, name := range disabled {
		delete(servers, name)
	}

	serversBytes, err := json.Marshal(servers)
	if err != nil {
		return fmt.Errorf("failed to encode filtered mcpServers: %w", err)
	}
	top["mcpServers"] = serversBytes

	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode filtered mcp_config.json: %w", err)
	}
	out = append(out, '\n')

	if err := os.MkdirAll(filepath.Dir(targetMCP), 0755); err != nil {
		return fmt.Errorf("failed to create profile config dir: %w", err)
	}
	if isSymlink(targetMCP) {
		if err := os.Remove(targetMCP); err != nil {
			return fmt.Errorf("failed to replace mcp_config.json symlink: %w", err)
		}
	}
	if err := writeFileAtomic(targetMCP, out, 0600); err != nil {
		return fmt.Errorf("failed to write filtered mcp_config.json: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		return fmt.Errorf("failed to create toolbelt state dir: %w", err)
	}
	if err := os.WriteFile(marker, []byte("1\n"), 0600); err != nil {
		return fmt.Errorf("failed to write managed mcp marker: %w", err)
	}
	return nil
}

func syncDirToolbelt(profileDir, hostHome, dirName string, disabled []string) error {
	if hasSentinel(profileDir, config.SentinelIsolatedSkills) {
		return nil
	}

	hostDir := filepath.Join(hostHome, ".gemini", "config", dirName)
	targetDir := filepath.Join(profileDir, ".gemini", "config", dirName)

	if len(disabled) == 0 {
		if isManagedDir(targetDir) {
			if err := os.RemoveAll(targetDir); err != nil {
				return fmt.Errorf("failed to remove managed %s dir: %w", dirName, err)
			}
		}
		symlinkIfMissing(hostDir, targetDir)
		return nil
	}

	hostInfo, err := os.Stat(hostDir)
	if err != nil || !hostInfo.IsDir() {
		return nil
	}

	if isSymlink(targetDir) {
		if err := os.Remove(targetDir); err != nil {
			return fmt.Errorf("failed to replace %s symlink: %w", dirName, err)
		}
	}
	if _, err := os.Lstat(targetDir); err == nil && !isManagedDir(targetDir) {
		// Preserve user-owned standalone directory; do not overwrite.
		return fmt.Errorf("profile %s directory is standalone and not managed", dirName)
	}

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("failed to create managed %s dir: %w", dirName, err)
	}
	marker := filepath.Join(targetDir, ToolbeltManagedMarker)
	if err := os.WriteFile(marker, []byte("1\n"), 0600); err != nil {
		return fmt.Errorf("failed to write managed marker in %s: %w", dirName, err)
	}

	disabledSet := toSet(disabled)
	hostEntries, err := os.ReadDir(hostDir)
	if err != nil {
		return fmt.Errorf("failed to read host %s dir: %w", dirName, err)
	}
	wanted := make(map[string]string, len(hostEntries))
	for _, entry := range hostEntries {
		name := entry.Name()
		if name == ToolbeltManagedMarker {
			continue
		}
		if _, isDisabled := disabledSet[name]; isDisabled {
			continue
		}
		wanted[name] = filepath.Join(hostDir, name)
	}

	existingEntries, err := os.ReadDir(targetDir)
	if err != nil {
		return fmt.Errorf("failed to read managed %s dir: %w", dirName, err)
	}
	for _, entry := range existingEntries {
		name := entry.Name()
		if name == ToolbeltManagedMarker {
			continue
		}
		dest := filepath.Join(targetDir, name)
		wantSrc, keep := wanted[name]
		if !keep {
			if isSymlink(dest) {
				_ = os.Remove(dest)
			}
			continue
		}
		if isSymlink(dest) {
			if curTarget, readErr := os.Readlink(dest); readErr == nil && curTarget == wantSrc {
				delete(wanted, name)
				continue
			}
			_ = os.Remove(dest)
		} else {
			// Leave unexpected non-symlink user entries untouched.
			delete(wanted, name)
			continue
		}
	}

	for name, src := range wanted {
		dest := filepath.Join(targetDir, name)
		if err := os.Symlink(src, dest); err != nil {
			return fmt.Errorf("failed to symlink %s entry %q: %w", dirName, name, err)
		}
	}

	return nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mg-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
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
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func copyDirFiltered(src, dest string, disabled []string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("failed to stat source %q: %w", src, err)
	}
	if !srcInfo.IsDir() {
		return fmt.Errorf("source %q is not a directory", src)
	}
	if err := os.MkdirAll(dest, srcInfo.Mode().Perm()); err != nil {
		return fmt.Errorf("failed to create destination %q: %w", dest, err)
	}
	disabledSet := toSet(disabled)
	entries, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("failed to read directory %q: %w", src, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == ToolbeltManagedMarker {
			continue
		}
		if _, skip := disabledSet[name]; skip {
			continue
		}
		srcPath := filepath.Join(src, name)
		destPath := filepath.Join(dest, name)
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("failed to get info for %q: %w", srcPath, err)
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			linkTarget, err := os.Readlink(srcPath)
			if err != nil {
				return fmt.Errorf("failed to readlink %q: %w", srcPath, err)
			}
			_ = os.Remove(destPath)
			if err := os.Symlink(linkTarget, destPath); err != nil {
				return fmt.Errorf("failed to create symlink at %q: %w", destPath, err)
			}
		case info.IsDir():
			if err := CopyDir(srcPath, destPath); err != nil {
				return err
			}
		default:
			if err := CopyFile(srcPath, destPath); err != nil {
				return err
			}
		}
	}
	return nil
}

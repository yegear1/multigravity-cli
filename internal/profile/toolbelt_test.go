package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ye-dev/multigravity-cli/internal/config"
)

func TestStripJSONCAndSanitizeError(t *testing.T) {
	raw := []byte("\xef\xbb\xbf{\n  // line comment\n  \"mcpServers\": {\n    \"a\": {\"url\": \"https://example.com//not-comment\",},\n    /* block\n       comment */\n    \"b\": {\"command\": \"echo\",},\n  },\n}\n")
	var parsed map[string]any
	if err := ParseJSONC(raw, &parsed); err != nil {
		t.Fatalf("ParseJSONC failed on valid JSONC: %v", err)
	}
	servers, ok := parsed["mcpServers"].(map[string]any)
	if !ok || len(servers) != 2 {
		t.Fatalf("expected 2 servers, got %+v", parsed)
	}

	if err := ParseJSONC([]byte("  // only comment\n"), &parsed); err != ErrEmptyJSON {
		t.Fatalf("expected ErrEmptyJSON, got %v", err)
	}

	bad := []byte("{\n  \"token\": \"super-secret-value\"\n  \"broken\": true\n}")
	err := ParseJSONC(bad, &parsed)
	if err == nil {
		t.Fatal("expected syntax error")
	}
	msg := SanitizeJSONError(bad, err)
	if strings.Contains(msg, "super-secret-value") {
		t.Fatalf("SanitizeJSONError leaked secret: %s", msg)
	}
	if !strings.Contains(msg, "line ") {
		t.Fatalf("expected line number in sanitized error, got %s", msg)
	}
}

func TestToolbeltDisableEnableMCP(t *testing.T) {
	_, hostHome := setupTestSharingEnvironment(t)
	hostMCP := filepath.Join(hostHome, ".gemini", "config", "mcp_config.json")
	content := `{
		"mcpServers": {
			"alpha": {"command": "alpha-bin", "env": {"SECRET": "keep-secret"}},
			"beta": {"command": "beta-bin"}
		},
		"customTop": {"flag": true}
	}`
	if err := os.WriteFile(hostMCP, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	name := "tb-mcp"
	if err := CreateProfile(CreateOptions{Name: name}); err != nil {
		t.Fatal(err)
	}
	profDir := config.GetProfileDir(name)
	targetMCP := filepath.Join(profDir, ".gemini", "config", "mcp_config.json")
	if !isSymlink(targetMCP) {
		t.Fatal("expected initial symlink to host mcp_config.json")
	}

	// Disable beta
	if _, err := SetToolbeltItemEnabled(name, "mcp", "beta", false); err != nil {
		t.Fatalf("disable beta failed: %v", err)
	}
	if isSymlink(targetMCP) {
		t.Fatal("expected managed filtered file when beta is disabled")
	}
	data, err := os.ReadFile(targetMCP)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, hasAlpha := servers["alpha"]; !hasAlpha {
		t.Fatalf("expected alpha kept, got %+v", servers)
	}
	if _, hasBeta := servers["beta"]; hasBeta {
		t.Fatalf("expected beta removed, got %+v", servers)
	}
	if !strings.Contains(string(data), "keep-secret") {
		t.Fatalf("expected enabled server env preserved verbatim")
	}
	if _, hasTop := doc["customTop"]; !hasTop {
		t.Fatalf("expected extra top-level key preserved")
	}

	st, err := GetMcpStatus(name)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode != "shared" {
		t.Fatalf("expected shared mode for managed filtered mcp, got %+v", st)
	}

	// Re-enable beta -> restores symlink
	if _, err := SetToolbeltItemEnabled(name, "mcp", "beta", true); err != nil {
		t.Fatalf("enable beta failed: %v", err)
	}
	if !isSymlink(targetMCP) {
		t.Fatal("expected symlink restored when no MCP servers are disabled")
	}
	if isManagedMCP(profDir) {
		t.Fatal("expected managed MCP marker removed")
	}
}

func TestToolbeltDisableEnableSkillsAndPlugins(t *testing.T) {
	_, hostHome := setupTestSharingEnvironment(t)
	hostSkills := filepath.Join(hostHome, ".gemini", "config", "skills")
	if err := os.MkdirAll(filepath.Join(hostSkills, "s1"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hostSkills, "s2"), 0755); err != nil {
		t.Fatal(err)
	}

	name := "tb-skills"
	if err := CreateProfile(CreateOptions{Name: name}); err != nil {
		t.Fatal(err)
	}
	profDir := config.GetProfileDir(name)
	targetSkills := filepath.Join(profDir, ".gemini", "config", "skills")

	if _, err := SetToolbeltItemEnabled(name, "skills", "s2", false); err != nil {
		t.Fatalf("disable s2 failed: %v", err)
	}
	if !isManagedDir(targetSkills) {
		t.Fatal("expected managed skills dir")
	}
	if !isSymlink(filepath.Join(targetSkills, "s1")) {
		t.Fatal("expected s1 symlinked")
	}
	if _, err := os.Lstat(filepath.Join(targetSkills, "s2")); !os.IsNotExist(err) {
		t.Fatal("expected s2 omitted from managed skills dir")
	}

	// Host adds s3 -> re-sync exposes s3 automatically while keeping s2 hidden
	if err := os.MkdirAll(filepath.Join(hostSkills, "s3"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureProfileLayout(profDir); err != nil {
		t.Fatal(err)
	}
	if !isSymlink(filepath.Join(targetSkills, "s3")) {
		t.Fatal("expected new host skill s3 linked after EnsureProfileLayout")
	}
	if _, err := os.Lstat(filepath.Join(targetSkills, "s2")); !os.IsNotExist(err) {
		t.Fatal("expected s2 still hidden")
	}

	// Re-enable s2 -> restores single directory symlink
	if _, err := SetToolbeltItemEnabled(name, "skills", "s2", true); err != nil {
		t.Fatalf("enable s2 failed: %v", err)
	}
	if !isSymlink(targetSkills) {
		t.Fatal("expected skills dir symlink restored")
	}
}

func TestRepeatedIsolateShareBackup(t *testing.T) {
	setupTestSharingEnvironment(t)
	name := "repeat-share"
	if err := CreateProfile(CreateOptions{Name: name}); err != nil {
		t.Fatal(err)
	}
	profDir := config.GetProfileDir(name)
	targetSkills := filepath.Join(profDir, ".gemini", "config", "skills")

	for i := 0; i < 2; i++ {
		if _, err := SkillsIsolate(name); err != nil {
			t.Fatalf("cycle %d isolate failed: %v", i, err)
		}
		if _, err := SkillsShare(name); err != nil {
			t.Fatalf("cycle %d share failed: %v", i, err)
		}
		if !isSymlink(targetSkills) {
			t.Fatalf("cycle %d expected skills to be symlink after share", i)
		}
	}
}

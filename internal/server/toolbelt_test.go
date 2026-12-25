package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ye-dev/multigravity-cli/internal/profile"
)

func TestToolbeltEndpoints(t *testing.T) {
	srv, hostHome := setupTestServer(t)
	t.Setenv("REAL_HOME", hostHome)
	t.Setenv("HOME", hostHome)

	bin := filepath.Join(hostHome, "fake-mcp")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	mcpPath := filepath.Join(hostHome, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(mcpPath), 0755); err != nil {
		t.Fatal(err)
	}
	mcpBody := `{"mcpServers":{"alpha":{"command":"` + bin + `","env":{"SECRET":"do-not-leak"}},"beta":{"command":"` + bin + `"}}}`
	if err := os.WriteFile(mcpPath, []byte(mcpBody), 0644); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(hostHome, ".gemini", "config", "skills", "demo-folder")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: demo-skill\ndescription: Demo\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := profile.CreateProfile(profile.CreateOptions{Name: "tb-api"}); err != nil {
		t.Fatal(err)
	}

	// 1. GET toolbelt
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/profiles/tb-api/toolbelt", nil)
	getRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), "do-not-leak") {
		t.Fatalf("toolbelt endpoint leaked secret: %s", getRec.Body.String())
	}

	// 2. Disable MCP server beta
	postReq := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/tb-api/toolbelt/mcp", strings.NewReader(`{"name":"beta","enabled":false}`))
	postRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("expected 200 disabling mcp, got %d: %s", postRec.Code, postRec.Body.String())
	}
	var env struct {
		Success bool                    `json:"success"`
		Data    ProfileToolbeltResponse `json:"data"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Data.DisabledMCP) != 1 || env.Data.DisabledMCP[0] != "beta" {
		t.Fatalf("expected disabled_mcp=[beta], got %+v", env.Data.DisabledMCP)
	}

	// 3. Disable skill by folder id
	skReq := httptest.NewRequest(http.MethodPut, "/api/profiles/tb-api/toolbelt/skills", strings.NewReader(`{"id":"demo-folder","disabled":true}`))
	skRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(skRec, skReq)
	if skRec.Code != http.StatusOK {
		t.Fatalf("expected 200 disabling skill, got %d: %s", skRec.Code, skRec.Body.String())
	}

	// 4. Isolated MCP returns 409 Conflict
	if _, err := profile.McpIsolate("tb-api"); err != nil {
		t.Fatal(err)
	}
	isoReq := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/tb-api/toolbelt/mcp", strings.NewReader(`{"name":"beta","enabled":true}`))
	isoRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(isoRec, isoReq)
	if isoRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when MCP isolated, got %d: %s", isoRec.Code, isoRec.Body.String())
	}
}

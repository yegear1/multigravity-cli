package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/agent"
	"github.com/ye-dev/multigravity-cli/internal/catalog"
	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/doctor"
	"github.com/ye-dev/multigravity-cli/internal/idelog"
	"github.com/ye-dev/multigravity-cli/internal/profile"
)

// HealthResponse holds the health check status
type HealthResponse struct {
	Status        string `json:"status"`
	Version       string `json:"version"`
	UptimeSeconds int64  `json:"uptime_seconds"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	uptime := int64(time.Since(s.cfg.StartTime).Seconds())
	version := s.cfg.Version
	if version == "" {
		version = "dev"
	}
	s.writeJSON(w, http.StatusOK, HealthResponse{
		Status:        "ok",
		Version:       version,
		UptimeSeconds: uptime,
	})
}

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	rep, err := doctor.Diagnose()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		name = queryString(r, "profile")
	}
	rep, err := catalog.Inspect(name)
	if err != nil {
		if strings.Contains(err.Error(), "does not exist") {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, rep)
}

// ProfileToolbeltResponse combines a profile's sharing modes, per-item disabled
// overrides, and sanitized catalog inventory/health checks.
type ProfileToolbeltResponse struct {
	Profile         string           `json:"profile"`
	MCPMode         string           `json:"mcp_mode"`
	SkillsMode      string           `json:"skills_mode"`
	DisabledMCP     []string         `json:"disabled_mcp"`
	DisabledSkills  []string         `json:"disabled_skills"`
	DisabledPlugins []string         `json:"disabled_plugins"`
	Servers         []catalog.Server `json:"servers"`
	Skills          []catalog.Skill  `json:"skills"`
	Plugins         []catalog.Plugin `json:"plugins"`
	Checks          []catalog.Check  `json:"checks"`
	Errors          int              `json:"errors"`
	Warnings        int              `json:"warnings"`
	Healthy         bool             `json:"healthy"`
}

// SetToolbeltItemRequest defines the JSON payload for toggling one MCP server, skill, or plugin.
type SetToolbeltItemRequest struct {
	Name     string `json:"name,omitempty"`
	ID       string `json:"id,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty"`
	Disabled *bool  `json:"disabled,omitempty"`
	Action   string `json:"action,omitempty"`
}

func buildProfileToolbeltResponse(name string) (*ProfileToolbeltResponse, error) {
	rep, err := catalog.Inspect(name)
	if err != nil {
		return nil, err
	}
	mcpMode := "none"
	skillsMode := "none"
	if len(rep.Profiles) > 0 {
		mcpMode = rep.Profiles[0].MCP
		skillsMode = rep.Profiles[0].Skills
	}
	disabledMCP := []string{}
	disabledSkills := []string{}
	disabledPlugins := []string{}
	if rep.Toolbelt != nil {
		if rep.Toolbelt.DisabledMCP != nil {
			disabledMCP = rep.Toolbelt.DisabledMCP
		}
		if rep.Toolbelt.DisabledSkills != nil {
			disabledSkills = rep.Toolbelt.DisabledSkills
		}
		if rep.Toolbelt.DisabledPlugins != nil {
			disabledPlugins = rep.Toolbelt.DisabledPlugins
		}
	}
	return &ProfileToolbeltResponse{
		Profile:         name,
		MCPMode:         mcpMode,
		SkillsMode:      skillsMode,
		DisabledMCP:     disabledMCP,
		DisabledSkills:  disabledSkills,
		DisabledPlugins: disabledPlugins,
		Servers:         rep.Servers,
		Skills:          rep.Skills,
		Plugins:         rep.Plugins,
		Checks:          rep.Checks,
		Errors:          rep.Errors,
		Warnings:        rep.Warnings,
		Healthy:         rep.Healthy,
	}, nil
}

func (s *Server) handleGetProfileToolbelt(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	resp, err := buildProfileToolbeltResponse(name)
	if err != nil {
		if strings.Contains(err.Error(), "does not exist") {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSetProfileToolbeltItem(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(name) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q does not exist", name))
		return
	}

	req, ok := bindJSON[SetToolbeltItemRequest](s, w, r)
	if !ok {
		return
	}
	itemName := strings.TrimSpace(req.Name)
	if itemName == "" {
		itemName = strings.TrimSpace(req.ID)
	}
	if itemName == "" {
		s.writeError(w, http.StatusBadRequest, "item name (or id) is required")
		return
	}

	var normKind string
	switch kind {
	case "mcp", "mcps", "server", "servers":
		normKind = "mcp"
		if st, err := profile.GetMcpStatus(name); err == nil && st.Mode == "isolated" {
			s.writeError(w, http.StatusConflict, "MCP is isolated for this profile; switch to shared mode to toggle individual servers")
			return
		}
	case "skill", "skills":
		normKind = "skills"
		if st, err := profile.GetSkillsStatus(name); err == nil && st.Mode == "isolated" {
			s.writeError(w, http.StatusConflict, "Skills and plugins are isolated for this profile; switch to shared mode to toggle individual items")
			return
		}
	case "plugin", "plugins":
		normKind = "plugins"
		if st, err := profile.GetSkillsStatus(name); err == nil && st.Mode == "isolated" {
			s.writeError(w, http.StatusConflict, "Skills and plugins are isolated for this profile; switch to shared mode to toggle individual items")
			return
		}
	default:
		s.writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid toolbelt kind %q: must be mcp, skills, or plugins", kind))
		return
	}

	var enabled bool
	switch {
	case req.Enabled != nil:
		enabled = *req.Enabled
	case req.Disabled != nil:
		enabled = !*req.Disabled
	case strings.EqualFold(strings.TrimSpace(req.Action), "enable"):
		enabled = true
	case strings.EqualFold(strings.TrimSpace(req.Action), "disable"):
		enabled = false
	case strings.EqualFold(strings.TrimSpace(req.Action), "toggle"):
		cfg, err := profile.LoadToolbeltConfig(config.GetProfileDir(name))
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var list []string
		switch normKind {
		case "mcp":
			list = cfg.DisabledMCP
		case "skills":
			list = cfg.DisabledSkills
		case "plugins":
			list = cfg.DisabledPlugins
		}
		currentlyDisabled := false
		for _, v := range list {
			if v == itemName {
				currentlyDisabled = true
				break
			}
		}
		enabled = currentlyDisabled
	default:
		s.writeError(w, http.StatusBadRequest, "enabled, disabled, or action (enable|disable|toggle) is required")
		return
	}

	if _, err := profile.SetToolbeltItemEnabled(name, normKind, itemName, enabled); err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "invalid "):
			s.writeError(w, http.StatusBadRequest, msg)
		case strings.Contains(msg, "does not exist"):
			s.writeError(w, http.StatusNotFound, msg)
		default:
			s.writeError(w, http.StatusUnprocessableEntity, msg)
		}
		return
	}

	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "action",
			Data: map[string]any{
				"action":  "toolbelt",
				"profile": name,
				"kind":    normKind,
				"name":    itemName,
				"enabled": enabled,
			},
			Time: time.Now().UTC().Format(time.RFC3339),
		})
	}

	resp, err := buildProfileToolbeltResponse(name)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	profiles, _ := profile.GetProfiles()
	if profiles == nil {
		profiles = []profile.ProfileInfo{}
	}

	sessions := agent.GetDefaultManager().ListSessions(agent.SessionFilter{})
	if sessions == nil {
		sessions = []agent.Session{}
	}

	initData := map[string]any{
		"profiles":  profiles,
		"version":   s.cfg.Version,
		"quota":     s.quotaPoller.Snapshot(),
		"sessions":  sessions,
		"hubs":      s.listHubInstances(),
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}
	initBytes, err := json.Marshal(initData)
	if err == nil {
		fmt.Fprintf(w, "event: init\ndata: %s\n\n", string(initBytes))
		flusher.Flush()
	}

	clientChan := make(chan SSEEvent, 32)
	s.broker.Register(clientChan)
	defer s.broker.Unregister(clientChan)

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-clientChan:
			if !ok {
				return
			}
			payload, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, string(payload))
			flusher.Flush()
		}
	}
}

func (s *Server) handleGetIDELogs(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	tail := queryInt(r, "tail", 100)
	if tail < 0 {
		tail = 100
	}
	follow := queryBool(r, "follow")
	if !follow {
		snap, err := idelog.Read(name, tail)
		if err != nil {
			s.writeIDELogError(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, snap)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		s.writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	ch, err := idelog.Follow(r.Context(), name, tail)
	if err != nil {
		s.writeIDELogError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	for chunk := range ch {
		payload, err := json.Marshal(map[string]string{"chunk": chunk})
		if err != nil {
			return
		}
		fmt.Fprintf(w, "event: log\ndata: %s\n\n", payload)
		flusher.Flush()
	}
}

func (s *Server) writeIDELogError(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "invalid"):
		s.writeError(w, http.StatusBadRequest, msg)
	case strings.Contains(msg, "does not exist"), strings.Contains(msg, "not found"):
		s.writeError(w, http.StatusNotFound, msg)
	default:
		s.writeError(w, http.StatusInternalServerError, msg)
	}
}

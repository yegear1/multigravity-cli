package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/agent"
	"github.com/ye-dev/multigravity-cli/internal/app"
	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/deck"
	"github.com/ye-dev/multigravity-cli/internal/profile"
	"github.com/ye-dev/multigravity-cli/internal/quota"
)

const (
	hubStartupTimeout    = 30 * time.Second
	hubOutputTailMax     = 2048
	hubScanOverlapBytes  = 512
)

var (
	hubURLRegex     = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1):[0-9]+[^\s"'<>]*`)
	ansiEscapeRegex = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	hubTokenRegex   = regexp.MustCompile(`(#t=)[^\s"'<>]+`)
)

type hubOutputTail struct {
	mu  sync.Mutex
	buf []byte
}

func (b *hubOutputTail) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > hubOutputTailMax {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-hubOutputTailMax:]...)
	}
}

func (b *hubOutputTail) String() string {
	b.mu.Lock()
	raw := string(b.buf)
	b.mu.Unlock()
	return sanitizeHubOutput(raw)
}

func sanitizeHubOutput(raw string) string {
	cleaned := ansiEscapeRegex.ReplaceAllString(raw, "")
	cleaned = hubTokenRegex.ReplaceAllString(cleaned, "${1}[REDACTED]")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}
	lines := strings.Split(cleaned, "\n")
	compact := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			compact = append(compact, trimmed)
		}
	}
	joined := strings.Join(compact, " | ")
	if len(joined) > hubOutputTailMax {
		joined = joined[len(joined)-hubOutputTailMax:]
	}
	return joined
}

func extractHubURL(raw string) string {
	cleaned := ansiEscapeRegex.ReplaceAllString(raw, "")
	return hubURLRegex.FindString(cleaned)
}

func extractCompleteHubURL(raw string, atEOF bool) string {
	cleaned := ansiEscapeRegex.ReplaceAllString(raw, "")
	loc := hubURLRegex.FindStringIndex(cleaned)
	if loc == nil {
		return ""
	}
	if !atEOF && loc[1] == len(cleaned) {
		return ""
	}
	return cleaned[loc[0]:loc[1]]
}

func scanHubOutput(r io.Reader, urlCh chan<- string, tail *hubOutputTail) {
	buf := make([]byte, 4096)
	var window string
	found := false

	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if tail != nil {
				tail.Write(chunk)
			}
			if !found {
				window += string(chunk)
			}
		}
		if !found && window != "" {
			if match := extractCompleteHubURL(window, err != nil); match != "" {
				found = true
				select {
				case urlCh <- match:
				default:
				}
				window = ""
			} else if len(window) > hubScanOverlapBytes {
				window = window[len(window)-hubScanOverlapBytes:]
			}
		}
		if err != nil {
			return
		}
	}
}

// HubInstance describes a running agy --hub process and its iframe-safe embed proxy.
type HubInstance struct {
	Profile   string    `json:"profile"`
	URL       string    `json:"url"`
	EmbedURL  string    `json:"embed_url"`
	Port      int       `json:"port"`
	EmbedPort int       `json:"embed_port"`
	PID       int       `json:"pid"`
	Cwd       string    `json:"cwd,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

func (p *hubProcess) toInstance() HubInstance {
	return HubInstance{
		Profile:   p.profile,
		URL:       p.url,
		EmbedURL:  p.embedURL,
		Port:      p.port,
		EmbedPort: p.embedPort,
		PID:       p.pid,
		Cwd:       p.cwd,
		StartedAt: p.startedAt,
	}
}

type hubStartRequest struct {
	Cwd string `json:"cwd,omitempty"`
}

type profileColorRequest struct {
	Color string `json:"color"`
	Clear bool   `json:"clear,omitempty"`
}

// --- Deck endpoints ---

func (s *Server) handleListDecks(w http.ResponseWriter, r *http.Request) {
	decks, err := s.deckStore.List()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if decks == nil {
		decks = []deck.Deck{}
	}
	s.writeJSON(w, http.StatusOK, decks)
}

func (s *Server) handleUpsertDeck(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		s.writeError(w, http.StatusBadRequest, "deck id is required")
		return
	}

	req, ok := bindJSON[deck.Deck](s, w, r)
	if !ok {
		return
	}
	req.ID = id

	saved, err := s.deckStore.Upsert(*req)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "action",
			Data: map[string]any{
				"action":    "deck",
				"type":      "upsert",
				"id":        saved.ID,
				"name":      saved.Name,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		})
	}

	s.writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteDeck(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.deckStore.Delete(id); err != nil {
		if errors.Is(err, deck.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "action",
			Data: map[string]any{
				"action":    "deck",
				"type":      "delete",
				"id":        id,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		})
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"id":      id,
		"deleted": true,
	})
}

// --- Quota refresh, routing & cooldown endpoints ---

func (s *Server) handleQuotaRefresh(w http.ResponseWriter, r *http.Request) {
	snap := s.quotaPoller.ForceRefresh(r.Context())
	if snap.Profiles == nil {
		snap.Profiles = []quota.ProfileQuotaItem{}
	}
	s.writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleRouteCandidates(w http.ResponseWriter, r *http.Request) {
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	rawExclude := strings.TrimSpace(r.URL.Query().Get("exclude"))

	excludeSet := make(map[string]bool)
	firstExclude := ""
	if rawExclude != "" {
		for _, part := range strings.Split(rawExclude, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			if firstExclude == "" {
				firstExclude = p
			}
			excludeSet[p] = true
		}
	}

	candidates := s.quotaPoller.RankFailoverCandidates(firstExclude, model)
	if len(excludeSet) > 1 {
		filtered := make([]quota.FailoverCandidate, 0, len(candidates))
		for _, c := range candidates {
			if !excludeSet[c.Profile] {
				filtered = append(filtered, c)
			}
		}
		candidates = filtered
	}
	if candidates == nil {
		candidates = []quota.FailoverCandidate{}
	}
	s.writeJSON(w, http.StatusOK, candidates)
}

func (s *Server) handleListCooldowns(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	entriesByTarget := make(map[string]quota.CooldownEntry)

	// Read persisted shared cooldown pool file without modifying internal/quota.
	if home := config.GetMultigravityHome(); home != "" {
		poolPath := filepath.Join(home, ".multigravity", "cooldown-pool.json")
		if raw, err := os.ReadFile(poolPath); err == nil && len(raw) > 0 {
			var pool quota.CooldownPool
			if json.Unmarshal(raw, &pool) == nil {
				for target, entry := range pool.Entries {
					if now.Before(entry.Until) {
						if entry.Target == "" {
							entry.Target = target
						}
						entriesByTarget[entry.Target] = entry
					}
				}
			}
		}
	}

	// Merge any active in-memory profile cooldowns visible in the poller snapshot.
	if s.quotaPoller != nil {
		snap := s.quotaPoller.Snapshot()
		for _, item := range snap.Profiles {
			if !item.InCooldown {
				continue
			}
			target := "profile:" + item.Name
			if _, exists := entriesByTarget[target]; exists {
				continue
			}
			until, _ := time.Parse(time.RFC3339, item.CooldownUntil)
			if !until.IsZero() && !now.Before(until) {
				continue
			}
			entriesByTarget[target] = quota.CooldownEntry{
				Target: target,
				Until:  until,
				Reason: item.CooldownReason,
			}
		}
	}

	list := make([]quota.CooldownEntry, 0, len(entriesByTarget))
	for _, e := range entriesByTarget {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Target < list[j].Target
	})
	s.writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleClearCooldowns(w http.ResponseWriter, r *http.Request) {
	quota.ResetSharedCooldowns()

	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "action",
			Data: map[string]any{
				"action":    "cooldowns",
				"type":      "clear",
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		})
	}
	if s.quotaPoller != nil {
		baseCtx := s.ctx
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		go s.quotaPoller.ForceRefresh(baseCtx)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"cleared": true,
	})
}

// --- Profile color & hub endpoints ---

func (s *Server) handleProfileColor(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(name) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q does not exist", name))
		return
	}

	req, ok := bindJSON[profileColorRequest](s, w, r)
	if !ok {
		return
	}
	if !req.Clear && strings.TrimSpace(req.Color) == "" {
		s.writeError(w, http.StatusBadRequest, "color is required (or pass clear=true)")
		return
	}

	if err := profile.ApplyProfileColor(name, req.Color, req.Clear); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "action",
			Data: map[string]any{
				"action":    "color",
				"profile":   name,
				"color":     req.Color,
				"clear":     req.Clear,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		})
		s.broker.CheckProfilesChange()
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"profile": name,
		"color":   req.Color,
		"clear":   req.Clear,
	})
}

func stripCSPFrameAncestors(csp string) string {
	parts := strings.Split(csp, ";")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if lower == "frame-ancestors" || strings.HasPrefix(lower, "frame-ancestors ") || strings.HasPrefix(lower, "frame-ancestors\t") {
			continue
		}
		kept = append(kept, trimmed)
	}
	return strings.Join(kept, "; ")
}

func setEnvVar(env []string, key, value string) []string {
	entry := key + "=" + value
	for i, kv := range env {
		if eq := strings.IndexByte(kv, '='); eq > 0 && strings.EqualFold(kv[:eq], key) {
			env[i] = entry
			return env
		}
	}
	return append(env, entry)
}

func startHubEmbedProxy(targetPort int, rawHubURL string) (int, string, *http.Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, "", nil, fmt.Errorf("failed to bind hub embed proxy listener: %w", err)
	}
	embedPort := ln.Addr().(*net.TCPAddr).Port

	targetURL, err := url.Parse("http://127.0.0.1:" + strconv.Itoa(targetPort))
	if err != nil {
		_ = ln.Close()
		return 0, "", nil, fmt.Errorf("failed to parse hub target URL: %w", err)
	}

	localhostAddr := fmt.Sprintf("localhost:%d", targetPort)
	localhostOrigin := "http://" + localhostAddr

	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.Director = nil
	proxy.FlushInterval = -1
	proxy.Rewrite = func(pr *httputil.ProxyRequest) {
		pr.SetURL(targetURL)
		pr.Out.URL.Scheme = "http"
		pr.Out.URL.Host = targetURL.Host
		pr.Out.Host = localhostAddr
		if pr.In.Header.Get("Origin") != "" {
			pr.Out.Header.Set("Origin", localhostOrigin)
		}
		if ref := pr.In.Header.Get("Referer"); ref != "" {
			if refURL, parseErr := url.Parse(ref); parseErr == nil {
				refURL.Scheme = "http"
				refURL.Host = localhostAddr
				pr.Out.Header.Set("Referer", refURL.String())
			} else {
				pr.Out.Header.Set("Referer", localhostOrigin+"/")
			}
		}
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Del("X-Frame-Options")
		resp.Header.Del("Cross-Origin-Opener-Policy")
		if cspValues := resp.Header.Values("Content-Security-Policy"); len(cspValues) > 0 {
			resp.Header.Del("Content-Security-Policy")
			for _, v := range cspValues {
				if cleaned := stripCSPFrameAncestors(v); cleaned != "" {
					resp.Header.Add("Content-Security-Policy", cleaned)
				}
			}
		}
		return nil
	}

	fragmentPart := ""
	if idx := strings.IndexByte(rawHubURL, '#'); idx >= 0 {
		fragmentPart = rawHubURL[idx:]
	}
	embedURL := fmt.Sprintf("http://127.0.0.1:%d/%s", embedPort, fragmentPart)

	srv := &http.Server{
		Handler:           proxy,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	return embedPort, embedURL, srv, nil
}

func shutdownHubServer(srv *http.Server) {
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
}

func (s *Server) listHubInstances() []HubInstance {
	s.hubMu.Lock()
	list := make([]HubInstance, 0, len(s.hubs))
	for name, p := range s.hubs {
		if p == nil {
			delete(s.hubs, name)
			continue
		}
		if p.done != nil {
			select {
			case <-p.done:
				delete(s.hubs, name)
				continue
			default:
			}
		}
		list = append(list, p.toInstance())
	}
	s.hubMu.Unlock()

	sort.Slice(list, func(i, j int) bool {
		return list[i].Profile < list[j].Profile
	})
	return list
}

func (s *Server) broadcastHubs() {
	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "hubs",
			Data:  s.listHubInstances(),
		})
	}
}

func (s *Server) handleListHubs(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.listHubInstances())
}

func (s *Server) handleProfileHub(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(name) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q does not exist", name))
		return
	}

	req, ok := bindOptionalJSON[hubStartRequest](s, w, r)
	if !ok {
		return
	}
	cmdDir := ""
	if trimmedCwd := strings.TrimSpace(req.Cwd); trimmedCwd != "" {
		if info, err := os.Stat(trimmedCwd); err == nil && info.IsDir() {
			cmdDir = trimmedCwd
		}
	}

	// Reuse existing running hub process for this profile when alive.
	s.hubMu.Lock()
	if existing, ok := s.hubs[name]; ok && existing != nil {
		select {
		case <-existing.done:
			delete(s.hubs, name)
		default:
			inst := existing.toInstance()
			s.hubMu.Unlock()
			s.writeJSON(w, http.StatusOK, inst)
			return
		}
	}
	s.hubMu.Unlock()

	agyPath, err := app.FindAgy()
	if err != nil || agyPath == "" {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to locate agy binary: %v", err))
		return
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to allocate free hub port: %v", err))
		return
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	env, err := agent.BuildAgentEnv(agent.CreateSessionOptions{
		Profile:   name,
		Command:   agyPath,
		DaemonURL: "http://" + s.Addr(),
		APIToken:  s.cfg.AuthToken,
	})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to build isolated hub env: %v", err))
		return
	}
	env = setEnvVar(env, "BROWSER", "true")
	env = setEnvVar(env, "NO_COLOR", "1")

	pr, pw := io.Pipe()
	cmd := exec.Command(agyPath, "--hub", "--hub-port", strconv.Itoa(port))
	if cmdDir != "" {
		cmd.Dir = cmdDir
	}
	cmd.Env = env
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to start agy hub: %v", err))
		return
	}

	done := make(chan struct{})
	readDone := make(chan struct{})
	urlCh := make(chan string, 1)
	outputTail := &hubOutputTail{}

	go func() {
		defer close(readDone)
		scanHubOutput(pr, urlCh, outputTail)
	}()

	go func() {
		_ = cmd.Wait()
		_ = pw.Close()
		_ = pr.Close()
		close(done)

		var embedSrvToStop *http.Server
		removed := false
		s.hubMu.Lock()
		if cur, ok := s.hubs[name]; ok && cur.cmd == cmd {
			embedSrvToStop = cur.embedSrv
			delete(s.hubs, name)
			removed = true
		}
		s.hubMu.Unlock()

		shutdownHubServer(embedSrvToStop)
		if removed {
			s.broadcastHubs()
		}
	}()

	var hubURL string
	timer := time.NewTimer(hubStartupTimeout)
	defer timer.Stop()

	select {
	case hubURL = <-urlCh:
	case <-done:
		select {
		case <-readDone:
		case <-time.After(200 * time.Millisecond):
		}
		msg := "agy hub exited before publishing local URL"
		if detail := outputTail.String(); detail != "" {
			msg = fmt.Sprintf("%s (output: %s)", msg, detail)
		}
		s.writeError(w, http.StatusInternalServerError, msg)
		return
	case <-timer.C:
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		msg := "timed out waiting for agy hub local URL"
		if detail := outputTail.String(); detail != "" {
			msg = fmt.Sprintf("%s (output: %s)", msg, detail)
		}
		s.writeError(w, http.StatusGatewayTimeout, msg)
		return
	case <-r.Context().Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		s.writeError(w, http.StatusRequestTimeout, "request cancelled while starting agy hub")
		return
	}

	embedPort, embedURL, embedSrv, err := startHubEmbedProxy(port, hubURL)
	if err != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to start hub embed proxy: %v", err))
		return
	}

	proc := &hubProcess{
		profile:   name,
		url:       hubURL,
		embedURL:  embedURL,
		port:      port,
		embedPort: embedPort,
		pid:       cmd.Process.Pid,
		cwd:       cmdDir,
		startedAt: time.Now().UTC(),
		cmd:       cmd,
		embedSrv:  embedSrv,
		done:      done,
	}
	var inst HubInstance
	s.hubMu.Lock()
	select {
	case <-done:
		s.hubMu.Unlock()
		shutdownHubServer(embedSrv)
		s.writeError(w, http.StatusInternalServerError, "agy hub exited before registering")
		return
	default:
		s.hubs[name] = proc
		inst = proc.toInstance()
		s.hubMu.Unlock()
	}

	s.broadcastHubs()
	s.writeJSON(w, http.StatusOK, inst)
}

func (s *Server) handleStopProfileHub(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.hubMu.Lock()
	proc := s.hubs[name]
	delete(s.hubs, name)
	s.hubMu.Unlock()

	if proc != nil {
		if proc.cmd != nil && proc.cmd.Process != nil {
			_ = proc.cmd.Process.Kill()
		}
		shutdownHubServer(proc.embedSrv)
	}

	s.broadcastHubs()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"profile": name,
		"stopped": true,
	})
}

func (s *Server) stopAllHubs() {
	s.hubMu.Lock()
	procs := make([]*hubProcess, 0, len(s.hubs))
	for k, p := range s.hubs {
		procs = append(procs, p)
		delete(s.hubs, k)
	}
	s.hubMu.Unlock()

	for _, p := range procs {
		if p == nil {
			continue
		}
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		shutdownHubServer(p.embedSrv)
	}
}

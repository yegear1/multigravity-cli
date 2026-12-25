package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/ye-dev/multigravity-cli/internal/agent"
	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/deck"
	"github.com/ye-dev/multigravity-cli/internal/profile"
	"github.com/ye-dev/multigravity-cli/internal/quota"
)

func setupDeckTestServer(t *testing.T, authToken string) (*Server, string) {
	t.Helper()
	tempHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tempHome)
	t.Setenv("MULTIGRAVITY_TEST_SHORTCUTS_DIR", filepath.Join(tempHome, "shortcuts"))

	cdCleanup := quota.SetTestCooldownPoolPath(filepath.Join(tempHome, ".multigravity", "cooldown-pool.json"))
	t.Cleanup(func() {
		quota.ResetSharedCooldowns()
		cdCleanup()
	})

	srv := NewServer(Config{
		Host:               "127.0.0.1",
		Port:               0,
		AllowEphemeralPort: true,
		AuthToken:          authToken,
		Version:            "2.2.0-deck-test",
		StartTime:          time.Now().Add(-5 * time.Second),
		QuotaPollInterval:  30 * time.Second,
		DeckStorePath:      filepath.Join(tempHome, ".multigravity", "decks.json"),
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	return srv, tempHome
}

func TestEphemeralPortListenAndServe(t *testing.T) {
	srv, _ := setupDeckTestServer(t, "")
	if err := srv.Listen(); err != nil {
		t.Fatalf("Listen() failed: %v", err)
	}
	addr := srv.Addr()
	if strings.HasSuffix(addr, ":0") || addr == "" {
		t.Fatalf("expected non-zero bound ephemeral port, got %q", addr)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve()
	}()

	resp, err := http.Get("http://" + addr + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Serve returned unexpected error: %v", err)
	}
}

func TestAuthAndOriginMiddleware(t *testing.T) {
	const token = "deck-secret-token-123"
	srv, _ := setupDeckTestServer(t, token)

	// 1. /health, /api/health, and /api/v1/health stay open without token on GET
	var req *http.Request
	var rec *httptest.ResponseRecorder
	for _, healthPath := range []string{"/health", "/api/health", "/api/v1/health"} {
		req = httptest.NewRequest(http.MethodGet, healthPath, nil)
		rec = httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected %s 200 without token, got %d", healthPath, rec.Code)
		}
	}

	// Non-GET health request without token stays rejected
	req = httptest.NewRequest(http.MethodPost, "/api/v1/health", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected POST /api/v1/health 401 without token, got %d", rec.Code)
	}

	// 2. OPTIONS preflight stays open without token and reflects allowed local origin
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/decks", nil)
	req.Header.Set("Origin", "tauri://localhost")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected OPTIONS 204, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "tauri://localhost" {
		t.Fatalf("expected reflected origin tauri://localhost, got %q", got)
	}

	// 3. Protected route without token -> 401
	req = httptest.NewRequest(http.MethodGet, "/api/v1/decks", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 4. Protected route with wrong token -> 401
	req = httptest.NewRequest(http.MethodGet, "/api/v1/decks", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", rec.Code)
	}

	// 5. Protected route with Bearer header -> 200
	req = httptest.NewRequest(http.MethodGet, "/api/v1/decks", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with Bearer token, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Protected route with ?token= query param -> 200
	req = httptest.NewRequest(http.MethodGet, "/api/v1/decks?token="+token, nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with query token, got %d", rec.Code)
	}

	// 7. Allowed local origins
	for _, origin := range []string{
		"tauri://localhost",
		"http://tauri.localhost",
		"https://tauri.localhost",
		"http://localhost:5173",
		"http://127.0.0.1:1420",
	} {
		req = httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("Origin", origin)
		rec = httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("origin %q rejected with %d", origin, rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("origin %q not reflected, got %q", origin, got)
		}
	}

	// 8. Non-local browser origins rejected with 403
	for _, origin := range []string{
		"https://evil.example.com",
		"http://localhost.evil.com",
		"http://127.0.0.1.evil.com",
		"https://localhost:5173",
	} {
		req = httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("Origin", origin)
		rec = httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("origin %q expected 403, got %d", origin, rec.Code)
		}
	}

	// 9. Backward compatibility: no auth token configured allows wildcard CORS and open access
	openSrv, _ := setupDeckTestServer(t, "")
	req = httptest.NewRequest(http.MethodGet, "/api/v1/decks", nil)
	req.Header.Set("Origin", "https://any.example.com")
	rec = httptest.NewRecorder()
	openSrv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 in no-token mode, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected wildcard CORS in no-token mode, got %q", got)
	}
}

func TestDecksCRUD(t *testing.T) {
	srv, _ := setupDeckTestServer(t, "")

	// GET seeds default deck
	req := httptest.NewRequest(http.MethodGet, "/api/v1/decks", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /decks expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Success bool        `json:"success"`
		Data    []deck.Deck `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode decks failed: %v", err)
	}
	if !listResp.Success || len(listResp.Data) != 1 || listResp.Data[0].ID != "default" {
		t.Fatalf("expected seeded default deck, got %+v", listResp)
	}

	// PUT forces deck ID from path
	body := `{"id":"wrong-id","name":"Focus Deck","layout":"grid","groups":[{"id":"g1","name":"Core","path":"/tmp/core","worktree_ids":["wt1"],"collapsed":false}]}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/decks/focus-1", strings.NewReader(body))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /decks/focus-1 expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var upsertResp struct {
		Success bool      `json:"success"`
		Data    deck.Deck `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &upsertResp); err != nil {
		t.Fatalf("decode upsert failed: %v", err)
	}
	if upsertResp.Data.ID != "focus-1" || upsertResp.Data.Name != "Focus Deck" {
		t.Fatalf("unexpected upserted deck: %+v", upsertResp.Data)
	}

	// DELETE existing deck
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/decks/focus-1", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /decks/focus-1 expected 200, got %d", rec.Code)
	}

	// DELETE missing deck -> 404
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/decks/nonexistent", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing deck expected 404, got %d", rec.Code)
	}
}

func TestAuthEndpoints_NoTokenLeak(t *testing.T) {
	srv, _ := setupDeckTestServer(t, "")
	if err := profile.CreateProfile(profile.CreateOptions{Name: "auth-prof"}); err != nil {
		t.Fatalf("create profile failed: %v", err)
	}

	pDir := config.GetProfileDir("auth-prof")
	vaultPath := filepath.Join(pDir, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(vaultPath), 0o700); err != nil {
		t.Fatal(err)
	}
	secretPayload := `{"token":{"access_token":"ya29.SUPER_SECRET_ACCESS","refresh_token":"1//SUPER_SECRET_REFRESH","token_type":"Bearer","expiry":"2099-01-01T00:00:00Z"},"auth_method":"consumer"}`
	if err := os.WriteFile(vaultPath, []byte(secretPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	accountPath := filepath.Join(pDir, ".gemini", "antigravity-cli", "account.json")
	if err := os.WriteFile(accountPath, []byte(`{"email":"dev@example.com","name":"Dev User"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// GET /api/v1/auth/status
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/status expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	if strings.Contains(raw, "SUPER_SECRET_ACCESS") || strings.Contains(raw, "SUPER_SECRET_REFRESH") {
		t.Fatalf("auth status leaked secret tokens: %s", raw)
	}

	var allResp struct {
		Data map[string]AuthStatusDTO `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &allResp); err != nil {
		t.Fatalf("decode auth status failed: %v", err)
	}
	dto, ok := allResp.Data["auth-prof"]
	if !ok || !dto.Authenticated || dto.Email != "dev@example.com" || dto.Expired {
		t.Fatalf("unexpected AuthStatusDTO: %+v (ok=%v)", dto, ok)
	}

	// GET /api/v1/auth/{profile}/status
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/auth-prof/status", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/auth-prof/status expected 200, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "SUPER_SECRET") {
		t.Fatalf("single auth status leaked secret tokens")
	}

	// POST /api/v1/auth/{profile}/login returns auth_url immediately
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/auth-prof/login", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /auth/auth-prof/login expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("decode login resp failed: %v", err)
	}
	if loginResp.Data["status"] != "pending" || !strings.HasPrefix(fmt.Sprint(loginResp.Data["auth_url"]), "https://") {
		t.Fatalf("unexpected login response: %+v", loginResp.Data)
	}

	// POST /api/v1/auth/{profile}/logout removes vault and cancels pending login
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/auth-prof/logout", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /auth/auth-prof/logout expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(vaultPath); !os.IsNotExist(err) {
		t.Fatalf("expected vault file removed after logout")
	}
}

func TestQuotaRefreshRouteCandidatesAndCooldowns(t *testing.T) {
	srv, _ := setupDeckTestServer(t, "")

	srv.QuotaPoller().SetProbeFunc(func(ctx context.Context) quota.FleetQuotaSnapshot {
		return quota.FleetQuotaSnapshot{
			Profiles: []quota.ProfileQuotaItem{
				{
					Name:             "acct-low",
					Authenticated:    true,
					QuotaKnown:       true,
					FiveHourFraction: 0.15,
					WeeklyFraction:   0.30,
					RoutingFraction:  0.15,
					Status:           quota.StatusWarning,
				},
				{
					Name:             "acct-high",
					Authenticated:    true,
					QuotaKnown:       true,
					FiveHourFraction: 0.90,
					WeeklyFraction:   0.85,
					RoutingFraction:  0.85,
					Status:           quota.StatusHealthy,
				},
				{
					Name:             "acct-cool",
					Authenticated:    true,
					QuotaKnown:       true,
					FiveHourFraction: 0.95,
					WeeklyFraction:   0.95,
					RoutingFraction:  0.95,
					InCooldown:       true,
					CooldownUntil:    time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
					CooldownReason:   "429",
					Status:           quota.StatusCooldown,
				},
			},
			UpdatedAt:       time.Now().UTC(),
			AverageFraction: 0.65,
			HealthyCount:    1,
			ExhaustedCount:  1,
		}
	})

	// POST /api/v1/quota/refresh
	req := httptest.NewRequest(http.MethodPost, "/api/v1/quota/refresh", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /quota/refresh expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var snapResp struct {
		Data quota.FleetQuotaSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapResp); err != nil {
		t.Fatalf("decode refresh resp failed: %v", err)
	}
	if len(snapResp.Data.Profiles) != 3 || snapResp.Data.HealthyCount != 1 {
		t.Fatalf("unexpected snapshot: %+v", snapResp.Data)
	}

	// GET /api/v1/quota uses cached snapshot with FleetQuotaSnapshot fields
	req = httptest.NewRequest(http.MethodGet, "/api/v1/quota", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /quota expected 200, got %d", rec.Code)
	}
	var fleetResp struct {
		Data QuotaFleetResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fleetResp); err != nil {
		t.Fatalf("decode /quota resp failed: %v", err)
	}
	if len(fleetResp.Data.Profiles) != 3 || fleetResp.Data.HealthyCount != 1 || fleetResp.Data.ExhaustedCount != 1 {
		t.Fatalf("unexpected /quota response: %+v", fleetResp.Data)
	}

	// GET /api/v1/route/candidates excludes specified profile and ranks healthy first
	req = httptest.NewRequest(http.MethodGet, "/api/v1/route/candidates?exclude=acct-low&model=gemini-2.5-pro", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /route/candidates expected 200, got %d", rec.Code)
	}
	var candResp struct {
		Data []quota.FailoverCandidate `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &candResp); err != nil {
		t.Fatalf("decode candidates failed: %v", err)
	}
	if len(candResp.Data) != 2 || candResp.Data[0].Profile != "acct-high" {
		t.Fatalf("expected acct-high ranked first without acct-low, got %+v", candResp.Data)
	}

	// Cooldowns list and clear
	if err := quota.RecordCooldown("profile:acct-cool", 5*time.Minute, "rate limit", "gateway"); err != nil {
		t.Fatalf("record cooldown failed: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/cooldowns", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /cooldowns expected 200, got %d", rec.Code)
	}
	var cdResp struct {
		Data []quota.CooldownEntry `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cdResp); err != nil {
		t.Fatalf("decode cooldowns failed: %v", err)
	}
	if len(cdResp.Data) != 1 || cdResp.Data[0].Target != "profile:acct-cool" {
		t.Fatalf("expected acct-cool cooldown, got %+v", cdResp.Data)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/cooldowns", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /cooldowns expected 200, got %d", rec.Code)
	}
}

func TestProfileColorEndpoint(t *testing.T) {
	srv, _ := setupDeckTestServer(t, "")
	if err := profile.CreateProfile(profile.CreateOptions{Name: "color-prof"}); err != nil {
		t.Fatalf("create profile failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/color-prof/color", strings.NewReader(`{"color":"emerald"}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /color expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAgentSessionWSSeenReportAndHandoff(t *testing.T) {
	const token = "ws-test-token"
	srv, _ := setupDeckTestServer(t, token)

	if err := profile.CreateProfile(profile.CreateOptions{Name: "src-acct"}); err != nil {
		t.Fatal(err)
	}
	if err := profile.CreateProfile(profile.CreateOptions{Name: "dst-acct"}); err != nil {
		t.Fatal(err)
	}

	var capturedOpts []agent.CreateSessionOptions
	restore := agent.SetTestHooks(func(opts agent.CreateSessionOptions) *exec.Cmd {
		capturedOpts = append(capturedOpts, opts)
		if runtime.GOOS == "windows" {
			return exec.Command("powershell", "-NoLogo", "-NoProfile", "-Command", "[Console]::Write('ready> '); while ($null -ne ($line = [Console]::ReadLine())) { [Console]::WriteLine($line) }")
		}
		return exec.Command("sh", "-c", "trap 'exit 0' INT TERM; printf 'ready> '; cat")
	})
	defer restore()

	if err := srv.Listen(); err != nil {
		t.Fatalf("Listen failed: %v", err)
	}
	go func() { _ = srv.Serve() }()
	baseURL := "http://" + srv.Addr()
	wsBase := "ws://" + srv.Addr()

	// 1. Create session with default command ("agy") and metadata forwarding
	createBody := `{"profile":"src-acct","label":"Main Task","deck_id":"deck-1","group_id":"grp-1"}`
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/agent/sessions", strings.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create session failed: %v", err)
	}
	var createResp struct {
		Data agent.Session `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&createResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 create session, got %d", resp.StatusCode)
	}
	sessID := createResp.Data.ID
	defer func() { _ = agent.GetDefaultManager().KillSession(sessID) }()

	if len(capturedOpts) == 0 {
		t.Fatal("expected test hook to be called")
	}
	if capturedOpts[0].Label != "Main Task" || capturedOpts[0].DeckID != "deck-1" || capturedOpts[0].GroupID != "grp-1" {
		t.Fatalf("session metadata not forwarded: %+v", capturedOpts[0])
	}
	if capturedOpts[0].DaemonURL != baseURL || capturedOpts[0].APIToken != token || !capturedOpts[0].InstallHook {
		t.Fatalf("expected daemon url/token/install_hook forwarded, got %+v", capturedOpts[0])
	}

	// Wait briefly for initial scrollback
	time.Sleep(150 * time.Millisecond)

	// 2. Connect real WebSocket client using ?token= query param
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel()
	conn, _, err := websocket.Dial(wsCtx, fmt.Sprintf("%s/api/v1/agent/sessions/%s/ws?token=%s", wsBase, sessID, token), nil)
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	defer conn.CloseNow()

	// Expect initial scrollback (binary) and state (text)
	var sawState, sawScrollback bool
	for i := 0; i < 4 && (!sawState || !sawScrollback); i++ {
		mt, data, err := conn.Read(wsCtx)
		if err != nil {
			t.Fatalf("ws initial read %d failed: %v", i, err)
		}
		if mt == websocket.MessageBinary && bytes.Contains(data, []byte("ready>")) {
			sawScrollback = true
		} else if mt == websocket.MessageText && strings.Contains(string(data), `"type":"state"`) {
			sawState = true
		}
	}
	if !sawState || !sawScrollback {
		t.Fatalf("expected initial state (%v) and scrollback (%v)", sawState, sawScrollback)
	}

	// Send binary input and expect echoed output
	if err := conn.Write(wsCtx, websocket.MessageBinary, []byte("hello-bin\n")); err != nil {
		t.Fatalf("ws binary write failed: %v", err)
	}
	var binEcho bytes.Buffer
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !bytes.Contains(binEcho.Bytes(), []byte("hello-bin")) {
		mt, data, err := conn.Read(wsCtx)
		if err != nil {
			t.Fatalf("ws echo read failed: %v", err)
		}
		if mt == websocket.MessageBinary {
			binEcho.Write(data)
		}
	}
	if !bytes.Contains(binEcho.Bytes(), []byte("hello-bin")) {
		t.Fatalf("did not receive binary echo, got %q", binEcho.String())
	}

	// Send JSON resize, seen, and input control frames
	_ = conn.Write(wsCtx, websocket.MessageText, []byte(`{"type":"resize","rows":40,"cols":120}`))
	_ = conn.Write(wsCtx, websocket.MessageText, []byte(`{"type":"seen"}`))
	_ = conn.Write(wsCtx, websocket.MessageText, []byte(`{"type":"input","data":"hello-json\n"}`))
	time.Sleep(150 * time.Millisecond)
	_ = conn.Close(websocket.StatusNormalClosure, "done")

	inst, err := agent.GetDefaultManager().GetSession(sessID)
	if err != nil {
		t.Fatal(err)
	}
	if info := inst.GetInfo(); info.Rows != 40 || info.Cols != 120 {
		t.Fatalf("expected resized 40x120, got %dx%d", info.Rows, info.Cols)
	}

	// 3. POST /seen and POST /report-session
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/agent/sessions/"+sessID+"/seen", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /seen failed: err=%v status=%v", err, resp)
	}
	resp.Body.Close()

	convID := "11111111-2222-3333-4444-555555555555"
	reportBody := fmt.Sprintf(`{"conversation_id":%q,"transcript_path":"/tmp/t.jsonl"}`, convID)
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/agent/sessions/"+sessID+"/report-session", strings.NewReader(reportBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /report-session failed: err=%v", err)
	}
	resp.Body.Close()

	if info := inst.GetInfo(); info.ConversationID != convID {
		t.Fatalf("expected conversation_id %q, got %q", convID, info.ConversationID)
	}

	// 4. Context handoff
	ctxHandoffBody := `{"target_profile":"dst-acct","mode":"context","stop_source":false,"extra_note":"continue tests"}`
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/agent/sessions/"+sessID+"/handoff", strings.NewReader(ctxHandoffBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("context handoff request failed: %v", err)
	}
	var ctxHandoffResp struct {
		Data struct {
			SourceSessionID string        `json:"source_session_id"`
			NewSession      agent.Session `json:"new_session"`
			Mode            string        `json:"mode"`
			HandoffPrompt   string        `json:"handoff_prompt"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&ctxHandoffResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("context handoff expected 201, got %d", resp.StatusCode)
	}
	defer func() { _ = agent.GetDefaultManager().KillSession(ctxHandoffResp.Data.NewSession.ID) }()
	if ctxHandoffResp.Data.Mode != "context" || ctxHandoffResp.Data.NewSession.Profile != "dst-acct" || !strings.Contains(ctxHandoffResp.Data.HandoffPrompt, "continue tests") {
		t.Fatalf("unexpected context handoff response: %+v", ctxHandoffResp.Data)
	}

	// 5. Trajectory handoff: seed a fake conversation DB in src-acct and hand off
	convFile := filepath.Join(config.GetProfileDir("src-acct"), ".gemini", "antigravity-cli", "conversations", convID+".db")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("sqlite-fake-trajectory"), 0o600); err != nil {
		t.Fatal(err)
	}

	trajBody := `{"target_profile":"dst-acct","mode":"trajectory"}`
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/agent/sessions/"+sessID+"/handoff", strings.NewReader(trajBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("trajectory handoff request failed: %v", err)
	}
	var trajResp struct {
		Data struct {
			NewSession     agent.Session `json:"new_session"`
			Mode           string        `json:"mode"`
			ConversationID string        `json:"conversation_id"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&trajResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("trajectory handoff expected 201, got %d", resp.StatusCode)
	}
	defer func() { _ = agent.GetDefaultManager().KillSession(trajResp.Data.NewSession.ID) }()
	if trajResp.Data.Mode != "trajectory" || trajResp.Data.ConversationID != convID || trajResp.Data.NewSession.Profile != "dst-acct" {
		t.Fatalf("unexpected trajectory handoff response: %+v", trajResp.Data)
	}
	if last := capturedOpts[len(capturedOpts)-1]; len(last.Args) != 2 || last.Args[0] != "--conversation" || last.Args[1] != convID {
		t.Fatalf("expected --conversation %s args, got %+v", convID, last.Args)
	}
	dstConv := filepath.Join(config.GetProfileDir("dst-acct"), ".gemini", "antigravity-cli", "conversations", convID+".db")
	if _, err := os.Stat(dstConv); err != nil {
		t.Fatalf("expected copied trajectory db at %s: %v", dstConv, err)
	}
}

func TestHubEmbedProxy(t *testing.T) {
	var (
		gotHost    string
		gotOrigin  string
		gotReferer string
		gotPath    string
		gotQuery   string
		targetPort int
	)

	mockHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		gotOrigin = r.Header.Get("Origin")
		gotReferer = r.Header.Get("Referer")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery

		expectedHost := fmt.Sprintf("localhost:%d", targetPort)
		expectedOrigin := "http://" + expectedHost
		if r.Host != expectedHost {
			http.Error(w, "bad host: "+r.Host, http.StatusForbidden)
			return
		}
		if r.Header.Get("Origin") != "" && r.Header.Get("Origin") != expectedOrigin {
			http.Error(w, "bad origin: "+r.Header.Get("Origin"), http.StatusForbidden)
			return
		}

		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self' http://localhost:*; default-src 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hub-ok"))
	}))
	defer mockHub.Close()

	u, err := url.Parse(mockHub.URL)
	if err != nil {
		t.Fatalf("parse mock hub URL: %v", err)
	}
	targetPort, err = strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse mock hub port: %v", err)
	}

	rawHubURL := fmt.Sprintf("http://127.0.0.1:%d/#t=secret-token-xyz", targetPort)
	embedPort, embedURL, embedSrv, err := startHubEmbedProxy(targetPort, rawHubURL)
	if err != nil {
		t.Fatalf("startHubEmbedProxy failed: %v", err)
	}
	defer shutdownHubServer(embedSrv)

	wantEmbedURL := fmt.Sprintf("http://127.0.0.1:%d/#t=secret-token-xyz", embedPort)
	if embedPort <= 0 || embedURL != wantEmbedURL {
		t.Fatalf("got embedPort=%d embedURL=%q, want port>0 and %q", embedPort, embedURL, wantEmbedURL)
	}

	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/rpc/status?foo=bar", embedPort), nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Origin", "tauri://localhost")
	req.Header.Set("Referer", "tauri://localhost/deck/pane-1")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("proxy request failed: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "hub-ok" {
		t.Fatalf("unexpected proxy response: status=%d body=%q", resp.StatusCode, string(body))
	}

	wantHost := fmt.Sprintf("localhost:%d", targetPort)
	wantOrigin := "http://" + wantHost
	wantReferer := wantOrigin + "/deck/pane-1"
	if gotHost != wantHost {
		t.Errorf("upstream Host = %q, want %q", gotHost, wantHost)
	}
	if gotOrigin != wantOrigin {
		t.Errorf("upstream Origin = %q, want %q", gotOrigin, wantOrigin)
	}
	if gotReferer != wantReferer {
		t.Errorf("upstream Referer = %q, want %q", gotReferer, wantReferer)
	}
	if gotPath != "/rpc/status" || gotQuery != "foo=bar" {
		t.Errorf("upstream path/query = %s?%s, want /rpc/status?foo=bar", gotPath, gotQuery)
	}

	if xfo := resp.Header.Get("X-Frame-Options"); xfo != "" {
		t.Errorf("expected X-Frame-Options stripped, got %q", xfo)
	}
	if coop := resp.Header.Get("Cross-Origin-Opener-Policy"); coop != "" {
		t.Errorf("expected Cross-Origin-Opener-Policy stripped, got %q", coop)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if strings.Contains(strings.ToLower(csp), "frame-ancestors") {
		t.Errorf("expected frame-ancestors stripped from CSP, got %q", csp)
	}
	if csp != "default-src 'self'" {
		t.Errorf("expected CSP %q, got %q", "default-src 'self'", csp)
	}
}

func TestHubCSPAndEnvHelpers(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"frame-ancestors 'self' http://localhost:*; default-src 'self'", "default-src 'self'"},
		{"default-src 'self'; Frame-Ancestors 'none'; script-src 'self'", "default-src 'self'; script-src 'self'"},
		{"frame-ancestors 'none'", ""},
		{"default-src 'self'", "default-src 'self'"},
	}
	for _, tc := range cases {
		if got := stripCSPFrameAncestors(tc.in); got != tc.want {
			t.Errorf("stripCSPFrameAncestors(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	env := setEnvVar([]string{"PATH=/usr/bin", "browser=open"}, "BROWSER", "true")
	if len(env) != 2 || env[1] != "BROWSER=true" {
		t.Errorf("expected BROWSER override without duplicate, got %v", env)
	}
	env = setEnvVar([]string{"PATH=/usr/bin"}, "BROWSER", "true")
	if len(env) != 2 || env[1] != "BROWSER=true" {
		t.Errorf("expected BROWSER appended, got %v", env)
	}
}

func TestHubListDeleteAndSSEInit(t *testing.T) {
	srv, _ := setupDeckTestServer(t, "")

	// Empty list returns [] (not null)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hubs", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/hubs expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Success bool          `json:"success"`
		Data    []HubInstance `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode empty hubs failed: %v", err)
	}
	if !listResp.Success || listResp.Data == nil || len(listResp.Data) != 0 {
		t.Fatalf("expected empty non-nil hubs slice, got %+v (raw=%s)", listResp, rec.Body.String())
	}

	// Register a mock hub process backed by a real embed proxy and short-lived child process
	mockHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer mockHub.Close()
	parsed, _ := url.Parse(mockHub.URL)
	targetPort, _ := strconv.Atoi(parsed.Port())
	rawURL := fmt.Sprintf("http://127.0.0.1:%d/#t=live-tok", targetPort)
	embedPort, embedURL, embedSrv, err := startHubEmbedProxy(targetPort, rawURL)
	if err != nil {
		t.Fatalf("startHubEmbedProxy failed: %v", err)
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "ping -n 30 127.0.0.1 >nul")
	} else {
		cmd = exec.Command("sh", "-c", "sleep 30")
	}
	if err := cmd.Start(); err != nil {
		shutdownHubServer(embedSrv)
		t.Fatalf("start mock hub process: %v", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	startedAt := time.Now().UTC().Truncate(time.Second)
	srv.hubMu.Lock()
	srv.hubs["hub-prof"] = &hubProcess{
		profile:   "hub-prof",
		url:       rawURL,
		embedURL:  embedURL,
		port:      targetPort,
		embedPort: embedPort,
		pid:       cmd.Process.Pid,
		cwd:       "/tmp/work",
		startedAt: startedAt,
		cmd:       cmd,
		embedSrv:  embedSrv,
		done:      done,
	}
	srv.hubMu.Unlock()

	// GET /api/v1/hubs returns the active hub instance
	req = httptest.NewRequest(http.MethodGet, "/api/v1/hubs", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/hubs expected 200, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode hubs failed: %v", err)
	}
	if len(listResp.Data) != 1 {
		t.Fatalf("expected 1 hub instance, got %+v", listResp.Data)
	}
	got := listResp.Data[0]
	if got.Profile != "hub-prof" || got.URL != rawURL || got.EmbedURL != embedURL ||
		got.Port != targetPort || got.EmbedPort != embedPort || got.PID != cmd.Process.Pid ||
		got.Cwd != "/tmp/work" || !got.StartedAt.Equal(startedAt) {
		t.Fatalf("unexpected HubInstance: %+v", got)
	}

	// Subscribe to SSE broker to verify DELETE broadcasts "hubs" event
	sseCh := make(chan SSEEvent, 8)
	srv.Broker().Register(sseCh)
	defer srv.Broker().Unregister(sseCh)

	// Also verify SSE init event includes "hubs"
	sseCtx, sseCancel := context.WithCancel(context.Background())
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil).WithContext(sseCtx)
	sseRec := httptest.NewRecorder()
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		srv.Handler().ServeHTTP(sseRec, sseReq)
	}()
	time.Sleep(50 * time.Millisecond)
	sseCancel()
	<-sseDone
	initBody := sseRec.Body.String()
	if !strings.Contains(initBody, "event: init") || !strings.Contains(initBody, `"hubs":[`) || !strings.Contains(initBody, `"hub-prof"`) {
		t.Fatalf("expected SSE init event to include hubs array with hub-prof, got %q", initBody)
	}

	// DELETE /api/v1/profiles/hub-prof/hub stops process, closes embed proxy, removes entry, broadcasts event
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/profiles/hub-prof/hub", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/v1/profiles/hub-prof/hub expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var delResp struct {
		Success bool `json:"success"`
		Data    struct {
			Profile string `json:"profile"`
			Stopped bool   `json:"stopped"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &delResp); err != nil {
		t.Fatalf("decode delete resp failed: %v", err)
	}
	if !delResp.Success || delResp.Data.Profile != "hub-prof" || !delResp.Data.Stopped {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}

	// Verify child process exited
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("expected hub process to be killed on DELETE")
	}

	// Verify embed proxy is shut down
	client := &http.Client{Timeout: 500 * time.Millisecond}
	if resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", embedPort)); err == nil {
		resp.Body.Close()
		t.Fatal("expected embed proxy listener to be closed after DELETE")
	}

	// Verify hubs SSE broadcast arrived with empty list
	var sawHubsEvent bool
	deadline := time.After(2 * time.Second)
	for !sawHubsEvent {
		select {
		case ev := <-sseCh:
			if ev.Event == "hubs" {
				hubs, ok := ev.Data.([]HubInstance)
				if !ok || len(hubs) != 0 {
					t.Fatalf("expected empty []HubInstance in hubs SSE event, got %#v", ev.Data)
				}
				sawHubsEvent = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for hubs SSE broadcast after DELETE")
		}
	}

	// Verify GET /api/v1/hubs is now empty
	req = httptest.NewRequest(http.MethodGet, "/api/v1/hubs", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode hubs after delete failed: %v", err)
	}
	if len(listResp.Data) != 0 {
		t.Fatalf("expected 0 hubs after delete, got %+v", listResp.Data)
	}

	// Invalid profile name on DELETE returns 400
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/profiles/invalid..name/hub", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid profile name on DELETE, got %d", rec.Code)
	}
}

func TestScanHubOutputAndSanitize(t *testing.T) {
	// ANSI-wrapped URL
	ansiLine := "  \x1b[32m➜\x1b[0m  Open in your browser:  \x1b[36mhttp://localhost:45990/#t=secret123\x1b[0m\n"
	if got := extractHubURL(ansiLine); got != "http://localhost:45990/#t=secret123" {
		t.Fatalf("extractHubURL with ANSI = %q, want clean URL", got)
	}

	// Chunk-split URL including token across Read boundary
	pr, pw := io.Pipe()
	urlCh := make(chan string, 1)
	tail := &hubOutputTail{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		scanHubOutput(pr, urlCh, tail)
	}()

	_, _ = pw.Write([]byte("Starting...\n  Open: http://localhost:45991/#t=part1"))
	time.Sleep(15 * time.Millisecond)
	select {
	case got := <-urlCh:
		t.Fatalf("should not emit incomplete URL before delimiter/EOF, got %q", got)
	default:
	}
	_, _ = pw.Write([]byte("part2\n"))
	_ = pw.Close()

	select {
	case got := <-urlCh:
		if got != "http://localhost:45991/#t=part1part2" {
			t.Fatalf("scanHubOutput split URL = %q, want full URL", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for split hub URL")
	}
	<-done

	// Tail redacts token and strips ANSI codes
	if got := tail.String(); strings.Contains(got, "part1part2") || !strings.Contains(got, "#t=[REDACTED]") {
		t.Fatalf("expected redacted token in tail, got %q", got)
	}

	// Tail without trailing newline still resolves on EOF
	urlChEOF := make(chan string, 1)
	scanHubOutput(strings.NewReader("http://127.0.0.1:41234/#t=eof-tok"), urlChEOF, nil)
	select {
	case got := <-urlChEOF:
		if got != "http://127.0.0.1:41234/#t=eof-tok" {
			t.Fatalf("EOF URL = %q, want full URL", got)
		}
	default:
		t.Fatal("expected URL to be emitted on EOF without trailing newline")
	}

	// Long output without URL preserves bounded sanitized tail
	longTail := &hubOutputTail{}
	longReader := strings.NewReader(strings.Repeat("x", hubOutputTailMax+200) + "\nauth required")
	urlChNone := make(chan string, 1)
	scanHubOutput(longReader, urlChNone, longTail)
	if len(longTail.String()) > hubOutputTailMax {
		t.Fatalf("expected tail <= %d bytes, got %d", hubOutputTailMax, len(longTail.String()))
	}
	if !strings.HasSuffix(longTail.String(), "auth required") {
		t.Fatalf("expected tail to keep final diagnostic line, got %q", longTail.String())
	}
}

func TestWaitForHubURLFallbackAndPriority(t *testing.T) {
	// 1. Silent stdout on Windows: HTTP probe detects live hub after grace period.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<!doctype html><title>Antigravity</title>"))
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server url: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse test server port: %v", err)
	}

	got, err := waitForHubURL(
		context.Background(),
		port,
		make(chan string),
		make(chan struct{}),
		2*time.Second,
		20*time.Millisecond,
		60*time.Millisecond,
		probeHubHTTP,
	)
	if err != nil {
		t.Fatalf("expected fallback HTTP probe to succeed, got err=%v", err)
	}
	want := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if got != want {
		t.Fatalf("fallback URL = %q, want %q", got, want)
	}

	// 2. Printed URL (with #t= token) wins over fallback probe during grace window.
	urlCh := make(chan string, 1)
	go func() {
		time.Sleep(35 * time.Millisecond)
		urlCh <- fmt.Sprintf("http://127.0.0.1:%d/#t=secret-token", port)
	}()
	gotPrinted, err := waitForHubURL(
		context.Background(),
		port,
		urlCh,
		make(chan struct{}),
		2*time.Second,
		15*time.Millisecond,
		150*time.Millisecond,
		probeHubHTTP,
	)
	if err != nil {
		t.Fatalf("expected printed URL to win, got err=%v", err)
	}
	if !strings.HasSuffix(gotPrinted, "/#t=secret-token") {
		t.Fatalf("expected printed URL with token fragment, got %q", gotPrinted)
	}

	// 3. Early exit still returns errHubExited.
	done := make(chan struct{})
	close(done)
	if _, err := waitForHubURL(
		context.Background(),
		port,
		make(chan string),
		done,
		2*time.Second,
		20*time.Millisecond,
		50*time.Millisecond,
		func(context.Context, int) bool { return false },
	); err != errHubExited {
		t.Fatalf("expected errHubExited, got %v", err)
	}
}

func TestHubEmbedProxyRewritesLocationAndCookies(t *testing.T) {
	gotLoc := rewriteHubLocationHeader("http://localhost:4100/auth/callback?code=1#ok", 4100, 5200)
	wantLoc := "http://127.0.0.1:5200/auth/callback?code=1#ok"
	if gotLoc != wantLoc {
		t.Fatalf("rewriteHubLocationHeader = %q, want %q", gotLoc, wantLoc)
	}

	gotExt := rewriteHubLocationHeader("https://example.com/login", 4100, 5200)
	if gotExt != "https://example.com/login" {
		t.Fatalf("external Location should be untouched, got %q", gotExt)
	}

	gotCookie := relaxCookieForCrossSiteIframe("session=abc; Path=/; Domain=localhost; HttpOnly; SameSite=Lax")
	for _, want := range []string{"session=abc", "Path=/", "HttpOnly", "SameSite=None", "Secure"} {
		if !strings.Contains(gotCookie, want) {
			t.Fatalf("expected cookie %q to contain %q", gotCookie, want)
		}
	}
	if strings.Contains(strings.ToLower(gotCookie), "domain=") {
		t.Fatalf("expected Domain= stripped from cookie, got %q", gotCookie)
	}

	// Trailing URL without newline should still flush via idle timer.
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	urlCh := make(chan string, 1)
	go scanHubOutput(pr, urlCh, &hubOutputTail{})
	_, _ = io.WriteString(pw, "http://127.0.0.1:4321/#t=no-newline-token")
	select {
	case gotURL := <-urlCh:
		if gotURL != "http://127.0.0.1:4321/#t=no-newline-token" {
			t.Fatalf("flushed URL = %q, want trailing token URL", gotURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for idle-flushed hub URL without newline")
	}
}

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/logbuf"
)

var daemonProxyHTTPClient = &http.Client{
	Timeout: 3 * time.Second,
}

type daemonDevLogsEnvelope struct {
	Success bool                 `json:"success"`
	Data    logbuf.QueryResponse `json:"data"`
	Error   string               `json:"error"`
}

func (s *Server) resolveDaemonProxyTarget(explicitURL string) (string, string) {
	baseURL := strings.TrimRight(strings.TrimSpace(explicitURL), "/")
	cfgURL, cfgToken := s.DaemonClient()
	if baseURL == "" {
		baseURL = cfgURL
	}
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("MULTIGRAVITY_API_URL")), "/")
	}
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8989"
	}
	token := cfgToken
	if token == "" {
		token = strings.TrimSpace(os.Getenv("MULTIGRAVITY_API_TOKEN"))
	}
	return baseURL, token
}

func fetchDaemonDevLogs(ctx context.Context, baseURL, token string, q logbuf.Query) (logbuf.QueryResponse, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + "/api/v1/dev/logs")
	if err != nil {
		return logbuf.QueryResponse{}, fmt.Errorf("invalid daemon url %q: %w", baseURL, err)
	}
	qs := u.Query()
	if v := strings.TrimSpace(q.Level); v != "" {
		qs.Set("level", v)
	}
	if v := strings.TrimSpace(q.Source); v != "" {
		qs.Set("source", v)
	}
	if v := strings.TrimSpace(q.TraceID); v != "" {
		qs.Set("trace_id", v)
	}
	if q.SinceID > 0 {
		qs.Set("since_id", strconv.FormatUint(q.SinceID, 10))
	}
	if q.Limit > 0 {
		qs.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.IncludeCrash {
		qs.Set("include_crash", "1")
	}
	u.RawQuery = qs.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return logbuf.QueryResponse{}, err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := daemonProxyHTTPClient.Do(req)
	if err != nil {
		return logbuf.QueryResponse{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return logbuf.QueryResponse{}, err
	}

	var env daemonDevLogsEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return logbuf.QueryResponse{}, fmt.Errorf("decode daemon dev_logs response (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || !env.Success {
		msg := env.Error
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return logbuf.QueryResponse{}, fmt.Errorf("daemon dev_logs error: %s", msg)
	}
	return env.Data, nil
}

package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ye-dev/multigravity-cli/internal/logbuf"
)

func TestDevLogsCommandJSONAndFilters(t *testing.T) {
	var gotAuth string
	var gotQuery string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/api/v1/dev/logs" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": logbuf.QueryResponse{
				Entries: []logbuf.Entry{
					{
						ID:      7,
						TSMS:    1735060000000,
						Level:   "error",
						Source:  "server",
						Target:  "http",
						Message: "boom",
						Fields:  map[string]string{"status": "500"},
					},
				},
				LatestID: 7,
				Buffered: 1,
				Capacity: 500,
				Totals:   logbuf.Counts{Error: 1},
			},
		})
	}))
	defer ts.Close()

	out, err := executeCommand(rootCmd, "dev-logs",
		"--url", ts.URL,
		"--token", "tok-abc",
		"--level", "warn",
		"--source", "server",
		"--since-id", "3",
		"--limit", "25",
		"--json",
	)
	if err != nil {
		t.Fatalf("dev-logs --json failed: %v", err)
	}
	if gotAuth != "Bearer tok-abc" {
		t.Fatalf("Authorization = %q, want Bearer tok-abc", gotAuth)
	}
	for _, want := range []string{"level=warn", "source=server", "since_id=3", "limit=25"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("query %q missing %q", gotQuery, want)
		}
	}

	var parsed logbuf.QueryResponse
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("decode JSON output: %v (raw=%q)", err, out)
	}
	if len(parsed.Entries) != 1 || parsed.Entries[0].ID != 7 || parsed.Entries[0].Message != "boom" {
		t.Fatalf("unexpected entries: %+v", parsed.Entries)
	}

	// Human-readable output
	textOut, err := executeCommand(rootCmd, "dev-logs", "--url", ts.URL, "--token", "tok-abc")
	if err != nil {
		t.Fatalf("dev-logs text failed: %v", err)
	}
	if !strings.Contains(textOut, "[#7]") || !strings.Contains(textOut, "ERROR server/http: boom {status=500}") || !strings.Contains(textOut, "buffered=1/500") {
		t.Fatalf("unexpected text output: %q", textOut)
	}
}

func TestDevLogsCommandErrorEnvelope(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"error":   "unauthorized",
		})
	}))
	defer ts.Close()

	_, err := executeCommand(rootCmd, "dev-logs", "--url", ts.URL)
	if err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized error, got %v", err)
	}
}

func TestDevLogsCommandMarkdownAndTraceID(t *testing.T) {
	var gotQuery, gotAccept string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		gotAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte("# Dev Logs (`latest_id=9`)\n- `[#9]` **ERROR** `server/http` `trace=req-9`: boom\n"))
	}))
	defer ts.Close()

	out, err := executeCommand(rootCmd, "dev-logs",
		"--url", ts.URL,
		"--trace-id", "req-9",
		"--include-crash",
		"--format", "markdown",
	)
	if err != nil {
		t.Fatalf("dev-logs --format markdown failed: %v", err)
	}
	if gotAccept != "text/markdown" {
		t.Fatalf("Accept = %q, want text/markdown", gotAccept)
	}
	for _, want := range []string{"trace_id=req-9", "include_crash=1", "format=markdown"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("query %q missing %q", gotQuery, want)
		}
	}
	if !strings.Contains(out, "trace=req-9") {
		t.Fatalf("unexpected markdown output: %q", out)
	}
}

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ye-dev/multigravity-cli/internal/logbuf"
)

func TestDevLogsPostAndGet(t *testing.T) {
	srv := NewServer(Config{})
	defer srv.Shutdown(t.Context())
	h := srv.Handler()

	// Single item payload with unknown level (defaults to error) and secret to redact.
	single := `{"target":"window:error","message":"boom Bearer secret123","fields":{"api_key":"topsecret","view":"deck"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dev/logs", strings.NewReader(single))
	req.RemoteAddr = "127.0.0.1:40001"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("single POST status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Batch payload via /api alias twin, with blank message skipped.
	batch := `{"entries":[
		{"level":"warn","source":"desktop","target":"sse","message":"reconnecting"},
		{"level":"info","target":"ui","message":"   "},
		{"level":"debug","target":"ui","message":"mounted"}
	]}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/dev/logs", strings.NewReader(batch))
	req2.RemoteAddr = "127.0.0.1:40001"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("batch POST status = %d, body = %s", rec2.Code, rec2.Body.String())
	}

	var ingestEnv struct {
		Success bool                 `json:"success"`
		Data    devLogIngestResponse `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &ingestEnv); err != nil {
		t.Fatalf("decode ingest response: %v", err)
	}
	if !ingestEnv.Success || ingestEnv.Data.Accepted != 2 || ingestEnv.Data.LatestID != 3 {
		t.Fatalf("unexpected ingest response: %+v", ingestEnv)
	}

	// Query filtered to warn+
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/dev/logs?level=warn&since_id=0", nil)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if cc := getRec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}

	var queryEnv struct {
		Success bool                 `json:"success"`
		Data    logbuf.QueryResponse `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &queryEnv); err != nil {
		t.Fatalf("decode query response: %v", err)
	}
	if len(queryEnv.Data.Entries) != 2 {
		t.Fatalf("expected 2 entries (error + warn), got %d: %+v", len(queryEnv.Data.Entries), queryEnv.Data.Entries)
	}
	first := queryEnv.Data.Entries[0]
	if first.Level != "error" || first.Source != "web" {
		t.Fatalf("unexpected first entry: %+v", first)
	}
	if strings.Contains(first.Message, "secret123") || first.Fields["api_key"] != "[redacted]" {
		t.Fatalf("secret leaked in entry: %+v", first)
	}
}

func TestDevLogsCapturesHTTPErrorsAndPanics(t *testing.T) {
	srv := NewServer(Config{AuthToken: "valid-token"})
	defer srv.Shutdown(t.Context())
	srv.register("GET", "/api/v1/test/boom", func(w http.ResponseWriter, r *http.Request) {
		panic("kaboom token=abc999")
	})
	srv.register("GET", "/api/v1/test/fail", func(w http.ResponseWriter, r *http.Request) {
		srv.writeError(w, http.StatusBadRequest, "bad input field")
	})
	h := srv.Handler()

	// Unauthorized request should be recorded once as warn.
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/v1/dev/logs", nil)
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthRec.Code)
	}

	// Handler writeError 400 should capture the exact message once.
	failReq := httptest.NewRequest(http.MethodGet, "/api/v1/test/fail", nil)
	failReq.Header.Set("Authorization", "Bearer valid-token")
	failRec := httptest.NewRecorder()
	h.ServeHTTP(failRec, failReq)
	if failRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", failRec.Code)
	}

	// Panic should recover with 500 JSON and log http:panic with redaction.
	panicReq := httptest.NewRequest(http.MethodGet, "/api/v1/test/boom", nil)
	panicReq.Header.Set("Authorization", "Bearer valid-token")
	panicRec := httptest.NewRecorder()
	h.ServeHTTP(panicRec, panicReq)
	if panicRec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 after panic, got %d", panicRec.Code)
	}

	snap := srv.LogBuffer().Query(logbuf.Query{})
	if snap.Buffered != 3 {
		t.Fatalf("expected 3 auto-captured entries (401, 400, panic), got %d: %+v", snap.Buffered, snap.Entries)
	}
	if snap.Entries[1].Message != "bad input field" || snap.Entries[1].Level != "warn" {
		t.Fatalf("unexpected 400 entry: %+v", snap.Entries[1])
	}
	if snap.Entries[2].Target != "http:panic" || snap.Entries[2].Level != "error" || strings.Contains(snap.Entries[2].Message, "abc999") {
		t.Fatalf("unexpected panic entry: %+v", snap.Entries[2])
	}
}

func TestDevLogsRateLimitDoesNotFloodBuffer(t *testing.T) {
	srv := NewServer(Config{})
	defer srv.Shutdown(t.Context())
	srv.logLimiter = newIPRateLimiter(2, logRateLimitWin)
	h := srv.Handler()

	for i := 0; i < 4; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/dev/logs", bytes.NewBufferString(fmt.Sprintf(`{"message":"hi-%d"}`, i)))
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		want := http.StatusOK
		if i >= 2 {
			want = http.StatusTooManyRequests
		}
		if rec.Code != want {
			t.Fatalf("iter %d: status = %d, want %d", i, rec.Code, want)
		}
	}

	snap := srv.LogBuffer().Query(logbuf.Query{})
	if snap.Buffered != 2 {
		t.Fatalf("expected only 2 buffered entries (no 429 flood), got %d: %+v", snap.Buffered, snap.Entries)
	}
}

func TestDevLogsPanicStackTraceTraceIDMarkdownAndCrash(t *testing.T) {
	logDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(logDir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "logs", "servidor-anterior.log"), []byte("fatal: boom Bearer secret777\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(Config{LogDir: logDir})
	defer srv.Shutdown(t.Context())
	srv.register("GET", "/api/v1/test/panic", func(w http.ResponseWriter, r *http.Request) {
		panic("nil deref")
	})
	h := srv.Handler()

	panicReq := httptest.NewRequest(http.MethodGet, "/api/v1/test/panic", nil)
	panicReq.Header.Set("X-Request-ID", "trace-panic-1")
	panicRec := httptest.NewRecorder()
	h.ServeHTTP(panicRec, panicReq)
	if panicRec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", panicRec.Code)
	}
	if got := panicRec.Header().Get("X-Request-ID"); got != "trace-panic-1" {
		t.Fatalf("X-Request-ID = %q, want trace-panic-1", got)
	}

	snap := srv.LogBuffer().Query(logbuf.Query{TraceID: "trace-panic-1"})
	if len(snap.Entries) != 1 || snap.Entries[0].Fields["stack"] == "" {
		t.Fatalf("expected panic entry with trace_id and stack, got %+v", snap.Entries)
	}

	// Markdown format + include_crash
	mdReq := httptest.NewRequest(http.MethodGet, "/api/v1/dev/logs?trace_id=trace-panic-1&include_crash=1&format=markdown", nil)
	mdRec := httptest.NewRecorder()
	h.ServeHTTP(mdRec, mdReq)
	if mdRec.Code != http.StatusOK {
		t.Fatalf("markdown status = %d, body = %s", mdRec.Code, mdRec.Body.String())
	}
	if ct := mdRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Fatalf("Content-Type = %q, want text/markdown", ct)
	}
	body := mdRec.Body.String()
	if !strings.Contains(body, "trace=trace-panic-1") || !strings.Contains(body, "Previous Crash Log") || strings.Contains(body, "secret777") {
		t.Fatalf("unexpected markdown body:\n%s", body)
	}
}

func TestErrorCaptureWriterPreservesFlusher(t *testing.T) {
	rec := httptest.NewRecorder()
	cw := &errorCaptureWriter{ResponseWriter: rec, status: http.StatusOK}
	var w http.ResponseWriter = cw
	f, ok := w.(http.Flusher)
	if !ok {
		t.Fatal("errorCaptureWriter must implement http.Flusher")
	}
	f.Flush()
	if !rec.Flushed {
		t.Fatal("Flush did not delegate to underlying ResponseWriter")
	}
	if cw.Unwrap() != rec {
		t.Fatal("Unwrap did not return underlying ResponseWriter")
	}
}

package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/logbuf"
)

const (
	maxClientLogBatch = 20
	maxClientLogBody  = 64 * 1024
	logRateLimitMax   = 60
	logRateLimitWin   = 60 * time.Second
)

var requestIDCounter atomic.Uint64

type clientLogItem struct {
	Level   string            `json:"level"`
	Source  string            `json:"source"`
	Target  string            `json:"target"`
	TraceID string            `json:"trace_id"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields"`
}

type clientLogBatchPayload struct {
	Entries []clientLogItem `json:"entries"`
}

type devLogIngestResponse struct {
	OK       bool   `json:"ok"`
	Accepted int    `json:"accepted"`
	LatestID uint64 `json:"latest_id"`
}

type ipRateLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	buckets map[string][]time.Time
}

func newIPRateLimiter(max int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		max:     max,
		window:  window,
		buckets: make(map[string][]time.Time),
	}
}

func (l *ipRateLimiter) allow(key string) bool {
	if l == nil {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	hits := l.buckets[key]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.max {
		l.buckets[key] = kept
		return false
	}
	l.buckets[key] = append(kept, now)

	// Occasional cleanup so long-lived servers do not retain stale keys.
	if len(l.buckets) > 256 {
		for k, v := range l.buckets {
			if len(v) == 0 || !v[len(v)-1].After(cutoff) {
				delete(l.buckets, k)
			}
		}
	}
	return true
}

func (s *Server) resolvedLogDir() string {
	if strings.TrimSpace(s.cfg.LogDir) != "" {
		return s.cfg.LogDir
	}
	return filepath.Join(config.GetMultigravityHome(), ".multigravity")
}

func wantsMarkdown(r *http.Request) bool {
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "markdown" || format == "md" {
		return true
	}
	if format == "json" {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/markdown")
}

func (s *Server) handleGetDevLogs(w http.ResponseWriter, r *http.Request) {
	sinceID := uint64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("since_id")); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
			sinceID = parsed
		}
	}
	limit := queryInt(r, "limit", logbuf.DefaultQueryLimit)
	includeCrash := queryBool(r, "include_crash", "include_previous_crash")
	q := logbuf.Query{
		Level:        queryString(r, "level"),
		Source:       queryString(r, "source"),
		TraceID:      queryString(r, "trace_id", "request_id"),
		SinceID:      sinceID,
		Limit:        limit,
		IncludeCrash: includeCrash,
	}
	res := s.logBuffer.Query(q)
	if includeCrash {
		res.PreviousCrash = logbuf.ReadPreviousCrash(s.resolvedLogDir(), 80, 16*1024)
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept")
	if wantsMarkdown(r) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, logbuf.FormatMarkdown(res))
		return
	}
	s.writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePostDevLogs(w http.ResponseWriter, r *http.Request) {
	ipKey := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
		ipKey = host
	}
	if !s.logLimiter.allow(ipKey) {
		s.writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	if r.Body == nil || r.Body == http.NoBody {
		s.writeError(w, http.StatusBadRequest, "request body is required")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxClientLogBody))
	if err != nil {
		s.writeError(w, http.StatusRequestEntityTooLarge, "log payload too large")
		return
	}

	items, ok := decodeClientLogPayload(body)
	if !ok {
		s.writeError(w, http.StatusBadRequest, "invalid log payload")
		return
	}

	if len(items) > maxClientLogBatch {
		items = items[:maxClientLogBatch]
	}

	headerTrace := strings.TrimSpace(r.Header.Get("X-Trace-ID"))
	accepted := 0
	var latestID uint64
	for _, item := range items {
		if strings.TrimSpace(item.Message) == "" {
			continue
		}
		target := strings.TrimSpace(item.Target)
		if target == "" {
			target = "web"
		}
		source := strings.TrimSpace(item.Source)
		if source == "" {
			source = "web"
		}
		traceID := strings.TrimSpace(item.TraceID)
		if traceID == "" {
			traceID = headerTrace
		}
		level := logbuf.NormalizeClientLevel(item.Level)
		latestID = s.logBuffer.PushWithTrace(source, level, target, traceID, item.Message, item.Fields)
		accepted++
	}

	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, devLogIngestResponse{
		OK:       true,
		Accepted: accepted,
		LatestID: latestID,
	})
}

func decodeClientLogPayload(body []byte) ([]clientLogItem, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil || raw == nil {
		return nil, false
	}
	if _, isBatch := raw["entries"]; isBatch {
		var batch clientLogBatchPayload
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, false
		}
		return batch.Entries, true
	}
	var single clientLogItem
	if err := json.Unmarshal(body, &single); err != nil {
		return nil, false
	}
	return []clientLogItem{single}, true
}

type errorCaptureWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	apiError    string
}

func (w *errorCaptureWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *errorCaptureWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(p)
}

func (w *errorCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *errorCaptureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijack not supported")
	}
	return h.Hijack()
}

func (w *errorCaptureWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func recordAPIErrorMessage(w http.ResponseWriter, msg string) {
	for cur := w; cur != nil; {
		if cw, ok := cur.(*errorCaptureWriter); ok {
			cw.apiError = msg
			return
		}
		u, ok := cur.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return
		}
		cur = u.Unwrap()
	}
}

func isDevLogsPath(path string) bool {
	return path == "/api/v1/dev/logs" || path == "/api/dev/logs"
}

func resolveRequestTraceID(r *http.Request) string {
	for _, hdr := range []string{"X-Request-ID", "X-Trace-ID"} {
		if val := strings.TrimSpace(r.Header.Get(hdr)); val != "" {
			clean := logbuf.StripControlChars(val, false)
			if len(clean) > 64 {
				clean = clean[:64]
			}
			if clean != "" {
				return clean
			}
		}
	}
	seq := requestIDCounter.Add(1)
	return fmt.Sprintf("req-%x-%d", time.Now().UnixMilli()&0xffffff, seq)
}

// compactPanicStack summarizes runtime/debug.Stack() into the top application frames
// so agents can locate panics immediately without bloating the ring buffer.
func compactPanicStack(raw []byte) string {
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	frames := make([]string, 0, 5)
	for i := 1; i+1 < len(lines) && len(frames) < 5; i += 2 {
		fn := strings.TrimSpace(lines[i])
		loc := strings.TrimSpace(lines[i+1])
		if fn == "" || loc == "" {
			continue
		}
		if strings.HasPrefix(fn, "runtime/debug.") ||
			strings.HasPrefix(fn, "runtime.gopanic") ||
			strings.Contains(fn, "errorCaptureMiddleware") {
			continue
		}
		// Keep basename + line from location to stay concise.
		if sp := strings.IndexByte(loc, ' '); sp > 0 {
			loc = loc[:sp]
		}
		if slash := strings.LastIndexByte(loc, '/'); slash >= 0 && slash+1 < len(loc) {
			loc = loc[slash+1:]
		}
		if slash := strings.LastIndexByte(fn, '/'); slash >= 0 && slash+1 < len(fn) {
			fn = fn[slash+1:]
		}
		frames = append(frames, fn+"@"+loc)
	}
	return strings.Join(frames, " <- ")
}

func (s *Server) errorCaptureMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID := resolveRequestTraceID(r)
		w.Header().Set("X-Request-ID", traceID)

		cw := &errorCaptureWriter{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		defer func() {
			if rec := recover(); rec != nil {
				fields := map[string]string{
					"method": r.Method,
					"path":   r.URL.Path,
					"panic":  fmt.Sprintf("%v", rec),
				}
				if stackSummary := compactPanicStack(debug.Stack()); stackSummary != "" {
					fields["stack"] = stackSummary
				}
				s.logBuffer.PushWithTrace("server", "error", "http:panic", traceID,
					fmt.Sprintf("panic handling %s %s: %v", r.Method, r.URL.Path, rec),
					fields,
				)
				if !cw.wroteHeader {
					s.writeError(cw, http.StatusInternalServerError, "internal server error")
				}
			}
		}()

		next.ServeHTTP(cw, r)

		if cw.status < 400 {
			return
		}
		// Prevent rate-limited dev-log spam from evicting real diagnostic entries.
		if r.Method == http.MethodPost && isDevLogsPath(r.URL.Path) && cw.status == http.StatusTooManyRequests {
			return
		}

		level := "warn"
		if cw.status >= 500 {
			level = "error"
		}
		msg := cw.apiError
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d %s %s", cw.status, r.Method, r.URL.Path)
		}
		s.logBuffer.PushWithTrace("server", level, "http", traceID, msg, map[string]string{
			"method": r.Method,
			"path":   r.URL.Path,
			"status": strconv.Itoa(cw.status),
		})
	})
}

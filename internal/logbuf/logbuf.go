package logbuf

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultCapacity matches the bounded ring buffer size used for diagnostics.
	DefaultCapacity = 500
	// DefaultQueryLimit is the default number of entries returned by Query.
	DefaultQueryLimit = 200
	// MaxQueryLimit caps the number of entries returned by a single Query.
	MaxQueryLimit = 500

	// defaultDedupWindow collapses consecutive identical entries emitted in rapid bursts.
	defaultDedupWindow = 5 * time.Second

	maxMessageChars  = 512
	maxTargetChars   = 96
	maxTraceIDChars  = 64
	maxFieldKeyChars = 48
	maxFieldValChars = 512
	maxFields        = 12
)

// Entry is a single sanitized diagnostic log record stored in the ring buffer.
type Entry struct {
	ID          uint64            `json:"id"`
	TSMS        int64             `json:"ts_ms"`
	LastTSMS    int64             `json:"last_ts_ms,omitempty"`
	Level       string            `json:"level"`
	Source      string            `json:"source"`
	Target      string            `json:"target"`
	TraceID     string            `json:"trace_id,omitempty"`
	Message     string            `json:"message"`
	RepeatCount int               `json:"repeat_count,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
}

// Counts tracks cumulative entries observed per level since buffer creation.
type Counts struct {
	Error uint64 `json:"error"`
	Warn  uint64 `json:"warn"`
	Info  uint64 `json:"info"`
	Debug uint64 `json:"debug"`
	Trace uint64 `json:"trace"`
}

// CrashTail holds a sanitized tail of a previous daemon stderr/crash log file.
type CrashTail struct {
	File      string `json:"file"`
	Lines     int    `json:"lines"`
	Truncated bool   `json:"truncated,omitempty"`
	Content   string `json:"content"`
}

// Query filters entries returned by Buffer.Query.
type Query struct {
	Level        string `json:"level,omitempty"`
	Source       string `json:"source,omitempty"`
	TraceID      string `json:"trace_id,omitempty"`
	SinceID      uint64 `json:"since_id,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	IncludeCrash bool   `json:"include_crash,omitempty"`
}

// QueryResponse is the JSON-ready payload returned by Buffer.Query.
type QueryResponse struct {
	Entries       []Entry    `json:"entries"`
	LatestID      uint64     `json:"latest_id"`
	Buffered      int        `json:"buffered"`
	Capacity      int        `json:"capacity"`
	Dropped       uint64     `json:"dropped"`
	Totals        Counts     `json:"totals"`
	PreviousCrash *CrashTail `json:"previous_crash,omitempty"`
}

// Buffer is a bounded, thread-safe in-memory ring buffer storing recent sanitized logs.
type Buffer struct {
	mu          sync.Mutex
	entries     []Entry
	capacity    int
	nextID      uint64
	dropped     uint64
	totals      Counts
	dedupWindow time.Duration
}

var defaultBuffer = New()

// Default returns the process-wide shared diagnostic ring buffer.
func Default() *Buffer {
	return defaultBuffer
}

// New creates a Buffer with DefaultCapacity.
func New() *Buffer {
	return NewWithCapacity(DefaultCapacity)
}

// NewWithCapacity creates a Buffer bounded to at least 1 entry.
func NewWithCapacity(capacity int) *Buffer {
	if capacity < 1 {
		capacity = 1
	}
	return &Buffer{
		entries:     make([]Entry, 0, capacity),
		capacity:    capacity,
		nextID:      1,
		dedupWindow: defaultDedupWindow,
	}
}

// Push sanitizes, redacts, deduplicates consecutive bursts, appends an entry
// (protecting error/warn entries from low-severity eviction), and returns its ID.
func (b *Buffer) Push(source, level, target, message string, fields map[string]string) uint64 {
	return b.PushWithTrace(source, level, target, "", message, fields)
}

// PushWithTrace behaves like Push while attaching an explicit correlation trace/request ID.
func (b *Buffer) PushWithTrace(source, level, target, traceID, message string, fields map[string]string) uint64 {
	normLevel := NormalizeLevel(level)
	normSource := NormalizeSource(source)
	cleanTarget := clipText(StripControlChars(target, false), maxTargetChars)
	cleanMsg := clipText(RedactInlineSecrets(StripControlChars(message, true)), maxMessageChars)
	cleanTrace := clipText(StripControlChars(traceID, false), maxTraceIDChars)

	var cleanFields map[string]string
	if len(fields) > 0 {
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		cleanFields = make(map[string]string, min(len(keys), maxFields))
		for _, k := range keys {
			if len(cleanFields) >= maxFields {
				break
			}
			key := clipText(StripControlChars(k, false), maxFieldKeyChars)
			if key == "" {
				continue
			}
			var val string
			if IsSensitiveKey(key) {
				val = "[redacted]"
			} else {
				val = clipText(RedactInlineSecrets(StripControlChars(fields[k], false)), maxFieldValChars)
			}
			if cleanTrace == "" && (strings.EqualFold(key, "trace_id") || strings.EqualFold(key, "request_id")) && val != "" && val != "[redacted]" {
				cleanTrace = clipText(val, maxTraceIDChars)
			}
			cleanFields[key] = val
		}
		if len(cleanFields) == 0 {
			cleanFields = nil
		}
	}

	nowMS := time.Now().UnixMilli()

	b.mu.Lock()
	defer b.mu.Unlock()

	id := b.nextID
	b.nextID++

	switch normLevel {
	case "error":
		b.totals.Error++
	case "warn":
		b.totals.Warn++
	case "info":
		b.totals.Info++
	case "debug":
		b.totals.Debug++
	default:
		b.totals.Trace++
	}

	// Collapse consecutive identical entries emitted within the dedup window so polling
	// loops or repeated failures cannot evict unrelated diagnostic context.
	if len(b.entries) > 0 && b.dedupWindow > 0 {
		last := &b.entries[len(b.entries)-1]
		lastSeen := last.LastTSMS
		if lastSeen == 0 {
			lastSeen = last.TSMS
		}
		if nowMS-lastSeen <= b.dedupWindow.Milliseconds() &&
			last.Source == normSource &&
			last.Level == normLevel &&
			last.Target == cleanTarget &&
			last.TraceID == cleanTrace &&
			last.Message == cleanMsg &&
			maps.Equal(last.Fields, cleanFields) {
			if last.RepeatCount < 2 {
				last.RepeatCount = 2
			} else {
				last.RepeatCount++
			}
			last.ID = id
			last.LastTSMS = nowMS
			return id
		}
	}

	if len(b.entries) >= b.capacity {
		evictIdx := b.selectEvictIndex(normLevel)
		if evictIdx < 0 {
			// Buffer is full of error/warn entries; drop incoming low-severity noise instead of evicting errors.
			b.dropped++
			return id
		}
		copy(b.entries[evictIdx:], b.entries[evictIdx+1:])
		b.entries = b.entries[:len(b.entries)-1]
		b.dropped++
	}

	b.entries = append(b.entries, Entry{
		ID:      id,
		TSMS:    nowMS,
		Level:   normLevel,
		Source:  normSource,
		Target:  cleanTarget,
		TraceID: cleanTrace,
		Message: cleanMsg,
		Fields:  cleanFields,
	})
	return id
}

// selectEvictIndex prefers evicting the oldest low-severity entry (info/debug/trace)
// before evicting warn/error entries. Returns -1 when an incoming low-severity entry
// would otherwise evict a warn/error entry.
func (b *Buffer) selectEvictIndex(incomingLevel string) int {
	for i, e := range b.entries {
		if !isHighSeverity(e.Level) {
			return i
		}
	}
	if !isHighSeverity(incomingLevel) {
		return -1
	}
	if incomingLevel == "error" {
		for i, e := range b.entries {
			if e.Level == "warn" {
				return i
			}
		}
	}
	return 0
}

func isHighSeverity(level string) bool {
	return level == "error" || level == "warn"
}

// Query returns up to limit most-recent matching entries in ascending ID order.
func (b *Buffer) Query(params Query) QueryResponse {
	minRank := levelRank(params.Level)
	sourceFilter := strings.ToLower(strings.TrimSpace(params.Source))
	if sourceFilter == "client" {
		sourceFilter = "web"
	}
	traceFilter := strings.TrimSpace(params.TraceID)
	limit := params.Limit
	if limit <= 0 {
		limit = DefaultQueryLimit
	}
	if limit > MaxQueryLimit {
		limit = MaxQueryLimit
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	matched := make([]Entry, 0, min(limit, len(b.entries)))
	for i := len(b.entries) - 1; i >= 0 && len(matched) < limit; i-- {
		entry := b.entries[i]
		if entry.ID <= params.SinceID {
			continue
		}
		if levelRank(entry.Level) < minRank {
			continue
		}
		if sourceFilter != "" && entry.Source != sourceFilter {
			continue
		}
		if traceFilter != "" && !strings.EqualFold(entry.TraceID, traceFilter) {
			continue
		}
		matched = append(matched, cloneEntry(entry))
	}
	slices.Reverse(matched)

	return QueryResponse{
		Entries:  matched,
		LatestID: b.nextID - 1,
		Buffered: len(b.entries),
		Capacity: b.capacity,
		Dropped:  b.dropped,
		Totals:   b.totals,
	}
}

// FormatMarkdown renders a compact, token-efficient Markdown diagnostic view for AI agents.
func FormatMarkdown(res QueryResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Dev Logs (`latest_id=%d` · `buffered=%d/%d` · `dropped=%d`)\n\n",
		res.LatestID, res.Buffered, res.Capacity, res.Dropped)
	fmt.Fprintf(&b, "Totals: `error=%d` `warn=%d` `info=%d` `debug=%d` `trace=%d`\n\n",
		res.Totals.Error, res.Totals.Warn, res.Totals.Info, res.Totals.Debug, res.Totals.Trace)

	if len(res.Entries) == 0 {
		b.WriteString("_No matching entries._\n")
	} else {
		for _, e := range res.Entries {
			ts := time.UnixMilli(e.TSMS).UTC().Format("15:04:05Z")
			lvl := strings.ToUpper(e.Level)
			target := e.Source
			if e.Target != "" {
				target += "/" + e.Target
			}
			fmt.Fprintf(&b, "- `[#%d]` `%s` **%s** `%s`", e.ID, ts, lvl, target)
			if e.TraceID != "" {
				fmt.Fprintf(&b, " `trace=%s`", e.TraceID)
			}
			if e.RepeatCount > 1 {
				fmt.Fprintf(&b, " **(x%d)**", e.RepeatCount)
			}
			fmt.Fprintf(&b, ": %s", e.Message)
			if len(e.Fields) > 0 {
				keys := make([]string, 0, len(e.Fields))
				for k := range e.Fields {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				pairs := make([]string, 0, len(keys))
				for _, k := range keys {
					pairs = append(pairs, fmt.Sprintf("%s=%s", k, e.Fields[k]))
				}
				fmt.Fprintf(&b, " `{%s}`", strings.Join(pairs, ", "))
			}
			b.WriteByte('\n')
		}
	}

	if res.PreviousCrash != nil && strings.TrimSpace(res.PreviousCrash.Content) != "" {
		fmt.Fprintf(&b, "\n## Previous Crash Log (`%s`, %d lines)\n\n```text\n%s\n```\n",
			res.PreviousCrash.File, res.PreviousCrash.Lines, res.PreviousCrash.Content)
	}
	return b.String()
}

func cloneEntry(e Entry) Entry {
	if len(e.Fields) == 0 {
		return e
	}
	cp := make(map[string]string, len(e.Fields))
	for k, v := range e.Fields {
		cp[k] = v
	}
	e.Fields = cp
	return e
}

// NormalizeLevel maps arbitrary level strings onto canonical lowercase names (defaulting to "info").
func NormalizeLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error", "err":
		return "error"
	case "warn", "warning":
		return "warn"
	case "info":
		return "info"
	case "debug":
		return "debug"
	case "trace":
		return "trace"
	default:
		return "info"
	}
}

// NormalizeClientLevel maps client-submitted levels, defaulting unrecognized values to "error".
func NormalizeClientLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error", "err":
		return "error"
	case "warn", "warning":
		return "warn"
	case "info":
		return "info"
	case "debug":
		return "debug"
	default:
		return "error"
	}
}

// NormalizeSource maps source names onto canonical labels.
func NormalizeSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "web", "client":
		return "web"
	case "desktop":
		return "desktop"
	case "tauri":
		return "tauri"
	case "cli":
		return "cli"
	case "telemetry":
		return "telemetry"
	case "mobile":
		return "mobile"
	case "worker":
		return "worker"
	default:
		return "server"
	}
}

func levelRank(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "trace":
		return 1
	case "debug":
		return 2
	case "info":
		return 3
	case "warn", "warning":
		return 4
	case "error", "err":
		return 5
	default:
		return 0
	}
}

var sensitiveKeyNeedles = []string{
	"token",
	"secret",
	"password",
	"authorization",
	"cookie",
	"ticket",
	"api_key",
	"apikey",
	"access_token",
	"client_secret",
	"csrf_token",
	"host_bridge_token",
	"installation_id",
}

// IsSensitiveKey reports whether a structured field key likely holds a credential.
func IsSensitiveKey(key string) bool {
	k := strings.ToLower(key)
	for _, needle := range sensitiveKeyNeedles {
		if strings.Contains(k, needle) {
			return true
		}
	}
	return false
}

// StripControlChars replaces control characters with spaces (optionally preserving '\n') and trims whitespace.
func StripControlChars(input string, allowNewline bool) string {
	var b strings.Builder
	b.Grow(len(input))
	for _, r := range input {
		if allowNewline && r == '\n' {
			b.WriteRune('\n')
		} else if unicode.IsControl(r) {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

var inlineSecretPrefixes = []string{
	"Bearer ",
	"bearer ",
	"access_token=",
	"client_secret=",
	"ticket=",
	"key=",
	"token=",
	"secret=",
	"--csrf_token=",
	"--csrf_token ",
	"--host_bridge_token=",
	"--host_bridge_token ",
}

// RedactInlineSecrets performs best-effort inline redaction for bearer tokens and sensitive KV/flag parameters.
func RedactInlineSecrets(input string) string {
	out := input
	for _, prefix := range inlineSecretPrefixes {
		out = redactAfterPrefix(out, prefix)
	}
	return out
}

func redactAfterPrefix(input, prefix string) string {
	if !strings.Contains(input, prefix) {
		return input
	}
	var b strings.Builder
	b.Grow(len(input))
	rest := input
	for {
		idx := strings.Index(rest, prefix)
		if idx < 0 {
			break
		}
		isBoundary := true
		if idx > 0 {
			prev, _ := utf8.DecodeLastRuneInString(rest[:idx])
			if isWordByte(prev) {
				isBoundary = false
			}
		}
		b.WriteString(rest[:idx+len(prefix)])
		after := rest[idx+len(prefix):]
		if !isBoundary {
			rest = after
			continue
		}
		valEnd := strings.IndexFunc(after, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("&,;\"')", r)
		})
		if valEnd < 0 {
			valEnd = len(after)
		}
		if valEnd > 0 {
			b.WriteString("[redacted]")
			rest = after[valEnd:]
		} else {
			rest = after
		}
	}
	b.WriteString(rest)
	return b.String()
}

func isWordByte(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

func clipText(input string, maxChars int) string {
	if maxChars <= 0 || utf8.RuneCountInString(input) <= maxChars {
		return input
	}
	i := 0
	count := 0
	for i < len(input) && count < maxChars {
		_, size := utf8.DecodeRuneInString(input[i:])
		i += size
		count++
	}
	return input[:i]
}

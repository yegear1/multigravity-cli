package logbuf

import (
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

	maxMessageChars  = 512
	maxTargetChars   = 96
	maxFieldKeyChars = 48
	maxFieldValChars = 256
	maxFields        = 12
)

// Entry is a single sanitized diagnostic log record stored in the ring buffer.
type Entry struct {
	ID      uint64            `json:"id"`
	TSMS    int64             `json:"ts_ms"`
	Level   string            `json:"level"`
	Source  string            `json:"source"`
	Target  string            `json:"target"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// Counts tracks cumulative entries observed per level since buffer creation.
type Counts struct {
	Error uint64 `json:"error"`
	Warn  uint64 `json:"warn"`
	Info  uint64 `json:"info"`
	Debug uint64 `json:"debug"`
	Trace uint64 `json:"trace"`
}

// Query filters entries returned by Buffer.Query.
type Query struct {
	Level   string `json:"level,omitempty"`
	Source  string `json:"source,omitempty"`
	SinceID uint64 `json:"since_id,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// QueryResponse is the JSON-ready payload returned by Buffer.Query.
type QueryResponse struct {
	Entries  []Entry `json:"entries"`
	LatestID uint64  `json:"latest_id"`
	Buffered int     `json:"buffered"`
	Capacity int     `json:"capacity"`
	Dropped  uint64  `json:"dropped"`
	Totals   Counts  `json:"totals"`
}

// Buffer is a bounded, thread-safe in-memory ring buffer storing recent sanitized logs.
type Buffer struct {
	mu       sync.Mutex
	entries  []Entry
	capacity int
	nextID   uint64
	dropped  uint64
	totals   Counts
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
		entries:  make([]Entry, 0, capacity),
		capacity: capacity,
		nextID:   1,
	}
}

// Push sanitizes, redacts, appends an entry, evicting the oldest if at capacity, and returns its ID.
func (b *Buffer) Push(source, level, target, message string, fields map[string]string) uint64 {
	normLevel := NormalizeLevel(level)
	normSource := NormalizeSource(source)
	cleanTarget := clipText(StripControlChars(target, false), maxTargetChars)
	cleanMsg := clipText(RedactInlineSecrets(StripControlChars(message, true)), maxMessageChars)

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
			cleanFields[key] = val
		}
		if len(cleanFields) == 0 {
			cleanFields = nil
		}
	}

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

	if len(b.entries) >= b.capacity {
		copy(b.entries, b.entries[1:])
		b.entries = b.entries[:len(b.entries)-1]
		b.dropped++
	}

	b.entries = append(b.entries, Entry{
		ID:      id,
		TSMS:    time.Now().UnixMilli(),
		Level:   normLevel,
		Source:  normSource,
		Target:  cleanTarget,
		Message: cleanMsg,
		Fields:  cleanFields,
	})
	return id
}

// Query returns up to limit most-recent matching entries in ascending ID order.
func (b *Buffer) Query(params Query) QueryResponse {
	minRank := levelRank(params.Level)
	sourceFilter := strings.ToLower(strings.TrimSpace(params.Source))
	if sourceFilter == "client" {
		sourceFilter = "web"
	}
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

package dispatch

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ansiEscapeRe matches CSI, OSC, and two-byte ANSI escape sequences.
var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// CLIUsage holds normalized token usage metrics extracted from CLI JSON output.
type CLIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	CachedTokens     int `json:"cached_tokens"`
}

// Total returns the sum of prompt and completion tokens.
func (u CLIUsage) Total() int {
	return u.PromptTokens + u.CompletionTokens
}

// StripANSI removes CSI, OSC, and two-byte ANSI escape sequences from s.
func StripANSI(s string) string {
	if s == "" || !strings.ContainsRune(s, '\x1b') {
		return s
	}
	return ansiEscapeRe.ReplaceAllString(s, "")
}

// TruncateHeadTail performs UTF-8-safe deterministic truncation preserving both
// the head (root cause) and tail (summary) around an omitted-bytes marker.
func TruncateHeadTail(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}

	maxMarkerLen := len(fmt.Sprintf("\n...[%d bytes truncated]...\n", len(s)))
	if maxBytes <= maxMarkerLen {
		return utf8Prefix(s, maxBytes)
	}

	budget := maxBytes - maxMarkerLen
	headBudget := budget / 2
	tailBudget := budget - headBudget

	head := utf8Prefix(s, headBudget)
	tail := utf8Suffix(s, tailBudget)
	omitted := len(s) - len(head) - len(tail)
	marker := fmt.Sprintf("\n...[%d bytes truncated]...\n", omitted)

	return head + marker + tail
}

func utf8Prefix(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	i := maxBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

func utf8Suffix(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	i := len(s) - maxBytes
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// ExtractJSONDocuments extracts parsed JSON values from CLI output.
// It tries parsing the whole trimmed output first, then each JSONL line,
// and finally the outermost {...} span.
func ExtractJSONDocuments(output string) []any {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil
	}

	var whole any
	if err := json.Unmarshal([]byte(trimmed), &whole); err == nil {
		return []any{whole}
	}

	var docs []any
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var doc any
		if err := json.Unmarshal([]byte(line), &doc); err == nil {
			docs = append(docs, doc)
		}
	}
	if len(docs) > 0 {
		return docs
	}

	first := strings.IndexByte(trimmed, '{')
	last := strings.LastIndexByte(trimmed, '}')
	if first >= 0 && last > first {
		var span any
		if err := json.Unmarshal([]byte(trimmed[first:last+1]), &span); err == nil {
			return []any{span}
		}
	}

	return nil
}

var (
	usageContainerKeys = []string{"usage", "usageMetadata", "tokenUsage", "token_usage"}
	promptTokenKeys    = []string{"prompt_tokens", "input_tokens", "inputTokens", "promptTokenCount"}
	completionKeys     = []string{"completion_tokens", "output_tokens", "outputTokens", "candidatesTokenCount"}
	cachedTokenKeys    = []string{"cached_tokens", "cached_input_tokens", "cachedInputTokens", "cachedContentTokenCount"}
	anthropicCacheRead = []string{"cache_read_input_tokens", "cacheReadInputTokens"}
	anthropicCacheMake = []string{"cache_creation_input_tokens", "cacheCreationInputTokens"}
	sessionIDKeys      = []string{"session_id", "sessionID", "sessionId", "thread_id", "threadId"}
)

// ParseCLIUsage extracts normalized token usage from CLI output JSON documents.
// If accumulate is true, usage is summed across all non-empty documents;
// otherwise the last non-empty usage is returned. Returns nil when absent.
func ParseCLIUsage(output string, accumulate bool) *CLIUsage {
	docs := ExtractJSONDocuments(output)
	if len(docs) == 0 {
		return nil
	}

	var total CLIUsage
	var last *CLIUsage
	found := false

	for _, doc := range docs {
		u, ok := extractUsageFromDoc(doc)
		if !ok || (u.PromptTokens == 0 && u.CompletionTokens == 0) {
			continue
		}
		found = true
		if accumulate {
			total.PromptTokens += u.PromptTokens
			total.CompletionTokens += u.CompletionTokens
			total.CachedTokens += u.CachedTokens
		} else {
			uCopy := u
			last = &uCopy
		}
	}

	if !found {
		return nil
	}
	if accumulate {
		return &total
	}
	return last
}

func extractUsageFromDoc(doc any) (CLIUsage, bool) {
	queue := []any{doc}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		switch v := cur.(type) {
		case map[string]any:
			for _, key := range usageContainerKeys {
				if raw, exists := v[key]; exists {
					if m, ok := raw.(map[string]any); ok {
						return parseUsageMap(m), true
					}
				}
			}
			for _, child := range v {
				switch child.(type) {
				case map[string]any, []any:
					queue = append(queue, child)
				}
			}
		case []any:
			queue = append(queue, v...)
		}
	}

	if root, ok := doc.(map[string]any); ok {
		u := parseUsageMap(root)
		if u.PromptTokens > 0 || u.CompletionTokens > 0 {
			return u, true
		}
	}

	return CLIUsage{}, false
}

func parseUsageMap(m map[string]any) CLIUsage {
	var u CLIUsage
	u.PromptTokens = firstIntByKeys(m, promptTokenKeys)
	u.CompletionTokens = firstIntByKeys(m, completionKeys)
	u.CachedTokens = firstIntByKeys(m, cachedTokenKeys)

	if u.CachedTokens == 0 {
		for _, detailsKey := range []string{"prompt_tokens_details", "input_tokens_details"} {
			if details, ok := m[detailsKey].(map[string]any); ok {
				if c := firstIntByKeys(details, cachedTokenKeys); c > 0 {
					u.CachedTokens = c
					break
				}
			}
		}
	}

	cacheRead := firstIntByKeys(m, anthropicCacheRead)
	cacheCreate := firstIntByKeys(m, anthropicCacheMake)
	u.PromptTokens += cacheRead + cacheCreate
	u.CachedTokens += cacheRead

	return u
}

func firstIntByKeys(m map[string]any, keys []string) int {
	for _, k := range keys {
		if raw, exists := m[k]; exists {
			if n, ok := intFromAny(raw); ok {
				return n
			}
		}
	}
	return 0
}

func intFromAny(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

// ParseSessionID extracts the first non-empty session or thread identifier
// across parsed JSON documents in CLI output.
func ParseSessionID(output string) string {
	docs := ExtractJSONDocuments(output)
	for _, doc := range docs {
		if id := extractSessionIDFromDoc(doc); id != "" {
			return id
		}
	}
	return ""
}

func extractSessionIDFromDoc(doc any) string {
	queue := []any{doc}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		switch v := cur.(type) {
		case map[string]any:
			if threadRaw, exists := v["thread"]; exists {
				if threadMap, ok := threadRaw.(map[string]any); ok {
					if id, ok := threadMap["id"].(string); ok {
						if trimmed := strings.TrimSpace(id); trimmed != "" {
							return trimmed
						}
					}
				}
			}
			for _, key := range sessionIDKeys {
				if raw, exists := v[key]; exists {
					if id, ok := raw.(string); ok {
						if trimmed := strings.TrimSpace(id); trimmed != "" {
							return trimmed
						}
					}
				}
			}
			for _, child := range v {
				switch child.(type) {
				case map[string]any, []any:
					queue = append(queue, child)
				}
			}
		case []any:
			queue = append(queue, v...)
		}
	}
	return ""
}

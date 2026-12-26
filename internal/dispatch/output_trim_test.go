package dispatch

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStripANSI(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty",
			in:   "",
			want: "",
		},
		{
			name: "plain text unchanged",
			in:   "hello world 123\nline two",
			want: "hello world 123\nline two",
		},
		{
			name: "CSI colors and cursor movement",
			in:   "\x1b[31mERROR\x1b[0m: \x1b[1;34mfailed\x1b[0m\x1b[2K",
			want: "ERROR: failed",
		},
		{
			name: "OSC window title BEL terminated",
			in:   "\x1b]0;My Terminal Title\x07output here",
			want: "output here",
		},
		{
			name: "OSC window title ST terminated",
			in:   "\x1b]2;Window Title\x1b\\done",
			want: "done",
		},
		{
			name: "two-byte escapes",
			in:   "before\x1bM\x1bD\x1bE\x1b_after",
			want: "beforeafter",
		},
		{
			name: "mixed ANSI sequences",
			in:   "\x1b]0;build\x07\x1b[32mPASS\x1b[0m \x1bMok",
			want: "PASS ok",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := StripANSI(tc.in)
			if got != tc.want {
				t.Fatalf("StripANSI(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTruncateHeadTail(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		maxBytes int
		check    func(t *testing.T, got string)
	}{
		{
			name:     "non-positive limit returns empty",
			in:       "hello world",
			maxBytes: 0,
			check: func(t *testing.T, got string) {
				if got != "" {
					t.Fatalf("got %q, want empty", got)
				}
			},
		},
		{
			name:     "negative limit returns empty",
			in:       "hello world",
			maxBytes: -5,
			check: func(t *testing.T, got string) {
				if got != "" {
					t.Fatalf("got %q, want empty", got)
				}
			},
		},
		{
			name:     "short string unchanged",
			in:       "short",
			maxBytes: 20,
			check: func(t *testing.T, got string) {
				if got != "short" {
					t.Fatalf("got %q, want %q", got, "short")
				}
			},
		},
		{
			name:     "exact limit unchanged",
			in:       "exact12345",
			maxBytes: 10,
			check: func(t *testing.T, got string) {
				if got != "exact12345" {
					t.Fatalf("got %q, want %q", got, "exact12345")
				}
			},
		},
		{
			name:     "head and tail preserved with marker",
			in:       "ROOT_CAUSE: panic at main.go:10\n" + strings.Repeat("x", 200) + "\nSUMMARY: 1 failed",
			maxBytes: 80,
			check: func(t *testing.T, got string) {
				if len(got) > 80 {
					t.Fatalf("len(got) = %d, exceeds maxBytes 80", len(got))
				}
				if !strings.HasPrefix(got, "ROOT_CAUSE:") {
					t.Fatalf("expected head to be preserved, got %q", got)
				}
				if !strings.HasSuffix(got, "SUMMARY: 1 failed") {
					t.Fatalf("expected tail to be preserved, got %q", got)
				}
				if !strings.Contains(got, "bytes truncated]...\n") {
					t.Fatalf("expected truncation marker, got %q", got)
				}
			},
		},
		{
			name:     "tiny limit smaller than marker",
			in:       "abcdefghijklmnopqrstuvwxyz",
			maxBytes: 5,
			check: func(t *testing.T, got string) {
				if len(got) > 5 {
					t.Fatalf("len(got) = %d, exceeds 5", len(got))
				}
				if got != "abcde" {
					t.Fatalf("got %q, want %q", got, "abcde")
				}
			},
		},
		{
			name:     "multi-byte UTF-8 Portuguese and emoji never split runes",
			in:       "Erro de validação 🚀🔥: " + strings.Repeat("ação🎉", 30) + " fim da execução ✅",
			maxBytes: 70,
			check: func(t *testing.T, got string) {
				if len(got) > 70 {
					t.Fatalf("len(got) = %d, exceeds 70", len(got))
				}
				if !utf8.ValidString(got) {
					t.Fatalf("output is not valid UTF-8: %q", got)
				}
				if !strings.Contains(got, "bytes truncated]...\n") {
					t.Fatalf("expected truncation marker, got %q", got)
				}
			},
		},
		{
			name:     "tiny limit with multi-byte UTF-8 boundary",
			in:       "ééééé",
			maxBytes: 3,
			check: func(t *testing.T, got string) {
				if len(got) > 3 {
					t.Fatalf("len(got) = %d, exceeds 3", len(got))
				}
				if !utf8.ValidString(got) {
					t.Fatalf("output is not valid UTF-8: %q", got)
				}
				if got != "é" {
					t.Fatalf("got %q, want %q", got, "é")
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := TruncateHeadTail(tc.in, tc.maxBytes)
			tc.check(t, got)
		})
	}
}

func TestExtractJSONDocuments(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantLen int
	}{
		{
			name:    "empty",
			in:      "   \n\t ",
			wantLen: 0,
		},
		{
			name:    "single JSON object",
			in:      `  {"ok": true, "count": 2}  `,
			wantLen: 1,
		},
		{
			name:    "JSONL stream",
			in:      "{\"type\":\"start\"}\n\n{\"type\":\"end\",\"n\":1}\n",
			wantLen: 2,
		},
		{
			name:    "noisy wrapper around JSON object",
			in:      "WARN: initializing...\n{\"status\":\"ok\",\"nested\":{\"a\":1}}\nDone.\n",
			wantLen: 1,
		},
		{
			name:    "malformed input",
			in:      "not json {broken: true",
			wantLen: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docs := ExtractJSONDocuments(tc.in)
			if len(docs) != tc.wantLen {
				t.Fatalf("len(ExtractJSONDocuments) = %d, want %d (docs=%v)", len(docs), tc.wantLen, docs)
			}
		})
	}
}

func TestCLIUsageTotal(t *testing.T) {
	u := CLIUsage{PromptTokens: 120, CompletionTokens: 30, CachedTokens: 50}
	if got := u.Total(); got != 150 {
		t.Fatalf("Total() = %d, want 150", got)
	}
}

func TestParseCLIUsage(t *testing.T) {
	tests := []struct {
		name       string
		output     string
		accumulate bool
		want       *CLIUsage
	}{
		{
			name:       "OpenAI usage",
			output:     `{"id":"resp_1","usage":{"prompt_tokens":100,"completion_tokens":40,"cached_tokens":25}}`,
			accumulate: false,
			want:       &CLIUsage{PromptTokens: 100, CompletionTokens: 40, CachedTokens: 25},
		},
		{
			name:       "OpenAI prompt_tokens_details cached_tokens",
			output:     `{"usage":{"prompt_tokens":200,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":80}}}`,
			accumulate: false,
			want:       &CLIUsage{PromptTokens: 200, CompletionTokens: 50, CachedTokens: 80},
		},
		{
			name:       "Anthropic cache_read and cache_creation",
			output:     `{"usage":{"input_tokens":50,"output_tokens":30,"cache_read_input_tokens":400,"cache_creation_input_tokens":100}}`,
			accumulate: false,
			want:       &CLIUsage{PromptTokens: 550, CompletionTokens: 30, CachedTokens: 400},
		},
		{
			name:       "Gemini usageMetadata",
			output:     `{"usageMetadata":{"promptTokenCount":300,"candidatesTokenCount":75,"cachedContentTokenCount":120}}`,
			accumulate: false,
			want:       &CLIUsage{PromptTokens: 300, CompletionTokens: 75, CachedTokens: 120},
		},
		{
			name: "codex JSONL accumulate true",
			output: strings.Join([]string{
				`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5,"cached_input_tokens":2}}`,
				`{"type":"turn.completed","usage":{"input_tokens":0,"output_tokens":0}}`,
				`{"type":"turn.completed","usage":{"input_tokens":20,"output_tokens":15,"cached_input_tokens":8}}`,
			}, "\n"),
			accumulate: true,
			want:       &CLIUsage{PromptTokens: 30, CompletionTokens: 20, CachedTokens: 10},
		},
		{
			name: "codex JSONL accumulate false returns last non-empty",
			output: strings.Join([]string{
				`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5,"cached_input_tokens":2}}`,
				`{"type":"turn.completed","usage":{"input_tokens":20,"output_tokens":15,"cached_input_tokens":8}}`,
				`{"type":"turn.completed","usage":{"input_tokens":0,"output_tokens":0}}`,
			}, "\n"),
			accumulate: false,
			want:       &CLIUsage{PromptTokens: 20, CompletionTokens: 15, CachedTokens: 8},
		},
		{
			name:       "absent usage",
			output:     `{"status":"ok","message":"hello"}`,
			accumulate: true,
			want:       nil,
		},
		{
			name:       "malformed input",
			output:     `not valid json {{{`,
			accumulate: false,
			want:       nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseCLIUsage(tc.output, tc.accumulate)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseCLIUsage(..., %v) = %+v, want %+v", tc.accumulate, got, tc.want)
			}
		})
	}
}

func TestParseSessionID(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{
			name:   "t3 thread.id",
			output: `{"event":"init","thread":{"id":"t3-abc-123"}}`,
			want:   "t3-abc-123",
		},
		{
			name:   "claude session_id",
			output: `{"type":"system","session_id":"sess_claude_456"}`,
			want:   "sess_claude_456",
		},
		{
			name:   "codex thread_id in JSONL",
			output: "{\"type\":\"log\",\"msg\":\"hi\"}\n{\"type\":\"thread.started\",\"thread_id\":\"th_codex_789\"}",
			want:   "th_codex_789",
		},
		{
			name:   "camelCase sessionId",
			output: `{"meta":{"sessionId":"sess_camel_1"}}`,
			want:   "sess_camel_1",
		},
		{
			name:   "missing session id",
			output: `{"status":"ok","thread":{"id":"   "}}`,
			want:   "",
		},
		{
			name:   "malformed output",
			output: `plain text without json`,
			want:   "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseSessionID(tc.output)
			if got != tc.want {
				t.Fatalf("ParseSessionID(%q) = %q, want %q", tc.output, got, tc.want)
			}
		})
	}
}

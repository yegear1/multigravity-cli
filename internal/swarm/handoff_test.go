package swarm

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHandoff(t *testing.T) {
	for _, tc := range []struct {
		input   string
		status  HandoffStatus
		summary string
	}{
		{"STATUS: DONE\nSUMMARY: changed\n files", HandoffDone, "changed files"},
		{"> **STATUS: BLOCKED**\n> *SUMMARY: waiting", HandoffBlocked, "waiting"},
		{"STATUS: DONE\nSUMMARY: echo\nSTATUS: REJECTED", HandoffRejected, ""},
		{`{"result":"STATUS: DONE\nSUMMARY: old","nested":[{"text":"STATUS: NEEDS_CONTEXT\nSUMMARY: new"}]}`, HandoffNeedsContext, "new"},
		{"{\"result\":\"STATUS: DONE\"}\n{\"result\":\"STATUS: DONE_WITH_CONCERNS\\nSUMMARY: caution\"}", HandoffDoneWithConcerns, "caution"},
	} {
		t.Run(string(tc.status)+tc.summary, func(t *testing.T) {
			h := ExtractHandoff(tc.input)
			if h.Status != tc.status || h.Summary != tc.summary {
				t.Fatalf("got %#v", h)
			}
		})
	}
	s := strings.Repeat("é🙂", 500)
	h := ExtractHandoff("STATUS: DONE\nSUMMARY: " + s)
	if len(h.Summary) > MaxSummaryBytes || !utf8.ValidString(h.Summary) {
		t.Fatal("invalid summary boundary")
	}
}
func TestVerdict(t *testing.T) {
	for _, v := range []HandoffVerdict{VerdictClear, VerdictConflict, VerdictPass, VerdictFail, VerdictNotProven} {
		t.Run(string(v), func(t *testing.T) {
			if got := ExtractVerdict("VERDICT: PASS\nVERDICT: " + string(v) + "\nVERDICT: UNKNOWN"); got != v {
				t.Fatal(got)
			}
		})
	}
}
func TestReport(t *testing.T) {
	if got := ExtractReport("STATUS: DONE\nSUMMARY: fallback"); got != "fallback" {
		t.Fatal(got)
	}
	s := strings.Repeat("🙂é", 1500)
	b, _ := json.Marshal(map[string]string{"result": "<<<REPORT\nold\nREPORT>>>\n<<<REPORT\n" + s + "\nREPORT>>>"})
	got := ExtractReport(string(b))
	if len(got) > MaxReportBytes || !utf8.ValidString(got) || !strings.HasPrefix(got, "🙂") {
		t.Fatal("invalid report")
	}
}

package swarm

import (
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxSummaryBytes = 1500
const MaxReportBytes = 6000

type HandoffStatus string

const (
	HandoffDone             HandoffStatus = "DONE"
	HandoffDoneWithConcerns HandoffStatus = "DONE_WITH_CONCERNS"
	HandoffBlocked          HandoffStatus = "BLOCKED"
	HandoffNeedsContext     HandoffStatus = "NEEDS_CONTEXT"
	HandoffRejected         HandoffStatus = "REJECTED"
)

type HandoffVerdict string

const (
	VerdictClear     HandoffVerdict = "CLEAR"
	VerdictConflict  HandoffVerdict = "CONFLICT"
	VerdictPass      HandoffVerdict = "PASS"
	VerdictFail      HandoffVerdict = "FAIL"
	VerdictNotProven HandoffVerdict = "NOT_PROVEN"
)

type Handoff struct {
	Status  HandoffStatus  `json:"status,omitempty"`
	Verdict HandoffVerdict `json:"verdict,omitempty"`
	Summary string         `json:"summary,omitempty"`
}

func HandoffFooterInstruction() string {
	return "End your final message with:\nSTATUS: <DONE|DONE_WITH_CONCERNS|BLOCKED|NEEDS_CONTEXT|REJECTED>\nSUMMARY: <at most 1500 characters: what changed, concerns, and file:line pointers; no transcript>"
}

// candidates preserves document and object field order, including JSONL streams.
func handoffCandidates(output string) []string {
	d := json.NewDecoder(strings.NewReader(output))
	var result []string
	var walk func() error
	walk = func() error {
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch v := t.(type) {
		case string:
			result = append(result, v)
		case json.Delim:
			switch v {
			case '{':
				for d.More() {
					if _, err := d.Token(); err != nil {
						return err
					}
					if err := walk(); err != nil {
						return err
					}
				}
				_, err = d.Token()
				return err
			case '[':
				for d.More() {
					if err := walk(); err != nil {
						return err
					}
				}
				_, err = d.Token()
				return err
			}
		}
		return nil
	}
	count := 0
	for {
		err := walk()
		if err == io.EOF {
			break
		}
		if err != nil {
			return []string{output}
		}
		count++
	}
	if count == 0 {
		return []string{output}
	}
	return result
}

var statusLine = regexp.MustCompile("(?m)^[ \\t>*_`-]*STATUS:[ \\t]*(DONE_WITH_CONCERNS|NEEDS_CONTEXT|BLOCKED|REJECTED|DONE)\\b")
var verdictLine = regexp.MustCompile("(?m)^[ \\t>*_`-]*VERDICT:[ \\t]*(NOT_PROVEN|CONFLICT|CLEAR|PASS|FAIL)\\b")
var summaryLine = regexp.MustCompile("(?m)^[ \\t>*_`-]*SUMMARY:[ \\t]*")
var reportBlock = regexp.MustCompile(`(?ms)^[ \t]*<<<REPORT[ \t]*\r?\n(.*?)\r?\n[ \t]*REPORT>>>[ \t]*\r?$`)

func capUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
func ExtractVerdict(output string) HandoffVerdict {
	c := handoffCandidates(output)
	for i := len(c) - 1; i >= 0; i-- {
		m := verdictLine.FindAllStringSubmatch(c[i], -1)
		if len(m) > 0 {
			return HandoffVerdict(m[len(m)-1][1])
		}
	}
	return ""
}
func ExtractHandoff(output string) Handoff {
	h := Handoff{Verdict: ExtractVerdict(output)}
	c := handoffCandidates(output)
	for i := len(c) - 1; i >= 0; i-- {
		matches := statusLine.FindAllStringSubmatchIndex(c[i], -1)
		if len(matches) == 0 {
			continue
		}
		m := matches[len(matches)-1]
		h.Status = HandoffStatus(c[i][m[2]:m[3]])
		tail := c[i][m[1]:]
		if end := strings.IndexByte(tail, '\n'); end >= 0 {
			tail = tail[end+1:]
			if loc := summaryLine.FindStringIndex(tail); loc != nil {
				h.Summary = capUTF8(strings.Join(strings.Fields(tail[loc[1]:]), " "), MaxSummaryBytes)
			}
		}
		return h
	}
	return h
}
func ExtractReport(output string) string {
	c := handoffCandidates(output)
	for i := len(c) - 1; i >= 0; i-- {
		m := reportBlock.FindAllStringSubmatch(c[i], -1)
		if len(m) > 0 {
			return capUTF8(m[len(m)-1][1], MaxReportBytes)
		}
	}
	return ExtractHandoff(output).Summary
}

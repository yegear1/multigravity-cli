package agent

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	idleConfirmTicks    = 3
	idleConfirmDuration = 500 * time.Millisecond

	quotaScanLines   = 12
	blockedScanLines = 8
	workingScanLines = 6
	idleScanLines    = 4
)

var (
	// quotaExhaustedRe matches API quota/rate-limit exhaustion indicators.
	quotaExhaustedRe = regexp.MustCompile(`(?i)\b(resource_exhausted|quota\s+exceeded|out\s+of\s+quota|rate\s+limit\s+exceeded|quota\s+limit|rate[- ]limit(?:ed)?|too\s+many\s+requests)\b`)
	quota429Re       = regexp.MustCompile(`(?i)(?:http(?:/\d\.\d)?\s+429|status(?:\s+code)?[:\s=]+429|error[^\n]{0,24}\b429\b|\b429\s+too\s+many|\(429\)|\[429\]|code[:\s=]+429|^\s*429\s*$)`)

	// blockedApproveRe matches standalone approval prompts.
	blockedApproveRe = regexp.MustCompile(`(?i)\bapprove\b`)

	// brailleSpinnerRunes contains the Unicode braille dots used by CLI spinners.
	brailleSpinnerRunes = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
)

// StateTransition describes the outcome of classifying a PTY output sample.
type StateTransition struct {
	State   AttentionState
	Reason  string
	Changed bool
}

// StateClassifier derives an agent's semantic AttentionState from terminal output
// using Herdr-inspired priority rules and anti-flicker idle hysteresis.
type StateClassifier struct {
	state             AttentionState
	reason            string
	nowFn             func() time.Time
	lastWorkingAt     time.Time
	pendingIdleTicks  int
	pendingIdleActive bool
	seen              bool
}

// NewStateClassifier creates a classifier with an optional injectable clock.
func NewStateClassifier(nowFn func() time.Time) *StateClassifier {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &StateClassifier{
		state: AttentionIdle,
		nowFn: nowFn,
		seen:  true,
	}
}

// State returns the current classified AttentionState.
func (c *StateClassifier) State() AttentionState {
	return c.state
}

// Reason returns the human-readable reason for the current state.
func (c *StateClassifier) Reason() string {
	return c.reason
}

// PendingIdleConfirmation reports whether the classifier is holding in working
// state awaiting hysteresis confirmation before transitioning to done/idle.
func (c *StateClassifier) PendingIdleConfirmation() bool {
	return c.pendingIdleActive
}

// MarkSeen clears the unseen completion flag; if the state is done, it transitions to idle.
func (c *StateClassifier) MarkSeen() {
	c.seen = true
	if c.state == AttentionDone {
		c.state = AttentionIdle
		c.reason = "seen"
	}
}

// MarkExited records process termination as a sticky terminal state.
func (c *StateClassifier) MarkExited() StateTransition {
	prev := c.state
	c.state = AttentionExited
	c.reason = "process exited"
	c.pendingIdleActive = false
	c.pendingIdleTicks = 0
	return StateTransition{
		State:   c.state,
		Reason:  c.reason,
		Changed: prev != c.state,
	}
}

// Classify inspects raw PTY output bytes and advances the state machine.
func (c *StateClassifier) Classify(raw []byte) StateTransition {
	if c.state == AttentionExited {
		return StateTransition{State: c.state, Reason: c.reason, Changed: false}
	}

	clean := StripANSI(raw)
	allLines := nonEmptyLines(clean)
	if len(allLines) == 0 {
		return StateTransition{State: c.state, Reason: c.reason, Changed: false}
	}

	now := c.nowFn()

	// Priority 1: quota_exhausted
	if reason, ok := matchQuotaExhausted(tailLines(allLines, quotaScanLines)); ok {
		return c.transition(AttentionQuotaExhausted, reason)
	}

	// Priority 2: blocked (interactive permission/choice/trust prompts)
	if reason, ok := matchBlocked(tailLines(allLines, blockedScanLines)); ok {
		return c.transition(AttentionBlocked, reason)
	}

	// Priority 3: working vs Priority 4: idle / done
	workingLines := tailLines(allLines, workingScanLines)
	idleLines := tailLines(allLines, idleScanLines)

	workIdx, workReason, workStrong, hasWorking := matchWorking(workingLines)
	idleIdx, idleReason, isHelpFooter, hasIdleChrome := matchIdleChrome(idleLines)

	// Convert indices into allLines coordinates so we can compare recency.
	workAbsIdx := -1
	if hasWorking {
		workAbsIdx = len(allLines) - len(workingLines) + workIdx
	}
	idleAbsIdx := -1
	if hasIdleChrome {
		idleAbsIdx = len(allLines) - len(idleLines) + idleIdx
	}

	// An explicit prompt line strictly below a non-cancel working mention (e.g.
	// prose "Thinking about..." above "> ") means the prompt is ready again.
	promptSupersedesWorking := hasIdleChrome && !isHelpFooter && idleAbsIdx > workAbsIdx && !workStrong
	if hasWorking && !promptSupersedesWorking {
		c.lastWorkingAt = now
		c.pendingIdleActive = false
		c.pendingIdleTicks = 0
		c.seen = false
		return c.transition(AttentionWorking, workReason)
	}

	if c.state == AttentionWorking {
		if hasIdleChrome {
			c.pendingIdleActive = false
			c.pendingIdleTicks = 0
			c.seen = false
			return c.transition(AttentionDone, idleReason)
		}

		c.pendingIdleActive = true
		c.pendingIdleTicks++
		elapsed := time.Duration(0)
		if !c.lastWorkingAt.IsZero() {
			elapsed = now.Sub(c.lastWorkingAt)
		}

		if c.pendingIdleTicks >= idleConfirmTicks || elapsed >= idleConfirmDuration {
			c.pendingIdleActive = false
			c.pendingIdleTicks = 0
			c.seen = false
			return c.transition(AttentionDone, "idle confirmed")
		}

		return StateTransition{State: c.state, Reason: c.reason, Changed: false}
	}

	if hasIdleChrome {
		if c.state == AttentionDone && !c.seen {
			return StateTransition{State: c.state, Reason: c.reason, Changed: false}
		}
		return c.transition(AttentionIdle, idleReason)
	}

	return StateTransition{State: c.state, Reason: c.reason, Changed: false}
}

func (c *StateClassifier) transition(next AttentionState, reason string) StateTransition {
	changed := c.state != next
	c.state = next
	c.reason = reason
	if next != AttentionWorking {
		c.pendingIdleActive = false
		c.pendingIdleTicks = 0
	}
	return StateTransition{
		State:   c.state,
		Reason:  c.reason,
		Changed: changed,
	}
}

// StripANSI removes ANSI escape sequences (CSI/OSC/SGR) and resolves carriage-return
// overwrites into clean, newline-delimited bottom text lines.
func StripANSI(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}

	var lines []string
	var cur []rune
	crPending := false

	flushLine := func() {
		line := strings.TrimRight(string(cur), " \t")
		lines = append(lines, line)
		cur = cur[:0]
		crPending = false
	}

	i := 0
	n := len(raw)
	for i < n {
		b := raw[i]

		// Handle ESC sequences
		if b == 0x1b {
			if i+1 >= n {
				break
			}
			next := raw[i+1]
			switch next {
			case '[': // CSI: ESC [ params intermediates final
				j := i + 2
				for j < n && raw[j] >= 0x30 && raw[j] <= 0x3f {
					j++
				}
				for j < n && raw[j] >= 0x20 && raw[j] <= 0x2f {
					j++
				}
				if j < n && raw[j] >= 0x40 && raw[j] <= 0x7e {
					final := raw[j]
					params := string(raw[i+2 : j])
					switch final {
					case 'H', 'f': // Cursor positioning separates lines cleanly
						if len(cur) > 0 {
							flushLine()
						}
					case 'J': // Erase display
						if params == "2" || params == "3" {
							if len(cur) > 0 {
								flushLine()
							}
						}
					case 'K': // Erase line
						if params == "2" {
							cur = cur[:0]
							crPending = false
						}
					}
					i = j + 1
					continue
				}
				i = j
				continue

			case ']': // OSC: ESC ] ... (BEL or ST)
				j := i + 2
				for j < n {
					if raw[j] == 0x07 { // BEL
						j++
						break
					}
					if raw[j] == 0x1b && j+1 < n && raw[j+1] == '\\' { // ST
						j += 2
						break
					}
					j++
				}
				i = j
				continue

			case '(', ')', '#', '%', '*', '+', '-', '/': // 3-byte designator escapes
				if i+2 < n {
					i += 3
				} else {
					i = n
				}
				continue

			default: // 2-byte escape sequence
				i += 2
				continue
			}
		}

		// Handle CRLF and CR overwrites
		if b == '\r' {
			if i+1 < n && raw[i+1] == '\n' {
				flushLine()
				i += 2
				continue
			}
			crPending = true
			i++
			continue
		}

		if b == '\n' {
			flushLine()
			i++
			continue
		}

		if b == '\t' {
			if crPending {
				cur = cur[:0]
				crPending = false
			}
			cur = append(cur, '\t')
			i++
			continue
		}

		// Drop other ASCII control characters
		if b < 0x20 || b == 0x7f {
			i++
			continue
		}

		r, size := utf8.DecodeRune(raw[i:])
		if crPending {
			cur = cur[:0]
			crPending = false
		}
		cur = append(cur, r)
		i += size
	}

	if len(cur) > 0 {
		flushLine()
	}

	// Filter trailing/leading blank lines while keeping clean lines.
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}

	return strings.Join(lines[start:end], "\n")
}

func nonEmptyLines(s string) []string {
	if s == "" {
		return nil
	}
	rawLines := strings.Split(s, "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func tailLines(lines []string, max int) []string {
	if max <= 0 || len(lines) <= max {
		return lines
	}
	return lines[len(lines)-max:]
}

func matchQuotaExhausted(lines []string) (string, bool) {
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if m := quotaExhaustedRe.FindString(line); m != "" {
			return "quota exhausted: " + strings.ToLower(m), true
		}
		if quota429Re.MatchString(line) {
			return "quota exhausted: HTTP 429", true
		}
	}
	return "", false
}

func matchBlocked(lines []string) (string, bool) {
	joined := strings.ToLower(strings.Join(lines, "\n"))

	phrases := []struct {
		pattern string
		reason  string
	}{
		{"allow once", "permission prompt: allow once"},
		{"always allow", "permission prompt: always allow"},
		{"do you trust", "trust prompt"},
		{"proceed?", "confirmation prompt: proceed?"},
		{"[y/n]", "confirmation prompt: [y/n]"},
		{"press enter to confirm", "confirmation prompt: press enter"},
		{"select an option", "choice prompt: select an option"},
	}

	for _, p := range phrases {
		if strings.Contains(joined, p.pattern) {
			return p.reason, true
		}
	}

	if strings.Contains(joined, "↑/↓ to navigate") && strings.Contains(joined, "enter to select") {
		return "choice prompt: navigate and select", true
	}

	if blockedApproveRe.MatchString(joined) {
		return "permission prompt: approve", true
	}

	return "", false
}

func matchWorking(lines []string) (idx int, reason string, strong bool, ok bool) {
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		lower := strings.ToLower(line)

		if strings.Contains(lower, "esc to cancel") {
			return i, "esc to cancel", true, true
		}
		if strings.Contains(lower, "ctrl+c to cancel") {
			return i, "ctrl+c to cancel", true, true
		}
		if strings.ContainsAny(line, brailleSpinnerRunes) {
			return i, "spinner active", true, true
		}
		if strings.Contains(lower, "working...") {
			return i, "working...", true, true
		}
		if strings.Contains(lower, "thinking") {
			return i, "thinking", false, true
		}
		if strings.Contains(lower, "running ") {
			return i, "running command", false, true
		}
	}
	return -1, "", false, false
}

func matchIdleChrome(lines []string) (idx int, reason string, isHelpFooter bool, ok bool) {
	for i := len(lines) - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		lower := strings.ToLower(trimmed)

		if strings.HasPrefix(trimmed, "> ") || trimmed == ">" {
			return i, "prompt ready", false, true
		}
		if strings.HasPrefix(trimmed, "❯") {
			return i, "prompt ready", false, true
		}
		if strings.Contains(lower, "type your message") {
			return i, "prompt ready: type your message", false, true
		}
		if strings.Contains(lower, "ask antigravity") {
			return i, "prompt ready: ask antigravity", false, true
		}
		if strings.Contains(lower, "/? for help") {
			return i, "prompt ready: help footer", true, true
		}
	}
	return -1, "", false, false
}

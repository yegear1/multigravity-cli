package swarm

import (
	"sort"
	"strings"
	"unicode"
)

// ParsedMentions holds extracted @name mentions, @all flag, and @#channel references from text.
type ParsedMentions struct {
	Mentions        []string
	All             bool
	ChannelMentions []string
}

func isNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

func isChannelSyntaxValid(lower string) bool {
	return channelNameRe.MatchString(lower)
}

// ParseMentions extracts Unicode-safe word-boundary @name mentions, @all, and @#channel references.
// Returned slices are non-nil, lowercased, and deduplicated in first-appearance order.
func ParseMentions(text string) ParsedMentions {
	result := ParsedMentions{
		Mentions:        []string{},
		ChannelMentions: []string{},
	}
	runes := []rune(text)
	seenMembers := make(map[string]bool)
	seenChannels := make(map[string]bool)

	for i := 0; i < len(runes); i++ {
		if runes[i] != '@' {
			continue
		}
		if i > 0 && isNameRune(runes[i-1]) {
			continue
		}
		if i+1 >= len(runes) {
			continue
		}

		// Channel mention: @#channel
		if runes[i+1] == '#' {
			j := i + 2
			for j < len(runes) && isNameRune(runes[j]) {
				j++
			}
			if j > i+2 {
				raw := strings.ToLower(string(runes[i+2 : j]))
				if isChannelSyntaxValid(raw) && !seenChannels[raw] {
					seenChannels[raw] = true
					result.ChannelMentions = append(result.ChannelMentions, raw)
				}
			}
			i = j - 1
			continue
		}

		// Member mention or @all
		j := i + 1
		for j < len(runes) && isNameRune(runes[j]) {
			j++
		}
		if j > i+1 {
			token := strings.ToLower(string(runes[i+1 : j]))
			if token == "all" {
				result.All = true
			} else if !seenMembers[token] {
				seenMembers[token] = true
				result.Mentions = append(result.Mentions, token)
			}
			i = j - 1
		}
	}

	return result
}

// ExtractChannelMentions extracts unique lowercased @#channel references in first-appearance order.
// Valid channel syntax including "main" is returned; callers resolving wakeups must ignore "main".
func ExtractChannelMentions(text string) []string {
	return ParseMentions(text).ChannelMentions
}

// CopyPrefix returns the base prefix when memberName matches "<prefix>-<digits>" (e.g., "parser-1" -> "parser").
// Returns "" if memberName does not have a trailing numeric copy suffix.
func CopyPrefix(memberName string) string {
	idx := strings.LastIndexByte(memberName, '-')
	if idx <= 0 || idx == len(memberName)-1 {
		return ""
	}
	suffix := memberName[idx+1:]
	for i := 0; i < len(suffix); i++ {
		if suffix[i] < '0' || suffix[i] > '9' {
			return ""
		}
	}
	return strings.ToLower(memberName[:idx])
}

// DirectlyMentioned reports whether msg.Mentions matches memberName exactly or via its copy prefix.
func DirectlyMentioned(memberName string, msg BoardMessage) bool {
	prefix := CopyPrefix(memberName)
	for _, m := range msg.Mentions {
		if strings.EqualFold(m, memberName) {
			return true
		}
		if prefix != "" && strings.EqualFold(m, prefix) {
			return true
		}
	}
	return false
}

// DefaultChannels returns the default channel subscription list for a member role.
// Coordinators and monitors default to ["*"]; all other roles default to [] (main only).
func DefaultChannels(role MemberRole) []string {
	if role == RoleCoordinator || role == RoleMonitor {
		return []string{AllChannels}
	}
	return []string{}
}

// EffectiveChannels returns stored channel subscriptions, or role defaults when stored is nil.
func EffectiveChannels(role MemberRole, stored []string) []string {
	if stored == nil {
		return DefaultChannels(role)
	}
	return cloneStrings(stored)
}

func cloneStrings(src []string) []string {
	if src == nil {
		return []string{}
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}

func containsChannel(channels []string, target string) bool {
	for _, ch := range channels {
		if strings.EqualFold(ch, target) {
			return true
		}
	}
	return false
}

func hasChannelOrWildcard(channels []string, target string) bool {
	for _, ch := range channels {
		if ch == AllChannels || strings.EqualFold(ch, target) {
			return true
		}
	}
	return false
}

func isMentionableChannelName(ch string) bool {
	lower := strings.ToLower(ch)
	return lower != "" && lower != MainChannel && lower != AllChannels && !reservedChannels[lower]
}

// ChannelRegistry rebuilds the channel registry strictly by replaying control messages in order.
func ChannelRegistry(msgs []BoardMessage) []Channel {
	var out []Channel
	indexByLower := make(map[string]int)

	for _, msg := range msgs {
		if msg.Kind != KindControl || msg.Control == nil {
			continue
		}
		chName := strings.ToLower(msg.Control.Channel)
		if chName == "" {
			continue
		}
		switch msg.Control.Op {
		case ControlOpCreate:
			if ValidateChannelName(chName) != nil {
				continue
			}
			if _, exists := indexByLower[chName]; !exists {
				indexByLower[chName] = len(out)
				out = append(out, Channel{
					Name:      chName,
					Topic:     msg.Control.Topic,
					CreatedBy: msg.Agent,
					Archived:  false,
				})
			}
		case ControlOpArchive:
			if idx, exists := indexByLower[chName]; exists {
				out[idx].Archived = true
			}
		}
	}
	if out == nil {
		return []Channel{}
	}
	return out
}

func lookupPrevChannels(ctrl *ControlPayload, name string) ([]string, bool) {
	if ctrl == nil || ctrl.Prev == nil {
		return nil, false
	}
	if prev, ok := ctrl.Prev[name]; ok {
		return cloneStrings(prev), true
	}
	for k, prev := range ctrl.Prev {
		if strings.EqualFold(k, name) {
			return cloneStrings(prev), true
		}
	}
	return nil, false
}

func listContainsFold(items []string, target string) bool {
	for _, it := range items {
		if strings.EqualFold(it, target) {
			return true
		}
	}
	return false
}

func removeChannelFold(items []string, target string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if !strings.EqualFold(it, target) {
			out = append(out, it)
		}
	}
	return out
}

// ChannelsAt resolves member name's historical channel subscription slice at each message in msgs
// by replaying control.prev backwards from current.
func ChannelsAt(name string, current []string, msgs []BoardMessage) [][]string {
	out := make([][]string, len(msgs))
	state := cloneStrings(current)

	for i := len(msgs) - 1; i >= 0; i-- {
		out[i] = cloneStrings(state)
		msg := msgs[i]
		if msg.Kind != KindControl || msg.Control == nil {
			continue
		}
		if prev, ok := lookupPrevChannels(msg.Control, name); ok {
			state = prev
			continue
		}
		if listContainsFold(msg.Control.Members, name) && msg.Control.Channel != "" {
			switch msg.Control.Op {
			case ControlOpSubscribe:
				state = removeChannelFold(state, msg.Control.Channel)
			case ControlOpUnsubscribe:
				if !containsChannel(state, msg.Control.Channel) {
					state = append(state, strings.ToLower(msg.Control.Channel))
				}
			}
		}
	}

	return out
}

// ActiveAt returns, for each message index in msgs, a predicate reporting whether a channel name
// was created and not yet archived as of that message.
func ActiveAt(registry []Channel, msgs []BoardMessage) []func(string) bool {
	out := make([]func(string) bool, len(msgs))
	if len(msgs) == 0 {
		return out
	}

	hasCreate := make(map[string]bool)
	hasArchive := make(map[string]bool)
	for _, msg := range msgs {
		if msg.Kind != KindControl || msg.Control == nil {
			continue
		}
		ch := strings.ToLower(msg.Control.Channel)
		switch msg.Control.Op {
		case ControlOpCreate:
			hasCreate[ch] = true
		case ControlOpArchive:
			hasArchive[ch] = true
		}
	}

	state := make(map[string]bool, len(registry))
	for _, ch := range registry {
		lower := strings.ToLower(ch.Name)
		if !isMentionableChannelName(lower) {
			continue
		}
		if hasCreate[lower] {
			continue
		}
		if !ch.Archived || hasArchive[lower] {
			state[lower] = true
		}
	}

	for i, msg := range msgs {
		if msg.Kind == KindControl && msg.Control != nil {
			ch := strings.ToLower(msg.Control.Channel)
			if isMentionableChannelName(ch) {
				switch msg.Control.Op {
				case ControlOpCreate:
					state[ch] = true
				case ControlOpArchive:
					state[ch] = false
				}
			}
		}
		snapshot := make(map[string]bool, len(state))
		for k, v := range state {
			if v {
				snapshot[k] = true
			}
		}
		out[i] = func(channel string) bool {
			lower := strings.ToLower(channel)
			if !isMentionableChannelName(lower) {
				return false
			}
			return snapshot[lower]
		}
	}

	return out
}

// SeesMessage reports whether member name with effectiveSet channels can see msg under active.
func SeesMessage(name string, effectiveSet []string, msg BoardMessage, active func(string) bool) bool {
	if msg.Channel == "" || strings.EqualFold(msg.Channel, MainChannel) {
		return true
	}
	if strings.EqualFold(msg.Agent, name) {
		return true
	}
	if hasChannelOrWildcard(effectiveSet, msg.Channel) {
		return true
	}
	if msg.All || DirectlyMentioned(name, msg) {
		return true
	}
	if active != nil {
		for _, ch := range msg.ChannelMentions {
			if !isMentionableChannelName(ch) {
				continue
			}
			if active(ch) && containsChannel(effectiveSet, ch) {
				return true
			}
		}
	}
	return false
}

// CountsUnread reports whether msg contributes to unread counts. Control messages do not.
func CountsUnread(msg BoardMessage) bool {
	return msg.Kind != KindControl
}

// VisibleUnreadCount returns the count of unread messages after lastReadSeq visible to name.
func VisibleUnreadCount(name string, role MemberRole, current []string, msgs []BoardMessage, lastReadSeq int, registry []Channel) int {
	if len(msgs) == 0 {
		return 0
	}
	effective := EffectiveChannels(role, current)
	chAt := ChannelsAt(name, effective, msgs)
	activeAt := ActiveAt(registry, msgs)

	count := 0
	for i, msg := range msgs {
		if msg.Seq <= lastReadSeq {
			continue
		}
		if !CountsUnread(msg) {
			continue
		}
		if strings.EqualFold(msg.Agent, name) {
			continue
		}
		if SeesMessage(name, chAt[i], msg, activeAt[i]) {
			count++
		}
	}
	return count
}

func activeFromRegistry(registry []Channel) func(string) bool {
	active := make(map[string]bool, len(registry))
	for _, ch := range registry {
		lower := strings.ToLower(ch.Name)
		if isMentionableChannelName(lower) && !ch.Archived {
			active[lower] = true
		}
	}
	return func(channel string) bool {
		lower := strings.ToLower(channel)
		if !isMentionableChannelName(lower) {
			return false
		}
		return active[lower]
	}
}

// ResolveWakeTargets returns sorted unique non-killed member names (excluding sender)
// that should be woken by msg. Control messages never wake members, and @#main never wakes.
func ResolveWakeTargets(roster *Roster, msg BoardMessage, registry []Channel) []string {
	if roster == nil || msg.Kind == KindControl {
		return []string{}
	}

	reg := registry
	if reg == nil {
		reg = roster.Channels
	}
	isActive := activeFromRegistry(reg)

	seen := make(map[string]bool)
	targets := make([]string, 0)

	for _, m := range roster.Members {
		if m == nil || m.Killed || m.State == StateKilled {
			continue
		}
		if strings.EqualFold(m.Name, msg.Agent) {
			continue
		}

		eff := EffectiveChannels(m.Role, m.Channels)
		wake := false

		if msg.All || DirectlyMentioned(m.Name, msg) {
			wake = true
		}

		if !wake {
			for _, ch := range msg.ChannelMentions {
				if !isMentionableChannelName(ch) {
					continue
				}
				if isActive(ch) && containsChannel(eff, ch) {
					wake = true
					break
				}
			}
		}

		if !wake && m.WakeMode == WakeAnything {
			if msg.Channel == "" || strings.EqualFold(msg.Channel, MainChannel) || hasChannelOrWildcard(eff, msg.Channel) {
				wake = true
			}
		}

		if wake && !seen[m.Name] {
			seen[m.Name] = true
			targets = append(targets, m.Name)
		}
	}

	sort.Strings(targets)
	return targets
}

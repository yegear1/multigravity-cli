package swarm

import (
	"reflect"
	"testing"
)

func TestParseMentions(t *testing.T) {
	tests := []struct {
		name            string
		text            string
		wantMentions    []string
		wantAll         bool
		wantChannelRefs []string
	}{
		{
			name:            "simple mention",
			text:            "@verifier [done] tests pass",
			wantMentions:    []string{"verifier"},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
		{
			name:            "case insensitive dedup preserves first appearance",
			text:            "@Bob and @alice then @BOB and @ALICE",
			wantMentions:    []string{"bob", "alice"},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
		{
			name:            "word boundary ignores email and unicode letter prefix",
			text:            "user@bob café@alice — (@carol), @dave!",
			wantMentions:    []string{"carol", "dave"},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
		{
			name:            "unicode name rune works with prefix boundary",
			text:            "你好@foo @αβγ",
			wantMentions:    []string{"αβγ"},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
		{
			name:            "all mention sets flag without adding to mentions",
			text:            "@ALL pause edits; ping @parser",
			wantMentions:    []string{"parser"},
			wantAll:         true,
			wantChannelRefs: []string{},
		},
		{
			name:            "all with suffix does not trigger all",
			text:            "@all-hands @all_workers",
			wantMentions:    []string{"all-hands", "all_workers"},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
		{
			name:            "channel mentions extracted unique lowercased including main",
			text:            "@#Parser check @#ui-v2 and @#parser and @#Main",
			wantMentions:    []string{},
			wantAll:         false,
			wantChannelRefs: []string{"parser", "ui-v2", "main"},
		},
		{
			name:            "invalid channel mention ignored due to underscore boundary",
			text:            "@#parser_extra @#123bad @#valid-1",
			wantMentions:    []string{},
			wantAll:         false,
			wantChannelRefs: []string{"valid-1"},
		},
		{
			name:            "mixed member, all, and channel mentions",
			text:            "@parser-1 @#backend @all check",
			wantMentions:    []string{"parser-1"},
			wantAll:         true,
			wantChannelRefs: []string{"backend"},
		},
		{
			name:            "trailing bare at sign ignored",
			text:            "ping @ or @#",
			wantMentions:    []string{},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
		{
			name:            "underscore and hyphen word boundaries before at sign",
			text:            "foo_@a bar-@b 123@c (@d)",
			wantMentions:    []string{"d"},
			wantAll:         false,
			wantChannelRefs: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseMentions(tt.text)
			if !reflect.DeepEqual(got.Mentions, tt.wantMentions) {
				t.Errorf("Mentions = %v, want %v", got.Mentions, tt.wantMentions)
			}
			if got.All != tt.wantAll {
				t.Errorf("All = %v, want %v", got.All, tt.wantAll)
			}
			if !reflect.DeepEqual(got.ChannelMentions, tt.wantChannelRefs) {
				t.Errorf("ChannelMentions = %v, want %v", got.ChannelMentions, tt.wantChannelRefs)
			}
			if gotCh := ExtractChannelMentions(tt.text); !reflect.DeepEqual(gotCh, tt.wantChannelRefs) {
				t.Errorf("ExtractChannelMentions = %v, want %v", gotCh, tt.wantChannelRefs)
			}
		})
	}
}

func TestCopyPrefixAndDirectlyMentioned(t *testing.T) {
	tests := []struct {
		member string
		prefix string
	}{
		{"parser-1", "parser"},
		{"parser-12", "parser"},
		{"my-worker-3", "my-worker"},
		{"parser-a", ""},
		{"parser-", ""},
		{"-1", ""},
		{"parser", ""},
	}
	for _, tt := range tests {
		if got := CopyPrefix(tt.member); got != tt.prefix {
			t.Errorf("CopyPrefix(%q) = %q, want %q", tt.member, got, tt.prefix)
		}
	}

	msgPrefix := BoardMessage{Mentions: []string{"parser"}}
	if !DirectlyMentioned("parser-1", msgPrefix) {
		t.Errorf("expected parser-1 to match @parser")
	}
	if DirectlyMentioned("parser-a", msgPrefix) {
		t.Errorf("expected parser-a NOT to match @parser")
	}

	msgSpecific := BoardMessage{Mentions: []string{"parser-2"}}
	if DirectlyMentioned("parser-1", msgSpecific) {
		t.Errorf("expected parser-1 NOT to match @parser-2")
	}
	if !DirectlyMentioned("parser-2", msgSpecific) {
		t.Errorf("expected parser-2 to match @parser-2")
	}
}

func TestEffectiveChannels(t *testing.T) {
	if got := EffectiveChannels(RoleCoordinator, nil); !reflect.DeepEqual(got, []string{AllChannels}) {
		t.Errorf("coordinator default = %v, want [*]", got)
	}
	if got := EffectiveChannels(RoleMonitor, nil); !reflect.DeepEqual(got, []string{AllChannels}) {
		t.Errorf("monitor default = %v, want [*]", got)
	}
	if got := EffectiveChannels(RoleWorker, nil); !reflect.DeepEqual(got, []string{}) {
		t.Errorf("worker default = %v, want []", got)
	}
	if got := EffectiveChannels(RoleVerifier, nil); !reflect.DeepEqual(got, []string{}) {
		t.Errorf("verifier default = %v, want []", got)
	}
	if got := EffectiveChannels(RoleCoordinator, []string{}); !reflect.DeepEqual(got, []string{}) {
		t.Errorf("explicit empty coordinator channels = %v, want []", got)
	}
}

func TestHistoricalVisibilityAndUnreadCount(t *testing.T) {
	msgs := []BoardMessage{
		{Seq: 1, Agent: "coordinator", Channel: MainChannel, Kind: KindControl, Control: &ControlPayload{Op: ControlOpCreate, Channel: "parser", Topic: "lexer"}},
		{Seq: 2, Agent: "alice", Channel: "parser", Kind: KindPost, Text: "early parser post"},
		{Seq: 3, Agent: "coordinator", Channel: MainChannel, Kind: KindControl, Control: &ControlPayload{Op: ControlOpSubscribe, Channel: "parser", Members: []string{"bob"}, Prev: map[string][]string{"bob": {}}, Next: map[string][]string{"bob": {"parser"}}}},
		{Seq: 4, Agent: "alice", Channel: "parser", Kind: KindPost, Text: "post while bob subscribed"},
		{Seq: 5, Agent: "alice", Channel: "ui", Kind: KindPost, Text: "@#parser cross-channel ping", ChannelMentions: []string{"parser"}},
		{Seq: 6, Agent: "coordinator", Channel: MainChannel, Kind: KindControl, Control: &ControlPayload{Op: ControlOpArchive, Channel: "parser"}},
		{Seq: 7, Agent: "alice", Channel: "ui", Kind: KindPost, Text: "@#parser after archive", ChannelMentions: []string{"parser"}},
		{Seq: 8, Agent: "coordinator", Channel: MainChannel, Kind: KindControl, Control: &ControlPayload{Op: ControlOpUnsubscribe, Channel: "parser", Members: []string{"bob"}, Prev: map[string][]string{"bob": {"parser"}}, Next: map[string][]string{"bob": {}}}},
		{Seq: 9, Agent: "alice", Channel: "parser", Kind: KindPost, Text: "after bob unsubscribed"},
		{Seq: 10, Agent: "alice", Channel: MainChannel, Kind: KindPost, Text: "main broadcast"},
		{Seq: 11, Agent: "bob", Channel: MainChannel, Kind: KindPost, Text: "bob own post"},
		{Seq: 12, Agent: "alice", Channel: "ui", Kind: KindPost, Text: "@#main ignored", ChannelMentions: []string{"main"}},
	}

	registry := ChannelRegistry(msgs)
	if len(registry) != 1 || registry[0].Name != "parser" || !registry[0].Archived {
		t.Fatalf("unexpected registry: %+v", registry)
	}

	// Bob is currently unsubscribed ([]).
	chAt := ChannelsAt("bob", []string{}, msgs)
	wantBobCh := [][]string{
		{},         // seq 1
		{},         // seq 2
		{"parser"}, // seq 3 (post-subscribe)
		{"parser"}, // seq 4
		{"parser"}, // seq 5
		{"parser"}, // seq 6
		{"parser"}, // seq 7
		{},         // seq 8 (post-unsubscribe)
		{},         // seq 9
		{},         // seq 10
		{},         // seq 11
		{},         // seq 12
	}
	if !reflect.DeepEqual(chAt, wantBobCh) {
		t.Fatalf("ChannelsAt(bob) = %v, want %v", chAt, wantBobCh)
	}

	activeAt := ActiveAt(registry, msgs)
	wantActive := []bool{true, true, true, true, true, false, false, false, false, false, false, false}
	for i, want := range wantActive {
		if got := activeAt[i]("parser"); got != want {
			t.Errorf("activeAt[%d](\"parser\") = %v, want %v", i, got, want)
		}
		if activeAt[i]("main") {
			t.Errorf("activeAt[%d](\"main\") must be false", i)
		}
	}

	// Check visibility per message for bob.
	wantVisible := []bool{
		true,  // 1: control on main
		false, // 2: parser before bob subscribed
		true,  // 3: control on main
		true,  // 4: parser while bob subscribed
		true,  // 5: ui post mentioning active @#parser while bob subscribed
		true,  // 6: archive control on main
		false, // 7: ui post mentioning archived @#parser
		true,  // 8: unsubscribe control on main
		false, // 9: parser after bob unsubscribed
		true,  // 10: main broadcast
		true,  // 11: bob own post
		false, // 12: ui post mentioning @#main (never grants visibility)
	}
	for i, want := range wantVisible {
		if got := SeesMessage("bob", chAt[i], msgs[i], activeAt[i]); got != want {
			t.Errorf("seq %d SeesMessage(bob) = %v, want %v", msgs[i].Seq, got, want)
		}
	}

	// Unread count after seq 0: seq 4, 5, 10 (control messages and bob's own post excluded) = 3.
	if got := VisibleUnreadCount("bob", RoleWorker, []string{}, msgs, 0, registry); got != 3 {
		t.Errorf("VisibleUnreadCount(bob, 0) = %d, want 3", got)
	}
	// After seq 4: seq 5 and seq 10 = 2.
	if got := VisibleUnreadCount("bob", RoleWorker, []string{}, msgs, 4, registry); got != 2 {
		t.Errorf("VisibleUnreadCount(bob, 4) = %d, want 2", got)
	}
}

func TestActiveAtPreExistingChannelAndNotYetCreated(t *testing.T) {
	registry := []Channel{
		{Name: "legacy", Archived: false},
		{Name: "ui", Archived: true},
	}
	msgs := []BoardMessage{
		{Seq: 1, Agent: "a", Channel: MainChannel, Kind: KindPost, Text: "before create"},
		{Seq: 2, Agent: "coordinator", Channel: MainChannel, Kind: KindControl, Control: &ControlPayload{Op: ControlOpCreate, Channel: "fresh"}},
		{Seq: 3, Agent: "a", Channel: MainChannel, Kind: KindPost, Text: "after create"},
		{Seq: 4, Agent: "coordinator", Channel: MainChannel, Kind: KindControl, Control: &ControlPayload{Op: ControlOpArchive, Channel: "fresh"}},
	}
	activeAt := ActiveAt(registry, msgs)
	if !activeAt[0]("legacy") {
		t.Errorf("legacy should be active at 0")
	}
	if activeAt[0]("ui") {
		t.Errorf("archived ui should not be active at 0")
	}
	if activeAt[0]("fresh") {
		t.Errorf("fresh should not be active before create")
	}
	if !activeAt[1]("fresh") || !activeAt[2]("fresh") {
		t.Errorf("fresh should be active at 1 and 2")
	}
	if activeAt[3]("fresh") {
		t.Errorf("fresh should not be active after archive")
	}
}

func TestResolveWakeTargets(t *testing.T) {
	roster := &Roster{
		Members: map[string]*Member{
			"coordinator": {Name: "coordinator", Role: RoleCoordinator, State: StateWaiting, WakeMode: WakeMentions, Channels: []string{AllChannels}},
			"monitor":     {Name: "monitor", Role: RoleMonitor, State: StateWaiting, WakeMode: WakeAnything, Channels: []string{AllChannels}},
			"parser-1":    {Name: "parser-1", Role: RoleWorker, State: StateWaiting, WakeMode: WakeMentions, Channels: []string{"parser"}},
			"parser-2":    {Name: "parser-2", Role: RoleWorker, State: StateWaiting, WakeMode: WakeMentions, Channels: []string{"parser"}},
			"ui":          {Name: "ui", Role: RoleWorker, State: StateWaiting, WakeMode: WakeAnything, Channels: []string{"ui"}},
			"dead":        {Name: "dead", Role: RoleWorker, State: StateKilled, WakeMode: WakeAnything, Channels: []string{"parser"}, Killed: true},
		},
	}
	registry := []Channel{
		{Name: "parser", Archived: false},
		{Name: "ui", Archived: true},
	}

	tests := []struct {
		name string
		msg  BoardMessage
		want []string
	}{
		{
			name: "control message never wakes anyone",
			msg:  BoardMessage{Agent: "coordinator", Channel: MainChannel, Kind: KindControl, All: true},
			want: []string{},
		},
		{
			name: "copy prefix wakes all matching copies plus anything-monitor",
			msg:  BoardMessage{Agent: "coordinator", Channel: MainChannel, Kind: KindPost, Mentions: []string{"parser"}},
			want: []string{"monitor", "parser-1", "parser-2", "ui"}, // ui wakes because it is WakeAnything on main
		},
		{
			name: "specific copy wakes only that copy not sibling",
			msg:  BoardMessage{Agent: "parser-1", Channel: "parser", Kind: KindPost, Mentions: []string{"parser-2"}},
			want: []string{"monitor", "parser-2"},
		},
		{
			name: "all wakes every non-killed member except sender",
			msg:  BoardMessage{Agent: "coordinator", Channel: MainChannel, Kind: KindPost, All: true},
			want: []string{"monitor", "parser-1", "parser-2", "ui"},
		},
		{
			name: "active channel mention wakes explicit subscribers not wildcard coordinator",
			msg:  BoardMessage{Agent: "coordinator", Channel: MainChannel, Kind: KindPost, ChannelMentions: []string{"parser"}},
			want: []string{"monitor", "parser-1", "parser-2", "ui"}, // ui wakes because it is WakeAnything on main
		},
		{
			name: "archived channel mention does not wake mention-mode subscribers",
			msg:  BoardMessage{Agent: "coordinator", Channel: MainChannel, Kind: KindPost, ChannelMentions: []string{"ui"}},
			want: []string{"monitor", "ui"}, // ui wakes only because it is WakeAnything on main!
		},
		{
			name: "archived channel mention from non-main does not wake ui",
			msg:  BoardMessage{Agent: "coordinator", Channel: "parser", Kind: KindPost, ChannelMentions: []string{"ui"}},
			want: []string{"monitor"},
		},
		{
			name: "main channel mention never wakes mention-mode workers",
			msg:  BoardMessage{Agent: "coordinator", Channel: "parser", Kind: KindPost, ChannelMentions: []string{"main"}},
			want: []string{"monitor"},
		},
		{
			name: "sender never wakes self even on WakeAnything and All",
			msg:  BoardMessage{Agent: "monitor", Channel: MainChannel, Kind: KindPost, All: true},
			want: []string{"coordinator", "parser-1", "parser-2", "ui"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveWakeTargets(roster, tt.msg, registry)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ResolveWakeTargets() = %v, want %v", got, tt.want)
			}
		})
	}
}

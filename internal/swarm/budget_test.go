package swarm

import (
	"strings"
	"testing"
)

func TestComputeBudgetUsage(t *testing.T) {
	tests := []struct {
		name       string
		roster     *Roster
		msgs       []BoardMessage
		wantTurns  map[string]int
		wantTokens int
		wantActive int
	}{
		{
			name:       "nil roster and empty messages",
			roster:     nil,
			msgs:       nil,
			wantTurns:  map[string]int{},
			wantTokens: 0,
			wantActive: 0,
		},
		{
			name: "excludes coordinator monitor system control and empty agent turns",
			roster: &Roster{
				Members: map[string]*Member{
					"coordinator": {Name: "coordinator", Role: RoleCoordinator, State: StateWorking},
					"monitor":     {Name: "monitor", Role: RoleMonitor, State: StateWaiting},
					"killed-bool": {Name: "killed-bool", Role: RoleWorker, State: StateWaiting, Killed: true},
					"killed-stat": {Name: "killed-stat", Role: RoleWorker, State: StateKilled},
					"nil-member":  nil,
					"worker-a":    {Name: "worker-a", Role: RoleWorker, State: StateWorking},
					"verifier-b":  {Name: "verifier-b", Role: RoleVerifier, State: StateWaiting},
				},
			},
			msgs: []BoardMessage{
				{Kind: KindPost, Agent: "Worker-A", Execution: &ExecutionMeta{TokensUsed: 120}},
				{Kind: KindPost, Agent: "  worker-a  ", Execution: &ExecutionMeta{TokensUsed: 80}},
				{Kind: KindPost, Agent: "coordinator", Execution: &ExecutionMeta{TokensUsed: 50}},
				{Kind: KindPost, Agent: "Monitor", Execution: &ExecutionMeta{TokensUsed: 25}},
				{Kind: KindSystem, Agent: "worker-a", Execution: &ExecutionMeta{TokensUsed: 10}},
				{Kind: KindControl, Agent: "worker-a"},
				{Kind: KindPost, Agent: "   ", Execution: &ExecutionMeta{TokensUsed: 5}},
				{Kind: KindPost, Agent: "verifier-b", Execution: &ExecutionMeta{TokensUsed: -10}},
				{Kind: KindPost, Agent: "verifier-b"},
			},
			wantTurns: map[string]int{
				"worker-a":   2,
				"verifier-b": 2,
			},
			wantTokens: 290,
			wantActive: 2,
		},
		{
			name: "empty roster map with zero tokens",
			roster: &Roster{
				Members: map[string]*Member{},
			},
			msgs: []BoardMessage{
				{Kind: KindPost, Agent: "solo"},
			},
			wantTurns: map[string]int{
				"solo": 1,
			},
			wantTokens: 0,
			wantActive: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeBudgetUsage(tc.roster, tc.msgs)
			if got.MemberTurns == nil {
				t.Fatal("expected non-nil MemberTurns map")
			}
			if got.TotalTokens != tc.wantTokens {
				t.Errorf("TotalTokens = %d, want %d", got.TotalTokens, tc.wantTokens)
			}
			if got.ActiveMembers != tc.wantActive {
				t.Errorf("ActiveMembers = %d, want %d", got.ActiveMembers, tc.wantActive)
			}
			if len(got.MemberTurns) != len(tc.wantTurns) {
				t.Fatalf("len(MemberTurns) = %d (%v), want %d (%v)", len(got.MemberTurns), got.MemberTurns, len(tc.wantTurns), tc.wantTurns)
			}
			for k, want := range tc.wantTurns {
				if got.MemberTurns[k] != want {
					t.Errorf("MemberTurns[%q] = %d, want %d", k, got.MemberTurns[k], want)
				}
			}
		})
	}
}

func TestCheckBudget(t *testing.T) {
	baseUsage := BudgetUsage{
		MemberTurns: map[string]int{
			"worker-a": 3,
			"worker-b": 1,
		},
		TotalTokens:   1000,
		ActiveMembers: 2,
	}

	tests := []struct {
		name           string
		cfg            BudgetConfig
		usage          BudgetUsage
		memberName     string
		wantBreach     string
		wantReasonPart string
	}{
		{
			name:       "unlimited zero config",
			cfg:        BudgetConfig{},
			usage:      baseUsage,
			memberName: "worker-a",
			wantBreach: "",
		},
		{
			name:       "within token and turn limits",
			cfg:        BudgetConfig{MaxTotalTokens: 1001, MaxTurnsPerMember: 4},
			usage:      baseUsage,
			memberName: "worker-a",
			wantBreach: "",
		},
		{
			name:           "token budget exact threshold",
			cfg:            BudgetConfig{MaxTotalTokens: 1000},
			usage:          baseUsage,
			memberName:     "worker-b",
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: "total token budget exceeded: 1000 >= 1000",
		},
		{
			name:           "token budget exceeded over threshold",
			cfg:            BudgetConfig{MaxTotalTokens: 500},
			usage:          baseUsage,
			memberName:     "",
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: "total token budget exceeded: 1000 >= 500",
		},
		{
			name:           "per-member turn breach exact threshold case-insensitive",
			cfg:            BudgetConfig{MaxTurnsPerMember: 3},
			usage:          baseUsage,
			memberName:     "  Worker-A ",
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: `turn budget exceeded: 3 >= 3`,
		},
		{
			name:           "per-member turn breach over threshold",
			cfg:            BudgetConfig{MaxTurnsPerMember: 2},
			usage:          baseUsage,
			memberName:     "worker-a",
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: `member "worker-a" turn budget exceeded: 3 >= 2`,
		},
		{
			name:       "other member unaffected by sibling turn count",
			cfg:        BudgetConfig{MaxTurnsPerMember: 3},
			usage:      baseUsage,
			memberName: "worker-b",
			wantBreach: "",
		},
		{
			name:       "empty memberName skips turn check",
			cfg:        BudgetConfig{MaxTurnsPerMember: 1},
			usage:      baseUsage,
			memberName: "",
			wantBreach: "",
		},
		{
			name:       "nil MemberTurns map is safe",
			cfg:        BudgetConfig{MaxTurnsPerMember: 1},
			usage:      BudgetUsage{TotalTokens: 10},
			memberName: "worker-a",
			wantBreach: "",
		},
		{
			name:           "token breach checked before member turn breach",
			cfg:            BudgetConfig{MaxTotalTokens: 1000, MaxTurnsPerMember: 1},
			usage:          baseUsage,
			memberName:     "worker-a",
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: "total token budget exceeded",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotBreach, gotReason := CheckBudget(tc.cfg, tc.usage, tc.memberName)
			if gotBreach != tc.wantBreach {
				t.Errorf("breachKind = %q, want %q (reason=%q)", gotBreach, tc.wantBreach, gotReason)
			}
			if tc.wantBreach == "" {
				if gotReason != "" {
					t.Errorf("expected empty reason when within budget, got %q", gotReason)
				}
				return
			}
			if tc.wantReasonPart != "" && !strings.Contains(gotReason, tc.wantReasonPart) {
				t.Errorf("reason = %q, want substring %q", gotReason, tc.wantReasonPart)
			}
		})
	}
}

func TestCheckMemberLimit(t *testing.T) {
	tests := []struct {
		name           string
		cfg            BudgetConfig
		usage          BudgetUsage
		wantBreach     string
		wantReasonPart string
	}{
		{
			name:       "unlimited zero max members",
			cfg:        BudgetConfig{},
			usage:      BudgetUsage{ActiveMembers: 10},
			wantBreach: "",
		},
		{
			name:       "below limit",
			cfg:        BudgetConfig{MaxMembers: 3},
			usage:      BudgetUsage{ActiveMembers: 2},
			wantBreach: "",
		},
		{
			name:           "exact limit",
			cfg:            BudgetConfig{MaxMembers: 3},
			usage:          BudgetUsage{ActiveMembers: 3},
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: "active member limit exceeded: 3 >= 3",
		},
		{
			name:           "over limit",
			cfg:            BudgetConfig{MaxMembers: 2},
			usage:          BudgetUsage{ActiveMembers: 5},
			wantBreach:     FailureBudgetExceeded,
			wantReasonPart: "active member limit exceeded: 5 >= 2",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotBreach, gotReason := CheckMemberLimit(tc.cfg, tc.usage)
			if gotBreach != tc.wantBreach {
				t.Errorf("breachKind = %q, want %q (reason=%q)", gotBreach, tc.wantBreach, gotReason)
			}
			if tc.wantBreach == "" {
				if gotReason != "" {
					t.Errorf("expected empty reason when within limit, got %q", gotReason)
				}
				return
			}
			if tc.wantReasonPart != "" && !strings.Contains(gotReason, tc.wantReasonPart) {
				t.Errorf("reason = %q, want substring %q", gotReason, tc.wantReasonPart)
			}
		})
	}
}

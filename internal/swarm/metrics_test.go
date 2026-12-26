package swarm

import (
	"math"
	"testing"
)

func assertFloatPtr(t *testing.T, label string, got *float64, want *float64) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s: got %v, want nil", label, *got)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s: got nil, want %v", label, *want)
	}
	if math.Abs(*got-*want) > 1e-9 {
		t.Fatalf("%s: got %.10f, want %.10f", label, *got, *want)
	}
}

func floatPtr(v float64) *float64 {
	return &v
}

func TestComputeSwarmMetrics(t *testing.T) {
	tests := []struct {
		name   string
		roster *Roster
		msgs   []BoardMessage
		check  func(t *testing.T, got SwarmMetrics)
	}{
		{
			name:   "nil roster and empty messages",
			roster: nil,
			msgs:   nil,
			check: func(t *testing.T, got SwarmMetrics) {
				if got.Members == nil {
					t.Fatal("Members slice must be non-nil")
				}
				if len(got.Members) != 0 {
					t.Fatalf("len(Members) = %d, want 0", len(got.Members))
				}
				if got.SwarmID != "" {
					t.Fatalf("SwarmID = %q, want empty", got.SwarmID)
				}
				assertFloatPtr(t, "FirstPassRate", got.FirstPassRate, nil)
				assertFloatPtr(t, "SelfHealRate", got.SelfHealRate, nil)
				assertFloatPtr(t, "CacheHitRate", got.CacheHitRate, nil)
				assertFloatPtr(t, "ValueRetentionRate", got.ValueRetentionRate, nil)
			},
		},
		{
			name: "empty roster members",
			roster: &Roster{
				ID:      "swarm-empty",
				Members: map[string]*Member{},
			},
			msgs: []BoardMessage{
				{Seq: 1, Agent: "coordinator", Kind: KindPost, Execution: &ExecutionMeta{TokensUsed: 500, CachedTokens: 100}},
			},
			check: func(t *testing.T, got SwarmMetrics) {
				if got.SwarmID != "swarm-empty" {
					t.Fatalf("SwarmID = %q, want swarm-empty", got.SwarmID)
				}
				if got.Members == nil || len(got.Members) != 0 {
					t.Fatalf("Members = %#v, want empty non-nil slice", got.Members)
				}
				if got.TotalTokens != 0 {
					t.Fatalf("TotalTokens = %d, want 0", got.TotalTokens)
				}
				assertFloatPtr(t, "FirstPassRate", got.FirstPassRate, nil)
				assertFloatPtr(t, "SelfHealRate", got.SelfHealRate, nil)
				assertFloatPtr(t, "CacheHitRate", got.CacheHitRate, nil)
				assertFloatPtr(t, "ValueRetentionRate", got.ValueRetentionRate, nil)
			},
		},
		{
			name: "excludes coordinator, monitor, and nil members",
			roster: &Roster{
				ID: "swarm-roles",
				Members: map[string]*Member{
					"coordinator": {
						Name:           "coordinator",
						Role:           RoleCoordinator,
						AccountHistory: []AccountHistoryEntry{{Profile: "p1", Outcome: "completed"}},
					},
					"monitor": {
						Name:           "monitor",
						Role:           RoleMonitor,
						AccountHistory: []AccountHistoryEntry{{Profile: "p1", Outcome: "failed"}},
					},
					"ghost": nil,
					"alpha": {
						Name:           "alpha",
						Role:           RoleWorker,
						ActiveProfile:  "p1",
						Model:          "model-a",
						AccountHistory: []AccountHistoryEntry{{Profile: "p1", Outcome: "completed"}},
					},
				},
			},
			msgs: []BoardMessage{
				{
					Seq:       1,
					Agent:     "coordinator",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 999, CachedTokens: 500, FailoverFrom: "p0"},
					Artifacts: []ArtifactRef{{Type: "diff_ref", Additions: 100, Deletions: 50}},
				},
				{
					Seq:       2,
					Agent:     "monitor",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 888, CachedTokens: 400},
				},
				{
					Seq:       3,
					Agent:     "ALPHA",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 200, CachedTokens: 50},
					Artifacts: []ArtifactRef{
						{Type: "diff_ref", Additions: 12, Deletions: 3},
						{Type: "screenshot", Additions: 99, Deletions: 99},
					},
				},
			},
			check: func(t *testing.T, got SwarmMetrics) {
				if len(got.Members) != 1 {
					t.Fatalf("len(Members) = %d, want 1", len(got.Members))
				}
				m := got.Members[0]
				if m.Name != "alpha" {
					t.Fatalf("Name = %q, want alpha", m.Name)
				}
				if m.TokensUsed != 200 || m.CachedTokens != 50 {
					t.Fatalf("tokens = (%d, %d), want (200, 50)", m.TokensUsed, m.CachedTokens)
				}
				if m.Additions != 12 || m.Deletions != 3 {
					t.Fatalf("diff = (+%d -%d), want (+12 -3)", m.Additions, m.Deletions)
				}
				if got.TotalAdditions != 12 || got.TotalDeletions != 3 {
					t.Fatalf("swarm diff = (+%d -%d), want (+12 -3)", got.TotalAdditions, got.TotalDeletions)
				}
				if got.TotalTurns != 1 || got.CompletedTurns != 1 || got.FailedTurns != 0 {
					t.Fatalf("turns = (%d, %d, %d), want (1, 1, 0)", got.TotalTurns, got.CompletedTurns, got.FailedTurns)
				}
				assertFloatPtr(t, "member.FirstPassRate", m.FirstPassRate, floatPtr(1.0))
				assertFloatPtr(t, "member.CacheHitRate", m.CacheHitRate, floatPtr(0.25))
				assertFloatPtr(t, "swarm.FirstPassRate", got.FirstPassRate, floatPtr(1.0))
				assertFloatPtr(t, "swarm.SelfHealRate", got.SelfHealRate, nil)
				assertFloatPtr(t, "swarm.CacheHitRate", got.CacheHitRate, floatPtr(0.25))
				assertFloatPtr(t, "swarm.ValueRetentionRate", got.ValueRetentionRate, floatPtr(1.0))
			},
		},
		{
			name: "first-pass, self-heal, failover, wasted tokens, and exact rates",
			roster: &Roster{
				ID: "swarm-mixed",
				Members: map[string]*Member{
					"worker-b": {
						Name:          "worker-b",
						Role:          RoleWorker,
						ActiveProfile: "acct-2",
						Model:         "m-pro",
						AccountHistory: []AccountHistoryEntry{
							{Seq: 1, Profile: "acct-1", Outcome: "quota_exceeded"},
							{Seq: 2, Profile: "acct-2", Outcome: "completed"},
						},
					},
					"worker-a": {
						Name:          "worker-a",
						Role:          RoleWorker,
						ActiveProfile: "acct-1",
						Model:         "m-flash",
						AccountHistory: []AccountHistoryEntry{
							{Seq: 1, Profile: "acct-1", Outcome: "completed"},
						},
					},
					"worker-c": {
						Name:          "worker-c",
						Role:          RoleVerifier,
						ActiveProfile: "acct-3",
						Killed:        false,
						AccountHistory: []AccountHistoryEntry{
							{Seq: 1, Profile: "acct-3", Outcome: "error"},
							{Seq: 2, Profile: "", Outcome: "timeout"},
						},
					},
					"worker-d": {
						Name:          "worker-d",
						Role:          RoleWorker,
						ActiveProfile: "acct-4",
						Killed:        true,
						AccountHistory: []AccountHistoryEntry{
							{Seq: 1, Profile: "acct-4", Outcome: "completed"},
						},
					},
				},
			},
			msgs: []BoardMessage{
				{
					Seq:       1,
					Agent:     "worker-a",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 400, CachedTokens: 200},
					Artifacts: []ArtifactRef{{Type: "diff_ref", Additions: 30, Deletions: 5}},
				},
				{
					Seq:       2,
					Agent:     "worker-b",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 600, CachedTokens: 150, FailoverFrom: "acct-1"},
					Artifacts: []ArtifactRef{
						{Type: "diff_ref", Additions: 10, Deletions: 2},
						{Type: "diff_ref", Additions: 5, Deletions: 8},
					},
				},
				{
					Seq:       3,
					Agent:     "worker-c",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 250, CachedTokens: 50},
				},
				{
					Seq:       4,
					Agent:     "worker-d",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 750, CachedTokens: 0},
				},
				{
					// Control message execution metadata must not be counted.
					Seq:       5,
					Agent:     "worker-a",
					Kind:      KindControl,
					Execution: &ExecutionMeta{TokensUsed: 5000, CachedTokens: 5000},
				},
			},
			check: func(t *testing.T, got SwarmMetrics) {
				if len(got.Members) != 4 {
					t.Fatalf("len(Members) = %d, want 4", len(got.Members))
				}
				// Verify sorted order by Name.
				wantOrder := []string{"worker-a", "worker-b", "worker-c", "worker-d"}
				for i, wantName := range wantOrder {
					if got.Members[i].Name != wantName {
						t.Fatalf("Members[%d].Name = %q, want %q", i, got.Members[i].Name, wantName)
					}
				}

				if got.TotalTurns != 6 {
					t.Fatalf("TotalTurns = %d, want 6", got.TotalTurns)
				}
				if got.CompletedTurns != 3 {
					t.Fatalf("CompletedTurns = %d, want 3", got.CompletedTurns)
				}
				if got.FailedTurns != 3 {
					t.Fatalf("FailedTurns = %d, want 3", got.FailedTurns)
				}
				// Only worker-b switched between two consecutive non-empty profiles.
				if got.FailoverCount != 1 {
					t.Fatalf("FailoverCount = %d, want 1", got.FailoverCount)
				}
				if got.Members[1].Failovers != 1 {
					t.Fatalf("worker-b.Failovers = %d, want 1", got.Members[1].Failovers)
				}
				if got.TotalTokens != 2000 || got.CachedTokens != 400 {
					t.Fatalf("tokens = (%d, %d), want (2000, 400)", got.TotalTokens, got.CachedTokens)
				}
				// worker-a (400) + worker-b (600) used; worker-c (250, failed w/ 0 completed) + worker-d (750, killed) wasted.
				if got.UsedTokens != 1000 || got.WastedTokens != 1000 {
					t.Fatalf("used/wasted = (%d, %d), want (1000, 1000)", got.UsedTokens, got.WastedTokens)
				}
				if got.TotalAdditions != 45 || got.TotalDeletions != 15 {
					t.Fatalf("diff = (+%d -%d), want (+45 -15)", got.TotalAdditions, got.TotalDeletions)
				}

				// First-pass: worker-a (1), worker-b (0), worker-c (0), worker-d (1) => 2/4 = 0.5
				assertFloatPtr(t, "swarm.FirstPassRate", got.FirstPassRate, floatPtr(0.5))
				assertFloatPtr(t, "worker-a.FirstPassRate", got.Members[0].FirstPassRate, floatPtr(1.0))
				assertFloatPtr(t, "worker-b.FirstPassRate", got.Members[1].FirstPassRate, floatPtr(0.0))
				assertFloatPtr(t, "worker-c.FirstPassRate", got.Members[2].FirstPassRate, floatPtr(0.0))
				assertFloatPtr(t, "worker-d.FirstPassRate", got.Members[3].FirstPassRate, floatPtr(1.0))

				// Self-heal: failures in worker-b and worker-c (2); healed in worker-b (1) => 0.5
				assertFloatPtr(t, "swarm.SelfHealRate", got.SelfHealRate, floatPtr(0.5))

				// Cache hit rate: 400 / 2000 = 0.2
				assertFloatPtr(t, "swarm.CacheHitRate", got.CacheHitRate, floatPtr(0.2))
				assertFloatPtr(t, "worker-a.CacheHitRate", got.Members[0].CacheHitRate, floatPtr(0.5))
				assertFloatPtr(t, "worker-b.CacheHitRate", got.Members[1].CacheHitRate, floatPtr(0.25))
				assertFloatPtr(t, "worker-c.CacheHitRate", got.Members[2].CacheHitRate, floatPtr(0.2))
				assertFloatPtr(t, "worker-d.CacheHitRate", got.Members[3].CacheHitRate, floatPtr(0.0))

				// Value retention rate: 1000 / 2000 = 0.5
				assertFloatPtr(t, "swarm.ValueRetentionRate", got.ValueRetentionRate, floatPtr(0.5))
			},
		},
		{
			name: "failover fallback from messages when account history is empty",
			roster: &Roster{
				ID: "swarm-fallback",
				Members: map[string]*Member{
					"worker-1": {
						Name:          "worker-1",
						Role:          RoleWorker,
						ActiveProfile: "acct-2",
					},
				},
			},
			msgs: []BoardMessage{
				{
					Seq:       1,
					Agent:     "worker-1",
					Kind:      KindPost,
					Execution: &ExecutionMeta{TokensUsed: 300, CachedTokens: 100, FailoverFrom: "acct-1"},
				},
			},
			check: func(t *testing.T, got SwarmMetrics) {
				if got.FailoverCount != 1 {
					t.Fatalf("FailoverCount = %d, want 1", got.FailoverCount)
				}
				if got.Members[0].Failovers != 1 {
					t.Fatalf("worker-1.Failovers = %d, want 1", got.Members[0].Failovers)
				}
				assertFloatPtr(t, "worker-1.FirstPassRate", got.Members[0].FirstPassRate, nil)
				assertFloatPtr(t, "swarm.FirstPassRate", got.FirstPassRate, nil)
				assertFloatPtr(t, "swarm.SelfHealRate", got.SelfHealRate, nil)
				assertFloatPtr(t, "swarm.CacheHitRate", got.CacheHitRate, floatPtr(1.0/3.0))
				assertFloatPtr(t, "swarm.ValueRetentionRate", got.ValueRetentionRate, floatPtr(1.0))
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeSwarmMetrics(tc.roster, tc.msgs)
			tc.check(t, got)
		})
	}
}

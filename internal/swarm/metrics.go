package swarm

import (
	"sort"
	"strings"
)

// MemberMetrics captures aggregated execution, token, and diff metrics for a single worker or verifier.
type MemberMetrics struct {
	Name           string   `json:"name"`
	Profile        string   `json:"profile,omitempty"`
	Model          string   `json:"model,omitempty"`
	Turns          int      `json:"turns"`
	CompletedTurns int      `json:"completed_turns"`
	FailedTurns    int      `json:"failed_turns"`
	Failovers      int      `json:"failovers"`
	TokensUsed     int      `json:"tokens_used"`
	CachedTokens   int      `json:"cached_tokens"`
	Additions      int      `json:"additions"`
	Deletions      int      `json:"deletions"`
	FirstPassRate  *float64 `json:"first_pass_rate,omitempty"`
	CacheHitRate   *float64 `json:"cache_hit_rate,omitempty"`
}

// SwarmMetrics captures swarm-wide efficiency, failover, token retention, and cache hit metrics.
type SwarmMetrics struct {
	SwarmID            string          `json:"swarm_id,omitempty"`
	TotalTurns         int             `json:"total_turns"`
	CompletedTurns     int             `json:"completed_turns"`
	FailedTurns        int             `json:"failed_turns"`
	FailoverCount      int             `json:"failover_count"`
	TotalTokens        int             `json:"total_tokens"`
	CachedTokens       int             `json:"cached_tokens"`
	UsedTokens         int             `json:"used_tokens"`
	WastedTokens       int             `json:"wasted_tokens"`
	TotalAdditions     int             `json:"total_additions"`
	TotalDeletions     int             `json:"total_deletions"`
	FirstPassRate      *float64        `json:"first_pass_rate,omitempty"`
	SelfHealRate       *float64        `json:"self_heal_rate,omitempty"`
	CacheHitRate       *float64        `json:"cache_hit_rate,omitempty"`
	ValueRetentionRate *float64        `json:"value_retention_rate,omitempty"`
	Members            []MemberMetrics `json:"members"`
}

func ratioPtr(num, den int) *float64 {
	if den == 0 {
		return nil
	}
	v := float64(num) / float64(den)
	return &v
}

// ComputeSwarmMetrics aggregates per-member and swarm-level efficiency metrics from roster state and board messages.
// It is pure, nil-safe, excludes coordinator and monitor roles, and returns Members sorted by Name.
func ComputeSwarmMetrics(roster *Roster, msgs []BoardMessage) SwarmMetrics {
	out := SwarmMetrics{
		Members: make([]MemberMetrics, 0),
	}
	if roster == nil {
		return out
	}
	out.SwarmID = roster.ID

	type memberAccum struct {
		member       *Member
		metrics      MemberMetrics
		msgFailovers int
	}

	byLower := make(map[string]*memberAccum, len(roster.Members))
	accums := make([]*memberAccum, 0, len(roster.Members))

	for key, m := range roster.Members {
		if m == nil || m.Role == RoleCoordinator || m.Role == RoleMonitor {
			continue
		}
		name := m.Name
		if name == "" {
			name = key
		}
		acc := &memberAccum{
			member: m,
			metrics: MemberMetrics{
				Name:    name,
				Profile: m.ActiveProfile,
				Model:   m.Model,
			},
		}

		for i, entry := range m.AccountHistory {
			acc.metrics.Turns++
			if entry.Outcome == "completed" {
				acc.metrics.CompletedTurns++
			} else if entry.Outcome != "" {
				acc.metrics.FailedTurns++
			}
			if i > 0 {
				prev := m.AccountHistory[i-1].Profile
				cur := entry.Profile
				if prev != "" && cur != "" && prev != cur {
					acc.metrics.Failovers++
				}
			}
		}

		if len(m.AccountHistory) > 0 {
			rate := 0.0
			if m.AccountHistory[0].Outcome == "completed" {
				rate = 1.0
			}
			acc.metrics.FirstPassRate = &rate
		}

		lower := strings.ToLower(name)
		byLower[lower] = acc
		accums = append(accums, acc)
	}

	for i := range msgs {
		msg := &msgs[i]
		acc, ok := byLower[strings.ToLower(msg.Agent)]
		if !ok {
			continue
		}
		if msg.Kind == KindPost && msg.Execution != nil {
			acc.metrics.TokensUsed += msg.Execution.TokensUsed
			acc.metrics.CachedTokens += msg.Execution.CachedTokens
			if msg.Execution.FailoverFrom != "" {
				acc.msgFailovers++
			}
		}
		for _, art := range msg.Artifacts {
			if art.Type == "diff_ref" {
				acc.metrics.Additions += art.Additions
				acc.metrics.Deletions += art.Deletions
			}
		}
	}

	sort.Slice(accums, func(i, j int) bool {
		return accums[i].metrics.Name < accums[j].metrics.Name
	})

	var (
		membersWithHistory int
		firstPassSuccesses int
		membersWithFailure int
		selfHealedMembers  int
	)

	out.Members = make([]MemberMetrics, 0, len(accums))
	for _, acc := range accums {
		if len(acc.member.AccountHistory) == 0 {
			acc.metrics.Failovers = acc.msgFailovers
		}
		acc.metrics.CacheHitRate = ratioPtr(acc.metrics.CachedTokens, acc.metrics.TokensUsed)

		if len(acc.member.AccountHistory) > 0 {
			membersWithHistory++
			if acc.member.AccountHistory[0].Outcome == "completed" {
				firstPassSuccesses++
			}
		}

		if acc.metrics.FailedTurns > 0 {
			membersWithFailure++
			if acc.metrics.CompletedTurns > 0 {
				selfHealedMembers++
			}
		}

		if acc.member.Killed || (acc.metrics.CompletedTurns == 0 && acc.metrics.FailedTurns > 0) {
			out.WastedTokens += acc.metrics.TokensUsed
		} else {
			out.UsedTokens += acc.metrics.TokensUsed
		}

		out.TotalTurns += acc.metrics.Turns
		out.CompletedTurns += acc.metrics.CompletedTurns
		out.FailedTurns += acc.metrics.FailedTurns
		out.FailoverCount += acc.metrics.Failovers
		out.TotalTokens += acc.metrics.TokensUsed
		out.CachedTokens += acc.metrics.CachedTokens
		out.TotalAdditions += acc.metrics.Additions
		out.TotalDeletions += acc.metrics.Deletions

		out.Members = append(out.Members, acc.metrics)
	}

	out.FirstPassRate = ratioPtr(firstPassSuccesses, membersWithHistory)
	out.SelfHealRate = ratioPtr(selfHealedMembers, membersWithFailure)
	out.CacheHitRate = ratioPtr(out.CachedTokens, out.TotalTokens)
	out.ValueRetentionRate = ratioPtr(out.UsedTokens, out.UsedTokens+out.WastedTokens)

	return out
}

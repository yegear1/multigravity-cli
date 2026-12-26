package swarm

import (
	"fmt"
	"strings"
)

const (
	// FailureBudgetExceeded marks a failure triggered by hitting a hard turn, token, or member budget limit.
	FailureBudgetExceeded = "budget_exceeded"
	// FailureScopeViolation marks a failure triggered by a member writing outside its declared scope.
	FailureScopeViolation = "scope_violation"
)

// BudgetConfig defines hard execution limits for a swarm. Zero values mean unlimited.
type BudgetConfig struct {
	MaxTurnsPerMember int `json:"max_turns_per_member,omitempty"`
	MaxTotalTokens    int `json:"max_total_tokens,omitempty"`
	MaxMembers        int `json:"max_members,omitempty"`
}

// BudgetUsage captures current resource consumption computed from a swarm roster and board log.
type BudgetUsage struct {
	MemberTurns   map[string]int `json:"member_turns"`
	TotalTokens   int            `json:"total_tokens"`
	ActiveMembers int            `json:"active_members"`
}

// ComputeBudgetUsage aggregates per-member post turns, total tokens used, and active worker count.
func ComputeBudgetUsage(roster *Roster, msgs []BoardMessage) BudgetUsage {
	usage := BudgetUsage{
		MemberTurns: make(map[string]int),
	}

	for _, msg := range msgs {
		if msg.Execution != nil && msg.Execution.TokensUsed > 0 {
			usage.TotalTokens += msg.Execution.TokensUsed
		}
		if msg.Kind != KindPost {
			continue
		}
		agent := strings.ToLower(strings.TrimSpace(msg.Agent))
		if agent == "" || agent == string(RoleCoordinator) || agent == string(RoleMonitor) {
			continue
		}
		usage.MemberTurns[agent]++
	}

	if roster != nil {
		for _, member := range roster.Members {
			if member == nil {
				continue
			}
			if member.Killed || member.State == StateKilled {
				continue
			}
			if member.Role == RoleCoordinator || member.Role == RoleMonitor {
				continue
			}
			usage.ActiveMembers++
		}
	}

	return usage
}

// CheckBudget checks total token usage and optional per-member turn limits.
// Zero-valued limits in cfg are treated as unlimited.
func CheckBudget(cfg BudgetConfig, usage BudgetUsage, memberName string) (breachKind string, reason string) {
	if cfg.MaxTotalTokens > 0 && usage.TotalTokens >= cfg.MaxTotalTokens {
		return FailureBudgetExceeded, fmt.Sprintf("total token budget exceeded: %d >= %d", usage.TotalTokens, cfg.MaxTotalTokens)
	}
	if memberName != "" && cfg.MaxTurnsPerMember > 0 {
		key := strings.ToLower(strings.TrimSpace(memberName))
		if turns := usage.MemberTurns[key]; turns >= cfg.MaxTurnsPerMember {
			return FailureBudgetExceeded, fmt.Sprintf("member %q turn budget exceeded: %d >= %d", memberName, turns, cfg.MaxTurnsPerMember)
		}
	}
	return "", ""
}

// CheckMemberLimit checks whether active member count has reached or exceeded cfg.MaxMembers.
// A zero or negative MaxMembers limit is treated as unlimited.
func CheckMemberLimit(cfg BudgetConfig, usage BudgetUsage) (breachKind string, reason string) {
	if cfg.MaxMembers > 0 && usage.ActiveMembers >= cfg.MaxMembers {
		return FailureBudgetExceeded, fmt.Sprintf("active member limit exceeded: %d >= %d", usage.ActiveMembers, cfg.MaxMembers)
	}
	return "", ""
}

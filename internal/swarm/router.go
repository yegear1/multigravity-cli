package swarm

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/quota"
)

// DefaultCooldownFallback is the default profile cooldown duration used when a
// rate-limit error does not specify an explicit reset duration.
const DefaultCooldownFallback = 5 * time.Minute

// ErrNoEligibleProfile is returned when no healthy, non-excluded profile is
// available for a member's target model and quota bucket.
var ErrNoEligibleProfile = errors.New("no eligible profile available")

// ProfileSelector abstracts quota-aware profile discovery and cooldown tracking
// so routing decisions are hermetically unit-testable.
type ProfileSelector interface {
	SelectProfiles(model string, weight quota.RouteWeight, exclude []string) ([]string, error)
	IsOnCooldown(profile string) bool
	RecordCooldown(profile string, duration time.Duration)
}

// QuotaProfileSelector is the default ProfileSelector backed by internal/quota.
type QuotaProfileSelector struct{}

// SelectProfiles queries quota.SelectEligibleProfilesForModel for up to 16 candidates.
func (QuotaProfileSelector) SelectProfiles(model string, weight quota.RouteWeight, exclude []string) ([]string, error) {
	return quota.SelectEligibleProfilesForModel(16, model, weight, exclude...)
}

// IsOnCooldown checks quota.IsProfileOnCooldown.
func (QuotaProfileSelector) IsOnCooldown(profile string) bool {
	return quota.IsProfileOnCooldown(profile)
}

// RecordCooldown persists a profile cooldown via quota.RecordProfileCooldown.
func (QuotaProfileSelector) RecordCooldown(profile string, duration time.Duration) {
	quota.RecordProfileCooldown(profile, duration)
}

// WeightForModel maps a model identifier to its quota.RouteWeight.
// Micro/low models map to WeightLight, medium models to WeightMedium, and
// high/argon/pro/opus models to WeightHeavy.
func WeightForModel(model string) quota.RouteWeight {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return quota.NormalizeWeight(quota.WeightLight)
	}
	if strings.Contains(m, "argon") || strings.Contains(m, "opus") || strings.Contains(m, "pro") || strings.HasSuffix(m, "-high") {
		return quota.NormalizeWeight(quota.WeightHeavy)
	}
	switch quota.TierForModel(m) {
	case quota.TierMicro:
		return quota.NormalizeWeight(quota.WeightLight)
	case quota.TierReasoning, quota.TierArchitecture:
		return quota.NormalizeWeight(quota.WeightHeavy)
	default:
		if strings.HasSuffix(m, "-low") {
			return quota.NormalizeWeight(quota.WeightLight)
		}
		return quota.NormalizeWeight(quota.WeightMedium)
	}
}

// AccountRouter elects isolated profiles for swarm member turns with per-bucket
// round-robin cursors and cooldown-aware failover.
type AccountRouter struct {
	mu                  sync.Mutex
	selector            ProfileSelector
	cursors             map[string]int
	SpendStrong         *quota.SpendStrongConfig
	QuotaBucketProvider func(profile string) map[string]quota.QuotaBucket
}

// RecommendModel returns an optional spend_strong model promotion decision for
// profile when SpendStrong and QuotaBucketProvider are configured. When unset,
// the original model is returned unpromoted.
func (r *AccountRouter) RecommendModel(profile, model string, now time.Time) quota.SpendStrongDecision {
	if r == nil || r.SpendStrong == nil || r.QuotaBucketProvider == nil {
		return quota.SpendStrongDecision{
			Promoted:      false,
			OriginalModel: model,
			SelectedModel: model,
		}
	}
	buckets := r.QuotaBucketProvider(strings.TrimSpace(profile))
	return quota.ShouldPromoteSpendStrong(model, buckets, *r.SpendStrong, now)
}

// NewAccountRouter creates an AccountRouter using selector (or QuotaProfileSelector if nil).
func NewAccountRouter(selector ProfileSelector) *AccountRouter {
	if selector == nil {
		selector = QuotaProfileSelector{}
	}
	return &AccountRouter{
		selector: selector,
		cursors:  make(map[string]int),
	}
}

// IsOnCooldown reports whether profile is currently on cooldown according to the selector.
func (r *AccountRouter) IsOnCooldown(profile string) bool {
	return r.selector.IsOnCooldown(strings.TrimSpace(profile))
}

// RecordCooldown records a cooldown duration for profile using the selector.
func (r *AccountRouter) RecordCooldown(profile string, duration time.Duration) {
	prof := strings.TrimSpace(profile)
	if prof == "" {
		return
	}
	r.selector.RecordCooldown(prof, duration)
}

// Elect selects an isolated profile and quota bucket for member, honoring
// member.ProfilePolicy, member.ExcludeProfiles, extraExclude, and cooldown state.
func (r *AccountRouter) Elect(member *Member, extraExclude []string) (profile string, bucket string, err error) {
	if member == nil {
		return "", "", errors.New("member cannot be nil")
	}

	bucket = quota.BucketGroupForModel(member.Model)
	policy := member.ProfilePolicy
	if policy == "" {
		policy = PolicyAuto
	}

	if policy == PolicyGateway {
		return "", bucket, nil
	}

	excludeSet, excludeList := mergeExclude(member.ExcludeProfiles, extraExclude)
	weight := WeightForModel(member.Model)

	switch policy {
	case PolicyPinned:
		for _, cand := range member.PreferredProfiles {
			prof := strings.TrimSpace(cand)
			if prof == "" || excludeSet[prof] || r.selector.IsOnCooldown(prof) {
				continue
			}
			return prof, bucket, nil
		}
		eligible, selErr := r.selectFiltered(member.Model, weight, excludeList, excludeSet)
		if len(eligible) > 0 {
			return eligible[0], bucket, nil
		}
		if selErr != nil {
			return "", bucket, fmt.Errorf("%w: model=%s bucket=%s: %v", ErrNoEligibleProfile, member.Model, bucket, selErr)
		}
		return "", bucket, fmt.Errorf("%w: model=%s bucket=%s", ErrNoEligibleProfile, member.Model, bucket)

	case PolicyAuto:
		eligible, selErr := r.selectFiltered(member.Model, weight, excludeList, excludeSet)
		if len(eligible) == 0 {
			if selErr != nil {
				return "", bucket, fmt.Errorf("%w: model=%s bucket=%s: %v", ErrNoEligibleProfile, member.Model, bucket, selErr)
			}
			return "", bucket, fmt.Errorf("%w: model=%s bucket=%s", ErrNoEligibleProfile, member.Model, bucket)
		}
		return eligible[0], bucket, nil

	case PolicyPoolRoundRobin:
		eligible, selErr := r.selectFiltered(member.Model, weight, excludeList, excludeSet)
		if len(eligible) == 0 {
			if selErr != nil {
				return "", bucket, fmt.Errorf("%w: model=%s bucket=%s: %v", ErrNoEligibleProfile, member.Model, bucket, selErr)
			}
			return "", bucket, fmt.Errorf("%w: model=%s bucket=%s", ErrNoEligibleProfile, member.Model, bucket)
		}
		r.mu.Lock()
		idx := r.cursors[bucket] % len(eligible)
		r.cursors[bucket] = (idx + 1) % len(eligible)
		r.mu.Unlock()
		return eligible[idx], bucket, nil

	default:
		return "", bucket, fmt.Errorf("unsupported profile policy %q", policy)
	}
}

func (r *AccountRouter) selectFiltered(model string, weight quota.RouteWeight, excludeList []string, excludeSet map[string]bool) ([]string, error) {
	raw, err := r.selector.SelectProfiles(model, weight, excludeList)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(raw))
	eligible := make([]string, 0, len(raw))
	for _, cand := range raw {
		prof := strings.TrimSpace(cand)
		if prof == "" || seen[prof] || excludeSet[prof] || r.selector.IsOnCooldown(prof) {
			continue
		}
		seen[prof] = true
		eligible = append(eligible, prof)
	}
	return eligible, nil
}

func mergeExclude(a, b []string) (map[string]bool, []string) {
	set := make(map[string]bool, len(a)+len(b))
	list := make([]string, 0, len(a)+len(b))
	for _, group := range [][]string{a, b} {
		for _, item := range group {
			prof := strings.TrimSpace(item)
			if prof == "" || set[prof] {
				continue
			}
			set[prof] = true
			list = append(list, prof)
		}
	}
	return set, list
}

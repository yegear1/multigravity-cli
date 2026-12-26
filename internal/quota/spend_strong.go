package quota

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SpendStrongConfig configures opportunistic promotion of models to the next
// tier when spare 5-hour rolling quota is about to reset and weekly quota is healthy.
type SpendStrongConfig struct {
	Within             time.Duration `json:"within"`
	Min5hRemaining     float64       `json:"min_5h_remaining"`
	MinWeeklyRemaining float64       `json:"min_weekly_remaining"`
}

// SpendStrongDecision describes the outcome of evaluating a model for
// spend_strong promotion.
type SpendStrongDecision struct {
	Promoted      bool          `json:"promoted"`
	OriginalModel string        `json:"original_model"`
	SelectedModel string        `json:"selected_model"`
	Reason        string        `json:"reason,omitempty"`
	Remaining5h   float64       `json:"remaining_5h,omitempty"`
	ResetIn       time.Duration `json:"reset_in,omitempty"`
}

// DefaultSpendStrongConfig returns the default thresholds for spend_strong promotion.
func DefaultSpendStrongConfig() SpendStrongConfig {
	return SpendStrongConfig{
		Within:             2 * time.Hour,
		Min5hRemaining:     0.40,
		MinWeeklyRemaining: 0.25,
	}
}

// ShouldPromoteSpendStrong evaluates whether model should be promoted to the next
// higher tier via EscalateModel to consume spare 5h quota before it resets.
func ShouldPromoteSpendStrong(model string, buckets map[string]QuotaBucket, cfg SpendStrongConfig, now time.Time) SpendStrongDecision {
	decision := SpendStrongDecision{
		Promoted:      false,
		OriginalModel: model,
		SelectedModel: model,
	}

	if strings.TrimSpace(model) == "" || cfg.Within <= 0 || len(buckets) == 0 {
		return decision
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	targetGroup := BucketGroupForModel(model)

	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var group5h, fallback5h *QuotaBucket
	var groupWeekly, fallbackWeekly *QuotaBucket

	for _, key := range keys {
		b := buckets[key]
		if strings.TrimSpace(b.BucketID) == "" {
			b.BucketID = key
		}
		window := ClassifyWindow(b, now)
		if window != Window5h && window != WindowWeekly {
			continue
		}

		matched := matchesSpendStrongBucketGroup(key, b, targetGroup, window)
		copied := b

		switch window {
		case Window5h:
			if matched {
				if group5h == nil || copied.RemainingFraction < group5h.RemainingFraction {
					group5h = &copied
				}
			} else if fallback5h == nil || copied.RemainingFraction < fallback5h.RemainingFraction {
				fallback5h = &copied
			}
		case WindowWeekly:
			if matched {
				if groupWeekly == nil || copied.RemainingFraction < groupWeekly.RemainingFraction {
					groupWeekly = &copied
				}
			} else if fallbackWeekly == nil || copied.RemainingFraction < fallbackWeekly.RemainingFraction {
				fallbackWeekly = &copied
			}
		}
	}

	selected5h := group5h
	if selected5h == nil {
		selected5h = fallback5h
	}
	selectedWeekly := groupWeekly
	if selectedWeekly == nil {
		selectedWeekly = fallbackWeekly
	}

	if selected5h == nil {
		decision.Reason = "no 5h quota window"
		return decision
	}

	resetAt, ok := parseSpendStrongResetTime(selected5h.ResetTime)
	if !ok {
		decision.Reason = "invalid 5h reset time"
		return decision
	}

	resetIn := resetAt.Sub(now)
	decision.Remaining5h = selected5h.RemainingFraction
	if resetIn <= 0 {
		decision.Reason = "5h reset already passed"
		return decision
	}
	decision.ResetIn = resetIn

	if resetIn > cfg.Within {
		decision.Reason = "5h reset not within promotion window"
		return decision
	}

	if selected5h.RemainingFraction < cfg.Min5hRemaining {
		decision.Reason = "5h quota below promotion threshold"
		return decision
	}

	if selectedWeekly != nil && selectedWeekly.RemainingFraction < cfg.MinWeeklyRemaining {
		decision.Reason = "weekly quota below safety floor"
		return decision
	}

	nextModel, escalated := EscalateModel(model)
	if !escalated {
		decision.Reason = "model already at top tier"
		return decision
	}

	decision.Promoted = true
	decision.SelectedModel = nextModel
	decision.Reason = fmt.Sprintf(
		"promoted %s to %s: %.0f%% 5h quota remaining, resets in %s",
		model, nextModel, selected5h.RemainingFraction*100, resetIn.Round(time.Minute),
	)
	return decision
}

func matchesSpendStrongBucketGroup(key string, b QuotaBucket, targetGroup, window string) bool {
	id := strings.ToLower(strings.TrimSpace(b.BucketID))
	if id == "" {
		id = strings.ToLower(strings.TrimSpace(key))
	}

	switch targetGroup {
	case "argon":
		if strings.Contains(id, "argon") {
			return true
		}
		return window == Window5h && id == "gemini-5h"
	case "3p":
		return BucketGroupForModel(id) == "3p"
	default: // "gemini"
		return strings.Contains(id, "gemini") && !strings.Contains(id, "argon")
	}
}

func parseSpendStrongResetTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, true
	}
	return time.Time{}, false
}

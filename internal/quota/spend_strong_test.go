package quota

import (
	"testing"
	"time"
)

func TestDefaultSpendStrongConfig(t *testing.T) {
	cfg := DefaultSpendStrongConfig()
	if cfg.Within != 2*time.Hour {
		t.Fatalf("expected Within 2h, got %v", cfg.Within)
	}
	if cfg.Min5hRemaining != 0.40 {
		t.Fatalf("expected Min5hRemaining 0.40, got %v", cfg.Min5hRemaining)
	}
	if cfg.MinWeeklyRemaining != 0.25 {
		t.Fatalf("expected MinWeeklyRemaining 0.25, got %v", cfg.MinWeeklyRemaining)
	}
}

func TestShouldPromoteSpendStrong(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	cfg := DefaultSpendStrongConfig()

	tests := []struct {
		name          string
		model         string
		buckets       map[string]QuotaBucket
		cfg           SpendStrongConfig
		now           time.Time
		wantPromoted  bool
		wantSelected  string
		wantReason    string
		wantRem5h     float64
		wantResetIn   time.Duration
		checkReasonEq bool
	}{
		{
			name:  "promotes when 5h spare, reset within window, weekly healthy",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.75,
					ResetTime:         now.Add(45 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
				"gemini-weekly": {
					BucketID:          "gemini-weekly",
					RemainingFraction: 0.60,
					ResetTime:         now.Add(48 * time.Hour).Format(time.RFC3339),
					WindowType:        WindowWeekly,
				},
			},
			cfg:          cfg,
			now:          now,
			wantPromoted: true,
			wantSelected: "gemini-4-argon-medium",
			wantRem5h:    0.75,
			wantResetIn:  45 * time.Minute,
		},
		{
			name:  "promotes when 5h spare, reset within window, weekly absent",
			model: "gemini-3.8-flash-low",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.40,
					ResetTime:         now.Add(2 * time.Hour).Format(time.RFC3339Nano),
					WindowType:        Window5h,
				},
			},
			cfg:          cfg,
			now:          now,
			wantPromoted: true,
			wantSelected: "gemini-3.8-flash-medium",
			wantRem5h:    0.40,
			wantResetIn:  2 * time.Hour,
		},
		{
			name:  "does not promote when reset is too far out",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.80,
					ResetTime:         now.Add(3 * time.Hour).Format(time.RFC3339),
					WindowType:        Window5h,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "gemini-3.8-flash-medium",
			wantReason:    "5h reset not within promotion window",
			checkReasonEq: true,
			wantRem5h:     0.80,
			wantResetIn:   3 * time.Hour,
		},
		{
			name:  "does not promote when 5h remaining below threshold",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.39,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "gemini-3.8-flash-medium",
			wantReason:    "5h quota below promotion threshold",
			checkReasonEq: true,
			wantRem5h:     0.39,
			wantResetIn:   30 * time.Minute,
		},
		{
			name:  "does not promote when weekly remaining below safety floor",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(20 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
				"gemini-weekly": {
					BucketID:          "gemini-weekly",
					RemainingFraction: 0.24,
					ResetTime:         now.Add(72 * time.Hour).Format(time.RFC3339),
					WindowType:        WindowWeekly,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "gemini-3.8-flash-medium",
			wantReason:    "weekly quota below safety floor",
			checkReasonEq: true,
			wantRem5h:     0.90,
			wantResetIn:   20 * time.Minute,
		},
		{
			name:  "does not promote when model is already top tier",
			model: "claude-3-opus",
			buckets: map[string]QuotaBucket{
				"3p-5h": {
					BucketID:          "3p-5h",
					RemainingFraction: 0.95,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
				"3p-weekly": {
					BucketID:          "3p-weekly",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(72 * time.Hour).Format(time.RFC3339),
					WindowType:        WindowWeekly,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "claude-3-opus",
			wantReason:    "model already at top tier",
			checkReasonEq: true,
			wantRem5h:     0.95,
			wantResetIn:   30 * time.Minute,
		},
		{
			name:  "does not promote when reset already passed",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(-5 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "gemini-3.8-flash-medium",
			wantReason:    "5h reset already passed",
			checkReasonEq: true,
			wantRem5h:     0.90,
		},
		{
			name:  "does not promote when no 5h window exists",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-weekly": {
					BucketID:          "gemini-weekly",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(72 * time.Hour).Format(time.RFC3339),
					WindowType:        WindowWeekly,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "gemini-3.8-flash-medium",
			wantReason:    "no 5h quota window",
			checkReasonEq: true,
		},
		{
			name:         "does not promote when buckets empty",
			model:        "gemini-3.8-flash-medium",
			buckets:      map[string]QuotaBucket{},
			cfg:          cfg,
			now:          now,
			wantPromoted: false,
			wantSelected: "gemini-3.8-flash-medium",
		},
		{
			name:  "does not promote when model empty",
			model: "",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
			},
			cfg:          cfg,
			now:          now,
			wantPromoted: false,
			wantSelected: "",
		},
		{
			name:  "does not promote when cfg Within <= 0",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
			},
			cfg:          SpendStrongConfig{Within: 0, Min5hRemaining: 0.40, MinWeeklyRemaining: 0.25},
			now:          now,
			wantPromoted: false,
			wantSelected: "gemini-3.8-flash-medium",
		},
		{
			name:  "does not promote when reset time is invalid",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.90,
					ResetTime:         "not-a-timestamp",
					WindowType:        Window5h,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "gemini-3.8-flash-medium",
			wantReason:    "invalid 5h reset time",
			checkReasonEq: true,
		},
		{
			name:  "respects bucket group isolation: gemini ignores depleted 3p",
			model: "gemini-3.8-flash-medium",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.80,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
				"gemini-weekly": {
					BucketID:          "gemini-weekly",
					RemainingFraction: 0.70,
					ResetTime:         now.Add(72 * time.Hour).Format(time.RFC3339),
					WindowType:        WindowWeekly,
				},
				"3p-5h": {
					BucketID:          "3p-5h",
					RemainingFraction: 0.05,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
				"3p-weekly": {
					BucketID:          "3p-weekly",
					RemainingFraction: 0.05,
					ResetTime:         now.Add(72 * time.Hour).Format(time.RFC3339),
					WindowType:        WindowWeekly,
				},
			},
			cfg:          cfg,
			now:          now,
			wantPromoted: true,
			wantSelected: "gemini-4-argon-medium",
			wantRem5h:    0.80,
			wantResetIn:  30 * time.Minute,
		},
		{
			name:  "respects bucket group isolation: 3p uses depleted 3p bucket not healthy gemini",
			model: "claude-3.5-haiku",
			buckets: map[string]QuotaBucket{
				"gemini-5h": {
					BucketID:          "gemini-5h",
					RemainingFraction: 0.90,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
				"3p-5h": {
					BucketID:          "3p-5h",
					RemainingFraction: 0.10,
					ResetTime:         now.Add(30 * time.Minute).Format(time.RFC3339),
					WindowType:        Window5h,
				},
			},
			cfg:           cfg,
			now:           now,
			wantPromoted:  false,
			wantSelected:  "claude-3.5-haiku",
			wantReason:    "5h quota below promotion threshold",
			checkReasonEq: true,
			wantRem5h:     0.10,
			wantResetIn:   30 * time.Minute,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ShouldPromoteSpendStrong(tc.model, tc.buckets, tc.cfg, tc.now)
			if got.Promoted != tc.wantPromoted {
				t.Fatalf("Promoted = %v, want %v (reason: %q)", got.Promoted, tc.wantPromoted, got.Reason)
			}
			if got.OriginalModel != tc.model {
				t.Fatalf("OriginalModel = %q, want %q", got.OriginalModel, tc.model)
			}
			if got.SelectedModel != tc.wantSelected {
				t.Fatalf("SelectedModel = %q, want %q", got.SelectedModel, tc.wantSelected)
			}
			if tc.checkReasonEq && got.Reason != tc.wantReason {
				t.Fatalf("Reason = %q, want %q", got.Reason, tc.wantReason)
			}
			if tc.wantPromoted && got.Reason == "" {
				t.Fatalf("expected non-empty Reason when promoted")
			}
			if got.Remaining5h != tc.wantRem5h {
				t.Fatalf("Remaining5h = %v, want %v", got.Remaining5h, tc.wantRem5h)
			}
			if got.ResetIn != tc.wantResetIn {
				t.Fatalf("ResetIn = %v, want %v", got.ResetIn, tc.wantResetIn)
			}
		})
	}
}

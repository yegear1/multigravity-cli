package swarm

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/quota"
)

type fakeProfileSelector struct {
	mu        sync.Mutex
	pool      map[string][]string // bucket -> ordered profiles (or "*" default)
	cooldown  map[string]time.Duration
	selErr    error
	lastModel string
	lastWt    quota.RouteWeight
}

func newFakeProfileSelector(defaultProfiles ...string) *fakeProfileSelector {
	return &fakeProfileSelector{
		pool:     map[string][]string{"*": defaultProfiles},
		cooldown: make(map[string]time.Duration),
	}
}

func (f *fakeProfileSelector) SelectProfiles(model string, weight quota.RouteWeight, exclude []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastModel = model
	f.lastWt = weight
	if f.selErr != nil {
		return nil, f.selErr
	}
	bucket := quota.BucketGroupForModel(model)
	profs, ok := f.pool[bucket]
	if !ok {
		profs = f.pool["*"]
	}
	ex := make(map[string]bool, len(exclude))
	for _, e := range exclude {
		ex[e] = true
	}
	out := make([]string, 0, len(profs))
	for _, p := range profs {
		if f.cooldown[p] > 0 || ex[p] {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (f *fakeProfileSelector) IsOnCooldown(profile string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cooldown[profile] > 0
}

func (f *fakeProfileSelector) RecordCooldown(profile string, duration time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if duration <= 0 {
		delete(f.cooldown, profile)
		return
	}
	f.cooldown[profile] = duration
}

func TestAccountRouter_Auto(t *testing.T) {
	sel := newFakeProfileSelector("dev-a", "dev-b", "dev-c")
	router := NewAccountRouter(sel)
	member := &Member{
		Name:            "worker",
		Model:           "gemini-3.8-flash-low",
		ProfilePolicy:   PolicyAuto,
		ExcludeProfiles: []string{"dev-a"},
	}

	prof, bucket, err := router.Elect(member, []string{"dev-b"})
	if err != nil {
		t.Fatalf("Elect failed: %v", err)
	}
	if prof != "dev-c" {
		t.Fatalf("expected dev-c, got %q", prof)
	}
	if bucket != "gemini" {
		t.Fatalf("expected bucket gemini, got %q", bucket)
	}
	if sel.lastWt != quota.WeightLight {
		t.Fatalf("expected weight light, got %q", sel.lastWt)
	}
}

func TestAccountRouter_PoolRoundRobin(t *testing.T) {
	sel := newFakeProfileSelector()
	sel.pool["gemini"] = []string{"g-1", "g-2", "g-3"}
	sel.pool["argon"] = []string{"a-1", "a-2"}
	router := NewAccountRouter(sel)

	geminiMember := &Member{Name: "w1", Model: "gemini-3.8-flash-medium", ProfilePolicy: PolicyPoolRoundRobin}
	argonMember := &Member{Name: "w2", Model: "gemini-4-argon-medium", ProfilePolicy: PolicyPoolRoundRobin}

	var geminiSeq []string
	for i := 0; i < 4; i++ {
		p, b, err := router.Elect(geminiMember, nil)
		if err != nil {
			t.Fatalf("gemini Elect #%d failed: %v", i, err)
		}
		if b != "gemini" {
			t.Fatalf("expected bucket gemini, got %q", b)
		}
		geminiSeq = append(geminiSeq, p)
	}
	wantGemini := []string{"g-1", "g-2", "g-3", "g-1"}
	for i := range wantGemini {
		if geminiSeq[i] != wantGemini[i] {
			t.Fatalf("gemini seq mismatch at %d: got %v, want %v", i, geminiSeq, wantGemini)
		}
	}

	// Argon bucket cursor must rotate independently of gemini.
	p1, b1, err := router.Elect(argonMember, nil)
	if err != nil || b1 != "argon" || p1 != "a-1" {
		t.Fatalf("expected (a-1, argon, nil), got (%q, %q, %v)", p1, b1, err)
	}
	p2, b2, err := router.Elect(argonMember, nil)
	if err != nil || b2 != "argon" || p2 != "a-2" {
		t.Fatalf("expected (a-2, argon, nil), got (%q, %q, %v)", p2, b2, err)
	}
	if sel.lastWt != quota.WeightHeavy {
		t.Fatalf("expected weight heavy for argon, got %q", sel.lastWt)
	}
}

func TestAccountRouter_Gateway(t *testing.T) {
	sel := newFakeProfileSelector("dev-a")
	router := NewAccountRouter(sel)
	member := &Member{Name: "coord", Model: "claude-3-opus", ProfilePolicy: PolicyGateway}

	prof, bucket, err := router.Elect(member, nil)
	if err != nil {
		t.Fatalf("Elect failed: %v", err)
	}
	if prof != "" {
		t.Fatalf("expected empty profile for gateway policy, got %q", prof)
	}
	if bucket != "3p" {
		t.Fatalf("expected bucket 3p, got %q", bucket)
	}
}

func TestAccountRouter_PinnedAndFallback(t *testing.T) {
	sel := newFakeProfileSelector("dyn-1", "dyn-2")
	router := NewAccountRouter(sel)
	member := &Member{
		Name:              "worker",
		Model:             "gemini-3.8-flash-medium",
		ProfilePolicy:     PolicyPinned,
		PreferredProfiles: []string{"pin-1", "pin-2"},
	}

	// Honors first preferred profile.
	p, _, err := router.Elect(member, nil)
	if err != nil || p != "pin-1" {
		t.Fatalf("expected pin-1, got (%q, %v)", p, err)
	}

	// Falls through to second preferred profile when first is on cooldown.
	router.RecordCooldown("pin-1", 2*time.Minute)
	p, _, err = router.Elect(member, nil)
	if err != nil || p != "pin-2" {
		t.Fatalf("expected pin-2, got (%q, %v)", p, err)
	}

	// Falls back to dynamic pool when all pinned profiles are excluded or on cooldown.
	p, _, err = router.Elect(member, []string{"pin-2"})
	if err != nil || p != "dyn-1" {
		t.Fatalf("expected dynamic fallback dyn-1, got (%q, %v)", p, err)
	}
}

func TestAccountRouter_NoEligibleProfile(t *testing.T) {
	sel := newFakeProfileSelector("dev-a", "dev-b")
	sel.RecordCooldown("dev-a", time.Minute)
	router := NewAccountRouter(sel)

	member := &Member{
		Name:              "worker",
		Model:             "gemini-3.8-flash-low",
		ProfilePolicy:     PolicyPinned,
		PreferredProfiles: []string{"dev-a"},
		ExcludeProfiles:   []string{"dev-b"},
	}

	_, _, err := router.Elect(member, nil)
	if !errors.Is(err, ErrNoEligibleProfile) {
		t.Fatalf("expected ErrNoEligibleProfile, got %v", err)
	}
}

func TestAccountRouter_WeightForModel(t *testing.T) {
	cases := []struct {
		model string
		want  quota.RouteWeight
	}{
		{"gemini-3.8-flash-low", quota.WeightLight},
		{"claude-3-haiku", quota.WeightLight},
		{"gemini-3.8-flash-medium", quota.WeightMedium},
		{"gemini-3.8-flash-high", quota.WeightHeavy},
		{"gemini-4-argon-low", quota.WeightHeavy},
		{"gemini-4-argon-medium", quota.WeightHeavy},
		{"gemini-2.5-pro", quota.WeightHeavy},
		{"claude-3-opus", quota.WeightHeavy},
	}
	for _, tc := range cases {
		got := WeightForModel(tc.model)
		if got != tc.want {
			t.Errorf("WeightForModel(%q) = %q, want %q", tc.model, got, tc.want)
		}
	}
}

func TestAccountRouter_RecommendModel_SpendStrong(t *testing.T) {
	now := time.Date(2026, 12, 25, 22, 0, 0, 0, time.UTC)
	sel := newFakeProfileSelector("dev-a")
	router := NewAccountRouter(sel)

	// Unconfigured router leaves model unchanged.
	dec := router.RecommendModel("dev-a", "gemini-3.8-flash-low", now)
	if dec.Promoted || dec.SelectedModel != "gemini-3.8-flash-low" {
		t.Fatalf("expected unpromoted when unset, got %+v", dec)
	}

	cfg := quota.DefaultSpendStrongConfig()
	router.SpendStrong = &cfg
	router.QuotaBucketProvider = func(profile string) map[string]quota.QuotaBucket {
		return map[string]quota.QuotaBucket{
			"gemini-5h": {
				RemainingFraction: 0.75,
				ResetTime:         now.Add(45 * time.Minute).Format(time.RFC3339),
			},
			"gemini-weekly": {
				RemainingFraction: 0.60,
				ResetTime:         now.Add(72 * time.Hour).Format(time.RFC3339),
			},
		}
	}

	dec = router.RecommendModel("dev-a", "gemini-3.8-flash-low", now)
	if !dec.Promoted || dec.SelectedModel == "gemini-3.8-flash-low" {
		t.Fatalf("expected spend_strong promotion, got %+v", dec)
	}
}

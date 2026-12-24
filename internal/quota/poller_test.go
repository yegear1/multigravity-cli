package quota

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQuotaPoller_CachingAndSingleFlight(t *testing.T) {
	poller := NewQuotaPoller(200 * time.Millisecond)

	var calls atomic.Int32
	gate := make(chan struct{})
	poller.SetProbeFunc(func(ctx context.Context) FleetQuotaSnapshot {
		calls.Add(1)
		<-gate
		return FleetQuotaSnapshot{
			Profiles: []ProfileQuotaItem{
				{
					Name:             "acct-a",
					Authenticated:    true,
					QuotaKnown:       true,
					FiveHourFraction: 0.8,
					WeeklyFraction:   0.7,
					RoutingFraction:  0.7,
					Status:           StatusHealthy,
				},
			},
			UpdatedAt:       time.Now().UTC(),
			AverageFraction: 0.7,
			HealthyCount:    1,
		}
	})

	var wg sync.WaitGroup
	results := make([]FleetQuotaSnapshot, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = poller.ForceRefresh(context.Background())
		}(i)
	}

	// Allow all goroutines to hit single-flight before releasing.
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 single-flight probe call, got %d", got)
	}
	for i, snap := range results {
		if len(snap.Profiles) != 1 || snap.Profiles[0].Name != "acct-a" {
			t.Fatalf("result[%d] missing expected profile: %+v", i, snap)
		}
	}

	// Mutating returned slice must not mutate poller cache.
	results[0].Profiles[0].Name = "mutated"
	cached := poller.Snapshot()
	if cached.Profiles[0].Name != "acct-a" {
		t.Fatalf("cache was mutated via returned snapshot slice: got %q", cached.Profiles[0].Name)
	}
}

func TestQuotaPoller_OnChangeIgnoresUpdatedAt(t *testing.T) {
	poller := NewQuotaPoller(time.Minute)

	var frac atomic.Int64
	frac.Store(80)
	poller.SetProbeFunc(func(ctx context.Context) FleetQuotaSnapshot {
		f := float64(frac.Load()) / 100.0
		return FleetQuotaSnapshot{
			Profiles: []ProfileQuotaItem{
				{
					Name:            "alpha",
					Authenticated:   true,
					QuotaKnown:      true,
					RoutingFraction: f,
					Status:          StatusHealthy,
				},
			},
			UpdatedAt: time.Now().UTC(),
		}
	})

	var notifyCount atomic.Int32
	poller.SetOnChange(func(snap FleetQuotaSnapshot) {
		notifyCount.Add(1)
	})

	poller.ForceRefresh(context.Background())
	time.Sleep(5 * time.Millisecond)
	poller.ForceRefresh(context.Background()) // Only UpdatedAt changes

	if got := notifyCount.Load(); got != 1 {
		t.Fatalf("expected 1 onChange notification when only UpdatedAt changed, got %d", got)
	}

	frac.Store(40)
	poller.ForceRefresh(context.Background())
	if got := notifyCount.Load(); got != 2 {
		t.Fatalf("expected 2 onChange notifications after content change, got %d", got)
	}
}

func TestQuotaPoller_StartStopAndAsyncRefresh(t *testing.T) {
	poller := NewQuotaPoller(25 * time.Millisecond)

	var calls atomic.Int32
	poller.SetProbeFunc(func(ctx context.Context) FleetQuotaSnapshot {
		calls.Add(1)
		return FleetQuotaSnapshot{
			Profiles: []ProfileQuotaItem{
				{
					Name:            "worker-1",
					Authenticated:   true,
					QuotaKnown:      true,
					RoutingFraction: 0.9,
					Status:          StatusHealthy,
				},
			},
			UpdatedAt: time.Now().UTC(),
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	poller.Start(ctx)

	deadline := time.Now().Add(time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	poller.Stop()

	if calls.Load() < 2 {
		t.Fatalf("expected background polling to invoke probe at least twice, got %d", calls.Load())
	}

	afterStop := calls.Load()
	time.Sleep(60 * time.Millisecond)
	if calls.Load() != afterStop {
		t.Fatalf("probe kept running after Stop(): before=%d after=%d", afterStop, calls.Load())
	}
}

func TestQuotaPoller_RankFailoverCandidates(t *testing.T) {
	poller := NewQuotaPoller(time.Minute)
	poller.SetProbeFunc(func(ctx context.Context) FleetQuotaSnapshot {
		return FleetQuotaSnapshot{
			Profiles: []ProfileQuotaItem{
				{Name: "unauth", Authenticated: false, QuotaKnown: false},
				{Name: "cooling", Authenticated: true, InCooldown: true, CooldownReason: "429", QuotaKnown: true, RoutingFraction: 0.95},
				{Name: "exhausted", Authenticated: true, QuotaKnown: true, RoutingFraction: 0.0, FiveHourFraction: 0.0, WeeklyFraction: 0.0},
				{Name: "unknown", Authenticated: true, QuotaKnown: false, RoutingFraction: 0.0},
				{Name: "low", Authenticated: true, QuotaKnown: true, RoutingFraction: 0.10, FiveHourFraction: 0.10, WeeklyFraction: 0.50},
				{Name: "best", Authenticated: true, QuotaKnown: true, RoutingFraction: 0.85, FiveHourFraction: 0.85, WeeklyFraction: 0.90},
				{Name: "excluded", Authenticated: true, QuotaKnown: true, RoutingFraction: 0.99, FiveHourFraction: 0.99, WeeklyFraction: 0.99},
			},
			UpdatedAt: time.Now().UTC(),
		}
	})

	poller.ForceRefresh(context.Background())

	ranked := poller.RankFailoverCandidates("excluded", "gemini-4-argon-medium")
	wantOrder := []string{"best", "low", "unknown", "exhausted", "cooling", "unauth"}
	if len(ranked) != len(wantOrder) {
		t.Fatalf("expected %d candidates, got %d: %+v", len(wantOrder), len(ranked), ranked)
	}
	for i, want := range wantOrder {
		if ranked[i].Profile != want {
			t.Errorf("rank[%d]: want %q, got %q (all=%+v)", i, want, ranked[i].Profile, ranked)
		}
	}
	if !strings.Contains(ranked[1].Reason, "safety threshold") {
		t.Errorf("expected low candidate to mention safety threshold for reasoning model, got %q", ranked[1].Reason)
	}
}

func TestQuotaPoller_DefaultProbeMergesAuthLiveHistoryCooldownWithoutSecrets(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tmpHome)

	// Reset cooldown pool to isolated temp path.
	restorePool := SetTestCooldownPoolPath(filepath.Join(tmpHome, ".multigravity", "cooldown-pool.json"))
	defer restorePool()
	ResetSharedCooldowns()
	defer ResetSharedCooldowns()

	createTestProfile := func(name string, authOnly bool, authenticated bool, email string) string {
		dir := filepath.Join(tmpHome, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if authOnly {
			if err := os.WriteFile(filepath.Join(dir, ".auth_only"), []byte(""), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if authenticated {
			credDir := filepath.Join(dir, ".gemini", "antigravity-cli")
			if err := os.MkdirAll(credDir, 0o700); err != nil {
				t.Fatal(err)
			}
			cred := `{"token":{"access_token":"secret-access-token","refresh_token":"secret-refresh-token","token_type":"Bearer","expiry":"2099-01-01T00:00:00Z"},"auth_method":"consumer"}`
			if err := os.WriteFile(filepath.Join(credDir, "antigravity-oauth-token"), []byte(cred), 0o600); err != nil {
				t.Fatal(err)
			}
			acct := `{"email":"` + email + `","name":"Test User"}`
			if err := os.WriteFile(filepath.Join(credDir, "account.json"), []byte(acct), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	createTestProfile("live-prof", false, true, "live@example.com")
	createTestProfile("hist-prof", true, true, "hist@example.com")
	createTestProfile("cool-prof", false, true, "cool@example.com")
	createTestProfile("unknown-prof", false, true, "unknown@example.com")
	createTestProfile("unauth-prof", false, false, "")

	// Seed history for hist-prof (no live server running for it).
	now := time.Now().UTC()
	if err := RecordQuotaSnapshot("hist-prof", &QuotaSummaryResponse{
		Response: QuotaResponse{
			Groups: []QuotaGroup{
				{
					DisplayName: "Gemini",
					Buckets: []QuotaBucket{
						{BucketID: "gemini-5h", RemainingFraction: 0.65, ResetTime: now.Add(2 * time.Hour).Format(time.RFC3339), WindowType: Window5h},
						{BucketID: "gemini-weekly", RemainingFraction: 0.45, ResetTime: now.Add(48 * time.Hour).Format(time.RFC3339), WindowType: WindowWeekly},
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("failed to seed quota history: %v", err)
	}

	// Put cool-prof on cooldown via shared pool.
	if err := RecordCooldown("profile:cool-prof", 10*time.Minute, "http 429", SourceGateway); err != nil {
		t.Fatalf("failed to record cooldown: %v", err)
	}

	// Mock live server for live-prof with CSRF token (must never serialize).
	restoreHooks := SetTestHooks(func(target string) ([]ActiveServer, error) {
		return []ActiveServer{
			{
				Profile:    "live-prof",
				PID:        4242,
				Port:       9999,
				CSRF:       "super-secret-csrf-token",
				QuotaKnown: true,
				Data: &QuotaSummaryResponse{
					Response: QuotaResponse{
						Groups: []QuotaGroup{
							{
								DisplayName: "Gemini",
								Buckets: []QuotaBucket{
									{BucketID: "gemini-5h", RemainingFraction: 0.90, ResetTime: now.Add(3 * time.Hour).Format(time.RFC3339), WindowType: Window5h},
									{BucketID: "gemini-weekly", RemainingFraction: 0.80, ResetTime: now.Add(72 * time.Hour).Format(time.RFC3339), WindowType: WindowWeekly},
								},
							},
						},
					},
				},
			},
		}, nil
	})
	defer restoreHooks()

	poller := NewQuotaPoller(time.Minute)
	snap := poller.ForceRefresh(context.Background())

	rawJSON, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	jsonStr := string(rawJSON)
	for _, secret := range []string{"super-secret-csrf-token", "secret-access-token", "secret-refresh-token", "csrf"} {
		if strings.Contains(strings.ToLower(jsonStr), strings.ToLower(secret)) {
			t.Fatalf("serialized snapshot leaked sensitive substring %q: %s", secret, jsonStr)
		}
	}

	byName := make(map[string]ProfileQuotaItem, len(snap.Profiles))
	for _, item := range snap.Profiles {
		byName[item.Name] = item
	}

	// Live profile
	liveItem := byName["live-prof"]
	if !liveItem.Authenticated || liveItem.Email != "live@example.com" || !liveItem.QuotaKnown {
		t.Fatalf("unexpected live-prof item: %+v", liveItem)
	}
	if liveItem.FiveHourFraction != 0.90 || liveItem.WeeklyFraction != 0.80 || liveItem.RoutingFraction != 0.80 || liveItem.Status != StatusHealthy {
		t.Fatalf("unexpected live-prof fractions/status: %+v", liveItem)
	}

	// History fallback profile
	histItem := byName["hist-prof"]
	if !histItem.AuthOnly || !histItem.QuotaKnown || histItem.RoutingFraction != 0.45 || histItem.FiveHourFraction != 0.65 || histItem.Status != StatusHealthy {
		t.Fatalf("unexpected hist-prof item: %+v", histItem)
	}

	// Cooldown profile
	coolItem := byName["cool-prof"]
	if !coolItem.InCooldown || coolItem.Status != StatusCooldown || coolItem.CooldownUntil == "" || coolItem.CooldownReason != "http 429" {
		t.Fatalf("unexpected cool-prof item: %+v", coolItem)
	}

	// Unknown profile must NOT revert to 1.0 (INVARIANTS.md §12)
	unkItem := byName["unknown-prof"]
	if unkItem.QuotaKnown || unkItem.RoutingFraction != 0 || unkItem.Status != StatusUnknown {
		t.Fatalf("expected unknown-prof to remain unknown with 0 fraction, got: %+v", unkItem)
	}

	// Unauthenticated profile
	unauthItem := byName["unauth-prof"]
	if unauthItem.Authenticated || unauthItem.Status != StatusUnauthenticated {
		t.Fatalf("unexpected unauth-prof item: %+v", unauthItem)
	}

	if snap.HealthyCount != 2 {
		t.Errorf("expected HealthyCount=2, got %d", snap.HealthyCount)
	}
	if snap.ExhaustedCount != 1 {
		t.Errorf("expected ExhaustedCount=1, got %d", snap.ExhaustedCount)
	}
	wantAvg := (0.80 + 0.45) / 2.0
	if snap.AverageFraction < wantAvg-0.001 || snap.AverageFraction > wantAvg+0.001 {
		t.Errorf("expected AverageFraction=%.3f, got %.3f", wantAvg, snap.AverageFraction)
	}
}

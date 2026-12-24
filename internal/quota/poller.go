package quota

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/auth"
	"github.com/ye-dev/multigravity-cli/internal/profile"
)

const (
	// DefaultPollTTL is the default cache TTL for QuotaPoller snapshots.
	DefaultPollTTL = 10 * time.Second

	// Status constants for ProfileQuotaItem.
	StatusHealthy         = "healthy"
	StatusWarning         = "warning"
	StatusCritical        = "critical"
	StatusCooldown        = "cooldown"
	StatusUnauthenticated = "unauthenticated"
	StatusUnknown         = "unknown"

	defaultWarningThreshold = 0.20
	asyncRefreshTimeout     = 15 * time.Second
)

// ProfileQuotaItem holds the cached quota, auth, running, and cooldown status for a single profile.
// It never exposes OAuth tokens or CSRF tokens (INVARIANTS.md §10).
type ProfileQuotaItem struct {
	Name             string  `json:"name"`
	Email            string  `json:"email,omitempty"`
	AuthOnly         bool    `json:"auth_only"`
	Authenticated    bool    `json:"authenticated"`
	Running          bool    `json:"running"`
	QuotaKnown       bool    `json:"quota_known"`
	FiveHourFraction float64 `json:"five_hour_fraction"`
	WeeklyFraction   float64 `json:"weekly_fraction"`
	RoutingFraction  float64 `json:"routing_fraction"`
	FiveHourResetAt  string  `json:"five_hour_reset_at,omitempty"`
	WeeklyResetAt    string  `json:"weekly_reset_at,omitempty"`
	InCooldown       bool    `json:"in_cooldown"`
	CooldownUntil    string  `json:"cooldown_until,omitempty"`
	CooldownReason   string  `json:"cooldown_reason,omitempty"`
	Status           string  `json:"status"`
	Score            float64 `json:"score"`
}

// FleetQuotaSnapshot is a point-in-time snapshot across all profiles.
type FleetQuotaSnapshot struct {
	Profiles        []ProfileQuotaItem `json:"profiles"`
	UpdatedAt       time.Time          `json:"updated_at"`
	AverageFraction float64            `json:"average_fraction"`
	HealthyCount    int                `json:"healthy_count"`
	ExhaustedCount  int                `json:"exhausted_count"`
}

// FailoverCandidate represents a ranked profile candidate for failover routing.
type FailoverCandidate struct {
	Profile          string  `json:"profile"`
	Email            string  `json:"email,omitempty"`
	Score            float64 `json:"score"`
	RoutingFraction  float64 `json:"routing_fraction"`
	FiveHourFraction float64 `json:"five_hour_fraction"`
	WeeklyFraction   float64 `json:"weekly_fraction"`
	QuotaKnown       bool    `json:"quota_known"`
	Authenticated    bool    `json:"authenticated"`
	InCooldown       bool    `json:"in_cooldown"`
	CooldownUntil    string  `json:"cooldown_until,omitempty"`
	Reason           string  `json:"reason,omitempty"`
}

// QuotaPoller maintains a cached fleet quota snapshot refreshed periodically in the background
// with single-flight deduplication and change notifications.
type QuotaPoller struct {
	ttl time.Duration

	mu        sync.RWMutex
	cached    FleetQuotaSnapshot
	hasCached bool
	lastSig   string
	inFlight  chan struct{}
	probeFunc func(ctx context.Context) FleetQuotaSnapshot
	onChange  func(FleetQuotaSnapshot)

	lifecycleMu sync.Mutex
	bgCancel    context.CancelFunc
	bgCtx       context.Context
	bgWg        sync.WaitGroup
}

// NewQuotaPoller creates a new QuotaPoller with the given cache TTL (defaulting to 10s when <= 0).
func NewQuotaPoller(ttl time.Duration) *QuotaPoller {
	if ttl <= 0 {
		ttl = DefaultPollTTL
	}
	p := &QuotaPoller{
		ttl: ttl,
		cached: FleetQuotaSnapshot{
			Profiles: []ProfileQuotaItem{},
		},
	}
	p.probeFunc = p.defaultProbe
	return p
}

// SetProbeFunc overrides the probe function used to collect fleet snapshots (useful for hermetic tests).
func (p *QuotaPoller) SetProbeFunc(fn func(ctx context.Context) FleetQuotaSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if fn == nil {
		p.probeFunc = p.defaultProbe
		return
	}
	p.probeFunc = fn
}

// SetOnChange registers a callback invoked whenever the serialized snapshot content changes
// (ignoring UpdatedAt). Passing nil clears the callback.
func (p *QuotaPoller) SetOnChange(fn func(FleetQuotaSnapshot)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onChange = fn
}

// Start launches the background polling loop bound to ctx. Calling Start again restarts the loop.
func (p *QuotaPoller) Start(ctx context.Context) {
	p.Stop()

	if ctx == nil {
		ctx = context.Background()
	}
	bgCtx, cancel := context.WithCancel(ctx)

	p.lifecycleMu.Lock()
	p.bgCtx = bgCtx
	p.bgCancel = cancel
	p.bgWg.Add(1)
	p.lifecycleMu.Unlock()

	go func() {
		defer p.bgWg.Done()

		// Perform an initial refresh immediately.
		p.ForceRefresh(bgCtx)

		ticker := time.NewTicker(p.ttl)
		defer ticker.Stop()

		for {
			select {
			case <-bgCtx.Done():
				return
			case <-ticker.C:
				p.ForceRefresh(bgCtx)
			}
		}
	}()
}

// Stop stops the background polling loop and waits for it to exit.
func (p *QuotaPoller) Stop() {
	p.lifecycleMu.Lock()
	cancel := p.bgCancel
	p.bgCancel = nil
	p.bgCtx = nil
	p.lifecycleMu.Unlock()

	if cancel != nil {
		cancel()
		p.bgWg.Wait()
	}
}

// Snapshot returns the cached FleetQuotaSnapshot immediately without blocking.
// If the cache is absent or stale, it triggers an asynchronous single-flight refresh.
func (p *QuotaPoller) Snapshot() FleetQuotaSnapshot {
	p.mu.RLock()
	snap := cloneFleetSnapshot(p.cached)
	stale := !p.hasCached || time.Since(p.cached.UpdatedAt) >= p.ttl
	alreadyInFlight := p.inFlight != nil
	p.mu.RUnlock()

	if stale && !alreadyInFlight {
		go func() {
			ctx, cancel := p.asyncContext()
			defer cancel()
			p.ForceRefresh(ctx)
		}()
	}

	return snap
}

func (p *QuotaPoller) asyncContext() (context.Context, context.CancelFunc) {
	p.lifecycleMu.Lock()
	base := p.bgCtx
	p.lifecycleMu.Unlock()

	if base == nil {
		base = context.Background()
	}
	return context.WithTimeout(base, asyncRefreshTimeout)
}

// ForceRefresh refreshes the snapshot synchronously using single-flight deduplication.
// Concurrent callers share the in-flight probe unless their context expires first.
func (p *QuotaPoller) ForceRefresh(ctx context.Context) FleetQuotaSnapshot {
	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.Lock()
	if flight := p.inFlight; flight != nil {
		p.mu.Unlock()
		select {
		case <-flight:
			p.mu.RLock()
			defer p.mu.RUnlock()
			return cloneFleetSnapshot(p.cached)
		case <-ctx.Done():
			p.mu.RLock()
			defer p.mu.RUnlock()
			return cloneFleetSnapshot(p.cached)
		}
	}

	flight := make(chan struct{})
	p.inFlight = flight
	probe := p.probeFunc
	p.mu.Unlock()

	var snap FleetQuotaSnapshot
	if probe != nil {
		snap = probe(ctx)
	}
	if snap.Profiles == nil {
		snap.Profiles = []ProfileQuotaItem{}
	}
	if snap.UpdatedAt.IsZero() {
		snap.UpdatedAt = time.Now().UTC()
	}

	sig := snapshotSignature(snap)

	p.mu.Lock()
	p.cached = cloneFleetSnapshot(snap)
	p.hasCached = true
	changed := sig != p.lastSig
	p.lastSig = sig
	onChange := p.onChange
	p.inFlight = nil
	close(flight)
	out := cloneFleetSnapshot(p.cached)
	p.mu.Unlock()

	if changed && onChange != nil {
		onChange(cloneFleetSnapshot(out))
	}

	return out
}

// RankFailoverCandidates ranks profiles from the cached snapshot descending by score,
// excluding excludeProfile (if non-empty). Authenticated, non-cooldown profiles with the
// highest remaining quota always appear first.
func (p *QuotaPoller) RankFailoverCandidates(excludeProfile, model string) []FailoverCandidate {
	exclude := strings.TrimSpace(excludeProfile)
	snap := p.Snapshot()

	candidates := make([]FailoverCandidate, 0, len(snap.Profiles))
	for _, item := range snap.Profiles {
		if exclude != "" && item.Name == exclude {
			continue
		}
		score, reason := scoreProfileItem(item, model)
		candidates = append(candidates, FailoverCandidate{
			Profile:          item.Name,
			Email:            item.Email,
			Score:            score,
			RoutingFraction:  item.RoutingFraction,
			FiveHourFraction: item.FiveHourFraction,
			WeeklyFraction:   item.WeeklyFraction,
			QuotaKnown:       item.QuotaKnown,
			Authenticated:    item.Authenticated,
			InCooldown:       item.InCooldown,
			CooldownUntil:    item.CooldownUntil,
			Reason:           reason,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.RoutingFraction != b.RoutingFraction {
			return a.RoutingFraction > b.RoutingFraction
		}
		return a.Profile < b.Profile
	})

	return candidates
}

func (p *QuotaPoller) defaultProbe(ctx context.Context) FleetQuotaSnapshot {
	now := time.Now().UTC()
	snap := FleetQuotaSnapshot{
		Profiles:  []ProfileQuotaItem{},
		UpdatedAt: now,
	}

	profiles, err := profile.GetProfiles()
	if err != nil || len(profiles) == 0 {
		return snap
	}

	liveByProfile := make(map[string]ActiveServer)
	if live, err := FindActiveServers(""); err == nil {
		client := NewClient(2 * time.Second)
		for _, srv := range live {
			if ctx.Err() != nil {
				break
			}
			prof := strings.TrimSpace(srv.Profile)
			if prof == "" || prof == "host" {
				continue
			}
			if srv.Data == nil && srv.Port > 0 && srv.CSRF != "" {
				if data, qErr := client.RetrieveUserQuotaSummary(srv.Port, srv.CSRF); qErr == nil && data != nil {
					srv.Data = data
					srv.QuotaKnown = true
				}
			}
			if srv.Data != nil {
				// Keep the server with the tightest routing fraction or first valid one.
				if _, exists := liveByProfile[prof]; !exists {
					liveByProfile[prof] = srv
				}
			}
		}
	}

	pool, _ := readCooldownPoolFile(getCooldownPoolPath())

	var knownSum float64
	var knownCount int

	for _, prof := range profiles {
		if ctx.Err() != nil {
			break
		}

		item := ProfileQuotaItem{
			Name:     prof.Name,
			AuthOnly: prof.Type == "auth-only",
			Running:  prof.IsRunning,
		}

		// Read auth metadata only — never expose access or refresh tokens.
		if sess, aErr := auth.Status(prof.Name, prof.Path); aErr == nil {
			item.Authenticated = sess.Authenticated
			item.Email = sess.Email
		}

		// Merge cross-profile cooldown pool state.
		if inCD, until, reason := profileCooldownState(prof.Name, pool, now); inCD {
			item.InCooldown = true
			if !until.IsZero() {
				item.CooldownUntil = until.UTC().Format(time.RFC3339)
			}
			item.CooldownReason = reason
		}

		// Prefer live language server quota telemetry; fall back to latest history sample.
		if srv, ok := liveByProfile[prof.Name]; ok && srv.Data != nil {
			applySummaryToItem(&item, srv.Data, now)
		} else if series, sErr := LoadSeries(prof.Name, HistoryQuery{Source: SourceQuota, Limit: 5}); sErr == nil && series != nil {
			applyLatestHistoryToItem(&item, series.Samples, now)
		}

		item.Status = classifyItemStatus(item)
		item.Score, _ = scoreProfileItem(item, "")

		if item.QuotaKnown {
			knownSum += item.RoutingFraction
			knownCount++
		}
		switch item.Status {
		case StatusHealthy:
			snap.HealthyCount++
		case StatusCritical, StatusCooldown:
			snap.ExhaustedCount++
		}

		snap.Profiles = append(snap.Profiles, item)
	}

	if knownCount > 0 {
		snap.AverageFraction = knownSum / float64(knownCount)
	}

	return snap
}

func profileCooldownState(profileName string, pool *CooldownPool, now time.Time) (bool, time.Time, string) {
	target := "profile:" + profileName

	profileCooldownMu.RLock()
	until, ok := profileCooldowns[profileName]
	profileCooldownMu.RUnlock()
	if ok && now.Before(until) {
		return true, until, "profile cooldown"
	}

	sharedCooldownMu.RLock()
	sharedEntry, sharedOK := sharedCooldowns[target]
	sharedCooldownMu.RUnlock()
	if sharedOK && now.Before(sharedEntry.Until) {
		return true, sharedEntry.Until, sharedEntry.Reason
	}

	if pool != nil && pool.Entries != nil {
		if entry, found := pool.Entries[target]; found && now.Before(entry.Until) {
			return true, entry.Until, entry.Reason
		}
	}

	return false, time.Time{}, ""
}

func applySummaryToItem(item *ProfileQuotaItem, data *QuotaSummaryResponse, now time.Time) {
	if data == nil {
		return
	}
	var points []BucketPoint
	for _, group := range data.Response.Groups {
		for _, b := range group.Buckets {
			window := b.WindowType
			if window == "" {
				window = ClassifyWindow(b, now)
			}
			points = append(points, BucketPoint{
				BucketID:          b.BucketID,
				DisplayName:       b.DisplayName,
				WindowType:        window,
				RemainingFraction: b.RemainingFraction,
				ResetTime:         b.ResetTime,
			})
		}
	}
	applyBucketPointsToItem(item, points, now)
}

func applyLatestHistoryToItem(item *ProfileQuotaItem, samples []Sample, now time.Time) {
	for i := len(samples) - 1; i >= 0; i-- {
		if samples[i].Source == SourceQuota && len(samples[i].Buckets) > 0 {
			applyBucketPointsToItem(item, samples[i].Buckets, now)
			return
		}
	}
}

// applyBucketPointsToItem extracts 5h, weekly, and tightest routing fractions.
// Per INVARIANTS.md §12, unknown quota remains QuotaKnown=false with fraction 0.
func applyBucketPointsToItem(item *ProfileQuotaItem, buckets []BucketPoint, now time.Time) {
	var best5h, bestWeekly *BucketPoint
	for i := range buckets {
		b := buckets[i]
		window := b.WindowType
		if window != Window5h && window != WindowWeekly {
			window = ClassifyWindow(QuotaBucket{
				BucketID:          b.BucketID,
				DisplayName:       b.DisplayName,
				RemainingFraction: b.RemainingFraction,
				ResetTime:         b.ResetTime,
			}, now)
		}
		switch window {
		case Window5h:
			if best5h == nil || b.RemainingFraction < best5h.RemainingFraction {
				copied := b
				best5h = &copied
			}
		case WindowWeekly:
			if bestWeekly == nil || b.RemainingFraction < bestWeekly.RemainingFraction {
				copied := b
				bestWeekly = &copied
			}
		}
	}

	if best5h == nil && bestWeekly == nil {
		item.QuotaKnown = false
		item.RoutingFraction = 0
		return
	}

	item.QuotaKnown = true
	routing := 0.0
	hasRouting := false

	if best5h != nil {
		item.FiveHourFraction = best5h.RemainingFraction
		item.FiveHourResetAt = best5h.ResetTime
		routing = best5h.RemainingFraction
		hasRouting = true
	}
	if bestWeekly != nil {
		item.WeeklyFraction = bestWeekly.RemainingFraction
		item.WeeklyResetAt = bestWeekly.ResetTime
		if !hasRouting || bestWeekly.RemainingFraction < routing {
			routing = bestWeekly.RemainingFraction
		}
	}
	item.RoutingFraction = routing
}

func classifyItemStatus(item ProfileQuotaItem) string {
	if !item.Authenticated {
		return StatusUnauthenticated
	}
	if item.InCooldown {
		return StatusCooldown
	}
	if !item.QuotaKnown {
		return StatusUnknown
	}
	if item.RoutingFraction <= CriticalQuotaThreshold {
		return StatusCritical
	}
	if item.RoutingFraction < defaultWarningThreshold {
		return StatusWarning
	}
	return StatusHealthy
}

func scoreProfileItem(item ProfileQuotaItem, model string) (float64, string) {
	if !item.Authenticated {
		return -1000, "unauthenticated"
	}
	if item.InCooldown {
		if item.CooldownReason != "" {
			return -500, "cooldown: " + item.CooldownReason
		}
		return -500, "in cooldown"
	}
	if !item.QuotaKnown {
		return 5, "quota unknown"
	}
	if item.RoutingFraction <= CriticalQuotaThreshold {
		return item.RoutingFraction * 100.0, fmt.Sprintf("critical quota (%.0f%% remaining)", item.RoutingFraction*100)
	}

	tieBreak := (item.FiveHourFraction + item.WeeklyFraction) * 0.5
	threshold := CriticalQuotaThreshold
	if strings.TrimSpace(model) != "" {
		threshold = SafetyThresholdForModel(model, WeightMedium)
	}
	if item.RoutingFraction < threshold {
		return 50.0 + item.RoutingFraction*100.0 + tieBreak, fmt.Sprintf("below safety threshold for %s (%.0f%% remaining)", model, item.RoutingFraction*100)
	}

	return 100.0 + item.RoutingFraction*100.0 + tieBreak, fmt.Sprintf("available quota (%.0f%% remaining)", item.RoutingFraction*100)
}

func snapshotSignature(snap FleetQuotaSnapshot) string {
	comparable := snap
	comparable.UpdatedAt = time.Time{}
	data, err := json.Marshal(comparable)
	if err != nil {
		return ""
	}
	return string(data)
}

func cloneFleetSnapshot(snap FleetQuotaSnapshot) FleetQuotaSnapshot {
	out := snap
	if snap.Profiles == nil {
		out.Profiles = []ProfileQuotaItem{}
		return out
	}
	out.Profiles = make([]ProfileQuotaItem, len(snap.Profiles))
	copy(out.Profiles, snap.Profiles)
	return out
}

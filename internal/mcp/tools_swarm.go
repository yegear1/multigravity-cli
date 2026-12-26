package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
	"github.com/ye-dev/multigravity-cli/internal/quota"
	"github.com/ye-dev/multigravity-cli/internal/swarm"
	"github.com/ye-dev/multigravity-cli/internal/worktree"
)

const (
	defaultSwarmWaitSeconds = 120
	maxSwarmWaitSeconds     = 300
	swarmWaitPollInterval   = 200 * time.Millisecond
	swarmStuckThreshold     = 10 * time.Minute
)

// SwarmSchedulerResolver returns the live *swarm.Scheduler for a swarm, or nil when none is attached.
type SwarmSchedulerResolver func(repoPath, swarmID string) *swarm.Scheduler

var (
	swarmSchedulerResolverMu sync.RWMutex
	swarmSchedulerResolverFn SwarmSchedulerResolver
)

// SetSwarmSchedulerResolver registers a hook used by swarm_add and swarm_post to bridge to a live scheduler.
func SetSwarmSchedulerResolver(fn SwarmSchedulerResolver) {
	swarmSchedulerResolverMu.Lock()
	defer swarmSchedulerResolverMu.Unlock()
	swarmSchedulerResolverFn = fn
}

func resolveSwarmScheduler(repoPath, swarmID string) *swarm.Scheduler {
	swarmSchedulerResolverMu.RLock()
	fn := swarmSchedulerResolverFn
	swarmSchedulerResolverMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(repoPath, swarmID)
}

func openMCPSwarmStore(repoPath, swarmID string) (*swarm.Store, error) {
	repo := strings.TrimSpace(repoPath)
	if repo == "" {
		var err error
		repo, err = os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("failed to determine repository path: %w", err)
		}
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve repo_path: %w", err)
	}
	return swarm.Open(absRepo, swarmID)
}

func sortedMembersSlice(roster *swarm.Roster) []*swarm.Member {
	out := make([]*swarm.Member, 0, len(roster.Members))
	for _, m := range roster.Members {
		if m != nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func swarmActiveProfilesAndStalled(roster *swarm.Roster) ([]string, []string) {
	profSet := make(map[string]bool)
	stalled := []string{}
	now := time.Now().UTC()

	for _, m := range roster.Members {
		if m == nil || m.Killed || m.State == swarm.StateKilled {
			continue
		}
		if m.ActiveProfile != "" {
			profSet[m.ActiveProfile] = true
		}
		if m.State == swarm.StateWorking && !roster.UpdatedAt.IsZero() && now.Sub(roster.UpdatedAt) > swarmStuckThreshold {
			stalled = append(stalled, m.Name)
		}
	}

	profiles := make([]string, 0, len(profSet))
	for p := range profSet {
		profiles = append(profiles, p)
	}
	sort.Strings(profiles)
	sort.Strings(stalled)
	return profiles, stalled
}

func expandMCPSwarmMembers(baseName, baseBrief string, n int, tasks []string) ([]string, []string) {
	if len(tasks) > 0 {
		names := make([]string, 0, len(tasks))
		briefs := make([]string, 0, len(tasks))
		for i, task := range tasks {
			name := fmt.Sprintf("%s-%d", baseName, i+1)
			b := strings.TrimSpace(baseBrief)
			t := strings.TrimSpace(task)
			switch {
			case b != "" && t != "":
				b = b + "\n\nTask: " + t
			case t != "":
				b = t
			}
			names = append(names, name)
			briefs = append(briefs, b)
		}
		return names, briefs
	}
	if n > 1 {
		names := make([]string, 0, n)
		briefs := make([]string, 0, n)
		for i := 1; i <= n; i++ {
			names = append(names, fmt.Sprintf("%s-%d", baseName, i))
			briefs = append(briefs, baseBrief)
		}
		return names, briefs
	}
	return []string{baseName}, []string{baseBrief}
}

func resolveMCPSwarmMemberTaskID(member *swarm.Member) string {
	if member == nil {
		return ""
	}
	if strings.TrimSpace(member.ActiveTaskID) != "" {
		return strings.TrimSpace(member.ActiveTaskID)
	}
	for i := len(member.AccountHistory) - 1; i >= 0; i-- {
		e := member.AccountHistory[i]
		if e.Outcome == "completed" && strings.TrimSpace(e.TaskID) != "" {
			return strings.TrimSpace(e.TaskID)
		}
	}
	for i := len(member.AccountHistory) - 1; i >= 0; i-- {
		e := member.AccountHistory[i]
		if strings.TrimSpace(e.TaskID) != "" {
			return strings.TrimSpace(e.TaskID)
		}
	}
	return ""
}

func matchTargetMembers(roster *swarm.Roster, name string, skipKilled bool) []string {
	target := strings.TrimSpace(name)
	if target == "" || strings.EqualFold(target, "all") {
		names := make([]string, 0, len(roster.Members))
		for _, m := range roster.Members {
			if m == nil {
				continue
			}
			if skipKilled && (m.Killed || m.State == swarm.StateKilled) {
				continue
			}
			names = append(names, m.Name)
		}
		sort.Strings(names)
		return names
	}

	if m, ok := roster.Members[target]; ok && m != nil {
		if skipKilled && (m.Killed || m.State == swarm.StateKilled) {
			return nil
		}
		return []string{m.Name}
	}

	// Group prefix fallback (e.g. "parser" matches "parser-1", "parser-2").
	prefixMatches := make([]string, 0)
	for _, m := range roster.Members {
		if m == nil {
			continue
		}
		if skipKilled && (m.Killed || m.State == swarm.StateKilled) {
			continue
		}
		if strings.EqualFold(swarm.CopyPrefix(m.Name), target) {
			prefixMatches = append(prefixMatches, m.Name)
		}
	}
	sort.Strings(prefixMatches)
	return prefixMatches
}

func registerSwarmTools(s *Server) {
	type swarmCreateParams struct {
		Title         string `json:"title" description:"Human-readable title for the swarm." required:"true"`
		RepoPath      string `json:"repo_path" description:"Repository path where .multigravity/swarms state is stored (defaults to cwd)."`
		DefaultModel  string `json:"default_model" description:"Default model assigned to new swarm members."`
		ProfilePolicy string `json:"profile_policy" description:"Default profile routing policy for coordinator/members: auto, pool_round_robin, gateway, or pinned." enum:"auto,pool_round_robin,gateway,pinned"`
		WithMonitor   bool   `json:"with_monitor" description:"When true, adds a monitor member watching for stalled workers."`
	}
	RegisterTypedTool(s, "swarm_create", "Create an account-agnostic multi-profile swarm under <repo>/.multigravity/swarms/<swarm-id>/.", func(ctx context.Context, params swarmCreateParams) (*CallToolResult, error) {
		if params.Title == "" {
			return nil, fmt.Errorf("title is required")
		}
		repo := params.RepoPath
		if repo == "" {
			var err error
			repo, err = os.Getwd()
			if err != nil {
				return nil, fmt.Errorf("failed to determine repository path: %w", err)
			}
		}

		roster, err := swarm.Create(swarm.CreateSwarmOptions{
			Title:         params.Title,
			RepoPath:      repo,
			DefaultModel:  params.DefaultModel,
			ProfilePolicy: swarm.ProfilePolicy(params.ProfilePolicy),
		})
		if err != nil {
			return nil, err
		}

		store, err := swarm.Open(roster.RepoPath, roster.ID)
		if err != nil {
			return nil, err
		}
		if params.WithMonitor {
			_, _, err = store.AddMember(swarm.AddMemberOptions{
				Name:          "monitor",
				Role:          swarm.RoleMonitor,
				Brief:         "Monitor swarm progress and alert @coordinator if workers stall.",
				WorkspaceMode: swarm.WorkspaceInherit,
			})
			if err != nil {
				return nil, err
			}
		}

		return toJSONText(map[string]any{
			"swarm_id": roster.ID,
			"dir":      store.Dir(),
			"status":   roster.Status,
		})
	})

	type swarmStatusParams struct {
		SwarmID  string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		RepoPath string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_status", "Return swarm roster, head sequence, channels, active profiles, and stalled workers.", func(ctx context.Context, params swarmStatusParams) (*CallToolResult, error) {
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		roster, err := store.LoadRoster()
		if err != nil {
			return nil, err
		}
		res, err := store.ReadMessages(swarm.ReadOptions{})
		if err != nil {
			return nil, err
		}
		activeProfiles, stalled := swarmActiveProfilesAndStalled(roster)
		channels := roster.Channels
		if channels == nil {
			channels = []swarm.Channel{}
		}
		return toJSONText(map[string]any{
			"id":              roster.ID,
			"title":           roster.Title,
			"status":          roster.Status,
			"head":            res.Head,
			"channels":        channels,
			"members":         sortedMembersSlice(roster),
			"active_profiles": activeProfiles,
			"stalled":         stalled,
		})
	})

	type swarmAddParams struct {
		SwarmID       string   `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Name          string   `json:"name" description:"Member name (or base name when n > 1 or tasks is set)." required:"true"`
		Brief         string   `json:"brief" description:"Public assignment brief posted as @name <brief>." required:"true"`
		Role          string   `json:"role" description:"Member role: worker, verifier, monitor, or coordinator." enum:"worker,verifier,monitor,coordinator"`
		Model         string   `json:"model" description:"Target model override for this member."`
		AgentType     string   `json:"agent_type" description:"Agent runner type (e.g. agy, claude, aider, opencode, codex)."`
		ProfilePolicy string   `json:"profile_policy" description:"Profile routing policy: auto, pool_round_robin, gateway, or pinned." enum:"auto,pool_round_robin,gateway,pinned"`
		WorkspaceMode string   `json:"workspace_mode" description:"Workspace isolation mode: worktree, mirror, or inherit." enum:"worktree,mirror,inherit"`
		Paths         []string `json:"paths" description:"Mutable file/directory ownership globs for this member."`
		Read          []string `json:"read" description:"Line-ranged read hints injected into synthesized prompts."`
		Verify        string   `json:"verify" description:"Verification command executed after the member turn."`
		Channels      []string `json:"channels" description:"Initial channel subscriptions."`
		N             *int     `json:"n" description:"Spawn n copies named <name>-1..<name>-<n> sharing the same brief."`
		Tasks         []string `json:"tasks" description:"Spawn sharded copies named <name>-1..<name>-<k>, one per task slice."`
		RepoPath      string   `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_add", "Add a logical member (or sharded group via n or tasks) to a swarm and post its public brief.", func(ctx context.Context, params swarmAddParams) (*CallToolResult, error) {
		if params.Name == "" {
			return nil, fmt.Errorf("name is required")
		}
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}

		names, briefs := expandMCPSwarmMembers(params.Name, params.Brief, intOr(params.N, 1), params.Tasks)
		added := make([]string, 0, len(names))
		toWake := make([]string, 0, len(names))
		briefSeqs := make([]int, 0, len(names))

		for i, name := range names {
			member, msg, aErr := store.AddMember(swarm.AddMemberOptions{
				Name:          name,
				Role:          swarm.MemberRole(params.Role),
				Brief:         briefs[i],
				Model:         params.Model,
				AgentType:     params.AgentType,
				ProfilePolicy: swarm.ProfilePolicy(params.ProfilePolicy),
				WorkspaceMode: swarm.WorkspaceMode(params.WorkspaceMode),
				Paths:         params.Paths,
				Read:          params.Read,
				Verify:        params.Verify,
				Channels:      params.Channels,
			})
			if aErr != nil {
				return nil, aErr
			}
			added = append(added, member.Name)
			if member.Role != swarm.RoleCoordinator && !strings.EqualFold(member.Name, "coordinator") {
				toWake = append(toWake, member.Name)
			}
			briefSeqs = append(briefSeqs, msg.Seq)
		}

		if len(toWake) > 0 {
			if sched := resolveSwarmScheduler(store.RepoPath(), store.SwarmID()); sched != nil {
				sched.Enqueue(toWake...)
			}
		}

		return toJSONText(map[string]any{
			"added":      added,
			"brief_seqs": briefSeqs,
		})
	})

	type swarmPostParams struct {
		SwarmID  string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Text     string `json:"text" description:"Message body (supports @name, @all, @#channel mentions)." required:"true"`
		Agent    string `json:"agent" description:"Sender member name (defaults to coordinator)."`
		Channel  string `json:"channel" description:"Target channel (defaults to main)."`
		RepoPath string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_post", "Post a message to a swarm board channel and resolve @mention / @all / @#channel wake targets.", func(ctx context.Context, params swarmPostParams) (*CallToolResult, error) {
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		agent := strings.TrimSpace(params.Agent)
		if agent == "" {
			agent = "coordinator"
		}
		if strings.EqualFold(agent, "monitor") {
			return nil, fmt.Errorf("agent %q is reserved for system monitor notices", agent)
		}
		opts := swarm.PostMessageOptions{
			Agent:   agent,
			Channel: params.Channel,
			Text:    params.Text,
			Kind:    swarm.KindPost,
		}
		var (
			msg   *swarm.BoardMessage
			woken []string
		)
		if sched := resolveSwarmScheduler(store.RepoPath(), store.SwarmID()); sched != nil {
			msg, woken, err = sched.PostAndWake(opts)
		} else {
			msg, woken, err = store.PostMessage(opts)
		}
		if err != nil {
			return nil, err
		}
		if woken == nil {
			woken = []string{}
		}
		return toJSONText(map[string]any{
			"seq":   msg.Seq,
			"woken": woken,
		})
	})

	type swarmReadParams struct {
		SwarmID       string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Since         *int   `json:"since" description:"Return only messages with seq strictly greater than this value."`
		Before        *int   `json:"before" description:"Return only messages with seq strictly less than this value."`
		Channel       string `json:"channel" description:"Filter messages by channel name."`
		Viewer        string `json:"viewer" description:"Filter visibility as seen by this member name."`
		Limit         *int   `json:"limit" description:"Maximum number of messages to return."`
		IncludeStatus bool   `json:"include_status" description:"When true, includes the current member roster snapshot."`
		RepoPath      string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_read", "Read messages from a swarm board with optional sequence cursors, channel/viewer filters, and roster snapshot.", func(ctx context.Context, params swarmReadParams) (*CallToolResult, error) {
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		res, err := store.ReadMessages(swarm.ReadOptions{
			Since:   intOr(params.Since, 0),
			Before:  intOr(params.Before, 0),
			Limit:   intOr(params.Limit, 0),
			Channel: params.Channel,
			Viewer:  params.Viewer,
		})
		if err != nil {
			return nil, err
		}
		msgs := res.Messages
		if msgs == nil {
			msgs = []swarm.BoardMessage{}
		}
		out := map[string]any{
			"head":     res.Head,
			"messages": msgs,
		}
		if params.IncludeStatus {
			roster, rErr := store.LoadRoster()
			if rErr != nil {
				return nil, rErr
			}
			out["members"] = sortedMembersSlice(roster)
		}
		return toJSONText(out)
	})

	type swarmWaitParams struct {
		SwarmID        string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Since          *int   `json:"since" description:"Wait for new messages with seq strictly greater than this cursor." required:"true"`
		Member         string `json:"member" description:"Optional member name whose visibility and mentions govern wakeup."`
		MentionsOnly   bool   `json:"mentions_only" description:"When true, wake only on @member, @all, or subscribed @#channel mentions."`
		TimeoutSeconds *int   `json:"timeout_seconds" description:"Maximum seconds to wait (default 120, capped at 300)."`
		RepoPath       string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_wait", "Block server-side until new swarm board messages arrive after since (or timeout), consuming zero LLM tokens.", func(ctx context.Context, params swarmWaitParams) (*CallToolResult, error) {
		if params.Since == nil {
			return nil, fmt.Errorf("since is required")
		}
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}

		timeoutSec := intOr(params.TimeoutSeconds, defaultSwarmWaitSeconds)
		if timeoutSec <= 0 {
			timeoutSec = defaultSwarmWaitSeconds
		}
		if timeoutSec > maxSwarmWaitSeconds {
			timeoutSec = maxSwarmWaitSeconds
		}

		since := *params.Since
		deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)

		check := func() (head int, wokeBy string, matched []swarm.BoardMessage, done bool, err error) {
			res, rErr := store.ReadMessages(swarm.ReadOptions{
				Since:  since,
				Viewer: params.Member,
			})
			if rErr != nil {
				return 0, "", nil, false, rErr
			}
			var member *swarm.Member
			var reg []swarm.Channel
			if params.MentionsOnly && params.Member != "" {
				roster, lErr := store.LoadRoster()
				if lErr != nil {
					return res.Head, "", nil, false, lErr
				}
				member = roster.Members[params.Member]
				reg = roster.Channels
			}
			for _, msg := range res.Messages {
				if !swarm.CountsUnread(msg) {
					continue
				}
				if params.Member != "" && strings.EqualFold(msg.Agent, params.Member) {
					continue
				}
				if params.MentionsOnly {
					if params.Member != "" {
						isMatch := msg.All || swarm.DirectlyMentioned(params.Member, msg)
						if !isMatch && member != nil && len(msg.ChannelMentions) > 0 {
							eff := swarm.EffectiveChannels(member.Role, member.Channels)
							for _, ch := range msg.ChannelMentions {
								if strings.EqualFold(ch, swarm.MainChannel) {
									continue
								}
								active := false
								for _, rc := range reg {
									if strings.EqualFold(rc.Name, ch) && !rc.Archived {
										active = true
										break
									}
								}
								if !active {
									continue
								}
								for _, sub := range eff {
									if sub == swarm.AllChannels || strings.EqualFold(sub, ch) {
										isMatch = true
										break
									}
								}
								if isMatch {
									break
								}
							}
						}
						if !isMatch {
							continue
						}
					} else if !msg.All && len(msg.Mentions) == 0 && len(msg.ChannelMentions) == 0 {
						continue
					}
				}
				matched = append(matched, msg)
			}
			if len(matched) > 0 {
				return res.Head, matched[0].Agent, matched, true, nil
			}
			return res.Head, "", []swarm.BoardMessage{}, false, nil
		}

		head, wokeBy, matched, done, err := check()
		if err != nil {
			return nil, err
		}
		if done {
			return toJSONText(map[string]any{
				"head":      head,
				"woke_by":   wokeBy,
				"messages":  matched,
				"timed_out": false,
			})
		}

		ticker := time.NewTicker(swarmWaitPollInterval)
		defer ticker.Stop()

		for {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return toJSONText(map[string]any{
					"head":      head,
					"woke_by":   "",
					"messages":  []swarm.BoardMessage{},
					"timed_out": true,
				})
			}

			select {
			case <-ctx.Done():
				return toJSONText(map[string]any{
					"head":      head,
					"woke_by":   "",
					"messages":  []swarm.BoardMessage{},
					"timed_out": true,
				})
			case <-ticker.C:
				head, wokeBy, matched, done, err = check()
				if err != nil {
					return nil, err
				}
				if done {
					return toJSONText(map[string]any{
						"head":      head,
						"woke_by":   wokeBy,
						"messages":  matched,
						"timed_out": false,
					})
				}
			}
		}
	})

	type swarmModelParams struct {
		SwarmID       string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Name          string `json:"name" description:"Member name, group prefix, or 'all' (defaults to all non-killed members)."`
		Model         string `json:"model" description:"Target model identifier." required:"true"`
		ProfilePolicy string `json:"profile_policy" description:"Optional profile policy update: auto, pool_round_robin, gateway, or pinned." enum:"auto,pool_round_robin,gateway,pinned"`
		RepoPath      string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_model", "Switch the model (and optionally profile policy) for one member, a sharded group, or all active swarm members.", func(ctx context.Context, params swarmModelParams) (*CallToolResult, error) {
		if params.Model == "" {
			return nil, fmt.Errorf("model is required")
		}
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		roster, err := store.LoadRoster()
		if err != nil {
			return nil, err
		}
		targets := matchTargetMembers(roster, params.Name, true)
		if len(targets) == 0 {
			return nil, fmt.Errorf("no matching active member found for %q", params.Name)
		}
		policy := swarm.ProfilePolicy(params.ProfilePolicy)
		for _, name := range targets {
			if err := store.SwitchMemberModel(name, params.Model, policy); err != nil {
				return nil, err
			}
		}
		return toJSONText(map[string]any{
			"updated":      targets,
			"model":        params.Model,
			"quota_bucket": quota.BucketGroupForModel(params.Model),
		})
	})

	type swarmKillParams struct {
		SwarmID       string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Name          string `json:"name" description:"Member name or sharded group prefix to permanently kill." required:"true"`
		PruneWorktree bool   `json:"prune_worktree" description:"When true, removes the member's worktree and branch."`
		RepoPath      string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_kill", "Permanently kill a swarm member (or group prefix), cancelling any active task and optionally pruning its worktree.", func(ctx context.Context, params swarmKillParams) (*CallToolResult, error) {
		if params.Name == "" {
			return nil, fmt.Errorf("name is required")
		}
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		roster, err := store.LoadRoster()
		if err != nil {
			return nil, err
		}
		targets := matchTargetMembers(roster, params.Name, false)
		if len(targets) == 0 {
			return nil, fmt.Errorf("member %q not found", params.Name)
		}

		killed := make([]string, 0, len(targets))
		pruned := []string{}
		for _, name := range targets {
			m := roster.Members[name]
			if m != nil && strings.TrimSpace(m.ActiveTaskID) != "" {
				_ = dispatch.GetDefaultTaskManager().CancelTask(store.RepoPath(), m.ActiveTaskID, true)
			}
			if err := store.KillMember(name); err != nil {
				return nil, err
			}
			killed = append(killed, name)
			if params.PruneWorktree && m != nil && strings.TrimSpace(m.WorktreeID) != "" {
				if rErr := worktree.RemoveWorktree(store.RepoPath(), m.WorktreeID, worktree.RemoveOptions{Force: true, DeleteBranch: true}); rErr == nil {
					pruned = append(pruned, m.WorktreeID)
				}
			}
		}

		return toJSONText(map[string]any{
			"killed": killed,
			"pruned": pruned,
		})
	})

	type swarmPlanUpdateParams struct {
		SwarmID  string             `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Goal     swarm.PlanGoal     `json:"goal" description:"Overall objective displayed in the swarm overview." required:"true"`
		Tasks    map[string]string  `json:"tasks" description:"Map of task key to concise description." required:"true"`
		Threads  []swarm.PlanThread `json:"threads" description:"Optional workstream groupings referencing keys in tasks."`
		RepoPath string             `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_plan_update", "Validate and atomically update plan.json for a swarm (<= 64 KiB).", func(ctx context.Context, params swarmPlanUpdateParams) (*CallToolResult, error) {
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		threads := params.Threads
		if threads == nil {
			threads = []swarm.PlanThread{}
		}
		plan := &swarm.Plan{
			Version:   swarm.SchemaVersion,
			Goal:      params.Goal,
			Tasks:     params.Tasks,
			Threads:   threads,
			UpdatedAt: now,
		}
		if err := store.SavePlan(plan); err != nil {
			return nil, err
		}
		return toJSONText(map[string]any{
			"updated_at": now.Format(time.RFC3339),
		})
	})

	type swarmApplyParams struct {
		SwarmID  string `json:"swarm_id" description:"Unique swarm identifier." required:"true"`
		Name     string `json:"name" description:"Member name whose task worktree diff should be applied." required:"true"`
		DryRun   bool   `json:"dry_run" description:"Simulate applying the patch without modifying the repository."`
		NoPrune  bool   `json:"no_prune" description:"Keep the ephemeral worktree and branch after applying."`
		RepoPath string `json:"repo_path" description:"Repository path containing the swarm (defaults to cwd)."`
	}
	RegisterTypedTool(s, "swarm_apply", "Apply a swarm member's completed worktree diff into the base repository via dispatch.ApplyTask.", func(ctx context.Context, params swarmApplyParams) (*CallToolResult, error) {
		if params.Name == "" {
			return nil, fmt.Errorf("name is required")
		}
		store, err := openMCPSwarmStore(params.RepoPath, params.SwarmID)
		if err != nil {
			return nil, err
		}
		roster, err := store.LoadRoster()
		if err != nil {
			return nil, err
		}
		member, ok := roster.Members[params.Name]
		if !ok || member == nil {
			return nil, fmt.Errorf("member %q not found", params.Name)
		}
		taskID := resolveMCPSwarmMemberTaskID(member)
		if taskID == "" {
			return nil, fmt.Errorf("member %q has no task or worktree to apply", params.Name)
		}

		res, err := dispatch.GetDefaultTaskManager().ApplyTask(store.RepoPath(), taskID, dispatch.ApplyOptions{
			RepoPath: store.RepoPath(),
			DryRun:   params.DryRun,
			NoPrune:  params.NoPrune,
		})
		if err != nil {
			return nil, err
		}
		return toJSONText(res)
	})
}

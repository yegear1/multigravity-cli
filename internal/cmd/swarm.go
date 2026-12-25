package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
	"github.com/ye-dev/multigravity-cli/internal/quota"
	"github.com/ye-dev/multigravity-cli/internal/swarm"
	"github.com/ye-dev/multigravity-cli/internal/worktree"
)

type swarmGlobalFlags struct {
	repo string
	json bool
}

func (f *swarmGlobalFlags) resolveRepo() (string, error) {
	if strings.TrimSpace(f.repo) != "" {
		return filepath.Abs(strings.TrimSpace(f.repo))
	}
	return os.Getwd()
}

func (f *swarmGlobalFlags) openStore(swarmID string) (*swarm.Store, error) {
	repo, err := f.resolveRepo()
	if err != nil {
		return nil, err
	}
	return swarm.Open(repo, swarmID)
}

func writeSwarmJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func findSwarmCLITaskID(member *swarm.Member) string {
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

func newSwarmCmd() *cobra.Command {
	gf := &swarmGlobalFlags{}

	swarmCmd := &cobra.Command{
		Use:   "swarm",
		Short: "Coordinate account-agnostic multi-profile agent swarms",
		Long: `Create and manage collaborative multi-profile swarms stored under
<repo>/.multigravity/swarms/<swarm-id>/ with shared board messages, roster state, and plan overview.`,
	}

	swarmCmd.PersistentFlags().StringVar(&gf.repo, "repo", "", "Target git repository directory (defaults to current directory)")
	swarmCmd.PersistentFlags().BoolVar(&gf.json, "json", false, "Output results in machine-readable JSON format")

	swarmCmd.AddCommand(
		newSwarmCreateCmd(gf),
		newSwarmListCmd(gf),
		newSwarmStatusCmd(gf),
		newSwarmAddCmd(gf),
		newSwarmPostCmd(gf),
		newSwarmReadCmd(gf),
		newSwarmModelCmd(gf),
		newSwarmKillCmd(gf),
		newSwarmPlanCmd(gf),
		newSwarmApplyCmd(gf),
	)

	return swarmCmd
}

func newSwarmCreateCmd(gf *swarmGlobalFlags) *cobra.Command {
	var (
		title        string
		defaultModel string
		policy       string
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new swarm",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := gf.resolveRepo()
			if err != nil {
				return err
			}
			roster, err := swarm.Create(swarm.CreateSwarmOptions{
				Title:         title,
				RepoPath:      repo,
				DefaultModel:  defaultModel,
				ProfilePolicy: swarm.ProfilePolicy(policy),
			})
			if err != nil {
				return err
			}
			dir := swarm.SwarmDir(roster.RepoPath, roster.ID)
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), map[string]any{
					"swarm_id": roster.ID,
					"dir":      dir,
					"status":   roster.Status,
					"title":    roster.Title,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Created swarm %s (%s)\n  Dir: %s\n", roster.ID, roster.Title, dir)
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "Swarm title (required)")
	cmd.Flags().StringVar(&defaultModel, "default-model", "", "Default model for swarm members")
	cmd.Flags().StringVar(&policy, "policy", "", "Default profile policy (auto, pool_round_robin, gateway, pinned)")
	_ = cmd.MarkFlagRequired("title")
	return cmd
}

func newSwarmListCmd(gf *swarmGlobalFlags) *cobra.Command {
	var statusFilter string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List swarms in the repository",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := gf.resolveRepo()
			if err != nil {
				return err
			}
			rosters, err := swarm.ListSwarms(repo)
			if err != nil {
				return err
			}

			type summary struct {
				ID        string            `json:"id"`
				Title     string            `json:"title"`
				Status    swarm.SwarmStatus `json:"status"`
				Head      int               `json:"head"`
				Members   int               `json:"members"`
				UpdatedAt time.Time         `json:"updated_at"`
			}
			items := make([]summary, 0, len(rosters))
			for _, r := range rosters {
				if statusFilter != "" && !strings.EqualFold(string(r.Status), statusFilter) {
					continue
				}
				head := 0
				if st, oErr := swarm.Open(r.RepoPath, r.ID); oErr == nil {
					if rr, rErr := st.ReadMessages(swarm.ReadOptions{}); rErr == nil {
						head = rr.Head
					}
				}
				items = append(items, summary{
					ID:        r.ID,
					Title:     r.Title,
					Status:    r.Status,
					Head:      head,
					Members:   len(r.Members),
					UpdatedAt: r.UpdatedAt,
				})
			}

			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), items)
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No swarms found.")
				return nil
			}
			for _, it := range items {
				fmt.Fprintf(cmd.OutOrStdout(), "%s  [%s]  head=%d  members=%d  %s\n", it.ID, it.Status, it.Head, it.Members, it.Title)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&statusFilter, "status", "", "Filter by status (active, completed, cancelled)")
	return cmd
}

func newSwarmStatusCmd(gf *swarmGlobalFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "status <swarm-id>",
		Short: "Show swarm status, roster, and active profiles",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			roster, err := store.LoadRoster()
			if err != nil {
				return err
			}
			res, err := store.ReadMessages(swarm.ReadOptions{})
			if err != nil {
				return err
			}

			members := make([]*swarm.Member, 0, len(roster.Members))
			profSet := make(map[string]bool)
			for _, m := range roster.Members {
				if m == nil {
					continue
				}
				members = append(members, m)
				if !m.Killed && m.ActiveProfile != "" {
					profSet[m.ActiveProfile] = true
				}
			}
			sort.Slice(members, func(i, j int) bool { return members[i].Name < members[j].Name })
			activeProfiles := make([]string, 0, len(profSet))
			for p := range profSet {
				activeProfiles = append(activeProfiles, p)
			}
			sort.Strings(activeProfiles)

			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), map[string]any{
					"id":              roster.ID,
					"title":           roster.Title,
					"status":          roster.Status,
					"head":            res.Head,
					"channels":        roster.Channels,
					"members":         members,
					"active_profiles": activeProfiles,
				})
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Swarm %s — %s [%s] (head=%d)\n", roster.ID, roster.Title, roster.Status, res.Head)
			for _, m := range members {
				fmt.Fprintf(out, "  %-16s role=%-11s state=%-7s model=%-20s profile=%s\n",
					m.Name, m.Role, m.State, m.Model, m.ActiveProfile)
			}
			return nil
		},
	}
}

func newSwarmAddCmd(gf *swarmGlobalFlags) *cobra.Command {
	var (
		name      string
		brief     string
		role      string
		model     string
		policy    string
		workspace string
		pathsCSV  string
		readCSV   string
		verify    string
		chCSV     string
	)
	cmd := &cobra.Command{
		Use:   "add <swarm-id>",
		Short: "Add a member to a swarm",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			member, msg, err := store.AddMember(swarm.AddMemberOptions{
				Name:          name,
				Role:          swarm.MemberRole(role),
				Brief:         brief,
				Model:         model,
				ProfilePolicy: swarm.ProfilePolicy(policy),
				WorkspaceMode: swarm.WorkspaceMode(workspace),
				Paths:         splitCSV(pathsCSV),
				Read:          splitCSV(readCSV),
				Verify:        verify,
				Channels:      splitCSV(chCSV),
			})
			if err != nil {
				return err
			}
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), map[string]any{
					"added":     []string{member.Name},
					"member":    member,
					"brief_seq": msg.Seq,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Added member %s (role=%s, brief_seq=%d)\n", member.Name, member.Role, msg.Seq)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Member name (required)")
	cmd.Flags().StringVar(&brief, "brief", "", "Assignment brief (required)")
	cmd.Flags().StringVar(&role, "role", "", "Member role (worker, verifier, monitor, coordinator)")
	cmd.Flags().StringVar(&model, "model", "", "Model override")
	cmd.Flags().StringVar(&policy, "policy", "", "Profile policy (auto, pool_round_robin, gateway, pinned)")
	cmd.Flags().StringVar(&workspace, "workspace", "", "Workspace mode (worktree, mirror, inherit)")
	cmd.Flags().StringVar(&pathsCSV, "paths", "", "Comma-separated mutable path ownership globs")
	cmd.Flags().StringVar(&readCSV, "read", "", "Comma-separated line-ranged read hints")
	cmd.Flags().StringVar(&verify, "verify", "", "Verification command")
	cmd.Flags().StringVar(&chCSV, "channels", "", "Comma-separated initial channel subscriptions")
	_ = cmd.MarkFlagRequired("name")
	_ = cmd.MarkFlagRequired("brief")
	return cmd
}

func newSwarmPostCmd(gf *swarmGlobalFlags) *cobra.Command {
	var (
		text    string
		agent   string
		channel string
	)
	cmd := &cobra.Command{
		Use:   "post <swarm-id>",
		Short: "Post a message to a swarm board",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			if agent == "" {
				agent = "coordinator"
			}
			msg, woken, err := store.PostMessage(swarm.PostMessageOptions{
				Agent:   agent,
				Channel: channel,
				Text:    text,
				Kind:    swarm.KindPost,
			})
			if err != nil {
				return err
			}
			if woken == nil {
				woken = []string{}
			}
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), map[string]any{
					"seq":   msg.Seq,
					"woken": woken,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Posted #%d (%s -> #%s) woken=%v\n", msg.Seq, msg.Agent, msg.Channel, woken)
			return nil
		},
	}
	cmd.Flags().StringVar(&text, "text", "", "Message text (required)")
	cmd.Flags().StringVar(&agent, "agent", "coordinator", "Sender member name")
	cmd.Flags().StringVar(&channel, "channel", "", "Target channel (defaults to main)")
	_ = cmd.MarkFlagRequired("text")
	return cmd
}

func newSwarmReadCmd(gf *swarmGlobalFlags) *cobra.Command {
	var (
		since   int
		before  int
		limit   int
		channel string
		viewer  string
	)
	cmd := &cobra.Command{
		Use:   "read <swarm-id>",
		Short: "Read messages from a swarm board",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			res, err := store.ReadMessages(swarm.ReadOptions{
				Since:   since,
				Before:  before,
				Limit:   limit,
				Channel: channel,
				Viewer:  viewer,
			})
			if err != nil {
				return err
			}
			if res.Messages == nil {
				res.Messages = []swarm.BoardMessage{}
			}
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), res)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "head=%d (%d messages)\n", res.Head, len(res.Messages))
			for _, m := range res.Messages {
				ch := m.Channel
				if ch == "" {
					ch = swarm.MainChannel
				}
				fmt.Fprintf(out, "#%d [%s] %s: %s\n", m.Seq, ch, m.Agent, m.Text)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&since, "since", 0, "Only return messages with seq > N")
	cmd.Flags().IntVar(&before, "before", 0, "Only return messages with seq < N")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of messages to return")
	cmd.Flags().StringVar(&channel, "channel", "", "Filter by channel")
	cmd.Flags().StringVar(&viewer, "viewer", "", "Filter visibility for member name")
	return cmd
}

func newSwarmModelCmd(gf *swarmGlobalFlags) *cobra.Command {
	var (
		model  string
		policy string
	)
	cmd := &cobra.Command{
		Use:   "model <swarm-id> [name]",
		Short: "Switch model (and optionally policy) for one or all active members",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			roster, err := store.LoadRoster()
			if err != nil {
				return err
			}
			targetName := ""
			if len(args) == 2 {
				targetName = strings.TrimSpace(args[1])
			}

			var targets []string
			if targetName == "" || strings.EqualFold(targetName, "all") {
				for _, m := range roster.Members {
					if m != nil && !m.Killed && m.State != swarm.StateKilled {
						targets = append(targets, m.Name)
					}
				}
				sort.Strings(targets)
			} else if m, ok := roster.Members[targetName]; ok && m != nil && !m.Killed {
				targets = []string{m.Name}
			} else {
				for _, m := range roster.Members {
					if m != nil && !m.Killed && strings.EqualFold(swarm.CopyPrefix(m.Name), targetName) {
						targets = append(targets, m.Name)
					}
				}
				sort.Strings(targets)
			}
			if len(targets) == 0 {
				return fmt.Errorf("no matching active member found for %q", targetName)
			}

			for _, name := range targets {
				if err := store.SwitchMemberModel(name, model, swarm.ProfilePolicy(policy)); err != nil {
					return err
				}
			}
			bucket := quota.BucketGroupForModel(model)
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), map[string]any{
					"updated":      targets,
					"model":        model,
					"quota_bucket": bucket,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Updated %s to model %s (bucket=%s)\n", strings.Join(targets, ", "), model, bucket)
			return nil
		},
	}
	cmd.Flags().StringVar(&model, "model", "", "Target model identifier (required)")
	cmd.Flags().StringVar(&policy, "policy", "", "Optional profile policy (auto, pool_round_robin, gateway, pinned)")
	_ = cmd.MarkFlagRequired("model")
	return cmd
}

func newSwarmKillCmd(gf *swarmGlobalFlags) *cobra.Command {
	var pruneWorktree bool
	cmd := &cobra.Command{
		Use:   "kill <swarm-id> <name>",
		Short: "Permanently kill a swarm member",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			name := args[1]
			roster, err := store.LoadRoster()
			if err != nil {
				return err
			}
			member, ok := roster.Members[name]
			if !ok || member == nil {
				return fmt.Errorf("member %q not found", name)
			}
			if strings.TrimSpace(member.ActiveTaskID) != "" {
				_ = dispatch.GetDefaultTaskManager().CancelTask(store.RepoPath(), member.ActiveTaskID, true)
			}
			if err := store.KillMember(name); err != nil {
				return err
			}
			pruned := false
			if pruneWorktree && strings.TrimSpace(member.WorktreeID) != "" {
				if rErr := worktree.RemoveWorktree(store.RepoPath(), member.WorktreeID, worktree.RemoveOptions{Force: true, DeleteBranch: true}); rErr == nil {
					pruned = true
				}
			}
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), map[string]any{
					"killed": []string{name},
					"pruned": pruned,
				})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Killed member %s (pruned_worktree=%t)\n", name, pruned)
			return nil
		},
	}
	cmd.Flags().BoolVar(&pruneWorktree, "prune-worktree", false, "Remove the member's worktree and branch")
	return cmd
}

func newSwarmPlanCmd(gf *swarmGlobalFlags) *cobra.Command {
	var filePath string
	cmd := &cobra.Command{
		Use:   "plan <swarm-id>",
		Short: "Show or update swarm plan.json",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			if strings.TrimSpace(filePath) != "" {
				data, err := os.ReadFile(filePath)
				if err != nil {
					return fmt.Errorf("failed to read plan file: %w", err)
				}
				var plan swarm.Plan
				if err := json.Unmarshal(data, &plan); err != nil {
					return fmt.Errorf("failed to parse plan JSON: %w", err)
				}
				if plan.UpdatedAt.IsZero() {
					plan.UpdatedAt = time.Now().UTC()
				}
				if err := store.SavePlan(&plan); err != nil {
					return err
				}
				if gf.json {
					return writeSwarmJSON(cmd.OutOrStdout(), &plan)
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Updated plan for swarm %s: %s\n", store.SwarmID(), plan.Goal.Title)
				return nil
			}

			plan, err := store.LoadPlan()
			if err != nil {
				return err
			}
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), plan)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s\n%s\n", plan.Goal.Title, plan.Goal.Line)
			keys := make([]string, 0, len(plan.Tasks))
			for k := range plan.Tasks {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(out, "  - %s: %s\n", k, plan.Tasks[k])
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&filePath, "file", "", "Path to plan.json file to validate and save")
	return cmd
}

func newSwarmApplyCmd(gf *swarmGlobalFlags) *cobra.Command {
	var (
		dryRun  bool
		noPrune bool
	)
	cmd := &cobra.Command{
		Use:   "apply <swarm-id> <name>",
		Short: "Apply a swarm member's completed worktree diff to the base repository",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := gf.openStore(args[0])
			if err != nil {
				return err
			}
			memberName := args[1]
			roster, err := store.LoadRoster()
			if err != nil {
				return err
			}
			member, ok := roster.Members[memberName]
			if !ok || member == nil {
				return fmt.Errorf("member %q not found", memberName)
			}
			taskID := findSwarmCLITaskID(member)
			if taskID == "" {
				return fmt.Errorf("member %q has no task or worktree to apply", memberName)
			}
			res, err := dispatch.GetDefaultTaskManager().ApplyTask(store.RepoPath(), taskID, dispatch.ApplyOptions{
				RepoPath: store.RepoPath(),
				DryRun:   dryRun,
				NoPrune:  noPrune,
			})
			if err != nil {
				return err
			}
			if gf.json {
				return writeSwarmJSON(cmd.OutOrStdout(), res)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Applied task %s for member %s (files=%d, +%d/-%d, dry_run=%t, pruned=%t)\n",
				res.TaskID, memberName, res.FilesApplied, res.Additions, res.Deletions, res.DryRun, res.Pruned)
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Simulate patch application without modifying working tree")
	cmd.Flags().BoolVar(&noPrune, "no-prune", false, "Preserve ephemeral worktree and branch after application")
	return cmd
}

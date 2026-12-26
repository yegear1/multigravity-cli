package swarm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
)

const (
	// SchemaVersion is the current on-disk schema version for members.json and plan.json.
	SchemaVersion = 1
	// MainChannel is the default broadcast channel visible to all swarm members.
	MainChannel = "main"
	// AllChannels is the wildcard channel subscription matching every channel.
	AllChannels = "*"
	// MaxPlanBytes is the maximum serialized size of plan.json (64 KiB).
	MaxPlanBytes = 64 * 1024

	// BoardFileName is the append-only message and control log filename.
	BoardFileName = "board.jsonl"
	// MembersFileName is the roster snapshot filename.
	MembersFileName = "members.json"
	// PlanFileName is the coordinator-maintained overview plan filename.
	PlanFileName = "plan.json"
	// SnapshotsDirName is the optional directory for pruned board summaries.
	SnapshotsDirName = "snapshots"
	// GitExcludePattern is the .git/info/exclude entry for swarm state.
	GitExcludePattern = ".multigravity/swarms/"
)

// SwarmStatus represents the lifecycle state of a swarm.
type SwarmStatus string

const (
	SwarmStatusActive    SwarmStatus = "active"
	SwarmStatusCompleted SwarmStatus = "completed"
	SwarmStatusCancelled SwarmStatus = "cancelled"
)

// MemberRole identifies a member's logical role inside a swarm.
type MemberRole string

const (
	RoleCoordinator MemberRole = "coordinator"
	RoleWorker      MemberRole = "worker"
	RoleVerifier    MemberRole = "verifier"
	RoleMonitor     MemberRole = "monitor"
)

// MemberState represents the runtime lifecycle state of a swarm member.
type MemberState string

const (
	StateWaiting MemberState = "waiting"
	StateWorking MemberState = "working"
	StateStopped MemberState = "stopped"
	StateKilled  MemberState = "killed"
)

// WakeMode controls which messages trigger a wakeup for a member.
type WakeMode string

const (
	WakeMentions WakeMode = "mentions"
	WakeAnything WakeMode = "anything"
)

// ProfilePolicy controls how isolated profiles/accounts are assigned to a member.
type ProfilePolicy string

const (
	PolicyAuto           ProfilePolicy = "auto"
	PolicyPoolRoundRobin ProfilePolicy = "pool_round_robin"
	PolicyGateway        ProfilePolicy = "gateway"
	PolicyPinned         ProfilePolicy = "pinned"
)

// MessageKind classifies a line in board.jsonl.
type MessageKind string

const (
	KindPost    MessageKind = "post"
	KindControl MessageKind = "control"
	KindSystem  MessageKind = "system"
)

// ControlOp classifies channel lifecycle operations stored in control messages.
type ControlOp string

const (
	ControlOpCreate      ControlOp = "create"
	ControlOpSubscribe   ControlOp = "subscribe"
	ControlOpUnsubscribe ControlOp = "unsubscribe"
	ControlOpArchive     ControlOp = "archive"
)

// WorkspaceMode reuses dispatch.WorkspaceMode so values remain aligned across packages.
type WorkspaceMode = dispatch.WorkspaceMode

const (
	WorkspaceWorktree WorkspaceMode = dispatch.WorkspaceWorktree
	WorkspaceMirror   WorkspaceMode = dispatch.WorkspaceMirror
	WorkspaceInherit  WorkspaceMode = dispatch.WorkspaceInherit
)

var (
	channelNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	memberNameRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,23}$`)
	swarmIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

	reservedChannels = map[string]bool{
		"main": true,
		"all":  true,
		"here": true,
	}
)

// Channel describes a swarm message board channel.
type Channel struct {
	Name      string `json:"name"`
	Topic     string `json:"topic,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
	Archived  bool   `json:"archived"`
}

// ControlPayload describes a channel lifecycle event in board.jsonl.
type ControlPayload struct {
	Op      ControlOp           `json:"op"`
	Channel string              `json:"channel"`
	Topic   string              `json:"topic,omitempty"`
	Members []string            `json:"members,omitempty"`
	Prev    map[string][]string `json:"prev,omitempty"`
	Next    map[string][]string `json:"next,omitempty"`
}

// ExecutionMeta captures non-sensitive runtime execution metadata for a board post.
// It MUST NEVER store OAuth tokens, CSRF secrets, or session credentials.
type ExecutionMeta struct {
	TaskID          string  `json:"task_id,omitempty"`
	Profile         string  `json:"profile,omitempty"`
	Model           string  `json:"model,omitempty"`
	AgentType       string  `json:"agent_type,omitempty"`
	FailoverFrom    string  `json:"failover_from,omitempty"`
	FailoverReason  string  `json:"failover_reason,omitempty"`
	TokensUsed      int     `json:"tokens_used,omitempty"`
	CachedTokens    int     `json:"cached_tokens,omitempty"`
	SessionID       string  `json:"session_id,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
}

// ArtifactRef points to a screenshot, diff summary, or other output attached to a post.
type ArtifactRef struct {
	Type         string `json:"type"`
	Path         string `json:"path,omitempty"`
	Caption      string `json:"caption,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	FilesChanged int    `json:"files_changed,omitempty"`
	Additions    int    `json:"additions,omitempty"`
	Deletions    int    `json:"deletions,omitempty"`
}

// BoardMessage represents a single JSONL record in board.jsonl.
type BoardMessage struct {
	Seq             int             `json:"seq"`
	Agent           string          `json:"agent"`
	Channel         string          `json:"channel,omitempty"`
	Text            string          `json:"text"`
	Time            time.Time       `json:"time"`
	Kind            MessageKind     `json:"kind"`
	Mentions        []string        `json:"mentions"`
	All             bool            `json:"all"`
	ChannelMentions []string        `json:"channel_mentions"`
	Control         *ControlPayload `json:"control"`
	Execution       *ExecutionMeta  `json:"execution,omitempty"`
	Handoff         *Handoff        `json:"handoff,omitempty"`
	Artifacts       []ArtifactRef   `json:"artifacts,omitempty"`
}

// AccountHistoryEntry records a single profile execution attempt for a member.
type AccountHistoryEntry struct {
	Seq     int       `json:"seq"`
	TaskID  string    `json:"task_id,omitempty"`
	Profile string    `json:"profile"`
	Model   string    `json:"model,omitempty"`
	Outcome string    `json:"outcome"`
	At      time.Time `json:"at"`
}

// MemberFailure describes the last terminal or retryable failure on a member.
type MemberFailure struct {
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
	TaskID  string    `json:"task_id,omitempty"`
}

// Member holds the persistent logical identity, cursor, workspace, and routing metadata of a swarm member.
type Member struct {
	Name              string                `json:"name"`
	Role              MemberRole            `json:"role"`
	BriefSeq          int                   `json:"brief_seq,omitempty"`
	State             MemberState           `json:"state"`
	WakeMode          WakeMode              `json:"wake_mode"`
	WaitSince         int                   `json:"wait_since"`
	LastReadSeq       int                   `json:"last_read_seq"`
	LastPostSeq       int                   `json:"last_post_seq"`
	Channels          []string              `json:"channels"`
	WorkspaceMode     WorkspaceMode         `json:"workspace_mode,omitempty"`
	WorktreeID        string                `json:"worktree_id,omitempty"`
	WorktreePath      string                `json:"worktree_path,omitempty"`
	Branch            string                `json:"branch,omitempty"`
	Paths             []string              `json:"paths,omitempty"`
	Read              []string              `json:"read,omitempty"`
	Verify            string                `json:"verify,omitempty"`
	AgentType         string                `json:"agent_type,omitempty"`
	Model             string                `json:"model,omitempty"`
	ProfilePolicy     ProfilePolicy         `json:"profile_policy"`
	PreferredProfiles []string              `json:"preferred_profiles,omitempty"`
	ExcludeProfiles   []string              `json:"exclude_profiles,omitempty"`
	ActiveProfile     string                `json:"active_profile"`
	ActiveTaskID      string                `json:"active_task_id,omitempty"`
	RetryCount        int                   `json:"retry_count,omitempty"`
	AccountHistory    []AccountHistoryEntry `json:"account_history,omitempty"`
	Failure           *MemberFailure        `json:"failure"`
	Killed            bool                  `json:"killed"`
}

// Roster represents the members.json snapshot for a swarm.
type Roster struct {
	Version      int                `json:"version"`
	ID           string             `json:"id"`
	Title        string             `json:"title"`
	RepoPath     string             `json:"repo_path"`
	BaseCommit   string             `json:"base_commit,omitempty"`
	Status       SwarmStatus        `json:"status"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
	Channels     []Channel          `json:"channels"`
	DefaultModel string             `json:"default_model,omitempty"`
	GatewayURL   string             `json:"gateway_url,omitempty"`
	Budget       *BudgetConfig      `json:"budget,omitempty"`
	Members      map[string]*Member `json:"members"`
}

// PlanGoal summarizes the overall objective displayed in the swarm overview.
type PlanGoal struct {
	Title string `json:"title"`
	Line  string `json:"line"`
}

// PlanThread groups related task keys under a logical workstream.
type PlanThread struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Goal  string   `json:"goal"`
	Tasks []string `json:"tasks"`
}

// Plan represents the coordinator-maintained plan.json overview document (<= MaxPlanBytes).
type Plan struct {
	Version   int               `json:"version"`
	Goal      PlanGoal          `json:"goal"`
	Tasks     map[string]string `json:"tasks"`
	Threads   []PlanThread      `json:"threads"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// CreateSwarmOptions configures Store creation.
type CreateSwarmOptions struct {
	ID            string        `json:"id,omitempty"`
	Title         string        `json:"title"`
	RepoPath      string        `json:"repo_path"`
	BaseCommit    string        `json:"base_commit,omitempty"`
	DefaultModel  string        `json:"default_model,omitempty"`
	ProfilePolicy ProfilePolicy `json:"profile_policy,omitempty"`
	GatewayURL    string        `json:"gateway_url,omitempty"`
	Budget        *BudgetConfig `json:"budget,omitempty"`
	Plan          *Plan         `json:"plan,omitempty"`
}

// PostMessageOptions specifies a new message to append to board.jsonl.
type PostMessageOptions struct {
	Agent     string          `json:"agent"`
	Channel   string          `json:"channel,omitempty"`
	Text      string          `json:"text"`
	Kind      MessageKind     `json:"kind,omitempty"`
	Control   *ControlPayload `json:"control,omitempty"`
	Execution *ExecutionMeta  `json:"execution,omitempty"`
	Handoff   *Handoff        `json:"handoff,omitempty"`
	Artifacts []ArtifactRef   `json:"artifacts,omitempty"`
}

// ReadOptions filters and paginates messages from board.jsonl.
type ReadOptions struct {
	Since   int    `json:"since,omitempty"`
	Before  int    `json:"before,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Channel string `json:"channel,omitempty"`
	Viewer  string `json:"viewer,omitempty"`
}

// ReadResult holds the board head sequence and filtered messages.
type ReadResult struct {
	Head     int            `json:"head"`
	Messages []BoardMessage `json:"messages"`
}

// AddMemberOptions configures adding a new logical member to a swarm.
type AddMemberOptions struct {
	Name              string        `json:"name"`
	Role              MemberRole    `json:"role,omitempty"`
	Brief             string        `json:"brief"`
	WakeMode          WakeMode      `json:"wake_mode,omitempty"`
	Channels          []string      `json:"channels,omitempty"`
	WorkspaceMode     WorkspaceMode `json:"workspace_mode,omitempty"`
	WorktreeID        string        `json:"worktree_id,omitempty"`
	WorktreePath      string        `json:"worktree_path,omitempty"`
	Branch            string        `json:"branch,omitempty"`
	Paths             []string      `json:"paths,omitempty"`
	Read              []string      `json:"read,omitempty"`
	Verify            string        `json:"verify,omitempty"`
	AgentType         string        `json:"agent_type,omitempty"`
	Model             string        `json:"model,omitempty"`
	ProfilePolicy     ProfilePolicy `json:"profile_policy,omitempty"`
	PreferredProfiles []string      `json:"preferred_profiles,omitempty"`
	ExcludeProfiles   []string      `json:"exclude_profiles,omitempty"`
}

// ValidateSwarmID rejects empty IDs, traversal sequences, path separators, and unexpected characters.
func ValidateSwarmID(id string) error {
	if id == "" {
		return errors.New("swarm id cannot be empty")
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("invalid swarm id %q: path traversal not allowed", id)
	}
	if !swarmIDRe.MatchString(id) {
		return fmt.Errorf("invalid swarm id %q: must match ^[a-z0-9][a-z0-9._-]{0,63}$", id)
	}
	return nil
}

// ValidateChannelName enforces ^[a-z][a-z0-9-]{0,23}$ and rejects reserved names (main, all, here).
func ValidateChannelName(name string) error {
	if !channelNameRe.MatchString(name) {
		return fmt.Errorf("invalid channel name %q: must match ^[a-z][a-z0-9-]{0,23}$", name)
	}
	if reservedChannels[name] {
		return fmt.Errorf("channel name %q is reserved", name)
	}
	return nil
}

// IsReservedWorkerName reports whether name is reserved for the coordinator or broadcast mentions.
func IsReservedWorkerName(name string) bool {
	lower := strings.ToLower(name)
	return lower == "all" || lower == "coordinator" || strings.HasPrefix(lower, "coordinator-")
}

// ValidateMemberName checks member naming rules: lowercase, starting with [a-z0-9], up to 24 chars of [a-z0-9_-].
func ValidateMemberName(name string) error {
	if !memberNameRe.MatchString(name) {
		return fmt.Errorf("invalid member name %q: must match ^[a-z0-9][a-z0-9_-]{0,23}$", name)
	}
	return nil
}

// ValidateMemberNameForRole checks member naming rules and rejects reserved names for non-coordinator roles.
func ValidateMemberNameForRole(name string, role MemberRole) error {
	if err := ValidateMemberName(name); err != nil {
		return err
	}
	if role != RoleCoordinator && IsReservedWorkerName(name) {
		return fmt.Errorf("member name %q is reserved for non-coordinator roles", name)
	}
	return nil
}

// ValidateWorkspaceMode ensures mode is empty or one of the supported dispatch.WorkspaceMode values.
func ValidateWorkspaceMode(mode WorkspaceMode) error {
	switch mode {
	case "", WorkspaceWorktree, WorkspaceMirror, WorkspaceInherit:
		return nil
	default:
		return fmt.Errorf("invalid workspace mode %q: expected worktree, mirror, or inherit", mode)
	}
}

// ValidatePlan validates version, goal, tasks, thread task references, and serialized size (<= MaxPlanBytes).
func ValidatePlan(p *Plan) error {
	if p == nil {
		return errors.New("plan cannot be nil")
	}
	if p.Version == 0 {
		p.Version = SchemaVersion
	}
	if p.Version != SchemaVersion {
		return fmt.Errorf("unsupported plan version %d: expected %d", p.Version, SchemaVersion)
	}
	if strings.TrimSpace(p.Goal.Title) == "" {
		return errors.New("plan goal.title is required")
	}
	if strings.TrimSpace(p.Goal.Line) == "" {
		return errors.New("plan goal.line is required")
	}
	if len(p.Tasks) == 0 {
		return errors.New("plan must contain at least one task")
	}
	for k, v := range p.Tasks {
		if strings.TrimSpace(k) == "" {
			return errors.New("plan task key cannot be empty")
		}
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("plan task %q description cannot be empty", k)
		}
	}
	for i, t := range p.Threads {
		if strings.TrimSpace(t.ID) == "" {
			return fmt.Errorf("plan thread[%d].id is required", i)
		}
		if strings.TrimSpace(t.Title) == "" {
			return fmt.Errorf("plan thread %q title is required", t.ID)
		}
		for _, taskKey := range t.Tasks {
			if _, ok := p.Tasks[taskKey]; !ok {
				return fmt.Errorf("plan thread %q references unknown task %q", t.ID, taskKey)
			}
		}
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("failed to marshal plan: %w", err)
	}
	if len(encoded) > MaxPlanBytes {
		return fmt.Errorf("plan exceeds maximum size of %d bytes (got %d bytes)", MaxPlanBytes, len(encoded))
	}
	return nil
}

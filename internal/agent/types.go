package agent

import "time"

// SessionStatus represents the lifecycle state of an agent terminal session.
type SessionStatus string

const (
	StatusRunning SessionStatus = "running"
	StatusStopped SessionStatus = "stopped"
	StatusExited  SessionStatus = "exited"
	StatusFailed  SessionStatus = "failed"
)

// AttentionState represents the semantic attention state derived from agent PTY output.
type AttentionState string

const (
	AttentionBlocked        AttentionState = "blocked"
	AttentionQuotaExhausted AttentionState = "quota_exhausted"
	AttentionWorking        AttentionState = "working"
	AttentionDone           AttentionState = "done"
	AttentionIdle           AttentionState = "idle"
	AttentionExited         AttentionState = "exited"
)

// Session contains the serialized metadata and state of an agent session.
type Session struct {
	ID              string         `json:"id"`
	Profile         string         `json:"profile"`
	AgentType       string         `json:"agent_type"`
	Command         string         `json:"command"`
	Args            []string       `json:"args,omitempty"`
	Cwd             string         `json:"cwd"`
	WorktreeID      string         `json:"worktree_id,omitempty"`
	RepoPath        string         `json:"repo_path,omitempty"`
	Sandbox         bool           `json:"sandbox,omitempty"`
	Role            string         `json:"role,omitempty"`
	Status          SessionStatus  `json:"status"`
	ExitCode        int            `json:"exit_code"`
	PID             int            `json:"pid"`
	CreatedAt       time.Time      `json:"created_at"`
	StartedAt       time.Time      `json:"started_at"`
	EndedAt         *time.Time     `json:"ended_at,omitempty"`
	Rows            uint16         `json:"rows"`
	Cols            uint16         `json:"cols"`
	GatewayURL      string         `json:"gateway_url,omitempty"`
	TraceID         string         `json:"trace_id,omitempty"`
	AttentionState  AttentionState `json:"attention_state,omitempty"`
	AttentionReason string         `json:"attention_reason,omitempty"`
	ConversationID  string         `json:"conversation_id,omitempty"`
	TranscriptPath  string         `json:"transcript_path,omitempty"`
	LastActivityAt  *time.Time     `json:"last_activity_at,omitempty"`
	UnseenDone      bool           `json:"unseen_done,omitempty"`
	MemoryBytes     uint64         `json:"memory_bytes,omitempty"`
	CPUPercent      float64        `json:"cpu_percent,omitempty"`
	Label           string         `json:"label,omitempty"`
	DeckID          string         `json:"deck_id,omitempty"`
	GroupID         string         `json:"group_id,omitempty"`
}

// CreateSessionOptions specifies parameters for launching an agent session.
type CreateSessionOptions struct {
	Profile     string            `json:"profile"`
	AgentType   string            `json:"agent_type,omitempty"`
	Command     string            `json:"command"`
	Args        []string          `json:"args,omitempty"`
	Cwd         string            `json:"cwd,omitempty"`
	WorktreeID  string            `json:"worktree_id,omitempty"`
	RepoPath    string            `json:"repo_path,omitempty"`
	Sandbox     bool              `json:"sandbox,omitempty"`
	Role        string            `json:"role,omitempty"`
	ReadOnly    bool              `json:"read_only,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	GatewayURL  string            `json:"gateway_url,omitempty"`
	GatewayKey  string            `json:"gateway_key,omitempty"`
	TraceID     string            `json:"trace_id,omitempty"`
	Rows        uint16            `json:"rows,omitempty"`
	Cols        uint16            `json:"cols,omitempty"`
	Detached    bool              `json:"detached,omitempty"`
	Label       string            `json:"label,omitempty"`
	DeckID      string            `json:"deck_id,omitempty"`
	GroupID     string            `json:"group_id,omitempty"`
	DaemonURL   string            `json:"daemon_url,omitempty"`
	APIToken    string            `json:"api_token,omitempty"`
	InstallHook bool              `json:"install_hook,omitempty"`
}

// SessionFilter filters sessions during listing queries.
type SessionFilter struct {
	Profile   string
	Status    SessionStatus
	AgentType string
}

// OutputChunk is a data event emitted during terminal output streaming.
type OutputChunk struct {
	SessionID string    `json:"session_id"`
	Data      string    `json:"data"`
	Offset    int64     `json:"offset"`
	Timestamp time.Time `json:"timestamp"`
}

// ResizeOptions specifies new terminal dimensions.
type ResizeOptions struct {
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}

// SendInputRequest carries raw data to write to session stdin.
type SendInputRequest struct {
	Data string `json:"data"`
}

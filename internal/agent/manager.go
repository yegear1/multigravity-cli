package agent

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/app"
	"github.com/ye-dev/multigravity-cli/internal/config"
)

// Manager coordinates the creation, inspection, and termination of agent sessions.
type Manager struct {
	mu            sync.RWMutex
	sessions      map[string]*SessionInstance
	onStateChange func(Session)
}

var (
	defaultManager     *Manager
	defaultManagerOnce sync.Once
	cmdBuilderHook     func(opts CreateSessionOptions) *exec.Cmd
)

// SetTestHooks allows tests to inject custom command building logic for hermetic testing.
func SetTestHooks(fn func(opts CreateSessionOptions) *exec.Cmd) func() {
	orig := cmdBuilderHook
	cmdBuilderHook = fn
	return func() {
		cmdBuilderHook = orig
	}
}

// GetDefaultManager returns the process-wide agent Session Manager singleton.
func GetDefaultManager() *Manager {
	defaultManagerOnce.Do(func() {
		defaultManager = NewManager()
	})
	return defaultManager
}

// NewManager creates an isolated Manager instance.
func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]*SessionInstance),
	}
}

// GenerateSessionID produces a unique identifier for an agent session.
func GenerateSessionID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("pty-%d-%s", time.Now().Unix(), hex.EncodeToString(b))
}

// SetOnStateChange registers a callback invoked asynchronously whenever a session's
// AttentionState, Status, or ConversationID changes.
func (m *Manager) SetOnStateChange(fn func(Session)) {
	m.mu.Lock()
	m.onStateChange = fn
	for _, inst := range m.sessions {
		inst.setOnStateChange(fn)
	}
	m.mu.Unlock()
}

// StartSession launches a new agent process within an isolated pseudo-terminal environment.
func (m *Manager) StartSession(opts CreateSessionOptions) (*SessionInstance, error) {
	if opts.Command == "" {
		return nil, errors.New("command is required to start agent session")
	}

	command := opts.Command
	if command == "agy" && cmdBuilderHook == nil {
		if agyPath, findErr := app.FindAgy(); findErr == nil && agyPath != "" {
			command = agyPath
		}
	}

	sessionID := GenerateSessionID()

	envOpts := opts
	envCopy := make(map[string]string, len(opts.Env)+1)
	for k, v := range opts.Env {
		envCopy[k] = v
	}
	envCopy["MG_SESSION_ID"] = sessionID
	envOpts.Env = envCopy

	env, err := BuildAgentEnv(envOpts)
	if err != nil {
		return nil, fmt.Errorf("failed to build agent environment: %w", err)
	}

	agentType := opts.AgentType
	if agentType == "" {
		agentType = DetectAgentType(command)
	}

	cmdBase := strings.ToLower(strings.TrimSuffix(filepath.Base(command), filepath.Ext(command)))
	if opts.InstallHook && opts.Profile != "" && (agentType == "agy" || cmdBase == "agy") {
		profileDir := config.GetProfileDir(opts.Profile)
		if info, statErr := os.Stat(profileDir); statErr == nil && info.IsDir() {
			_, _ = EnsureAgyPreInvocationHook(profileDir)
		}
	}

	args := opts.Args

	if (opts.Sandbox || opts.ReadOnly) && !SupportsNativeSandbox(agentType) {
		repoPath := opts.RepoPath
		if repoPath == "" {
			repoPath = opts.Cwd
		}
		command, args = WrapWithAgentGuardWithOptions(command, args, GuardOptions{
			RepoPath: repoPath,
			Role:     opts.Role,
			ReadOnly: opts.ReadOnly,
		})
	}

	var cmd *exec.Cmd
	if cmdBuilderHook != nil {
		optsCopy := opts
		optsCopy.Command = command
		optsCopy.Args = args
		cmd = cmdBuilderHook(optsCopy)
	} else {
		cmd = exec.Command(command, args...)
	}
	if cmd.Env == nil {
		cmd.Env = env
	}
	if cmd.Dir == "" && opts.Cwd != "" {
		cmd.Dir = opts.Cwd
	}

	rows := opts.Rows
	if rows == 0 {
		rows = 24
	}
	cols := opts.Cols
	if cols == 0 {
		cols = 80
	}

	ptyDev, err := startPTY(cmd, rows, cols)
	if err != nil {
		return nil, fmt.Errorf("failed to start pty process: %w", err)
	}

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}

	now := time.Now()

	info := Session{
		ID:             sessionID,
		Profile:        opts.Profile,
		AgentType:      agentType,
		Command:        command,
		Args:           args,
		Cwd:            opts.Cwd,
		WorktreeID:     opts.WorktreeID,
		RepoPath:       opts.RepoPath,
		Sandbox:        opts.Sandbox,
		Role:           opts.Role,
		Status:         StatusRunning,
		ExitCode:       -1,
		PID:            pid,
		CreatedAt:      now,
		StartedAt:      now,
		LastActivityAt: &now,
		Rows:           rows,
		Cols:           cols,
		GatewayURL:     opts.GatewayURL,
		TraceID:        opts.TraceID,
		AttentionState: AttentionIdle,
		Label:          opts.Label,
		DeckID:         opts.DeckID,
		GroupID:        opts.GroupID,
	}

	m.mu.Lock()
	cb := m.onStateChange
	instance := newSessionInstance(info, cmd, ptyDev, cb)
	m.sessions[sessionID] = instance
	m.mu.Unlock()

	return instance, nil
}

// GetSession retrieves an active or past session by ID.
func (m *Manager) GetSession(id string) (*SessionInstance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	inst, exists := m.sessions[id]
	if !exists {
		return nil, fmt.Errorf("session %q not found", id)
	}
	return inst, nil
}

// ListSessions returns snapshots of sessions matching the provided filter.
func (m *Manager) ListSessions(filter SessionFilter) []Session {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var results []Session
	for _, inst := range m.sessions {
		info := inst.GetInfo()

		if filter.Profile != "" && info.Profile != filter.Profile {
			continue
		}
		if filter.Status != "" && info.Status != filter.Status {
			continue
		}
		if filter.AgentType != "" && info.AgentType != filter.AgentType {
			continue
		}

		results = append(results, info)
	}
	return results
}

// StopSession requests graceful shutdown of a session.
func (m *Manager) StopSession(id string) error {
	inst, err := m.GetSession(id)
	if err != nil {
		return err
	}
	return inst.Stop()
}

// KillSession forces termination of a session.
func (m *Manager) KillSession(id string) error {
	inst, err := m.GetSession(id)
	if err != nil {
		return err
	}
	return inst.Kill()
}

// WriteSessionInput passes raw input bytes to a session.
func (m *Manager) WriteSessionInput(id string, data []byte) error {
	inst, err := m.GetSession(id)
	if err != nil {
		return err
	}
	_, err = inst.WriteInput(data)
	return err
}

// ResizeSession updates terminal dimensions for a session.
func (m *Manager) ResizeSession(id string, rows, cols uint16) error {
	inst, err := m.GetSession(id)
	if err != nil {
		return err
	}
	return inst.Resize(rows, cols)
}

// GetSessionOutput returns buffered output for a session.
func (m *Manager) GetSessionOutput(id string, tailBytes int) ([]byte, error) {
	inst, err := m.GetSession(id)
	if err != nil {
		return nil, err
	}
	return inst.GetOutput(tailBytes), nil
}

// SubscribeSession returns a live output chunk channel for a session.
func (m *Manager) SubscribeSession(id string) (<-chan OutputChunk, func(), error) {
	inst, err := m.GetSession(id)
	if err != nil {
		return nil, nil, err
	}
	ch, unsub := inst.Subscribe()
	return ch, unsub, nil
}

// MarkSessionSeen clears UnseenDone for a session; if its state is done, it transitions to idle.
func (m *Manager) MarkSessionSeen(id string) error {
	inst, err := m.GetSession(id)
	if err != nil {
		return err
	}
	inst.MarkSeen()
	return nil
}

// ReportSessionConversation records the conversation ID and transcript path reported by hooks.
func (m *Manager) ReportSessionConversation(id, conversationID, transcriptPath string) error {
	inst, err := m.GetSession(id)
	if err != nil {
		return err
	}
	inst.ReportConversation(conversationID, transcriptPath)
	return nil
}

// RefreshSessionMetrics updates process memory and CPU metrics for a session.
func (m *Manager) RefreshSessionMetrics(id string) {
	inst, err := m.GetSession(id)
	if err != nil {
		return
	}
	inst.RefreshMetrics()
}

// PruneSessions removes terminated sessions that ended longer than maxAge ago.
func (m *Manager) PruneSessions(maxAge time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	pruned := 0

	for id, inst := range m.sessions {
		info := inst.GetInfo()
		if info.Status != StatusRunning && info.EndedAt != nil {
			if now.Sub(*info.EndedAt) > maxAge {
				delete(m.sessions, id)
				pruned++
			}
		}
	}

	return pruned
}

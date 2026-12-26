package swarm

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/worktree"
)

const maxBoardLineBytes = 10 * 1024 * 1024

// Store manages persistent filesystem state for a single swarm under
// <repo>/.multigravity/swarms/<swarm-id>/.
type Store struct {
	mu       sync.Mutex
	repoPath string
	swarmID  string
	dir      string
}

// RepoPath returns the absolute repository path associated with this store.
func (s *Store) RepoPath() string { return s.repoPath }

// SwarmID returns the swarm identifier.
func (s *Store) SwarmID() string { return s.swarmID }

// Dir returns the absolute path to the swarm state directory.
func (s *Store) Dir() string { return s.dir }

// SwarmsRoot returns <repoPath>/.multigravity/swarms.
func SwarmsRoot(repoPath string) string {
	return filepath.Join(repoPath, ".multigravity", "swarms")
}

// SwarmDir returns <repoPath>/.multigravity/swarms/<swarmID>.
func SwarmDir(repoPath, swarmID string) string {
	return filepath.Join(SwarmsRoot(repoPath), swarmID)
}

// EnsureSwarmGitExclude idempotently ensures ".multigravity/swarms/" is present in
// <git-common-dir>/info/exclude. If repoPath is not inside a git repository, it returns nil.
func EnsureSwarmGitExclude(repoPath string) error {
	if strings.TrimSpace(repoPath) == "" {
		return nil
	}
	root, err := worktree.FindRepoRoot(repoPath)
	if err != nil {
		if errors.Is(err, worktree.ErrNotGitRepo) {
			return nil
		}
		return err
	}
	return worktree.EnsureGitExclude(root, GitExcludePattern)
}

func generateSwarmID(now time.Time) (string, error) {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to generate swarm id: %w", err)
	}
	return fmt.Sprintf("swm-%s-%s", now.UTC().Format("20060102"), hex.EncodeToString(b[:])), nil
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("failed to create temp file in %s: %w", dir, err)
	}
	tmpPath := f.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("failed to write temp file %s: %w", tmpPath, err)
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("failed to chmod temp file %s: %w", tmpPath, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("failed to sync temp file %s: %w", tmpPath, err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return fmt.Errorf("failed to close temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanup()
		return fmt.Errorf("failed to rename %s to %s: %w", tmpPath, path, err)
	}
	return nil
}

// Create initializes a new swarm directory, writes members.json (with a coordinator member),
// optionally writes plan.json, and ensures .multigravity/swarms/ is git-excluded when in a repo.
func Create(opts CreateSwarmOptions) (*Roster, error) {
	if strings.TrimSpace(opts.RepoPath) == "" {
		return nil, errors.New("repo_path is required")
	}
	if strings.TrimSpace(opts.Title) == "" {
		return nil, errors.New("title is required")
	}

	absRepo, err := filepath.Abs(opts.RepoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve repo_path: %w", err)
	}

	now := time.Now().UTC()
	id := opts.ID
	if id == "" {
		id, err = generateSwarmID(now)
		if err != nil {
			return nil, err
		}
	}
	if err := ValidateSwarmID(id); err != nil {
		return nil, err
	}

	dir := SwarmDir(absRepo, id)
	membersPath := filepath.Join(dir, MembersFileName)
	if _, err := os.Stat(membersPath); err == nil {
		return nil, fmt.Errorf("swarm %q already exists in %s", id, absRepo)
	}

	if err := EnsureSwarmGitExclude(absRepo); err != nil {
		return nil, fmt.Errorf("failed to update git exclude: %w", err)
	}

	baseCommit := opts.BaseCommit
	if baseCommit == "" {
		if head, err := worktree.GetHeadCommit(absRepo); err == nil {
			baseCommit = head
		}
	}

	if opts.Plan != nil {
		if err := ValidatePlan(opts.Plan); err != nil {
			return nil, err
		}
	}

	if err := os.MkdirAll(filepath.Join(dir, SnapshotsDirName), 0o755); err != nil {
		return nil, fmt.Errorf("failed to create swarm directories: %w", err)
	}

	coordPolicy := opts.ProfilePolicy
	if coordPolicy == "" {
		coordPolicy = PolicyGateway
	}

	var budget *BudgetConfig
	if opts.Budget != nil {
		b := *opts.Budget
		budget = &b
	}

	roster := &Roster{
		Version:      SchemaVersion,
		ID:           id,
		Title:        opts.Title,
		RepoPath:     absRepo,
		BaseCommit:   baseCommit,
		Status:       SwarmStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
		Channels:     []Channel{},
		DefaultModel: opts.DefaultModel,
		GatewayURL:   opts.GatewayURL,
		Budget:       budget,
		Members: map[string]*Member{
			"coordinator": {
				Name:          "coordinator",
				Role:          RoleCoordinator,
				State:         StateWaiting,
				WakeMode:      WakeMentions,
				Channels:      []string{AllChannels},
				ProfilePolicy: coordPolicy,
				ActiveProfile: "",
				Failure:       nil,
				Killed:        false,
			},
		},
	}

	s := &Store{
		repoPath: absRepo,
		swarmID:  id,
		dir:      dir,
	}
	if err := s.saveRosterLocked(roster); err != nil {
		return nil, err
	}
	if opts.Plan != nil {
		if err := s.savePlanLocked(opts.Plan); err != nil {
			return nil, err
		}
	}
	return roster, nil
}

// Open opens an existing swarm store after validating the swarm ID and verifying members.json exists.
func Open(repoPath, swarmID string) (*Store, error) {
	if strings.TrimSpace(repoPath) == "" {
		return nil, errors.New("repo_path is required")
	}
	if err := ValidateSwarmID(swarmID); err != nil {
		return nil, err
	}
	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve repo_path: %w", err)
	}
	dir := SwarmDir(absRepo, swarmID)
	if _, err := os.Stat(filepath.Join(dir, MembersFileName)); err != nil {
		return nil, fmt.Errorf("swarm %q not found in %s: %w", swarmID, absRepo, err)
	}
	return &Store{
		repoPath: absRepo,
		swarmID:  swarmID,
		dir:      dir,
	}, nil
}

// ListSwarms returns rosters for all valid swarms stored under repoPath.
func ListSwarms(repoPath string) ([]*Roster, error) {
	if strings.TrimSpace(repoPath) == "" {
		return nil, errors.New("repo_path is required")
	}
	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve repo_path: %w", err)
	}
	root := SwarmsRoot(absRepo)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Roster{}, nil
		}
		return nil, fmt.Errorf("failed to read swarms dir: %w", err)
	}

	rosters := make([]*Roster, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if ValidateSwarmID(id) != nil {
			continue
		}
		s := &Store{
			repoPath: absRepo,
			swarmID:  id,
			dir:      filepath.Join(root, id),
		}
		r, err := s.LoadRoster()
		if err != nil {
			continue
		}
		rosters = append(rosters, r)
	}

	sort.Slice(rosters, func(i, j int) bool {
		if !rosters[i].CreatedAt.Equal(rosters[j].CreatedAt) {
			return rosters[i].CreatedAt.After(rosters[j].CreatedAt)
		}
		return rosters[i].ID < rosters[j].ID
	})
	return rosters, nil
}

func (s *Store) membersPath() string { return filepath.Join(s.dir, MembersFileName) }
func (s *Store) boardPath() string   { return filepath.Join(s.dir, BoardFileName) }
func (s *Store) planPath() string    { return filepath.Join(s.dir, PlanFileName) }

func (s *Store) loadRosterLocked() (*Roster, error) {
	data, err := os.ReadFile(s.membersPath())
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", MembersFileName, err)
	}
	var r Roster
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", MembersFileName, err)
	}
	if r.Members == nil {
		r.Members = make(map[string]*Member)
	}
	if r.Channels == nil {
		r.Channels = []Channel{}
	}
	return &r, nil
}

func (s *Store) saveRosterLocked(r *Roster) error {
	if r == nil {
		return errors.New("roster cannot be nil")
	}
	if r.Version == 0 {
		r.Version = SchemaVersion
	}
	if r.Channels == nil {
		r.Channels = []Channel{}
	}
	if r.Members == nil {
		r.Members = make(map[string]*Member)
	}
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", MembersFileName, err)
	}
	return atomicWriteFile(s.membersPath(), append(data, '\n'), 0o644)
}

// LoadRoster reads and returns members.json.
func (s *Store) LoadRoster() (*Roster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadRosterLocked()
}

// SaveRoster atomically writes members.json.
func (s *Store) SaveRoster(r *Roster) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveRosterLocked(r)
}

func (s *Store) savePlanLocked(p *Plan) error {
	if err := ValidatePlan(p); err != nil {
		return err
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal %s: %w", PlanFileName, err)
	}
	if len(data) > MaxPlanBytes {
		// Compact fallback if indentation pushed a near-limit plan past MaxPlanBytes.
		data, err = json.Marshal(p)
		if err != nil {
			return fmt.Errorf("failed to marshal %s: %w", PlanFileName, err)
		}
		if len(data) > MaxPlanBytes {
			return fmt.Errorf("plan exceeds maximum size of %d bytes (got %d bytes)", MaxPlanBytes, len(data))
		}
	}
	return atomicWriteFile(s.planPath(), append(data, '\n'), 0o644)
}

// LoadPlan reads and parses plan.json.
func (s *Store) LoadPlan() (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.planPath())
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", PlanFileName, err)
	}
	var p Plan
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", PlanFileName, err)
	}
	return &p, nil
}

// SavePlan validates plan.json (including <= MaxPlanBytes) and writes it atomically.
func (s *Store) SavePlan(p *Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.savePlanLocked(p)
}

func (s *Store) readBoardMessagesLocked() ([]BoardMessage, error) {
	f, err := os.Open(s.boardPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []BoardMessage{}, nil
		}
		return nil, fmt.Errorf("failed to open %s: %w", BoardFileName, err)
	}
	defer f.Close()

	var nonBlank []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), maxBoardLineBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		nonBlank = append(nonBlank, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to scan %s: %w", BoardFileName, err)
	}

	msgs := make([]BoardMessage, 0, len(nonBlank))
	for i, line := range nonBlank {
		var msg BoardMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			// Tolerate a torn trailing line from an interrupted append.
			if i == len(nonBlank)-1 {
				continue
			}
			return nil, fmt.Errorf("corrupt line %d in %s: %w", i+1, BoardFileName, err)
		}
		if msg.Mentions == nil {
			msg.Mentions = []string{}
		}
		if msg.ChannelMentions == nil {
			msg.ChannelMentions = []string{}
		}
		msgs = append(msgs, msg)
	}
	return msgs, nil
}

func (s *Store) appendBoardMessageLocked(msg *BoardMessage) error {
	if msg.Mentions == nil {
		msg.Mentions = []string{}
	}
	if msg.ChannelMentions == nil {
		msg.ChannelMentions = []string{}
	}
	line, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to marshal board message: %w", err)
	}
	line = append(line, '\n')

	f, err := os.OpenFile(s.boardPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("failed to open %s for append: %w", BoardFileName, err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to append to %s: %w", BoardFileName, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to sync %s: %w", BoardFileName, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close %s: %w", BoardFileName, err)
	}
	return nil
}

func lastSeq(msgs []BoardMessage) int {
	if len(msgs) == 0 {
		return 0
	}
	return msgs[len(msgs)-1].Seq
}

// AddMember validates and registers a new member, posts its public brief message "@<name> <brief>",
// records brief_seq, and persists members.json. Duplicate and killed-name reuse are rejected.
func (s *Store) AddMember(opts AddMemberOptions) (*Member, *BoardMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	role := opts.Role
	if role == "" {
		role = RoleWorker
	}
	if err := ValidateMemberNameForRole(opts.Name, role); err != nil {
		return nil, nil, err
	}
	if err := ValidateWorkspaceMode(opts.WorkspaceMode); err != nil {
		return nil, nil, err
	}

	roster, err := s.loadRosterLocked()
	if err != nil {
		return nil, nil, err
	}
	if existing, exists := roster.Members[opts.Name]; exists {
		if existing.Killed {
			return nil, nil, fmt.Errorf("cannot reuse killed member name %q", opts.Name)
		}
		return nil, nil, fmt.Errorf("member %q already exists", opts.Name)
	}
	if roster.Budget != nil && role != RoleCoordinator && role != RoleMonitor {
		usage := ComputeBudgetUsage(roster, nil)
		if _, reason := CheckMemberLimit(*roster.Budget, usage); reason != "" {
			return nil, nil, errors.New(reason)
		}
	}

	var channels []string
	if len(opts.Channels) == 0 {
		channels = DefaultChannels(role)
	} else {
		seen := make(map[string]bool)
		channels = make([]string, 0, len(opts.Channels))
		for _, ch := range opts.Channels {
			if ch != AllChannels {
				if err := ValidateChannelName(ch); err != nil {
					return nil, nil, err
				}
			}
			if !seen[ch] {
				seen[ch] = true
				channels = append(channels, ch)
			}
		}
	}

	wakeMode := opts.WakeMode
	if wakeMode == "" {
		wakeMode = WakeMentions
	}
	policy := opts.ProfilePolicy
	if policy == "" {
		if role == RoleCoordinator {
			policy = PolicyGateway
		} else {
			policy = PolicyAuto
		}
	}
	model := opts.Model
	if model == "" {
		model = roster.DefaultModel
	}

	msgs, err := s.readBoardMessagesLocked()
	if err != nil {
		return nil, nil, err
	}

	briefText := strings.TrimSpace(opts.Brief)
	if briefText == "" {
		briefText = "@" + opts.Name
	} else {
		briefText = "@" + opts.Name + " " + briefText
	}
	parsed := ParseMentions(briefText)
	now := time.Now().UTC()

	briefMsg := &BoardMessage{
		Seq:             lastSeq(msgs) + 1,
		Agent:           "coordinator",
		Channel:         MainChannel,
		Text:            briefText,
		Time:            now,
		Kind:            KindPost,
		Mentions:        parsed.Mentions,
		All:             parsed.All,
		ChannelMentions: parsed.ChannelMentions,
		Control:         nil,
	}
	if err := s.appendBoardMessageLocked(briefMsg); err != nil {
		return nil, nil, err
	}

	member := &Member{
		Name:              opts.Name,
		Role:              role,
		BriefSeq:          briefMsg.Seq,
		State:             StateWaiting,
		WakeMode:          wakeMode,
		Channels:          channels,
		WorkspaceMode:     opts.WorkspaceMode,
		WorktreeID:        opts.WorktreeID,
		WorktreePath:      opts.WorktreePath,
		Branch:            opts.Branch,
		Paths:             cloneSliceOrNil(opts.Paths),
		Read:              cloneSliceOrNil(opts.Read),
		Verify:            opts.Verify,
		AgentType:         opts.AgentType,
		Model:             model,
		ProfilePolicy:     policy,
		PreferredProfiles: cloneSliceOrNil(opts.PreferredProfiles),
		ExcludeProfiles:   cloneSliceOrNil(opts.ExcludeProfiles),
		ActiveProfile:     "",
		Failure:           nil,
		Killed:            false,
	}

	roster.Members[opts.Name] = member
	if coord, ok := roster.Members["coordinator"]; ok {
		coord.LastPostSeq = briefMsg.Seq
		if briefMsg.Seq > coord.LastReadSeq {
			coord.LastReadSeq = briefMsg.Seq
		}
	}
	roster.UpdatedAt = now
	if err := s.saveRosterLocked(roster); err != nil {
		return nil, nil, err
	}
	return member, briefMsg, nil
}

func cloneSliceOrNil(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// PostMessage parses mentions, appends the message to board.jsonl, updates sender cursors,
// and returns the appended message alongside resolved wake target member names.
func (s *Store) PostMessage(opts PostMessageOptions) (*BoardMessage, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(opts.Agent) == "" {
		return nil, nil, errors.New("agent is required")
	}
	kind := opts.Kind
	if kind == "" {
		kind = KindPost
	}
	if kind == KindPost && strings.EqualFold(strings.TrimSpace(opts.Agent), "monitor") {
		return nil, nil, errors.New(`agent "monitor" is reserved for system messages`)
	}
	if kind != KindControl && strings.TrimSpace(opts.Text) == "" {
		return nil, nil, errors.New("message text is required")
	}

	channel := opts.Channel
	if channel == "" {
		channel = MainChannel
	} else if channel != MainChannel {
		if err := ValidateChannelName(channel); err != nil {
			return nil, nil, err
		}
	}

	roster, err := s.loadRosterLocked()
	if err != nil {
		return nil, nil, err
	}
	msgs, err := s.readBoardMessagesLocked()
	if err != nil {
		return nil, nil, err
	}

	parsed := ParseMentions(opts.Text)
	now := time.Now().UTC()
	msg := &BoardMessage{
		Seq:             lastSeq(msgs) + 1,
		Agent:           opts.Agent,
		Channel:         channel,
		Text:            opts.Text,
		Time:            now,
		Kind:            kind,
		Mentions:        parsed.Mentions,
		All:             parsed.All,
		ChannelMentions: parsed.ChannelMentions,
		Control:         opts.Control,
		Execution:       opts.Execution,
		Handoff:         opts.Handoff,
		Artifacts:       opts.Artifacts,
	}

	if err := s.appendBoardMessageLocked(msg); err != nil {
		return nil, nil, err
	}

	if sender, ok := roster.Members[opts.Agent]; ok {
		sender.LastPostSeq = msg.Seq
		if msg.Seq > sender.LastReadSeq {
			sender.LastReadSeq = msg.Seq
		}
	}
	roster.UpdatedAt = now
	if err := s.saveRosterLocked(roster); err != nil {
		return nil, nil, err
	}

	registry := ChannelRegistry(append(msgs, *msg))
	if len(registry) == 0 && len(roster.Channels) > 0 {
		registry = roster.Channels
	}
	woken := ResolveWakeTargets(roster, *msg, registry)
	return msg, woken, nil
}

// ReadMessages reads board.jsonl with optional Since/Before/Limit/Channel and Viewer visibility filtering.
func (s *Store) ReadMessages(opts ReadOptions) (*ReadResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	msgs, err := s.readBoardMessagesLocked()
	if err != nil {
		return nil, err
	}
	head := lastSeq(msgs)

	var viewer *Member
	var chAt [][]string
	var activeAt []func(string) bool
	if opts.Viewer != "" {
		roster, err := s.loadRosterLocked()
		if err != nil {
			return nil, err
		}
		v, ok := roster.Members[opts.Viewer]
		if !ok {
			return nil, fmt.Errorf("viewer %q not found in roster", opts.Viewer)
		}
		viewer = v
		registry := ChannelRegistry(msgs)
		if len(registry) == 0 && len(roster.Channels) > 0 {
			registry = roster.Channels
		}
		eff := EffectiveChannels(viewer.Role, viewer.Channels)
		chAt = ChannelsAt(viewer.Name, eff, msgs)
		activeAt = ActiveAt(registry, msgs)
	}

	filtered := make([]BoardMessage, 0, len(msgs))
	for i, msg := range msgs {
		if opts.Since > 0 && msg.Seq <= opts.Since {
			continue
		}
		if opts.Before > 0 && msg.Seq >= opts.Before {
			continue
		}
		if opts.Channel != "" {
			if strings.EqualFold(opts.Channel, MainChannel) {
				if msg.Channel != "" && !strings.EqualFold(msg.Channel, MainChannel) {
					continue
				}
			} else if !strings.EqualFold(msg.Channel, opts.Channel) {
				continue
			}
		}
		if viewer != nil && !SeesMessage(viewer.Name, chAt[i], msg, activeAt[i]) {
			continue
		}
		filtered = append(filtered, msg)
	}

	if opts.Limit > 0 && len(filtered) > opts.Limit {
		if opts.Before > 0 && opts.Since == 0 {
			filtered = filtered[len(filtered)-opts.Limit:]
		} else {
			filtered = filtered[:opts.Limit]
		}
	}

	return &ReadResult{
		Head:     head,
		Messages: filtered,
	}, nil
}

// CreateChannel creates a new channel in members.json and appends a create control message.
func (s *Store) CreateChannel(actor, name, topic string) (*BoardMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if actor == "" {
		actor = "coordinator"
	}
	if err := ValidateChannelName(name); err != nil {
		return nil, err
	}

	roster, err := s.loadRosterLocked()
	if err != nil {
		return nil, err
	}
	for _, ch := range roster.Channels {
		if strings.EqualFold(ch.Name, name) {
			return nil, fmt.Errorf("channel %q already exists", name)
		}
	}

	msgs, err := s.readBoardMessagesLocked()
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	msg := &BoardMessage{
		Seq:             lastSeq(msgs) + 1,
		Agent:           actor,
		Channel:         MainChannel,
		Text:            fmt.Sprintf("created channel #%s", name),
		Time:            now,
		Kind:            KindControl,
		Mentions:        []string{},
		ChannelMentions: []string{},
		Control: &ControlPayload{
			Op:      ControlOpCreate,
			Channel: name,
			Topic:   topic,
		},
	}
	if err := s.appendBoardMessageLocked(msg); err != nil {
		return nil, err
	}

	roster.Channels = append(roster.Channels, Channel{
		Name:      name,
		Topic:     topic,
		CreatedBy: actor,
		Archived:  false,
	})
	roster.UpdatedAt = now
	if err := s.saveRosterLocked(roster); err != nil {
		return nil, err
	}
	return msg, nil
}

// SetChannelSubscription subscribes or unsubscribes memberName to/from channel,
// recording prev/next subscription snapshots in the control message.
func (s *Store) SetChannelSubscription(actor, memberName, channel string, subscribe bool) (*BoardMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if actor == "" {
		actor = "coordinator"
	}
	if err := ValidateChannelName(channel); err != nil {
		return nil, err
	}

	roster, err := s.loadRosterLocked()
	if err != nil {
		return nil, err
	}
	member, ok := roster.Members[memberName]
	if !ok {
		return nil, fmt.Errorf("member %q not found", memberName)
	}
	if member.Killed {
		return nil, fmt.Errorf("member %q is killed", memberName)
	}

	foundIdx := -1
	for i, ch := range roster.Channels {
		if strings.EqualFold(ch.Name, channel) {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		return nil, fmt.Errorf("channel %q does not exist", channel)
	}
	if subscribe && roster.Channels[foundIdx].Archived {
		return nil, fmt.Errorf("channel %q is archived", channel)
	}

	prev := EffectiveChannels(member.Role, member.Channels)
	var next []string
	var op ControlOp
	var text string
	if subscribe {
		op = ControlOpSubscribe
		next = cloneStrings(prev)
		if !containsChannel(next, channel) {
			next = append(next, channel)
		}
		text = fmt.Sprintf("subscribed %s to #%s", memberName, channel)
	} else {
		op = ControlOpUnsubscribe
		next = removeChannelFold(prev, channel)
		text = fmt.Sprintf("unsubscribed %s from #%s", memberName, channel)
	}

	msgs, err := s.readBoardMessagesLocked()
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	msg := &BoardMessage{
		Seq:             lastSeq(msgs) + 1,
		Agent:           actor,
		Channel:         MainChannel,
		Text:            text,
		Time:            now,
		Kind:            KindControl,
		Mentions:        []string{},
		ChannelMentions: []string{},
		Control: &ControlPayload{
			Op:      op,
			Channel: channel,
			Members: []string{memberName},
			Prev:    map[string][]string{memberName: prev},
			Next:    map[string][]string{memberName: cloneStrings(next)},
		},
	}
	if err := s.appendBoardMessageLocked(msg); err != nil {
		return nil, err
	}

	member.Channels = next
	roster.UpdatedAt = now
	if err := s.saveRosterLocked(roster); err != nil {
		return nil, err
	}
	return msg, nil
}

// ArchiveChannel marks a channel as archived in members.json and appends an archive control message.
func (s *Store) ArchiveChannel(actor, name string) (*BoardMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if actor == "" {
		actor = "coordinator"
	}
	if err := ValidateChannelName(name); err != nil {
		return nil, err
	}

	roster, err := s.loadRosterLocked()
	if err != nil {
		return nil, err
	}
	foundIdx := -1
	for i, ch := range roster.Channels {
		if strings.EqualFold(ch.Name, name) {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		return nil, fmt.Errorf("channel %q does not exist", name)
	}
	if roster.Channels[foundIdx].Archived {
		return nil, fmt.Errorf("channel %q is already archived", name)
	}

	msgs, err := s.readBoardMessagesLocked()
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	msg := &BoardMessage{
		Seq:             lastSeq(msgs) + 1,
		Agent:           actor,
		Channel:         MainChannel,
		Text:            fmt.Sprintf("archived channel #%s", name),
		Time:            now,
		Kind:            KindControl,
		Mentions:        []string{},
		ChannelMentions: []string{},
		Control: &ControlPayload{
			Op:      ControlOpArchive,
			Channel: name,
		},
	}
	if err := s.appendBoardMessageLocked(msg); err != nil {
		return nil, err
	}

	roster.Channels[foundIdx].Archived = true
	roster.UpdatedAt = now
	if err := s.saveRosterLocked(roster); err != nil {
		return nil, err
	}
	return msg, nil
}

// KillMember permanently marks a member as killed.
func (s *Store) KillMember(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	roster, err := s.loadRosterLocked()
	if err != nil {
		return err
	}
	member, ok := roster.Members[name]
	if !ok {
		return fmt.Errorf("member %q not found", name)
	}
	member.Killed = true
	member.State = StateKilled
	member.ActiveTaskID = ""
	roster.UpdatedAt = time.Now().UTC()
	return s.saveRosterLocked(roster)
}

// UpdateMemberState updates a member's runtime state, active profile, task ID, and failure info.
func (s *Store) UpdateMemberState(name string, state MemberState, activeProfile, taskID string, failure *MemberFailure) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	roster, err := s.loadRosterLocked()
	if err != nil {
		return err
	}
	member, ok := roster.Members[name]
	if !ok {
		return fmt.Errorf("member %q not found", name)
	}
	if member.Killed {
		return fmt.Errorf("cannot update state of killed member %q", name)
	}
	member.State = state
	member.ActiveProfile = activeProfile
	member.ActiveTaskID = taskID
	member.Failure = failure
	roster.UpdatedAt = time.Now().UTC()
	return s.saveRosterLocked(roster)
}

// RecordAccountHistory appends a profile execution attempt record to the member's history.
func (s *Store) RecordAccountHistory(name string, entry AccountHistoryEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	roster, err := s.loadRosterLocked()
	if err != nil {
		return err
	}
	member, ok := roster.Members[name]
	if !ok {
		return fmt.Errorf("member %q not found", name)
	}
	if entry.At.IsZero() {
		entry.At = time.Now().UTC()
	}
	member.AccountHistory = append(member.AccountHistory, entry)
	roster.UpdatedAt = time.Now().UTC()
	return s.saveRosterLocked(roster)
}

// SwitchMemberModel updates a member's model (and optionally profile policy) while preserving state and history.
func (s *Store) SwitchMemberModel(name, model string, policy ProfilePolicy) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(model) == "" {
		return errors.New("model is required")
	}
	roster, err := s.loadRosterLocked()
	if err != nil {
		return err
	}
	member, ok := roster.Members[name]
	if !ok {
		return fmt.Errorf("member %q not found", name)
	}
	if member.Killed {
		return fmt.Errorf("cannot switch model of killed member %q", name)
	}
	member.Model = model
	if policy != "" {
		member.ProfilePolicy = policy
	}
	roster.UpdatedAt = time.Now().UTC()
	return s.saveRosterLocked(roster)
}

// MarkRead advances a member's last_read_seq monotonically.
func (s *Store) MarkRead(name string, seq int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	roster, err := s.loadRosterLocked()
	if err != nil {
		return err
	}
	member, ok := roster.Members[name]
	if !ok {
		return fmt.Errorf("member %q not found", name)
	}
	if seq > member.LastReadSeq {
		member.LastReadSeq = seq
		roster.UpdatedAt = time.Now().UTC()
		return s.saveRosterLocked(roster)
	}
	return nil
}

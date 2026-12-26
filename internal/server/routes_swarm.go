package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/dispatch"
	"github.com/ye-dev/multigravity-cli/internal/quota"
	"github.com/ye-dev/multigravity-cli/internal/swarm"
	"github.com/ye-dev/multigravity-cli/internal/worktree"
)

const (
	maxSwarmFrameBytes = 8 * 1024 * 1024
	swarmStuckAfter    = 10 * time.Minute
)

var allowedSwarmFrameExts = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
}

func (s *Server) setupSwarmRoutes() {
	s.registerPair("GET", "/swarms", s.handleListSwarms)
	s.registerPair("POST", "/swarms", s.handleCreateSwarm)
	s.registerPair("GET", "/swarms/{id}", s.handleGetSwarm)
	s.registerPair("PATCH", "/swarms/{id}", s.handlePatchSwarm)
	s.registerPair("DELETE", "/swarms/{id}", s.handleDeleteSwarm)
	s.registerPair("POST", "/swarms/{id}/members", s.handleAddSwarmMembers)
	s.registerPair("PATCH", "/swarms/{id}/members/{name}", s.handlePatchSwarmMember)
	s.registerPair("DELETE", "/swarms/{id}/members/{name}", s.handleDeleteSwarmMember)
	s.registerPair("POST", "/swarms/{id}/members/{name}/apply", s.handleApplySwarmMember)
	s.registerPair("POST", "/swarms/{id}/messages", s.handlePostSwarmMessage)
	s.registerPair("GET", "/swarms/{id}/messages", s.handleGetSwarmMessages)
	s.registerPair("POST", "/swarms/{id}/channels", s.handleCreateSwarmChannel)
	s.registerPair("POST", "/swarms/{id}/channels/{channel}/archive", s.handleArchiveSwarmChannel)
	s.registerPair("GET", "/swarms/{id}/frame", s.handleGetSwarmFrame)
	s.registerPair("GET", "/swarms/{id}/metrics", s.handleGetSwarmMetrics)
}

// RegisterSwarmScheduler attaches a live swarm scheduler for wakeups and SSE bridging.
func (s *Server) RegisterSwarmScheduler(storeDir string, sched *swarm.Scheduler) {
	if storeDir == "" {
		return
	}
	key := filepath.Clean(storeDir)
	s.swarmMu.Lock()
	defer s.swarmMu.Unlock()
	if s.swarmSchedulers == nil {
		s.swarmSchedulers = make(map[string]*swarm.Scheduler)
	}
	if sched == nil {
		delete(s.swarmSchedulers, key)
		return
	}
	s.swarmSchedulers[key] = sched
}

func (s *Server) getSwarmScheduler(storeDir string) *swarm.Scheduler {
	key := filepath.Clean(storeDir)
	s.swarmMu.Lock()
	defer s.swarmMu.Unlock()
	if s.swarmSchedulers == nil {
		return nil
	}
	return s.swarmSchedulers[key]
}

// emitSwarmEvent forwards a swarm.Event to the server SSE broker with swarm_id and timestamp.
func (s *Server) emitSwarmEvent(ev swarm.Event) {
	if s.broker == nil {
		return
	}
	payload := make(map[string]any, len(ev.Data)+2)
	for k, v := range ev.Data {
		payload[k] = v
	}
	if ev.SwarmID != "" {
		payload["swarm_id"] = ev.SwarmID
	}
	ts := ev.At
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	tsStr := ts.UTC().Format(time.RFC3339)
	payload["timestamp"] = tsStr

	s.broker.Broadcast(SSEEvent{
		Event: string(ev.Type),
		Data:  payload,
		Time:  tsStr,
	})
}

func resolveSwarmRepoPath(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return filepath.Abs(strings.TrimSpace(explicit))
	}
	return os.Getwd()
}

func (s *Server) openSwarmStore(r *http.Request, id string) (*swarm.Store, error) {
	if err := swarm.ValidateSwarmID(id); err != nil {
		return nil, err
	}
	repoPath, err := resolveSwarmRepoPath(queryString(r, "repo", "repo_path"))
	if err != nil {
		return nil, err
	}
	return swarm.Open(repoPath, id)
}

func summarizeSwarmMembers(roster *swarm.Roster) (counts map[string]int, activeProfiles []string, stalled []string) {
	counts = map[string]int{
		"total":   0,
		"waiting": 0,
		"working": 0,
		"stopped": 0,
		"killed":  0,
	}
	profSet := make(map[string]bool)
	stalled = []string{}
	now := time.Now().UTC()

	for _, m := range roster.Members {
		if m == nil {
			continue
		}
		counts["total"]++
		if m.Killed || m.State == swarm.StateKilled {
			counts["killed"]++
			continue
		}
		switch m.State {
		case swarm.StateWorking:
			counts["working"]++
			if !roster.UpdatedAt.IsZero() && now.Sub(roster.UpdatedAt) > swarmStuckAfter {
				stalled = append(stalled, m.Name)
			}
		case swarm.StateStopped:
			counts["stopped"]++
		default:
			counts["waiting"]++
		}
		if m.ActiveProfile != "" {
			profSet[m.ActiveProfile] = true
		}
	}

	activeProfiles = make([]string, 0, len(profSet))
	for p := range profSet {
		activeProfiles = append(activeProfiles, p)
	}
	sort.Strings(activeProfiles)
	sort.Strings(stalled)
	return counts, activeProfiles, stalled
}

func computeSwarmETag(roster *swarm.Roster, plan *swarm.Plan, head int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s|%d|%d|%d|%d",
		roster.ID,
		roster.Status,
		roster.Title,
		roster.UpdatedAt.UTC().UnixNano(),
		head,
		len(roster.Members),
		len(roster.Channels),
	)
	if plan != nil {
		fmt.Fprintf(&b, "|p:%d", plan.UpdatedAt.UTC().UnixNano())
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

func expandShardedMembers(baseName, baseBrief string, n int, tasks []string) ([]string, []string, error) {
	if len(tasks) > 0 {
		names := make([]string, 0, len(tasks))
		briefs := make([]string, 0, len(tasks))
		for i, task := range tasks {
			name := fmt.Sprintf("%s-%d", baseName, i+1)
			t := strings.TrimSpace(task)
			b := strings.TrimSpace(baseBrief)
			switch {
			case b != "" && t != "":
				b = b + "\n\nTask: " + t
			case t != "":
				b = t
			}
			names = append(names, name)
			briefs = append(briefs, b)
		}
		return names, briefs, nil
	}
	if n > 1 {
		names := make([]string, 0, n)
		briefs := make([]string, 0, n)
		for i := 1; i <= n; i++ {
			names = append(names, fmt.Sprintf("%s-%d", baseName, i))
			briefs = append(briefs, baseBrief)
		}
		return names, briefs, nil
	}
	return []string{baseName}, []string{baseBrief}, nil
}

func findMemberTaskID(member *swarm.Member) string {
	if member == nil {
		return ""
	}
	if strings.TrimSpace(member.ActiveTaskID) != "" {
		return strings.TrimSpace(member.ActiveTaskID)
	}
	for i := len(member.AccountHistory) - 1; i >= 0; i-- {
		entry := member.AccountHistory[i]
		if entry.Outcome == "completed" && strings.TrimSpace(entry.TaskID) != "" {
			return strings.TrimSpace(entry.TaskID)
		}
	}
	for i := len(member.AccountHistory) - 1; i >= 0; i-- {
		entry := member.AccountHistory[i]
		if strings.TrimSpace(entry.TaskID) != "" {
			return strings.TrimSpace(entry.TaskID)
		}
	}
	return ""
}

func isPathWithinDir(candidate, dir string) bool {
	if candidate == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, candidate)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isSwarmErrorNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return errors.Is(err, os.ErrNotExist) || strings.Contains(msg, "not found") || strings.Contains(msg, "does not exist")
}

// --- Swarm Handlers ---

type swarmSummary struct {
	ID             string            `json:"id"`
	Title          string            `json:"title"`
	RepoPath       string            `json:"repo_path"`
	Status         swarm.SwarmStatus `json:"status"`
	Head           int               `json:"head"`
	MemberCounts   map[string]int    `json:"member_counts"`
	ActiveProfiles []string          `json:"active_profiles"`
	Channels       []swarm.Channel   `json:"channels"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

func (s *Server) handleListSwarms(w http.ResponseWriter, r *http.Request) {
	repoPath, err := resolveSwarmRepoPath(queryString(r, "repo", "repo_path"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))

	rosters, err := swarm.ListSwarms(repoPath)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	summaries := make([]swarmSummary, 0, len(rosters))
	for _, roster := range rosters {
		if statusFilter != "" && !strings.EqualFold(string(roster.Status), statusFilter) {
			continue
		}
		head := 0
		if st, oErr := swarm.Open(roster.RepoPath, roster.ID); oErr == nil {
			if res, rErr := st.ReadMessages(swarm.ReadOptions{}); rErr == nil {
				head = res.Head
			}
		}
		counts, activeProfiles, _ := summarizeSwarmMembers(roster)
		channels := roster.Channels
		if channels == nil {
			channels = []swarm.Channel{}
		}
		summaries = append(summaries, swarmSummary{
			ID:             roster.ID,
			Title:          roster.Title,
			RepoPath:       roster.RepoPath,
			Status:         roster.Status,
			Head:           head,
			MemberCounts:   counts,
			ActiveProfiles: activeProfiles,
			Channels:       channels,
			CreatedAt:      roster.CreatedAt,
			UpdatedAt:      roster.UpdatedAt,
		})
	}

	s.writeJSON(w, http.StatusOK, summaries)
}

type createSwarmMemberRequest struct {
	Name              string              `json:"name"`
	Role              swarm.MemberRole    `json:"role,omitempty"`
	Brief             string              `json:"brief"`
	WakeMode          swarm.WakeMode      `json:"wake_mode,omitempty"`
	Channels          []string            `json:"channels,omitempty"`
	WorkspaceMode     swarm.WorkspaceMode `json:"workspace_mode,omitempty"`
	WorktreeID        string              `json:"worktree_id,omitempty"`
	WorktreePath      string              `json:"worktree_path,omitempty"`
	Branch            string              `json:"branch,omitempty"`
	Paths             []string            `json:"paths,omitempty"`
	Read              []string            `json:"read,omitempty"`
	Verify            string              `json:"verify,omitempty"`
	AgentType         string              `json:"agent_type,omitempty"`
	Model             string              `json:"model,omitempty"`
	ProfilePolicy     swarm.ProfilePolicy `json:"profile_policy,omitempty"`
	PreferredProfiles []string            `json:"preferred_profiles,omitempty"`
	ExcludeProfiles   []string            `json:"exclude_profiles,omitempty"`
	N                 int                 `json:"n,omitempty"`
	Tasks             []string            `json:"tasks,omitempty"`
}

type createSwarmRequest struct {
	ID            string                     `json:"id,omitempty"`
	Title         string                     `json:"title"`
	RepoPath      string                     `json:"repo_path,omitempty"`
	DefaultModel  string                     `json:"default_model,omitempty"`
	ProfilePolicy swarm.ProfilePolicy        `json:"profile_policy,omitempty"`
	GatewayURL    string                     `json:"gateway_url,omitempty"`
	Plan          *swarm.Plan                `json:"plan,omitempty"`
	Members       []createSwarmMemberRequest `json:"members,omitempty"`
}

func (s *Server) handleCreateSwarm(w http.ResponseWriter, r *http.Request) {
	req, ok := bindJSON[createSwarmRequest](s, w, r)
	if !ok {
		return
	}

	repoInput := req.RepoPath
	if repoInput == "" {
		repoInput = queryString(r, "repo", "repo_path")
	}
	repoPath, err := resolveSwarmRepoPath(repoInput)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	roster, err := swarm.Create(swarm.CreateSwarmOptions{
		ID:            req.ID,
		Title:         req.Title,
		RepoPath:      repoPath,
		DefaultModel:  req.DefaultModel,
		ProfilePolicy: req.ProfilePolicy,
		GatewayURL:    req.GatewayURL,
		Plan:          req.Plan,
	})
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	store, err := swarm.Open(roster.RepoPath, roster.ID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Plan != nil {
		s.emitSwarmEvent(swarm.Event{
			Type:    swarm.EventPlanUpdated,
			SwarmID: roster.ID,
			At:      req.Plan.UpdatedAt,
			Data: map[string]any{
				"updated_at": req.Plan.UpdatedAt.UTC().Format(time.RFC3339),
			},
		})
	}

	for _, mReq := range req.Members {
		names, briefs, eErr := expandShardedMembers(mReq.Name, mReq.Brief, mReq.N, mReq.Tasks)
		if eErr != nil {
			s.writeError(w, http.StatusBadRequest, eErr.Error())
			return
		}
		for i, mName := range names {
			member, _, mErr := store.AddMember(swarm.AddMemberOptions{
				Name:              mName,
				Role:              mReq.Role,
				Brief:             briefs[i],
				WakeMode:          mReq.WakeMode,
				Channels:          mReq.Channels,
				WorkspaceMode:     mReq.WorkspaceMode,
				WorktreeID:        mReq.WorktreeID,
				WorktreePath:      mReq.WorktreePath,
				Branch:            mReq.Branch,
				Paths:             mReq.Paths,
				Read:              mReq.Read,
				Verify:            mReq.Verify,
				AgentType:         mReq.AgentType,
				Model:             mReq.Model,
				ProfilePolicy:     mReq.ProfilePolicy,
				PreferredProfiles: mReq.PreferredProfiles,
				ExcludeProfiles:   mReq.ExcludeProfiles,
			})
			if mErr != nil {
				s.writeError(w, http.StatusBadRequest, mErr.Error())
				return
			}
			s.emitSwarmEvent(swarm.Event{
				Type:    swarm.EventMemberState,
				SwarmID: roster.ID,
				Data: map[string]any{
					"name":           member.Name,
					"state":          string(member.State),
					"active_profile": member.ActiveProfile,
					"model":          member.Model,
					"task_id":        member.ActiveTaskID,
				},
			})
		}
	}

	if refreshed, rErr := store.LoadRoster(); rErr == nil {
		roster = refreshed
	}

	s.emitSwarmEvent(swarm.Event{
		Type:    swarm.EventMemberState,
		SwarmID: roster.ID,
		Data: map[string]any{
			"name":   "coordinator",
			"state":  string(swarm.StateWaiting),
			"status": string(roster.Status),
		},
	})

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"id":     roster.ID,
		"dir":    store.Dir(),
		"status": roster.Status,
		"roster": roster,
	})
}

func (s *Server) handleGetSwarm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	roster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	plan, planErr := store.LoadPlan()
	if planErr != nil {
		plan = nil
	}

	since := queryInt(r, "since", 0)
	tail := queryInt(r, "tail", 0)
	channel := strings.TrimSpace(r.URL.Query().Get("channel"))
	viewer := strings.TrimSpace(r.URL.Query().Get("viewer"))
	clientETag := strings.TrimSpace(r.URL.Query().Get("etag"))

	readRes, err := store.ReadMessages(swarm.ReadOptions{
		Since:   since,
		Channel: channel,
		Viewer:  viewer,
	})
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	etag := computeSwarmETag(roster, plan, readRes.Head)
	if clientETag != "" && clientETag == etag {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"id":        roster.ID,
			"etag":      etag,
			"head":      readRes.Head,
			"unchanged": true,
		})
		return
	}

	msgs := readRes.Messages
	if msgs == nil {
		msgs = []swarm.BoardMessage{}
	}
	delta := false
	if since > 0 {
		delta = true
	} else if tail > 0 && len(msgs) > tail {
		msgs = msgs[len(msgs)-tail:]
	}

	counts, activeProfiles, stalled := summarizeSwarmMembers(roster)
	resp := map[string]any{
		"id":              roster.ID,
		"repo_path":       roster.RepoPath,
		"title":           roster.Title,
		"status":          roster.Status,
		"head":            readRes.Head,
		"etag":            etag,
		"unchanged":       false,
		"delta":           delta,
		"roster":          roster,
		"messages":        msgs,
		"member_counts":   counts,
		"active_profiles": activeProfiles,
		"stalled":         stalled,
	}
	if plan != nil {
		resp["plan"] = plan
	}
	s.writeJSON(w, http.StatusOK, resp)
}

type patchSwarmRequest struct {
	Title  *string            `json:"title,omitempty"`
	Status *swarm.SwarmStatus `json:"status,omitempty"`
	Plan   *swarm.Plan        `json:"plan,omitempty"`
}

func (s *Server) handlePatchSwarm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindJSON[patchSwarmRequest](s, w, r)
	if !ok {
		return
	}

	roster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	now := time.Now().UTC()
	changed := false
	statusCompleted := false

	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			s.writeError(w, http.StatusBadRequest, "title cannot be empty")
			return
		}
		roster.Title = title
		changed = true
	}

	if req.Status != nil {
		switch *req.Status {
		case swarm.SwarmStatusActive, swarm.SwarmStatusCompleted, swarm.SwarmStatusCancelled:
			roster.Status = *req.Status
			changed = true
			if *req.Status == swarm.SwarmStatusCompleted {
				statusCompleted = true
			}
		default:
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid status %q: expected active, completed, or cancelled", *req.Status))
			return
		}
	}

	if req.Plan != nil {
		req.Plan.UpdatedAt = now
		if err := store.SavePlan(req.Plan); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.emitSwarmEvent(swarm.Event{
			Type:    swarm.EventPlanUpdated,
			SwarmID: roster.ID,
			At:      now,
			Data: map[string]any{
				"updated_at": now.Format(time.RFC3339),
			},
		})
	}

	if changed {
		roster.UpdatedAt = now
		if err := store.SaveRoster(roster); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if statusCompleted {
		s.emitSwarmEvent(swarm.Event{
			Type:    swarm.EventCompleted,
			SwarmID: roster.ID,
			At:      now,
			Data: map[string]any{
				"status":  string(swarm.SwarmStatusCompleted),
				"summary": roster.Title,
			},
		})
	}

	resp := map[string]any{
		"id":         roster.ID,
		"title":      roster.Title,
		"status":     roster.Status,
		"updated_at": roster.UpdatedAt,
		"roster":     roster,
	}
	if req.Plan != nil {
		resp["plan"] = req.Plan
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteSwarm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	force := queryBool(r, "force")
	pruneWorktrees := queryBool(r, "prune_worktrees", "prune-worktrees")

	roster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var working []string
	for _, m := range roster.Members {
		if m != nil && !m.Killed && m.State == swarm.StateWorking {
			working = append(working, m.Name)
		}
	}
	if len(working) > 0 && !force {
		sort.Strings(working)
		s.writeError(w, http.StatusConflict, fmt.Sprintf("cannot delete swarm %q while members are working: %s (use force=true to override)", id, strings.Join(working, ", ")))
		return
	}

	pruned := []string{}
	if pruneWorktrees {
		for _, m := range roster.Members {
			if m == nil || strings.TrimSpace(m.WorktreeID) == "" {
				continue
			}
			if rErr := worktree.RemoveWorktree(store.RepoPath(), m.WorktreeID, worktree.RemoveOptions{Force: force, DeleteBranch: true}); rErr == nil {
				pruned = append(pruned, m.WorktreeID)
			}
		}
		sort.Strings(pruned)
	}

	// Safety invariant: only remove strictly inside <repo>/.multigravity/swarms/
	cleanRoot := filepath.Clean(swarm.SwarmsRoot(store.RepoPath()))
	cleanDir := filepath.Clean(store.Dir())
	if !isPathWithinDir(cleanDir, cleanRoot) {
		s.writeError(w, http.StatusBadRequest, "refusing to delete directory outside swarms root")
		return
	}

	s.RegisterSwarmScheduler(store.Dir(), nil)
	if err := os.RemoveAll(cleanDir); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"id":               id,
		"deleted":          true,
		"pruned_worktrees": pruned,
	})
}

func (s *Server) handleAddSwarmMembers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindJSON[createSwarmMemberRequest](s, w, r)
	if !ok {
		return
	}

	names, briefs, err := expandShardedMembers(strings.TrimSpace(req.Name), req.Brief, req.N, req.Tasks)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	added := make([]*swarm.Member, 0, len(names))
	briefSeqs := make([]int, 0, len(names))
	addedNames := make([]string, 0, len(names))

	for i, name := range names {
		member, msg, aErr := store.AddMember(swarm.AddMemberOptions{
			Name:              name,
			Role:              req.Role,
			Brief:             briefs[i],
			WakeMode:          req.WakeMode,
			Channels:          req.Channels,
			WorkspaceMode:     req.WorkspaceMode,
			WorktreeID:        req.WorktreeID,
			WorktreePath:      req.WorktreePath,
			Branch:            req.Branch,
			Paths:             req.Paths,
			Read:              req.Read,
			Verify:            req.Verify,
			AgentType:         req.AgentType,
			Model:             req.Model,
			ProfilePolicy:     req.ProfilePolicy,
			PreferredProfiles: req.PreferredProfiles,
			ExcludeProfiles:   req.ExcludeProfiles,
		})
		if aErr != nil {
			s.writeError(w, http.StatusBadRequest, aErr.Error())
			return
		}
		added = append(added, member)
		addedNames = append(addedNames, member.Name)
		briefSeqs = append(briefSeqs, msg.Seq)

		s.emitSwarmEvent(swarm.Event{
			Type:    swarm.EventBoardPost,
			SwarmID: store.SwarmID(),
			At:      msg.Time,
			Data: map[string]any{
				"seq":      msg.Seq,
				"agent":    msg.Agent,
				"channel":  msg.Channel,
				"mentions": msg.Mentions,
				"all":      msg.All,
			},
		})
		s.emitSwarmEvent(swarm.Event{
			Type:    swarm.EventMemberState,
			SwarmID: store.SwarmID(),
			Data: map[string]any{
				"name":           member.Name,
				"state":          string(member.State),
				"active_profile": member.ActiveProfile,
				"model":          member.Model,
				"task_id":        member.ActiveTaskID,
			},
		})
	}

	if sched := s.getSwarmScheduler(store.Dir()); sched != nil {
		sched.Enqueue(addedNames...)
	}

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"added":      addedNames,
		"members":    added,
		"brief_seqs": briefSeqs,
	})
}

type patchSwarmMemberRequest struct {
	Actor               string               `json:"actor,omitempty"`
	Model               *string              `json:"model,omitempty"`
	ProfilePolicy       *swarm.ProfilePolicy `json:"profile_policy,omitempty"`
	PreferredProfiles   *[]string            `json:"preferred_profiles,omitempty"`
	SubscribeChannels   []string             `json:"subscribe_channels,omitempty"`
	UnsubscribeChannels []string             `json:"unsubscribe_channels,omitempty"`
}

func (s *Server) handlePatchSwarmMember(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	memberName := r.PathValue("name")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindJSON[patchSwarmMemberRequest](s, w, r)
	if !ok {
		return
	}

	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "coordinator"
	}

	roster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	member, exists := roster.Members[memberName]
	if !exists || member == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("member %q not found", memberName))
		return
	}
	if member.Killed {
		s.writeError(w, http.StatusConflict, fmt.Sprintf("member %q is killed", memberName))
		return
	}

	rosterDirty := false
	if req.Model != nil {
		model := strings.TrimSpace(*req.Model)
		if model == "" {
			s.writeError(w, http.StatusBadRequest, "model cannot be empty")
			return
		}
		member.Model = model
		rosterDirty = true
	}
	if req.ProfilePolicy != nil {
		switch *req.ProfilePolicy {
		case swarm.PolicyAuto, swarm.PolicyPoolRoundRobin, swarm.PolicyGateway, swarm.PolicyPinned:
			member.ProfilePolicy = *req.ProfilePolicy
			rosterDirty = true
		default:
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid profile_policy %q", *req.ProfilePolicy))
			return
		}
	}
	if req.PreferredProfiles != nil {
		cp := make([]string, len(*req.PreferredProfiles))
		copy(cp, *req.PreferredProfiles)
		member.PreferredProfiles = cp
		rosterDirty = true
	}

	if rosterDirty {
		roster.UpdatedAt = time.Now().UTC()
		if err := store.SaveRoster(roster); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	for _, ch := range req.SubscribeChannels {
		if _, err := store.SetChannelSubscription(actor, memberName, strings.TrimSpace(ch), true); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	for _, ch := range req.UnsubscribeChannels {
		if _, err := store.SetChannelSubscription(actor, memberName, strings.TrimSpace(ch), false); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	updatedRoster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updatedMember := updatedRoster.Members[memberName]

	s.emitSwarmEvent(swarm.Event{
		Type:    swarm.EventMemberState,
		SwarmID: store.SwarmID(),
		Data: map[string]any{
			"name":           updatedMember.Name,
			"state":          string(updatedMember.State),
			"active_profile": updatedMember.ActiveProfile,
			"model":          updatedMember.Model,
			"task_id":        updatedMember.ActiveTaskID,
		},
	})

	s.writeJSON(w, http.StatusOK, map[string]any{
		"member":       updatedMember,
		"quota_bucket": quota.BucketGroupForModel(updatedMember.Model),
	})
}

func (s *Server) handleDeleteSwarmMember(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	memberName := r.PathValue("name")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	pruneWT := queryBool(r, "prune_worktree", "prune-worktree")
	roster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	member, exists := roster.Members[memberName]
	if !exists || member == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("member %q not found", memberName))
		return
	}

	if strings.TrimSpace(member.ActiveTaskID) != "" {
		_ = dispatch.GetDefaultTaskManager().CancelTask(store.RepoPath(), member.ActiveTaskID, true)
	}

	if err := store.KillMember(memberName); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	pruned := false
	if pruneWT && strings.TrimSpace(member.WorktreeID) != "" {
		if rErr := worktree.RemoveWorktree(store.RepoPath(), member.WorktreeID, worktree.RemoveOptions{Force: true, DeleteBranch: true}); rErr == nil {
			pruned = true
		}
	}

	s.emitSwarmEvent(swarm.Event{
		Type:    swarm.EventMemberState,
		SwarmID: store.SwarmID(),
		Data: map[string]any{
			"name":           memberName,
			"state":          string(swarm.StateKilled),
			"active_profile": member.ActiveProfile,
			"model":          member.Model,
			"task_id":        "",
		},
	})

	s.writeJSON(w, http.StatusOK, map[string]any{
		"id":             id,
		"name":           memberName,
		"killed":         true,
		"pruned_worktree": pruned,
	})
}

type postSwarmMessageRequest struct {
	Agent     string              `json:"agent,omitempty"`
	Channel   string              `json:"channel,omitempty"`
	Text      string              `json:"text"`
	Artifacts []swarm.ArtifactRef `json:"artifacts,omitempty"`
}

func (s *Server) handlePostSwarmMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindJSON[postSwarmMessageRequest](s, w, r)
	if !ok {
		return
	}

	agent := strings.TrimSpace(req.Agent)
	if agent == "" {
		agent = "coordinator"
	}

	opts := swarm.PostMessageOptions{
		Agent:     agent,
		Channel:   strings.TrimSpace(req.Channel),
		Text:      req.Text,
		Kind:      swarm.KindPost,
		Artifacts: req.Artifacts,
	}

	var (
		msg   *swarm.BoardMessage
		woken []string
	)
	if sched := s.getSwarmScheduler(store.Dir()); sched != nil {
		msg, woken, err = sched.PostAndWake(opts)
	} else {
		msg, woken, err = store.PostMessage(opts)
		if err == nil {
			s.emitSwarmEvent(swarm.Event{
				Type:    swarm.EventBoardPost,
				SwarmID: store.SwarmID(),
				At:      msg.Time,
				Data: map[string]any{
					"seq":      msg.Seq,
					"agent":    msg.Agent,
					"channel":  msg.Channel,
					"mentions": msg.Mentions,
					"all":      msg.All,
				},
			})
		}
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if woken == nil {
		woken = []string{}
	}

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"seq":     msg.Seq,
		"woken":   woken,
		"message": msg,
	})
}

func (s *Server) handleGetSwarmMessages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	res, err := store.ReadMessages(swarm.ReadOptions{
		Since:   queryInt(r, "since", 0),
		Before:  queryInt(r, "before", 0),
		Limit:   queryInt(r, "limit", 0),
		Channel: strings.TrimSpace(r.URL.Query().Get("channel")),
		Viewer:  strings.TrimSpace(r.URL.Query().Get("viewer")),
	})
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.Messages == nil {
		res.Messages = []swarm.BoardMessage{}
	}
	s.writeJSON(w, http.StatusOK, res)
}

type createSwarmChannelRequest struct {
	Actor string `json:"actor,omitempty"`
	Name  string `json:"name"`
	Topic string `json:"topic,omitempty"`
}

func (s *Server) handleCreateSwarmChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindJSON[createSwarmChannelRequest](s, w, r)
	if !ok {
		return
	}

	msg, err := store.CreateChannel(strings.TrimSpace(req.Actor), strings.TrimSpace(req.Name), req.Topic)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.emitSwarmEvent(swarm.Event{
		Type:    swarm.EventBoardPost,
		SwarmID: store.SwarmID(),
		At:      msg.Time,
		Data: map[string]any{
			"seq":     msg.Seq,
			"agent":   msg.Agent,
			"channel": msg.Channel,
			"kind":    string(msg.Kind),
		},
	})

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"seq":     msg.Seq,
		"channel": strings.TrimSpace(req.Name),
		"message": msg,
	})
}

type archiveSwarmChannelRequest struct {
	Actor string `json:"actor,omitempty"`
}

func (s *Server) handleArchiveSwarmChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	channel := r.PathValue("channel")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindOptionalJSON[archiveSwarmChannelRequest](s, w, r)
	if !ok {
		return
	}

	msg, err := store.ArchiveChannel(strings.TrimSpace(req.Actor), channel)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.emitSwarmEvent(swarm.Event{
		Type:    swarm.EventBoardPost,
		SwarmID: store.SwarmID(),
		At:      msg.Time,
		Data: map[string]any{
			"seq":     msg.Seq,
			"agent":   msg.Agent,
			"channel": msg.Channel,
			"kind":    string(msg.Kind),
		},
	})

	s.writeJSON(w, http.StatusOK, map[string]any{
		"seq":      msg.Seq,
		"channel":  channel,
		"archived": true,
		"message":  msg,
	})
}

type applySwarmMemberRequest struct {
	DryRun   bool `json:"dry_run,omitempty"`
	NoPrune  bool `json:"no_prune,omitempty"`
	ThreeWay bool `json:"three_way,omitempty"`
}

func (s *Server) handleApplySwarmMember(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	memberName := r.PathValue("name")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req, ok := bindOptionalJSON[applySwarmMemberRequest](s, w, r)
	if !ok {
		return
	}

	roster, err := store.LoadRoster()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	member, exists := roster.Members[memberName]
	if !exists || member == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("member %q not found", memberName))
		return
	}

	taskID := findMemberTaskID(member)
	if taskID == "" {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("member %q has no task or worktree to apply", memberName))
		return
	}

	result, err := dispatch.GetDefaultTaskManager().ApplyTask(store.RepoPath(), taskID, dispatch.ApplyOptions{
		RepoPath: store.RepoPath(),
		DryRun:   req.DryRun || queryBool(r, "dry_run", "dry-run"),
		NoPrune:  req.NoPrune || queryBool(r, "no_prune", "no-prune"),
		ThreeWay: req.ThreeWay || queryBool(r, "three_way", "3way"),
	})
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleGetSwarmFrame(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if reqPath == "" || !filepath.IsAbs(reqPath) {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	rawExt := strings.ToLower(filepath.Ext(reqPath))
	if _, ok := allowedSwarmFrameExts[rawExt]; !ok {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	resolvedPath, err := filepath.EvalSymlinks(reqPath)
	if err != nil {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	contentType, ok := allowedSwarmFrameExts[strings.ToLower(filepath.Ext(resolvedPath))]
	if !ok {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	repoReal, err := filepath.EvalSymlinks(store.RepoPath())
	if err != nil {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}
	swarmReal, err := filepath.EvalSymlinks(store.Dir())
	if err != nil {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	inSwarmDir := isPathWithinDir(resolvedPath, swarmReal)
	inRepoDir := isPathWithinDir(resolvedPath, repoReal)
	if !inSwarmDir && !inRepoDir {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	if !inSwarmDir {
		// Files outside the swarm directory must be explicitly referenced as screenshot artifacts on board.jsonl.
		res, rErr := store.ReadMessages(swarm.ReadOptions{})
		if rErr != nil {
			s.writeError(w, http.StatusNotFound, "frame not found")
			return
		}
		referenced := false
		for _, msg := range res.Messages {
			for _, art := range msg.Artifacts {
				if !strings.EqualFold(art.Type, "screenshot") || art.Path == "" {
					continue
				}
				if artReal, aErr := filepath.EvalSymlinks(art.Path); aErr == nil && artReal == resolvedPath {
					referenced = true
					break
				}
			}
			if referenced {
				break
			}
		}
		if !referenced {
			s.writeError(w, http.StatusNotFound, "frame not found")
			return
		}
	}

	info, err := os.Stat(resolvedPath)
	if err != nil || !info.Mode().IsRegular() {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}
	if info.Size() > maxSwarmFrameBytes {
		s.writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("frame exceeds maximum size of %d bytes", maxSwarmFrameBytes))
		return
	}

	data, err := os.ReadFile(resolvedPath)
	if err != nil {
		s.writeError(w, http.StatusNotFound, "frame not found")
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleGetSwarmMetrics(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	store, err := s.openSwarmStore(r, id)
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	roster, err := store.LoadRoster()
	if err != nil {
		if isSwarmErrorNotFound(err) {
			s.writeError(w, http.StatusNotFound, err.Error())
			return
		}
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	readRes, err := store.ReadMessages(swarm.ReadOptions{})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	metrics := swarm.ComputeSwarmMetrics(roster, readRes.Messages)
	s.writeJSON(w, http.StatusOK, metrics)
}

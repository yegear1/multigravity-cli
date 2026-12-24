package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/ye-dev/multigravity-cli/internal/agent"
	"github.com/ye-dev/multigravity-cli/internal/chat"
	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/profile"
)

type wsControlMessage struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
}

type reportSessionRequest struct {
	ConversationID string `json:"conversation_id"`
	TranscriptPath string `json:"transcript_path"`
}

// HandoffSessionRequest defines parameters for semi-automatic account failover.
type HandoffSessionRequest struct {
	TargetProfile string `json:"target_profile"`
	Mode          string `json:"mode,omitempty"`
	StopSource    bool   `json:"stop_source,omitempty"`
	ExtraNote     string `json:"extra_note,omitempty"`
	AutoSubmit    bool   `json:"auto_submit,omitempty"`
}

func (s *Server) handleAgentSessionWS(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mgr := agent.GetDefaultManager()

	inst, err := mgr.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}

	// corsMiddleware enforces allowed local origins when AuthToken is configured;
	// skip coder/websocket's host-only check so tauri://localhost and non-browser clients work.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	ch, unsub, err := mgr.SubscribeSession(id)
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, err.Error())
		return
	}
	defer unsub()

	scrollback, _ := mgr.GetSessionOutput(id, 0)

	var writeMu sync.Mutex
	writeFrame := func(typ websocket.MessageType, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		writeCtx, wCancel := context.WithTimeout(ctx, 10*time.Second)
		defer wCancel()
		return conn.Write(writeCtx, typ, data)
	}

	if len(scrollback) > 0 {
		if err := writeFrame(websocket.MessageBinary, scrollback); err != nil {
			return
		}
	}

	statePayload, _ := json.Marshal(map[string]any{
		"type":    "state",
		"session": inst.GetInfo(),
	})
	if err := writeFrame(websocket.MessageText, statePayload); err != nil {
		return
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-ctx.Done():
				return
			case chunk, ok := <-ch:
				if !ok {
					exitPayload, _ := json.Marshal(map[string]any{
						"type":      "exit",
						"exit_code": inst.GetInfo().ExitCode,
					})
					_ = writeFrame(websocket.MessageText, exitPayload)
					_ = conn.Close(websocket.StatusNormalClosure, "session exited")
					return
				}
				if err := writeFrame(websocket.MessageBinary, []byte(chunk.Data)); err != nil {
					cancel()
					return
				}
			}
		}
	}()

	for {
		msgType, data, readErr := conn.Read(ctx)
		if readErr != nil {
			cancel()
			break
		}

		switch msgType {
		case websocket.MessageBinary:
			_ = mgr.WriteSessionInput(id, data)
		case websocket.MessageText:
			var msg wsControlMessage
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(msg.Type)) {
			case "input":
				if msg.Data != "" {
					_ = mgr.WriteSessionInput(id, []byte(msg.Data))
				}
			case "resize":
				if msg.Rows > 0 && msg.Cols > 0 {
					_ = mgr.ResizeSession(id, msg.Rows, msg.Cols)
				}
			case "seen":
				if err := mgr.MarkSessionSeen(id); err == nil && s.broker != nil {
					s.broker.Broadcast(SSEEvent{
						Event: "agent_state",
						Data:  inst.GetInfo(),
					})
				}
			}
		}
	}

	<-writerDone
}

func (s *Server) handleMarkAgentSessionSeen(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mgr := agent.GetDefaultManager()

	if err := mgr.MarkSessionSeen(id); err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}

	inst, err := mgr.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}
	info := inst.GetInfo()
	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "agent_state",
			Data:  info,
		})
	}
	s.writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleReportAgentSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	req, ok := bindJSON[reportSessionRequest](s, w, r)
	if !ok {
		return
	}

	mgr := agent.GetDefaultManager()
	if err := mgr.ReportSessionConversation(id, strings.TrimSpace(req.ConversationID), strings.TrimSpace(req.TranscriptPath)); err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}

	inst, err := mgr.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}
	info := inst.GetInfo()
	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "agent_state",
			Data:  info,
		})
	}
	s.writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleHandoffAgentSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	req, ok := bindJSON[HandoffSessionRequest](s, w, r)
	if !ok {
		return
	}

	mgr := agent.GetDefaultManager()
	srcInst, err := mgr.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}
	srcInfo := srcInst.GetInfo()

	targetProfile := strings.TrimSpace(req.TargetProfile)
	if targetProfile == "" {
		s.writeError(w, http.StatusBadRequest, "target_profile is required")
		return
	}
	if err := config.ValidateProfileName(targetProfile); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(targetProfile) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("target profile %q does not exist", targetProfile))
		return
	}
	if targetProfile == srcInfo.Profile {
		s.writeError(w, http.StatusBadRequest, "target_profile must differ from source session profile")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "context"
	}
	if mode != "context" && mode != "trajectory" {
		s.writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid handoff mode %q: must be \"context\" or \"trajectory\"", mode))
		return
	}

	label := handoffLabel(srcInfo.Label, srcInfo.Profile, targetProfile)
	baseOpts := agent.CreateSessionOptions{
		Profile:     targetProfile,
		AgentType:   "agy",
		Command:     "agy",
		Cwd:         srcInfo.Cwd,
		WorktreeID:  srcInfo.WorktreeID,
		RepoPath:    srcInfo.RepoPath,
		DeckID:      srcInfo.DeckID,
		GroupID:     srcInfo.GroupID,
		Label:       label,
		GatewayURL:  srcInfo.GatewayURL,
		DaemonURL:   "http://" + s.Addr(),
		APIToken:    s.cfg.AuthToken,
		InstallHook: true,
	}

	if mode == "trajectory" {
		if strings.TrimSpace(srcInfo.ConversationID) == "" {
			s.writeError(w, http.StatusBadRequest, "source session has no conversation_id for trajectory transfer")
			return
		}

		_ = srcInst.Stop()
		srcInst.Wait(5 * time.Second)

		res, tErr := chat.TransferTrajectory(chat.TrajectoryTransferOptions{
			SourceProfile:  srcInfo.Profile,
			TargetProfile:  targetProfile,
			ConversationID: srcInfo.ConversationID,
			Cwd:            srcInfo.Cwd,
		})
		if tErr != nil {
			if errors.Is(tErr, chat.ErrConversationOpen) {
				s.writeError(w, http.StatusConflict, tErr.Error())
				return
			}
			s.writeError(w, http.StatusBadRequest, tErr.Error())
			return
		}

		baseOpts.Args = []string{"--conversation", res.ConversationID}
		newInst, sErr := mgr.StartSession(baseOpts)
		if sErr != nil {
			s.writeError(w, http.StatusInternalServerError, sErr.Error())
			return
		}
		newInfo := newInst.GetInfo()
		s.broadcastHandoff(srcInfo.ID, newInfo, mode, res.ConversationID)

		s.writeJSON(w, http.StatusCreated, map[string]any{
			"source_session_id":    srcInfo.ID,
			"new_session":          newInfo,
			"mode":                 mode,
			"conversation_id":      res.ConversationID,
			"copied_files":         res.CopiedFiles,
			"project_id_rewritten": res.ProjectIDRewritten,
		})
		return
	}

	promptRes, pErr := chat.BuildContextHandoffPrompt(chat.ContextHandoffOptions{
		SourceProfile:  srcInfo.Profile,
		TargetProfile:  targetProfile,
		ConversationID: srcInfo.ConversationID,
		TranscriptPath: srcInfo.TranscriptPath,
		Cwd:            srcInfo.Cwd,
		ExtraNote:      req.ExtraNote,
	})
	if pErr != nil {
		s.writeError(w, http.StatusBadRequest, pErr.Error())
		return
	}

	if req.StopSource {
		_ = srcInst.Stop()
		srcInst.Wait(5 * time.Second)
	}

	newInst, sErr := mgr.StartSession(baseOpts)
	if sErr != nil {
		s.writeError(w, http.StatusInternalServerError, sErr.Error())
		return
	}

	if req.AutoSubmit && promptRes.Prompt != "" {
		payload := []byte(promptRes.Prompt + "\r")
		go func(sessID string) {
			time.Sleep(300 * time.Millisecond)
			_ = mgr.WriteSessionInput(sessID, payload)
		}(newInst.GetInfo().ID)
	}

	newInfo := newInst.GetInfo()
	s.broadcastHandoff(srcInfo.ID, newInfo, mode, srcInfo.ConversationID)

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"source_session_id":       srcInfo.ID,
		"new_session":             newInfo,
		"mode":                    mode,
		"conversation_id":         srcInfo.ConversationID,
		"handoff_prompt":          promptRes.Prompt,
		"handoff_summary_preview": promptRes.Preview,
	})
}

func (s *Server) broadcastHandoff(sourceID string, newInfo agent.Session, mode, conversationID string) {
	if s.broker == nil {
		return
	}
	s.broker.Broadcast(SSEEvent{
		Event: "action",
		Data: map[string]any{
			"action":            "handoff",
			"source_session_id": sourceID,
			"new_session_id":    newInfo.ID,
			"target_profile":    newInfo.Profile,
			"mode":              mode,
			"conversation_id":   conversationID,
			"timestamp":         time.Now().UTC().Format(time.RFC3339),
		},
	})
	s.broker.Broadcast(SSEEvent{
		Event: "agent_state",
		Data:  newInfo,
	})
}

func handoffLabel(current, sourceProfile, targetProfile string) string {
	trimmed := strings.TrimSpace(current)
	if trimmed == "" {
		return targetProfile
	}
	if sourceProfile != "" && strings.Contains(trimmed, sourceProfile) {
		return strings.Replace(trimmed, sourceProfile, targetProfile, 1)
	}
	return fmt.Sprintf("%s (%s)", trimmed, targetProfile)
}

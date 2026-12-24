package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/auth"
	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/profile"
)

const authLoginTimeout = 5 * time.Minute

type pendingAuthEntry struct {
	cancel func()
}

// AuthStatusDTO is the public, token-free authentication status for a profile.
type AuthStatusDTO struct {
	Profile       string `json:"profile"`
	Authenticated bool   `json:"authenticated"`
	Email         string `json:"email,omitempty"`
	Name          string `json:"name,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	Expired       bool   `json:"expired"`
	Source        string `json:"source,omitempty"`
}

func authDTOFromSession(sess auth.Session) AuthStatusDTO {
	return AuthStatusDTO{
		Profile:       sess.Profile,
		Authenticated: sess.Authenticated,
		Email:         sess.Email,
		Name:          sess.Name,
		ExpiresAt:     sess.Expiry,
		Expired:       sess.AccessExpired,
		Source:        sess.Vault,
	}
}

func (s *Server) cancelPendingLogins() {
	s.authMu.Lock()
	entries := make([]*pendingAuthEntry, 0, len(s.pendingLogins))
	for k, e := range s.pendingLogins {
		entries = append(entries, e)
		delete(s.pendingLogins, k)
	}
	s.authMu.Unlock()
	for _, e := range entries {
		if e != nil && e.cancel != nil {
			e.cancel()
		}
	}
}

func (s *Server) cancelPendingLogin(profileName string) {
	s.authMu.Lock()
	entry := s.pendingLogins[profileName]
	delete(s.pendingLogins, profileName)
	s.authMu.Unlock()
	if entry != nil && entry.cancel != nil {
		entry.cancel()
	}
}

func (s *Server) handleAuthStatusAll(w http.ResponseWriter, r *http.Request) {
	profiles, err := profile.GetProfiles()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	result := make(map[string]AuthStatusDTO, len(profiles))
	for _, p := range profiles {
		sess, sErr := auth.Status(p.Name, p.Path)
		if sErr != nil {
			result[p.Name] = AuthStatusDTO{Profile: p.Name}
			continue
		}
		result[p.Name] = authDTOFromSession(sess)
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAuthStatusProfile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("profile"))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(name) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q does not exist", name))
		return
	}

	sess, err := auth.Status(name, config.GetProfileDir(name))
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, authDTOFromSession(sess))
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("profile"))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(name) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q does not exist", name))
		return
	}

	// Abort any superseded login flow for this profile.
	s.cancelPendingLogin(name)

	baseCtx := s.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	profileDir := config.GetProfileDir(name)
	pending, err := auth.StartLoginFlow(baseCtx, name, profileDir, auth.Options{
		NoBrowser: true,
		Timeout:   authLoginTimeout,
	})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	entry := &pendingAuthEntry{cancel: pending.Cancel}
	s.authMu.Lock()
	s.pendingLogins[name] = entry
	s.authMu.Unlock()

	go func() {
		sess, waitErr := pending.Wait(baseCtx)

		s.authMu.Lock()
		isCurrent := s.pendingLogins[name] == entry
		if isCurrent {
			delete(s.pendingLogins, name)
		}
		s.authMu.Unlock()

		if waitErr != nil {
			if isCurrent && !errors.Is(waitErr, context.Canceled) && s.broker != nil {
				s.broker.Broadcast(SSEEvent{
					Event: "auth",
					Data: map[string]any{
						"profile": name,
						"status":  "error",
						"error":   waitErr.Error(),
					},
				})
			}
			return
		}

		dto := authDTOFromSession(sess)
		if s.broker != nil {
			s.broker.Broadcast(SSEEvent{
				Event: "auth",
				Data:  dto,
			})
		}
		if s.quotaPoller != nil {
			go s.quotaPoller.ForceRefresh(baseCtx)
		}
	}()

	s.writeJSON(w, http.StatusOK, map[string]any{
		"profile":  name,
		"auth_url": pending.AuthURL,
		"state":    pending.State,
		"status":   "pending",
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("profile"))
	if err := config.ValidateProfileName(name); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !profile.ProfileExists(name) {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q does not exist", name))
		return
	}

	s.cancelPendingLogin(name)

	err := auth.Logout(config.GetProfileDir(name))
	if err != nil && !errors.Is(err, auth.ErrNotAuthenticated) {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if s.broker != nil {
		s.broker.Broadcast(SSEEvent{
			Event: "auth",
			Data: AuthStatusDTO{
				Profile:       name,
				Authenticated: false,
			},
		})
	}
	if s.quotaPoller != nil {
		baseCtx := s.ctx
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		go s.quotaPoller.ForceRefresh(baseCtx)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"profile":    name,
		"logged_out": true,
	})
}

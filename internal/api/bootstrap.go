package api

import (
	"net/http"
	"sync"

	"chaski/internal/plugins"
	"chaski/internal/store"
	"chaski/internal/updates"
)

type bootstrapAuth struct {
	Required   bool `json:"required"`
	Authorized bool `json:"authorized"`
}

type bootstrapResponse struct {
	Auth     bootstrapAuth     `json:"auth"`
	Settings *settingsResponse `json:"settings,omitempty"`
	// The lists are always sent as arrays; omitempty would drop the empty ones.
	Sessions     []store.Session   `json:"sessions"`
	Approvals    []pendingApproval `json:"approvals"`
	Plugins      []plugins.Summary `json:"plugins"`
	Notices      []store.Notice    `json:"notices"`
	GroupsUnread int               `json:"groups_unread"`
	Updates      *updates.Status   `json:"updates,omitempty"`
}

// handleBootstrap returns everything the web app needs on first load in a single round-trip.
// When authentication is required and the caller is not signed in, it returns only the auth status.
func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	required := s.cfg.AuthToken() != ""
	authorized := s.isAuthorized(r)
	resp := bootstrapResponse{
		Auth: bootstrapAuth{Required: required, Authorized: authorized},
	}
	if required && !authorized {
		writeJSON(w, http.StatusOK, map[string]any{"auth": resp.Auth})
		return
	}

	ctx := r.Context()
	includeArchived := r.URL.Query().Get("include_archived") == "true"

	var (
		wg           sync.WaitGroup
		settings     settingsResponse
		sessions     []store.Session
		sessionsErr  error
		approvals    []pendingApproval
		pluginList   []plugins.Summary
		notices      []store.Notice
		groupsUnread int
		updateStatus *updates.Status
	)

	wg.Go(func() {
		settings = s.settingsResponse()
	})
	if s.store != nil {
		wg.Go(func() {
			sessions, sessionsErr = s.store.ListSessions(ctx, 100, includeArchived)
			if sessionsErr == nil && s.agent != nil {
				s.agent.MarkSubagentsWorking(sessions)
				approvals = s.pendingApprovals(r, sessions)
			}
		})
		wg.Go(func() {
			if list, err := s.store.Notices(ctx); err == nil {
				notices = list
			}
		})
		wg.Go(func() {
			groupsUnread, _ = s.store.TotalPeerUnread(ctx)
		})
	}
	if s.plugins != nil {
		wg.Go(func() {
			if list, err := s.plugins.List(); err == nil {
				pluginList = list
			}
		})
	}
	if s.updates != nil {
		allowed := true
		if s.cfg.Server.Managed {
			info := s.team.Info()
			allowed = info.Username != "" && info.IsAdmin
		}
		if allowed {
			wg.Go(func() {
				st := s.updates.Status()
				updateStatus = &st
			})
		}
	}

	wg.Wait()
	if sessionsErr != nil {
		writeErr(w, http.StatusInternalServerError, sessionsErr)
		return
	}
	if sessions == nil {
		sessions = []store.Session{}
	}
	if approvals == nil {
		approvals = []pendingApproval{}
	}
	if pluginList == nil {
		pluginList = []plugins.Summary{}
	}
	if notices == nil {
		notices = []store.Notice{}
	}

	resp.Settings = &settings
	resp.Sessions = sessions
	resp.Approvals = approvals
	resp.Plugins = pluginList
	resp.Notices = notices
	resp.GroupsUnread = groupsUnread
	resp.Updates = updateStatus
	writeJSON(w, http.StatusOK, resp)
}

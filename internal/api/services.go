package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"chaski/internal/agent"
	"chaski/internal/mcp"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSchedules(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": list, "time_zone": time.Now().Format("MST")})
}

// handleSaveSchedule creates a schedule, or changes the given fields of the one named in the path.
func (s *Server) handleSaveSchedule(w http.ResponseWriter, r *http.Request) {
	sc := &store.Schedule{Kind: store.ScheduleKindPrompt, Enabled: true}
	if r.PathValue("id") != "" {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var err error
		if sc, err = s.store.GetSchedule(r.Context(), id); err != nil {
			writeStoreErr(w, err)
			return
		}
	}
	body := struct {
		Title         *string    `json:"title"`
		Kind          *string    `json:"kind"`
		Prompt        *string    `json:"prompt"`
		Command       *string    `json:"command"`
		Cron          *string    `json:"cron"`
		At            *time.Time `json:"at"`
		ModelAlias    *string    `json:"model_alias"`
		WorkspacePath *string    `json:"workspace_path"`
		Enabled       *bool      `json:"enabled"`
	}{&sc.Title, &sc.Kind, &sc.Prompt, &sc.Command, &sc.Cron, nil, &sc.ModelAlias, &sc.WorkspacePath, &sc.Enabled}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	workspace, err := s.workspacePath(sc.WorkspacePath)
	if err == nil {
		sc.WorkspacePath = workspace
		err = s.schedules.Save(r.Context(), sc, body.At)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, sc)
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteSchedule(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleRunSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.schedules.RunNow(r.Context(), id); errors.Is(err, pgx.ErrNoRows) {
		writeStoreErr(w, err)
		return
	} else if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleScheduleRuns(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	runs, err := s.store.ListScheduleRuns(r.Context(), id, 30)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// handleUsage totals model calls over ?days=, split into days of the browser's time zone, ?zone=.
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days < 1 || days > 365 {
		days = 30
	}
	zone, err := time.LoadLocation(r.URL.Query().Get("zone"))
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	since := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, zone)
	usage, err := s.store.Usage(r.Context(), since, zone.String())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

func (s *Server) handleNotices(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.Notices(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notices": list})
}

func (s *Server) handleReadNotices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.MarkNoticesRead(r.Context(), body.IDs); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleDismissNotices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.DismissNotices(r.Context(), body.IDs); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleRestoreNotices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.RestoreNotices(r.Context(), body.IDs); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePushKey(w http.ResponseWriter, r *http.Request) {
	if s.push == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("push service is unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": s.push.PublicKey()})
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	if s.push == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("push service is unavailable"))
		return
	}
	var sub store.PushSubscription
	err := json.NewDecoder(r.Body).Decode(&sub)
	if err == nil {
		err = s.push.Subscribe(r.Context(), sub)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var sub store.PushSubscription
	err := json.NewDecoder(r.Body).Decode(&sub)
	if err == nil {
		err = s.store.DeletePushSubscription(r.Context(), sub.Endpoint)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePushTest(w http.ResponseWriter, r *http.Request) {
	if s.push == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("push service is unavailable"))
		return
	}
	s.push.Send(agent.Notice{SessionID: uuid.Nil, Title: "Chaski", Body: "Notifications work.", Urgent: true})
	writeOK(w)
}

func (s *Server) handleMCPList(w http.ResponseWriter, r *http.Request) {
	if s.mcp == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("MCP service is unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": s.mcp.List()})
}

func (s *Server) handleMCPSave(w http.ResponseWriter, r *http.Request) {
	if s.mcp == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("MCP service is unavailable"))
		return
	}
	var srv mcp.Server
	if err := json.NewDecoder(r.Body).Decode(&srv); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the server settings are not valid"))
		return
	}
	if err := s.mcp.Save(r.PathValue("name"), srv); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.handleMCPList(w, r)
}

func (s *Server) handleMCPRemove(w http.ResponseWriter, r *http.Request) {
	if s.mcp == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("MCP service is unavailable"))
		return
	}
	if err := s.mcp.Remove(r.PathValue("name")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.handleMCPList(w, r)
}

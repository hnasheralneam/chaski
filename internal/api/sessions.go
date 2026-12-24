package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	includeArchived := r.URL.Query().Get("include_archived") == "true"
	sessions, err := s.store.ListSessions(r.Context(), 100, includeArchived)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title      string `json:"title"`
		ModelAlias string `json:"model_alias"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.ModelAlias == "" {
		body.ModelAlias = s.cfg.LiteLLM.DefaultAlias
	}
	header, err := config.LoadSnapshot(s.cfg.Workspace.ConfigDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	sess, err := s.store.CreateSession(r.Context(), body.Title, body.ModelAlias, s.cfg.Workspace.Path, header)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	events, err := s.store.ListEvents(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	surface := store.BuildSurface(events)
	stats := compaction.Measure(events, surface)
	_, modelCfg, _ := s.cfg.ResolveModel(sess.ModelAlias)

	writeJSON(w, http.StatusOK, map[string]any{
		"session":       sess,
		"events":        events,
		"queue":         s.agent.Actor(id).ListQueue(),
		"token_stats":   stats,
		"context_limit": modelCfg.ContextWindow,
	})
}

func (s *Server) handlePatchSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body struct {
		Title      string `json:"title"`
		ModelAlias string `json:"model_alias"`
		Archived   *bool  `json:"archived"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Title != "" {
		if err := s.store.UpdateSessionTitle(r.Context(), id, body.Title); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if body.ModelAlias != "" {
		if err := s.store.UpdateSessionModel(r.Context(), id, body.ModelAlias); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if body.Archived != nil {
		if *body.Archived {
			s.agent.Stop(id)
		}
		if err := s.store.SetSessionArchived(r.Context(), id, *body.Archived); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeErr(w, http.StatusNotFound, err)
				return
			}
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.agent.Delete(id)
	if err := s.store.DeleteSession(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePostMessage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body struct {
		Text string `json:"text"`
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
		return
	}
	if body.Mode == "interrupt" {
		s.agent.Interrupt(id, body.Text, "web")
		writeJSON(w, http.StatusAccepted, map[string]string{"mode": "interrupt"})
		return
	}
	q := s.agent.Queue(id, body.Text, "web")
	writeJSON(w, http.StatusAccepted, map[string]any{"mode": "queue", "queued": q})
}

func (s *Server) handleEditQueue(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	qid := r.PathValue("qid")
	var body struct{ Text string `json:"text"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ok := s.agent.Actor(id).EditQueued(qid, body.Text)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": ok})
}

func (s *Server) handleDeleteQueue(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ok := s.agent.Actor(id).CancelQueued(r.PathValue("qid"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": ok})
}

func (s *Server) handleStopSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.agent.Stop(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCompactSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.agent.Compact(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleReloadTools(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	header, err := s.agent.ReloadTools(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, header)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"hits": []any{}})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	hits, err := s.store.SearchSessions(r.Context(), q, store.SearchOptions{Limit: limit})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

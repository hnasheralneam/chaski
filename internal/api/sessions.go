package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"chaski/internal/agent"
	"chaski/internal/compaction"
	"chaski/internal/llm"
	"chaski/internal/store"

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
		Workspace  string `json:"workspace_path"`
		Effort     string `json:"effort"`
		Approval   string `json:"approval"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	alias, _, err := s.cfg.ResolveModel(body.ModelAlias)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	workspace, err := s.workspacePath(body.Workspace)
	if err == nil {
		err = validateOptions(body.Approval, body.Effort)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	header, err := s.cfg.Snapshot()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	sess, err := s.store.CreateSession(r.Context(), store.NewSession{
		Title: body.Title, ModelAlias: alias, WorkspacePath: workspace, Header: header, Effort: body.Effort, Approval: body.Approval,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	events, err := s.store.ListEvents(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	children, err := s.store.ChildSessions(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	stats := compaction.Measure(events, store.BuildSurface(events))
	_, modelCfg, _ := s.cfg.ResolveModel(sess.ModelAlias)

	// Opening the session counts as having read it, unless the client already holds every event.
	// A client that already holds part of the log receives only what is newer.
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if after == 0 || len(events) > 0 && events[len(events)-1].Seq > after {
		if err := s.store.MarkSessionSeen(r.Context(), id); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		sess.SeenAt = &now
	}
	events = slices.DeleteFunc(events, func(ev store.Event) bool { return ev.Seq <= after })
	if sess.RequestHeader != nil && r.URL.Query().Get("header") == sess.RequestHeader.HeaderHash {
		sess.RequestHeader = nil
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"session":       sess,
		"events":        events,
		"queue":         s.agent.ListQueue(id),
		"token_stats":   stats,
		"context_limit": modelCfg.ContextWindow,
		"effort_levels": s.agent.EffortLevels(modelCfg.Model),
		"children":      children,
		"jobs":          s.agent.Jobs(id),
		"approvals":     s.agent.Approvals(id),
	})
}

// handleEventRequest returns the model request behind an assistant message, rebuilt from the events before it.
func (s *Server) handleEventRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	events, err := s.store.ReadEventsRange(r.Context(), id, 1, seq)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if len(events) == 0 || events[len(events)-1].Seq != seq || events[len(events)-1].Kind != store.KindAssistantMessage {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no model request belongs to this event"})
		return
	}
	var sent struct {
		Model      string `json:"model"`
		Effort     string `json:"effort"`
		HeaderHash string `json:"header_hash"`
	}
	_ = json.Unmarshal(events[len(events)-1].Payload, &sent)
	body, err := llm.BuildRequest(llm.ChatRequest{
		Model:        sent.Model,
		SystemPrompt: sess.RequestHeader.SystemPrompt,
		ToolsJSON:    sess.RequestHeader.ToolsJSON,
		Messages:     store.BuildSurface(events[:len(events)-1]).Messages,
		Effort:       sent.Effort,
	}, func(a store.Attachment) (string, error) { return "/api/blobs/" + a.SHA256, nil })
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request":      json.RawMessage(body),
		"header_exact": sent.HeaderHash == sess.RequestHeader.HeaderHash,
	})
}

func (s *Server) handlePatchSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Title      string  `json:"title"`
		ModelAlias string  `json:"model_alias"`
		Archived   *bool   `json:"archived"`
		Effort     *string `json:"effort"`
		Approval   string  `json:"approval"`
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
	if body.ModelAlias != "" || body.Approval != "" || body.Effort != nil {
		effort := ""
		if body.Effort != nil {
			effort = *body.Effort
		}
		_, _, err := s.cfg.ResolveModel(body.ModelAlias)
		if err == nil {
			err = validateOptions(body.Approval, effort)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := s.store.UpdateSessionOptions(r.Context(), id, body.ModelAlias, body.Approval, body.Effort); err != nil {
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
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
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
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Text        string             `json:"text"`
		Mode        string             `json:"mode"`
		Attachments []store.Attachment `json:"attachments"`
		// ReplaceSeq takes back an earlier user message, and everything after it, before sending.
		ReplaceSeq int64 `json:"replace_seq"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || (strings.TrimSpace(body.Text) == "" && len(body.Attachments) == 0) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
		return
	}
	if _, err := s.store.GetSession(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	if err := s.store.ShowSession(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if body.ReplaceSeq > 0 {
		if err := s.agent.Rewind(r.Context(), id, body.ReplaceSeq); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}
	// A replacement goes ahead of messages that were already waiting, as the original did.
	if body.Mode == "interrupt" || body.ReplaceSeq > 0 {
		s.agent.Interrupt(id, body.Text, agent.SourceWeb, body.Attachments...)
		writeJSON(w, http.StatusAccepted, map[string]string{"mode": "interrupt"})
		return
	}
	q := s.agent.Queue(id, body.Text, agent.SourceWeb, body.Attachments...)
	writeJSON(w, http.StatusAccepted, map[string]any{"mode": "queue", "queued": q})
}

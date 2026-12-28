package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"chaski/internal/agent"
	"chaski/internal/store"

	"github.com/jackc/pgx/v5"
)

var errNotQueued = errors.New("this message is no longer waiting; it was already sent")

func (s *Server) handleEditQueue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	qid := r.PathValue("qid")
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		writeErr(w, http.StatusBadRequest, errors.New("text is required"))
		return
	}
	if !s.agent.EditQueued(id, qid, body.Text) {
		writeErr(w, http.StatusConflict, errNotQueued)
		return
	}
	writeOK(w)
}

func (s *Server) handleDeleteQueue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !s.agent.CancelQueued(id, r.PathValue("qid")) {
		writeErr(w, http.StatusConflict, errNotQueued)
		return
	}
	writeOK(w)
}

func (s *Server) handleInterruptQueue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !s.agent.InterruptQueued(id, r.PathValue("qid")) {
		writeErr(w, http.StatusConflict, errNotQueued)
		return
	}
	writeOK(w)
}

func (s *Server) handleStopSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetSessionMeta(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	s.agent.Stop(id)
	writeOK(w)
}

// handleResumeSession continues a turn that ended without a complete answer.
func (s *Server) handleResumeSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	switch err := s.agent.Resume(r.Context(), id, agent.SourceWeb); {
	case errors.Is(err, agent.ErrBusy) || errors.Is(err, agent.ErrNothingToResume):
		writeErr(w, http.StatusConflict, err)
	case err != nil:
		writeStoreErr(w, err)
	default:
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	}
}

// handleSendQueue sends the messages that stopping the session put on hold.
func (s *Server) handleSendQueue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetSessionMeta(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	s.agent.Release(id)
	writeOK(w)
}

// handleGoal runs what the user typed after /goal.
func (s *Server) handleGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Command     string             `json:"command"`
		Attachments []store.Attachment `json:"attachments"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	goal, err := s.agent.Goal(r.Context(), id, body.Command, body.Attachments...)
	var refused agent.GoalError
	switch {
	case errors.As(err, &refused):
		writeErr(w, http.StatusConflict, err)
	case err != nil:
		writeStoreErr(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"goal": goal})
	}
}

func (s *Server) handleCompactSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.agent.Compact(r.Context(), id); err != nil {
		if errors.Is(err, agent.ErrBusy) {
			writeErr(w, http.StatusConflict, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleReloadTools(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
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
	writeJSON(w, http.StatusOK, map[string]any{"hits": append([]store.SearchHit{}, hits...)})
}

func (s *Server) handleKillJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.agent.KillJob(id, r.PathValue("jid")); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeOK(w)
}

func (s *Server) handleDecide(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Decision string                 `json:"decision"`
		Note     string                 `json:"note"`
		Answers  []agent.QuestionAnswer `json:"answers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var err error
	if body.Decision == agent.DecisionAnswer || len(body.Answers) > 0 {
		err = s.agent.AnswerQuestion(id, body.Answers, body.Note, agent.SourceWeb)
	} else {
		err = s.agent.Decide(id, body.Decision, body.Note, agent.SourceWeb)
	}
	switch {
	case errors.Is(err, agent.ErrApprovalGone):
		writeErr(w, http.StatusConflict, err)
	case err != nil:
		writeErr(w, http.StatusBadRequest, err)
	default:
		writeOK(w)
	}
}

// handleBranch starts a new session from a copy of this one, up to and including one event.
func (s *Server) handleBranch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Seq int64 `json:"seq"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sess, err := s.store.Branch(r.Context(), id, body.Seq)
	if errors.Is(err, pgx.ErrNoRows) {
		writeStoreErr(w, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

// handleAside streams the answer to a side question as JSON lines: {"delta"} for text, and {"error"} if it breaks off.
func (s *Server) handleAside(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Question string `json:"question"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	question := strings.TrimSpace(body.Question)
	if question == "" {
		writeErr(w, http.StatusBadRequest, errors.New("write a question after /btw"))
		return
	}
	started := false
	line := func(key, text string) {
		if !started {
			w.Header().Set("Content-Type", "application/x-ndjson")
			started = true
		}
		_ = json.NewEncoder(w).Encode(map[string]string{key: text})
		_ = http.NewResponseController(w).Flush()
	}
	_, err := s.agent.Aside(r.Context(), id, question, func(delta string) { line("delta", delta) })
	switch {
	case err == nil || r.Context().Err() != nil:
	case started:
		line("error", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeStoreErr(w, err)
	default:
		writeErr(w, http.StatusBadGateway, err)
	}
}

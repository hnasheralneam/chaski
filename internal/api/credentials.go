package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"chaski/internal/agent"
)

// handleSaveCredential takes the values a waiting request asks for. They go to storage and never come back.
func (s *Server) handleSaveCredential(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the credential could not be read"))
		return
	}
	switch err := s.agent.SaveCredential(id, body.Values, agent.SourceWeb); {
	case errors.Is(err, agent.ErrApprovalGone):
		writeErr(w, http.StatusConflict, err)
	case err != nil:
		writeErr(w, http.StatusBadRequest, err)
	default:
		writeOK(w)
	}
}

func (s *Server) handleCredentials(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"credentials": s.cfg.Credentials()})
}

func (s *Server) handleRemoveCredential(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.RemoveCredential(r.PathValue("name")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeOK(w)
}

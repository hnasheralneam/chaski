package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
)

func (s *Server) handleGetPrompt(w http.ResponseWriter, r *http.Request) {
	p := filepath.Join(s.cfg.Workspace.ConfigDir, "system_prompt.md")
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"content": string(data)})
}

func (s *Server) handlePutPrompt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p := filepath.Join(s.cfg.Workspace.ConfigDir, "system_prompt.md")
	if err := os.WriteFile(p, []byte(body.Content), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetTools(w http.ResponseWriter, r *http.Request) {
	snap, err := s.cfg.Snapshot()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleGetModels(w http.ResponseWriter, r *http.Request) {
	settings := s.cfg.Settings()
	writeJSON(w, http.StatusOK, map[string]any{
		"default_alias": settings.DefaultAlias,
		"models":        settings.Models,
	})
}

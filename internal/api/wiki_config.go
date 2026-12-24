package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"chaski/internal/config"
)

func (s *Server) handleWikiList(w http.ResponseWriter, r *http.Request) {
	pages, err := s.wiki.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": pages})
}

func (s *Server) handleWikiRead(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	content, err := s.wiki.Read(slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"slug": slug, "content": content})
}

func (s *Server) handleWikiWrite(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var body struct{ Content string `json:"content"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.wiki.Write(slug, body.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWikiDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.wiki.Delete(r.PathValue("slug")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWikiHistory(w http.ResponseWriter, r *http.Request) {
	commits, err := s.wiki.History(r.PathValue("slug"), 30)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commits": commits})
}

func (s *Server) handleWikiDiff(w http.ResponseWriter, r *http.Request) {
	diff, err := s.wiki.Diff(r.PathValue("hash"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
}

func (s *Server) handleGetPrompt(w http.ResponseWriter, r *http.Request) {
	p := filepath.Join(s.cfg.Workspace.ConfigDir, "system_prompt.md")
	data, err := os.ReadFile(p)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"content": string(data)})
}

func (s *Server) handlePutPrompt(w http.ResponseWriter, r *http.Request) {
	var body struct{ Content string `json:"content"` }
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
	snap, err := config.LoadSnapshot(s.cfg.Workspace.ConfigDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleGetModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"default_alias": s.cfg.LiteLLM.DefaultAlias,
		"models":        s.cfg.LiteLLM.Models,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"auto_title_mode": s.cfg.Sessions.AutoTitleMode,
	})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AutoTitleMode string `json:"auto_title_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	switch body.AutoTitleMode {
	case "start", "completion", "off":
		s.cfg.Sessions.AutoTitleMode = body.AutoTitleMode
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "auto_title_mode must be start, completion, or off"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"auto_title_mode": s.cfg.Sessions.AutoTitleMode,
	})
}

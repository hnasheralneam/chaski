package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"chaski/internal/plugins"
	"chaski/internal/tools"
)

func (s *Server) handlePluginList(w http.ResponseWriter, r *http.Request) {
	list, err := s.plugins.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": list})
}

func (s *Server) handlePluginSetEnabled(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Enabled == nil {
		writeErr(w, http.StatusBadRequest, errors.New(`expected {"enabled": true} or {"enabled": false}`))
		return
	}
	if err := s.plugins.SetEnabled(r.PathValue("id"), *body.Enabled); err != nil {
		writePluginErr(w, err)
		return
	}
	s.handlePluginList(w, r)
}

func writePluginErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, plugins.ErrInvalidID):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, plugins.ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) handlePluginCatalog(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	refresh := q == "1" || q == "true"
	res, err := s.plugins.Catalog(r.Context(), refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePluginInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.ID) == "" {
		writeErr(w, http.StatusBadRequest, errors.New(`expected {"id": "<plugin-id>"}`))
		return
	}
	if err := s.plugins.InstallOfficial(r.Context(), strings.TrimSpace(body.ID)); err != nil {
		switch {
		case errors.Is(err, plugins.ErrInvalidID):
			writeErr(w, http.StatusBadRequest, err)
		case errors.Is(err, plugins.ErrNotFound):
			writeErr(w, http.StatusNotFound, err)
		default:
			writeErr(w, http.StatusBadGateway, err)
		}
		return
	}
	s.handlePluginList(w, r)
}

func (s *Server) handlePluginUninstall(w http.ResponseWriter, r *http.Request) {
	if err := s.plugins.Uninstall(r.PathValue("id")); err != nil {
		writePluginErr(w, err)
		return
	}
	s.handlePluginList(w, r)
}

func (s *Server) handlePluginUI(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name, html, err := s.plugins.UIHTML(id)
	if err != nil {
		writePluginErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "html": html})
}

// handlePluginCall runs an action for the plugin's page. Approval rules are about the model, so they do not apply.
func (s *Server) handlePluginCall(w http.ResponseWriter, r *http.Request) {
	spec, env, err := s.plugins.Action(r.PathValue("id"), r.PathValue("action"))
	if err != nil {
		writePluginErr(w, err)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if raw = bytes.TrimSpace(raw); len(raw) == 0 {
		raw = []byte("{}")
	}
	if raw[0] != '{' || !json.Valid(raw) {
		writeErr(w, http.StatusBadRequest, errors.New("action arguments must be a JSON object"))
		return
	}

	out, err := tools.RunAction(r.Context(), s.cfg.Workspace.Path, s.cfg.Workspace.ConfigDir, spec, raw, env)
	if err != nil {
		writeErr(w, http.StatusBadGateway, errors.New(s.cfg.Redact(err.Error())))
		return
	}
	out = s.cfg.Redact(out)
	resp := map[string]any{"text": out}
	if json.Valid([]byte(out)) {
		resp["json"] = json.RawMessage(out)
	}
	writeJSON(w, http.StatusOK, resp)
}

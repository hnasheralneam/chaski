package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"chaski/internal/config"
	"chaski/internal/plugins"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

func (s *Server) handlePluginList(w http.ResponseWriter, r *http.Request) {
	list, err := s.plugins.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": list})
}

func (s *Server) handlePluginUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
		// Approve replaces what the plugin may reach. It names the addresses the user was shown.
		Approve *plugins.Grant `json:"approve"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Enabled == nil && body.Approve == nil {
		writeErr(w, http.StatusBadRequest, errors.New(`expected {"enabled": true}, {"enabled": false}, or {"approve": {"mcp": "...", "network": ["..."]}}`))
		return
	}
	if err := s.plugins.Update(r.PathValue("id"), body.Enabled, body.Approve); err != nil {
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
	case errors.Is(err, plugins.ErrNotRequested):
		writeErr(w, http.StatusConflict, err)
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

// handlePluginUpdates lists newer versions of installed plugins. The Tools page asks by itself, so it honors the setting
// that turns off update checks.
func (s *Server) handlePluginUpdates(w http.ResponseWriter, r *http.Request) {
	found := map[string]string{}
	if os.Getenv("CHASKI_UPDATE_CHECKS") != "no" {
		var err error
		if found, err = s.plugins.Updates(r.Context()); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"updates": found})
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
	name, html, network, err := s.plugins.UIHTML(id)
	if err != nil {
		writePluginErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "html": html, "network": network})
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

	var out string
	if r.URL.Query().Has("session") {
		out, err = s.callOnFile(w, r, spec, raw, env)
	} else {
		folder, ok := s.panelFolder(w, r)
		if !ok {
			return
		}
		out, err = tools.RunAction(r.Context(), folder, s.cfg.Workspace.ConfigDir, spec, raw, env)
	}
	if errors.Is(err, errAnswered) {
		return
	}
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

// panelFolder returns the folder a page's action runs in: that of the session named by ?chat= for a page beside a
// chat, otherwise the workspace. It answers the request itself when there is no such session.
func (s *Server) panelFolder(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !r.URL.Query().Has("chat") {
		return s.cfg.Workspace.Path, true
	}
	id, err := uuid.Parse(r.URL.Query().Get("chat"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid chat"))
		return "", false
	}
	sess, err := s.store.GetSessionMeta(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return "", false
	}
	return sess.WorkspacePath, true
}

// errAnswered says that the response has been written.
var errAnswered = errors.New("answered")

// callOnFile runs an action on the file a page shows, named by ?session= and ?path=. A document may have taken over the
// page that draws it, so such a page gets only the plugin's page actions, and only on that one file.
func (s *Server) callOnFile(w http.ResponseWriter, r *http.Request, spec config.ToolSpec, args []byte, env []string) (string, error) {
	if !spec.UIOnly {
		writeErr(w, http.StatusForbidden, errors.New("a page that shows a file can only use the plugin's page actions"))
		return "", errAnswered
	}
	id, err := uuid.Parse(r.URL.Query().Get("session"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid session"))
		return "", errAnswered
	}
	sess, path, ok := s.sessionFile(w, r, id)
	if !ok {
		return "", errAnswered
	}
	out, err := s.agent.FileAction(r.Context(), sess, spec, path, r.URL.Query().Get("version"), args, env)
	if errors.Is(err, tools.ErrChangedSince) {
		writeErr(w, http.StatusConflict, errors.New("the file has changed meanwhile, so nothing was saved"))
		return "", errAnswered
	}
	return out, err
}

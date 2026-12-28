package api

import (
	"net/http"
	"strings"

	"chaski/internal/device"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func (s *Server) connectDevice(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthToken() == "" || r.Header.Get("Origin") != "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || !s.isAuthorized(r) {
		http.Error(w, "desktop authentication required", http.StatusForbidden)
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" || len(name) > 200 {
		http.Error(w, "invalid computer name", http.StatusBadRequest)
		return
	}
	hub := s.agent.Computers()
	if hub.Closed() {
		http.Error(w, "desktop server shutting down", http.StatusServiceUnavailable)
		return
	}
	var upgrade websocket.Upgrader
	conn, err := upgrade.Upgrade(w, r, nil)
	if err == nil {
		hub.Serve(device.New(conn), name)
	}
}

func (s *Server) sessionDevices(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid session", http.StatusBadRequest)
		return
	}
	session, err := s.store.GetSessionMeta(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	// A subagent inherits the visible parent's computer grant. Its own jobs
	// still use the child session ID in the agent/tool execution context.
	deviceSession := id.String()
	if session.ParentID != nil {
		deviceSession = session.ParentID.String()
	}
	hub := s.agent.Computers()
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, hub.List(deviceSession))
		return
	}
	if r.Method == http.MethodPost {
		if r.Header.Get("X-Chaski-Device") != "1" {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := hub.Access(r.Context(), r.PathValue("device"), deviceSession, session.Title, r.URL.Query().Get("enable") == "true"); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	}
	writeJSON(w, http.StatusOK, hub.List(deviceSession))
}

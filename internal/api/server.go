package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"chaski/internal/agent"
	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/wiki"
)

type Server struct {
	cfg   *config.Config
	store *store.Store
	agent *agent.Manager
	wiki  *wiki.Manager
	ws    *WSHub
	webFS fs.FS
}

func NewServer(ctx context.Context, cfg *config.Config, st *store.Store, mgr *agent.Manager, w *wiki.Manager, webFS fs.FS) *Server {
	s := &Server{
		cfg:   cfg,
		store: st,
		agent: mgr,
		wiki:  w,
		ws:    NewWSHub(),
		webFS: webFS,
	}
	s.startEventFanout(ctx)
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("GET /api/ws", s.ws.ServeWS)

	mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	mux.HandleFunc("POST /api/sessions", s.handleCreateSession)
	mux.HandleFunc("GET /api/sessions/{id}", s.handleGetSession)
	mux.HandleFunc("PATCH /api/sessions/{id}", s.handlePatchSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDeleteSession)
	mux.HandleFunc("POST /api/sessions/{id}/messages", s.handlePostMessage)
	mux.HandleFunc("PATCH /api/sessions/{id}/queue/{qid}", s.handleEditQueue)
	mux.HandleFunc("DELETE /api/sessions/{id}/queue/{qid}", s.handleDeleteQueue)
	mux.HandleFunc("POST /api/sessions/{id}/stop", s.handleStopSession)
	mux.HandleFunc("POST /api/sessions/{id}/compact", s.handleCompactSession)
	mux.HandleFunc("POST /api/sessions/{id}/reload-tools", s.handleReloadTools)
	mux.HandleFunc("GET /api/search", s.handleSearch)

	mux.HandleFunc("GET /api/wiki", s.handleWikiList)
	mux.HandleFunc("GET /api/wiki/{slug}", s.handleWikiRead)
	mux.HandleFunc("PUT /api/wiki/{slug}", s.handleWikiWrite)
	mux.HandleFunc("DELETE /api/wiki/{slug}", s.handleWikiDelete)
	mux.HandleFunc("GET /api/wiki/{slug}/history", s.handleWikiHistory)
	mux.HandleFunc("GET /api/wiki-diff/{hash}", s.handleWikiDiff)

	mux.HandleFunc("GET /api/config/system-prompt", s.handleGetPrompt)
	mux.HandleFunc("PUT /api/config/system-prompt", s.handlePutPrompt)
	mux.HandleFunc("GET /api/config/tools", s.handleGetTools)
	mux.HandleFunc("GET /api/config/models", s.handleGetModels)
	mux.HandleFunc("GET /api/config/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/config/settings", s.handlePutSettings)

	if s.webFS != nil {
		mux.Handle("/", spaHandler(s.webFS))
	}

	return s.authMiddleware(mux)
}

func spaHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(staticFS, p); err == nil {
			fileServer.ServeHTTP(w, r)
			return
		}
		index, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

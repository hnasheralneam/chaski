package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"chaski/internal/agent"
	"chaski/internal/backdrop"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/mcp"
	"chaski/internal/notify"
	"chaski/internal/schedule"
	"chaski/internal/store"
	"chaski/internal/wiki"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Deps are the services the API exposes. Push, Schedules, and MCP may be nil in tests.
type Deps struct {
	Config    *config.Config
	Store     *store.Store
	Agent     *agent.Manager
	Wiki      *wiki.Manager
	Blobs     *blobs.Store
	Push      *notify.Service
	Schedules *schedule.Service
	MCP       *mcp.Manager
	Web       fs.FS
}

type Server struct {
	cfg       *config.Config
	store     *store.Store
	agent     *agent.Manager
	wiki      *wiki.Manager
	blobs     *blobs.Store
	push      *notify.Service
	schedules *schedule.Service
	mcp       *mcp.Manager
	ws        *WSHub
	webFS     fs.FS
	backdrops *backdrop.Service
}

func NewServer(ctx context.Context, d Deps) *Server {
	s := &Server{
		cfg: d.Config, store: d.Store, agent: d.Agent, wiki: d.Wiki, blobs: d.Blobs,
		push: d.Push, schedules: d.Schedules, mcp: d.MCP, ws: NewWSHub(), webFS: d.Web,
		backdrops: backdrop.New(),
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
	mux.HandleFunc("GET /api/sessions/{id}/events/{seq}/request", s.handleEventRequest)
	mux.HandleFunc("PATCH /api/sessions/{id}", s.handlePatchSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDeleteSession)
	mux.HandleFunc("POST /api/sessions/{id}/messages", s.handlePostMessage)
	mux.HandleFunc("PATCH /api/sessions/{id}/queue/{qid}", s.handleEditQueue)
	mux.HandleFunc("DELETE /api/sessions/{id}/queue/{qid}", s.handleDeleteQueue)
	mux.HandleFunc("POST /api/sessions/{id}/stop", s.handleStopSession)
	mux.HandleFunc("POST /api/sessions/{id}/resume", s.handleResumeSession)
	mux.HandleFunc("POST /api/sessions/{id}/queue/send", s.handleSendQueue)
	mux.HandleFunc("POST /api/sessions/{id}/btw", s.handleAside)
	mux.HandleFunc("POST /api/sessions/{id}/compact", s.handleCompactSession)
	mux.HandleFunc("POST /api/sessions/{id}/reload-tools", s.handleReloadTools)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("POST /api/sessions/{id}/branch", s.handleBranch)
	mux.HandleFunc("GET /api/sessions/{id}/export", s.handleExport)
	mux.HandleFunc("DELETE /api/sessions/{id}/jobs/{jid}", s.handleKillJob)
	mux.HandleFunc("POST /api/approvals/{id}", s.handleDecide)

	mux.HandleFunc("POST /api/uploads", s.handleUpload)
	mux.HandleFunc("GET /api/blobs/{sha}", s.handleBlob)
	mux.HandleFunc("GET /api/sessions/{id}/changes", s.handleChanges)
	mux.HandleFunc("POST /api/sessions/{id}/changes/{seq}/undo", s.handleUndo)
	mux.HandleFunc("GET /api/sessions/{id}/file", s.handleDownload)
	mux.HandleFunc("GET /api/backdrop", s.handleBackdrop)
	mux.HandleFunc("GET /api/backdrop/{id}/image", s.handleBackdropImage)
	mux.HandleFunc("GET /api/folders", s.handleFolders)

	mux.HandleFunc("GET /api/schedules", s.handleListSchedules)
	mux.HandleFunc("POST /api/schedules", s.handleSaveSchedule)
	mux.HandleFunc("PUT /api/schedules/{id}", s.handleSaveSchedule)
	mux.HandleFunc("DELETE /api/schedules/{id}", s.handleDeleteSchedule)
	mux.HandleFunc("POST /api/schedules/{id}/run", s.handleRunSchedule)
	mux.HandleFunc("GET /api/schedules/{id}/runs", s.handleScheduleRuns)

	mux.HandleFunc("GET /api/usage", s.handleUsage)
	mux.HandleFunc("GET /api/push/key", s.handlePushKey)
	mux.HandleFunc("POST /api/push/subscriptions", s.handlePushSubscribe)
	mux.HandleFunc("DELETE /api/push/subscriptions", s.handlePushUnsubscribe)
	mux.HandleFunc("POST /api/push/test", s.handlePushTest)
	mux.HandleFunc("GET /api/mcp", s.handleMCPList)
	mux.HandleFunc("PUT /api/mcp/{name}", s.handleMCPSave)
	mux.HandleFunc("DELETE /api/mcp/{name}", s.handleMCPRemove)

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
	mux.HandleFunc("GET /api/config/models/discover", s.handleDiscoverModels)
	mux.HandleFunc("GET /api/config/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/config/settings", s.handlePutSettings)

	if s.webFS != nil {
		mux.Handle("/", spaHandler(s.webFS))
	}

	return s.guard(s.authMiddleware(mux))
}

func spaHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if strings.HasPrefix(p, "assets/") {
			// Vite puts a content hash in these names.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if _, err := fs.Stat(staticFS, p); err == nil {
			fileServer.ServeHTTP(w, r)
			return
		}
		index, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.Error(w, "The web UI is not built into this binary. Run: cd web && npm ci && npm run build, then rebuild chaski.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

// pathID reads the {id} of a route, answering the request itself when it is malformed.
func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
	}
	return id, err == nil
}

func writeOK(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeStoreErr separates a missing row from a database failure, which clients should retry.
func writeStoreErr(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeErr(w, http.StatusInternalServerError, err)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

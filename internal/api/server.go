package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"chaski/internal/agent"
	"chaski/internal/backdrop"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/logs"
	"chaski/internal/mcp"
	"chaski/internal/notify"
	"chaski/internal/peer"
	"chaski/internal/plugins"
	"chaski/internal/providers"
	"chaski/internal/schedule"
	"chaski/internal/sites"
	"chaski/internal/store"
	"chaski/internal/team"
	"chaski/internal/updates"
	"chaski/internal/wiki"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Deps are the services the API exposes. Push, Schedules, and MCP may be nil in tests.
type Deps struct {
	Updates   *updates.Checker
	Config    *config.Config
	Store     *store.Store
	Agent     *agent.Manager
	Wiki      *wiki.Manager
	Team      *team.Client
	Blobs     *blobs.Store
	Sites     *sites.Versions
	Push      *notify.Service
	Schedules *schedule.Service
	MCP       *mcp.Manager
	Plugins   *plugins.Manager
	Peers     *peer.Manager
	Discord   DiscordController
	Logs      *logs.Log
	Web       fs.FS

	Home    string // CHASKI_HOME, for backups
	Version string
	Restart func() // shuts down in order and starts again
}

type Server struct {
	updates   *updates.Checker
	cfg       *config.Config
	store     *store.Store
	agent     *agent.Manager
	wiki      *wiki.Manager
	team      *team.Client
	blobs     *blobs.Store
	sites     *sites.Versions
	push      *notify.Service
	schedules *schedule.Service
	mcp       *mcp.Manager
	plugins   *plugins.Manager
	peers     *peer.Manager
	discord   DiscordController
	logs      *logs.Log
	ws        *WSHub
	webFS     fs.FS
	home      string
	version   string
	restart   func()
	importing atomic.Bool
	backdrops *backdrop.Service
	providers *providers.List

	stats        statsMemo // last token measurement per session, guarded by its own mutex
	seen         seenGate  // limits how often opening a session writes seen_at
	loginLimiter *ipLimiter
}

// routeMux records every registered pattern so the route inventory test can walk the full API surface.
type routeMux struct {
	*http.ServeMux
	patterns []string
}

func newRouteMux() *routeMux {
	return &routeMux{ServeMux: http.NewServeMux()}
}

func (m *routeMux) HandleFunc(pattern string, handler http.HandlerFunc) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.HandleFunc(pattern, handler)
}

func NewServer(ctx context.Context, d Deps) *Server {
	s := &Server{
		updates: d.Updates,
		cfg:     d.Config, store: d.Store, agent: d.Agent, wiki: d.Wiki, team: d.Team, blobs: d.Blobs, sites: d.Sites,
		push: d.Push, schedules: d.Schedules, mcp: d.MCP, plugins: d.Plugins, peers: d.Peers, discord: d.Discord, logs: d.Logs, ws: NewWSHub(), webFS: d.Web,
		backdrops: backdrop.New(), providers: &providers.List{}, loginLimiter: newIPLimiter(loginPerMinute, loginBurst),
		home: d.Home, version: d.Version, restart: d.Restart,
	}
	s.startEventFanout(ctx)
	return s
}

func (s *Server) Handler() http.Handler {
	mux := newRouteMux()
	s.routes(mux)
	if s.webFS != nil {
		mux.Handle("/", spaHandler(s.webFS))
	}
	return s.withRequestLogging(s.guard(s.authMiddleware(compress(mux))))
}

func (s *Server) routes(mux *routeMux) {

	updateGuard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if s.cfg.Server.Managed {
				if s.team == nil {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				info := s.team.Info()
				if info.Username == "" || !info.IsAdmin {
					w.WriteHeader(http.StatusForbidden)
					return
				}
			}
			if s.updates == nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next(w, r)
		}
	}
	mux.HandleFunc("GET /api/updates", updateGuard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.updates.Status())
	}))
	mux.HandleFunc("POST /api/updates/check", updateGuard(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.updates.CheckNow(r.Context()))
	}))
	mux.HandleFunc("POST /api/updates/upgrade", updateGuard(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Interrupt bool   `json:"interrupt"`
			Version   string `json:"version"`
		}
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
		}
		st, err := s.updates.StartUpgrade(req.Version, req.Interrupt)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, updates.ErrUpgradeInProgress) || errors.Is(err, updates.ErrManaged) {
				code = http.StatusConflict
			}
			writeJSON(w, code, map[string]any{"error": err.Error(), "status": st})
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))
	mux.HandleFunc("POST /api/updates/upgrade/cancel", updateGuard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.updates.CancelUpgrade())
	}))
	mux.HandleFunc("PUT /api/updates/automatic", updateGuard(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On *bool `json:"on"`
		}
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
		if err == nil && req.On == nil {
			err = errors.New("on must be true or false")
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		st, err := s.updates.SetAutomatic(*req.On)
		if err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, updates.ErrAutomaticBlocked) {
				code = http.StatusConflict
			}
			writeErr(w, code, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))
	mux.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("GET /api/auth/token", s.handleGetAuthToken)
	mux.HandleFunc("PUT /api/auth/token", s.handleSetAuthToken)
	mux.HandleFunc("GET /api/internal/activity", s.handleActivity)
	mux.HandleFunc("GET /api/ws", s.ws.ServeWS)

	mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	mux.HandleFunc("POST /api/sessions", s.handleCreateSession)
	mux.HandleFunc("GET /api/sessions/{id}", s.handleGetSession)
	mux.HandleFunc("GET /api/sessions/{id}/events/{seq}/request", s.handleEventRequest)
	mux.HandleFunc("PATCH /api/sessions/{id}", s.handlePatchSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDeleteSession)
	mux.HandleFunc("POST /api/sessions/{id}/messages", s.handlePostMessage)
	mux.HandleFunc("POST /api/sessions/{id}/tokens", s.handleCreateSessionToken)
	mux.HandleFunc("GET /api/sessions/{id}/tokens", s.handleListSessionTokens)
	mux.HandleFunc("DELETE /api/sessions/{id}/tokens/{tid}", s.handleRevokeSessionToken)
	mux.HandleFunc("PATCH /api/sessions/{id}/queue/{qid}", s.handleEditQueue)
	mux.HandleFunc("DELETE /api/sessions/{id}/queue/{qid}", s.handleDeleteQueue)
	mux.HandleFunc("POST /api/sessions/{id}/queue/{qid}/interrupt", s.handleInterruptQueue)
	mux.HandleFunc("POST /api/sessions/{id}/stop", s.handleStopSession)
	mux.HandleFunc("POST /api/sessions/{id}/resume", s.handleResumeSession)
	mux.HandleFunc("POST /api/sessions/{id}/queue/send", s.handleSendQueue)
	mux.HandleFunc("POST /api/sessions/{id}/btw", s.handleAside)
	mux.HandleFunc("POST /api/sessions/{id}/goal", s.handleGoal)
	mux.HandleFunc("POST /api/sessions/{id}/compact", s.handleCompactSession)
	mux.HandleFunc("POST /api/sessions/{id}/reload-tools", s.handleReloadTools)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("POST /api/sessions/{id}/branch", s.handleBranch)
	mux.HandleFunc("GET /api/sessions/{id}/export", s.handleExport)
	mux.HandleFunc("DELETE /api/sessions/{id}/jobs/{jid}", s.handleKillJob)
	mux.HandleFunc("POST /api/approvals/{id}", s.handleDecide)
	mux.HandleFunc("POST /api/approvals/{id}/credential", s.handleSaveCredential)
	mux.HandleFunc("GET /api/credentials", s.handleCredentials)
	mux.HandleFunc("DELETE /api/credentials/{name}", s.handleRemoveCredential)

	mux.HandleFunc("POST /api/uploads", s.handleUpload)
	mux.HandleFunc("GET /api/blobs/{sha}", s.handleBlob)
	mux.HandleFunc("GET /api/sessions/{id}/changes", s.handleChanges)
	mux.HandleFunc("POST /api/sessions/{id}/changes/{seq}/undo", s.handleUndo)
	mux.HandleFunc("GET /api/sessions/{id}/file", s.handleDownload)
	mux.HandleFunc("GET /api/backdrop", s.handleBackdrop)
	mux.HandleFunc("GET /api/backdrop/{id}/image", s.handleBackdropImage)
	mux.HandleFunc("GET /api/folders", s.handleFolders)
	mux.HandleFunc("POST /api/folders/pick", s.handlePickFolder)

	mux.HandleFunc("GET /api/sites", s.requireSites(s.handleListSites))
	mux.HandleFunc("POST /api/sites", s.requireSites(s.handleCreateSite))
	mux.HandleFunc("GET /api/sites/{id}", s.requireSites(s.handleGetSite))
	mux.HandleFunc("PATCH /api/sites/{id}", s.requireSites(s.handleUpdateSite))
	mux.HandleFunc("DELETE /api/sites/{id}", s.requireSites(s.handleDeleteSite))
	mux.HandleFunc("GET /api/sites/{id}/versions", s.requireSites(s.handleListSiteVersions))
	mux.HandleFunc("POST /api/sites/{id}/versions/{number}/restore", s.requireSites(s.handleRestoreSiteVersion))
	mux.HandleFunc("POST /api/sites/{id}/share-peer", s.requireSites(s.handleShareSitePeer))
	mux.HandleFunc("DELETE /api/sites/{id}/grants/{grantId}", s.requireSites(s.handleDeleteSiteGrant))
	mux.HandleFunc("/s/{id}", s.requireSites(s.handleSitePreview))
	mux.HandleFunc("/s/{id}/{rest...}", s.requireSites(s.handleSitePreview))
	mux.HandleFunc("/internal/public-site/{id}", s.requireSites(s.handlePublicSite))
	mux.HandleFunc("/internal/public-site/{id}/{rest...}", s.requireSites(s.handlePublicSite))

	mux.HandleFunc("GET /api/schedules", s.handleListSchedules)
	mux.HandleFunc("POST /api/schedules", s.handleSaveSchedule)
	mux.HandleFunc("PUT /api/schedules/{id}", s.handleSaveSchedule)
	mux.HandleFunc("DELETE /api/schedules/{id}", s.handleDeleteSchedule)
	mux.HandleFunc("POST /api/schedules/{id}/run", s.handleRunSchedule)
	mux.HandleFunc("GET /api/schedules/{id}/runs", s.handleScheduleRuns)

	mux.HandleFunc("GET /api/backup", s.unlessManaged(s.handleBackupStatus))
	mux.HandleFunc("GET /api/backup/export", s.unlessManaged(s.handleBackupExport))
	mux.HandleFunc("POST "+backupImportPath, s.unlessManaged(s.handleBackupImport))
	mux.HandleFunc("GET /api/devices", s.listDevices)
	mux.HandleFunc("POST /api/devices/pair", s.createDevicePair)
	mux.HandleFunc("POST /api/devices/pair/exchange", s.exchangeDevicePair)
	mux.HandleFunc("GET /api/devices/connect", s.connectDevice)
	mux.HandleFunc("POST /api/devices/{device}/pick-folder", s.pickDeviceFolder)
	mux.HandleFunc("GET /api/devices/{device}/dir", s.listDeviceDir)
	mux.HandleFunc("GET /api/devices/{device}/file", s.readDeviceFile)
	mux.HandleFunc("GET /api/sessions/{id}/devices", s.sessionDevices)
	mux.HandleFunc("POST /api/sessions/{id}/devices/{device}", s.sessionDevices)
	mux.HandleFunc("POST /api/sessions/{id}/folders", s.addSessionFolder)
	mux.HandleFunc("DELETE /api/sessions/{id}/folders", s.removeSessionFolder)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/server/stats", s.handleServerStats)
	mux.HandleFunc("GET /api/usage", s.handleUsage)
	mux.HandleFunc("GET /api/notices", s.handleNotices)
	mux.HandleFunc("POST /api/notices/read", s.handleReadNotices)
	mux.HandleFunc("POST /api/notices/dismiss", s.handleDismissNotices)
	mux.HandleFunc("POST /api/notices/restore", s.handleRestoreNotices)
	mux.HandleFunc("GET /api/push/key", s.handlePushKey)
	mux.HandleFunc("POST /api/push/subscriptions", s.handlePushSubscribe)
	mux.HandleFunc("DELETE /api/push/subscriptions", s.handlePushUnsubscribe)
	mux.HandleFunc("POST /api/push/test", s.handlePushTest)
	mux.HandleFunc("GET /api/mcp", s.handleMCPList)
	mux.HandleFunc("PUT /api/mcp/{name}", s.handleMCPSave)
	mux.HandleFunc("DELETE /api/mcp/{name}", s.handleMCPRemove)

	if s.plugins != nil {
		mux.HandleFunc("GET /api/plugins", s.handlePluginList)
		mux.HandleFunc("GET /api/plugins/catalog", s.handlePluginCatalog)
		mux.HandleFunc("GET /api/plugins/updates", s.handlePluginUpdates)
		mux.HandleFunc("POST /api/plugins/install", s.handlePluginInstall)
		mux.HandleFunc("PUT /api/plugins/{id}", s.handlePluginUpdate)
		mux.HandleFunc("DELETE /api/plugins/{id}", s.handlePluginUninstall)
		mux.HandleFunc("GET /api/plugins/{id}/ui", s.handlePluginUI)
		mux.HandleFunc("GET /api/plugins/{id}/vnc", s.handlePluginVNC)
		mux.HandleFunc("POST /api/plugins/{id}/call/{action}", s.handlePluginCall)
	}

	mux.HandleFunc("GET /api/wiki", s.handleWikiList)
	mux.HandleFunc("GET /api/wiki/{slug}", s.handleWikiRead)
	mux.HandleFunc("PUT /api/wiki/{slug}", s.handleWikiWrite)
	mux.HandleFunc("DELETE /api/wiki/{slug}", s.handleWikiDelete)
	mux.HandleFunc("GET /api/wiki/{slug}/history", s.handleWikiHistory)
	mux.HandleFunc("GET /api/wiki-diff/{hash}", s.handleWikiDiff)

	s.registerPeerRoutes(mux)

	mux.HandleFunc("GET /api/config/system-prompt", s.handleGetPrompt)
	mux.HandleFunc("PUT /api/config/system-prompt", s.handlePutPrompt)
	mux.HandleFunc("GET /api/config/tools", s.handleGetTools)
	mux.HandleFunc("GET /api/config/models", s.handleGetModels)
	mux.HandleFunc("GET /api/config/models/discover", s.handleDiscoverModels)
	mux.HandleFunc("POST /api/config/models/test", s.handleTestModel)
	mux.HandleFunc("GET /api/config/providers", s.unlessManaged(s.handleProviders))
	mux.HandleFunc("POST /api/config/endpoints", s.unlessManaged(s.handleSaveEndpoint))
	mux.HandleFunc("PUT /api/config/endpoints/{id}", s.unlessManaged(s.handleSaveEndpoint))
	mux.HandleFunc("DELETE /api/config/endpoints/{id}", s.unlessManaged(s.handleRemoveEndpoint))
	mux.HandleFunc("GET /api/config/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/config/settings", s.handlePutSettings)
	mux.HandleFunc("GET /api/config/discord", s.handleGetDiscord)
	mux.HandleFunc("PUT /api/config/discord", s.handlePutDiscord)
	mux.HandleFunc("DELETE /api/config/discord", s.handleDeleteDiscord)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusNotFound, errors.New("there is no such API endpoint"))
	})
}

// pagePolicy lets the app embed same-origin site previews (/s/{id}/) while keeping inline
// sandboxed graphics and plugin pages from navigating their frame to another origin.
const pagePolicy = "frame-src 'self'"

func spaHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	var (
		etagMu sync.RWMutex
		etags  = map[string]string{}
	)
	fileETag := func(name string) (string, []byte, error) {
		etagMu.RLock()
		tag, ok := etags[name]
		etagMu.RUnlock()
		if ok {
			return tag, nil, nil
		}
		data, err := fs.ReadFile(staticFS, name)
		if err != nil {
			return "", nil, err
		}
		sum := sha256.Sum256(data)
		tag = `"` + hex.EncodeToString(sum[:8]) + `"`
		etagMu.Lock()
		etags[name] = tag
		etagMu.Unlock()
		return tag, data, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		_, missing := fs.Stat(staticFS, p)
		asset := strings.HasPrefix(p, "assets/")
		if asset && missing != nil {
			// A page from before an upgrade may ask for this; the app itself in its place would only confuse it.
			http.NotFound(w, r)
			return
		}
		if asset {
			// Vite puts a content hash in these names.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Security-Policy", pagePolicy)
			target := p
			if missing != nil {
				target = "index.html"
			}
			if tag, _, err := fileETag(target); err == nil {
				w.Header().Set("ETag", tag)
				if r.Header.Get("If-None-Match") == tag {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
		}
		if missing == nil {
			if strings.HasSuffix(p, ".webmanifest") {
				w.Header().Set("Content-Type", "application/manifest+json")
			}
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
	// A browser without a connection would otherwise answer from its cache, with an old conversation.
	w.Header().Set("Cache-Control", "no-store")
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
	if status >= 500 && !errors.Is(err, context.Canceled) {
		log.Printf("api: %v", err)
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

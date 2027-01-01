package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/sites"
	"chaski/internal/store"

	"github.com/google/uuid"
)

const (
	sitePreviewCSP = "sandbox allow-scripts allow-forms allow-popups allow-downloads allow-modals allow-pointer-lock"
	maxHTMLInject  = 2 << 20 // 2 MiB max HTML for <base> injection
)

var (
	baseTagRe = regexp.MustCompile(`(?i)<base\s`)
	headTagRe = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
)

// cloudSiteConfig mirrors GET /site-config on the chaski-cloud private gateway.
type cloudSiteConfig struct {
	Enabled bool   `json:"enabled"`
	Plan    string `json:"plan"`
	BaseURL string `json:"base_url"`
}

type siteConfigCache struct {
	mu      sync.Mutex
	cfg     cloudSiteConfig
	fetched time.Time
}

var cachedSiteCfg siteConfigCache

// requireSites returns 404 when sites are turned off in Settings or config.yaml.
func (s *Server) requireSites(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg != nil && !s.cfg.SitesEnabled() {
			writeErr(w, http.StatusNotFound, errors.New("sites are disabled in Settings"))
			return
		}
		next(w, r)
	}
}

func (s *Server) getSiteCloudConfig(ctx context.Context) cloudSiteConfig {
	// Self-hosted override via environment variable.
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv("CHASKI_PUBLIC_SITE_BASE")), "/"); base != "" {
		return cloudSiteConfig{Enabled: true, Plan: "self-hosted", BaseURL: base}
	}
	gw := strings.TrimRight(strings.TrimSpace(os.Getenv("CHASKI_CLOUD_GATEWAY")), "/")
	key := strings.TrimSpace(os.Getenv("LITELLM_API_KEY"))
	if gw == "" || key == "" {
		return cloudSiteConfig{}
	}

	cachedSiteCfg.mu.Lock()
	ttl := 15 * time.Second
	if !cachedSiteCfg.cfg.Enabled && cachedSiteCfg.cfg.Plan == "" {
		ttl = 10 * time.Second
	}
	if !cachedSiteCfg.fetched.IsZero() && time.Since(cachedSiteCfg.fetched) < ttl {
		cfg := cachedSiteCfg.cfg
		cachedSiteCfg.mu.Unlock()
		return cfg
	}
	cachedSiteCfg.mu.Unlock()

	markFailed := func() cloudSiteConfig {
		cachedSiteCfg.mu.Lock()
		cachedSiteCfg.cfg = cloudSiteConfig{}
		cachedSiteCfg.fetched = time.Now()
		cachedSiteCfg.mu.Unlock()
		return cloudSiteConfig{}
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, gw+"/site-config", nil)
	if err != nil {
		return markFailed()
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return markFailed()
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return markFailed()
	}
	var cfg cloudSiteConfig
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&cfg); err != nil {
		return markFailed()
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")

	cachedSiteCfg.mu.Lock()
	cachedSiteCfg.cfg = cfg
	cachedSiteCfg.fetched = time.Now()
	cachedSiteCfg.mu.Unlock()
	return cfg
}

// SiteResponse enriches store.Site with computed URLs, live status, and Relay grants.
type SiteResponse struct {
	store.Site
	PreviewURL          string                `json:"preview_url"`
	PublicURL           string                `json:"public_url,omitempty"`
	CloudSharingEnabled bool                  `json:"cloud_sharing_enabled"`
	CloudPlan           string                `json:"cloud_plan,omitempty"`
	Status              string                `json:"status"` // "ready" | "missing" | "running" | "stopped"
	Grants              []store.SitePeerGrant `json:"grants,omitempty"`
}

func (s *Server) buildSiteResponse(ctx context.Context, site store.Site, cc cloudSiteConfig, includeGrants bool) SiteResponse {
	r := SiteResponse{
		Site:                site,
		PreviewURL:          "/s/" + site.ID + "/",
		CloudSharingEnabled: cc.Enabled,
		CloudPlan:           cc.Plan,
		Status:              siteStatus(site),
	}
	if cc.Enabled && cc.BaseURL != "" && site.Visibility == "public" {
		r.PublicURL = cc.BaseURL + "/" + site.ID + "/"
	}
	if includeGrants {
		if grants, err := s.store.ListSitePeerGrants(ctx, site.ID); err == nil {
			r.Grants = grants
		}
	}
	return r
}

func siteStatus(site store.Site) string {
	if site.Kind == "static" {
		if site.RootDir == "" {
			return "missing"
		}
		if fi, err := os.Stat(site.RootDir); err == nil && fi.IsDir() {
			return "ready"
		}
		return "missing"
	}
	if site.Port <= 0 {
		return "stopped"
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", site.Port), 200*time.Millisecond)
	if err != nil {
		return "stopped"
	}
	_ = conn.Close()
	return "running"
}

// validateSiteRoot checks that a site's root_dir stays within one of the allowed base directories
// (workspace or /projects), resolving symlinks so symlinked parents cannot bypass the boundary.
func validateSiteRoot(raw string, allowedRoots ...string) (string, error) {
	abs, err := filepath.Abs(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid root_dir: %w", err)
	}
	resolved := evalPathBestEffort(abs)
	if len(allowedRoots) == 0 {
		return resolved, nil
	}
	hasRoot := false
	for _, base := range allowedRoots {
		base = strings.TrimSpace(base)
		if base == "" {
			continue
		}
		baseAbs, err := filepath.Abs(base)
		if err != nil {
			continue
		}
		hasRoot = true
		baseResolved := evalPathBestEffort(baseAbs)
		rel, err := filepath.Rel(baseResolved, resolved)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel == "." {
				return "", errors.New("root_dir must be a subfolder inside the workspace or /projects, not the root itself")
			}
			return resolved, nil
		}
	}
	if !hasRoot {
		return resolved, nil
	}
	return "", errors.New("root_dir must be inside the workspace or /projects")
}

func evalPathBestEffort(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	return filepath.Join(evalPathBestEffort(dir), filepath.Base(p))
}

func (s *Server) allowedSiteRoots() []string {
	roots := []string{"/projects"}
	if s.cfg != nil && s.cfg.Workspace.Path != "" {
		roots = append(roots, s.cfg.Workspace.Path)
	}
	return roots
}

func validateSiteConfig(kind, rootDir string, port int, allowedRoots ...string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "static":
		rootDir = strings.TrimSpace(rootDir)
		if rootDir == "" {
			return "", errors.New("root_dir is required for static sites")
		}
		return validateSiteRoot(rootDir, allowedRoots...)
	case "server":
		if port < 1024 || port > 65535 {
			return "", errors.New("port must be between 1024 and 65535")
		}
		if port == 8085 || port == 5432 {
			return "", fmt.Errorf("port %d is reserved by Chaski", port)
		}
		rootDir = strings.TrimSpace(rootDir)
		if rootDir != "" {
			return validateSiteRoot(rootDir, allowedRoots...)
		}
		return "", nil
	default:
		return "", errors.New("kind must be static or server")
	}
}

// sitesChanged tells every open page to load the sites again.
func (s *Server) sitesChanged() {
	s.agent.Broadcast(agent.StreamEvent{Type: "sites_updated"})
}

func (s *Server) handleListSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.store.ListSites(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	cc := s.getSiteCloudConfig(r.Context())
	out := make([]SiteResponse, 0, len(sites))
	for _, site := range sites {
		out = append(out, s.buildSiteResponse(r.Context(), site, cc, true))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sites":                 out,
		"cloud_sharing_enabled": cc.Enabled,
		"cloud_plan":            cc.Plan,
		"public_base_url":       cc.BaseURL,
	})
}

func (s *Server) handleGetSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	site, err := s.store.GetSite(r.Context(), id)
	if errors.Is(err, store.ErrSiteNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	cc := s.getSiteCloudConfig(r.Context())
	writeJSON(w, http.StatusOK, s.buildSiteResponse(r.Context(), site, cc, true))
}

func (s *Server) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		SessionID   string `json:"session_id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Kind        string `json:"kind"`
		RootDir     string `json:"root_dir"`
		Port        int    `json:"port"`
		SPAFallback *bool  `json:"spa_fallback"`
		Visibility  string `json:"visibility"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rootDir, err := validateSiteConfig(req.Kind, req.RootDir, req.Port, s.allowedSiteRoots()...)
	if err == nil && strings.EqualFold(strings.TrimSpace(req.Kind), "server") {
		if s.isReservedPort(req.Port) {
			err = fmt.Errorf("port %d is reserved by Chaski", req.Port)
		}
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var sessionID *uuid.UUID
	if req.SessionID != "" {
		parsed, parseErr := uuid.Parse(req.SessionID)
		if parseErr != nil {
			writeErr(w, http.StatusBadRequest, errors.New("session_id must be a valid UUID"))
			return
		}
		sessionID = &parsed
	}
	spa := true
	if req.SPAFallback != nil {
		spa = *req.SPAFallback
	}
	site, err := s.store.UpsertSite(r.Context(), store.Site{
		ID:          req.ID,
		SessionID:   sessionID,
		Title:       req.Title,
		Description: req.Description,
		Kind:        req.Kind,
		RootDir:     rootDir,
		Port:        req.Port,
		SPAFallback: spa,
		Visibility:  req.Visibility,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if site.Kind == "static" {
		if _, err := s.sites.Save(r.Context(), site, ""); err != nil {
			log.Printf("save a version of site %s: %v", site.ID, err)
		}
	}
	s.sitesChanged()
	cc := s.getSiteCloudConfig(r.Context())
	writeJSON(w, http.StatusCreated, s.buildSiteResponse(r.Context(), site, cc, true))
}

func (s *Server) handleUpdateSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		Visibility  *string `json:"visibility"`
		SPAFallback *bool   `json:"spa_fallback"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	site, err := s.store.UpdateSiteMeta(r.Context(), id, req.Title, req.Description, req.Visibility, req.SPAFallback)
	if errors.Is(err, store.ErrSiteNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.sitesChanged()
	cc := s.getSiteCloudConfig(r.Context())
	writeJSON(w, http.StatusOK, s.buildSiteResponse(r.Context(), site, cc, true))
}

func (s *Server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteSite(r.Context(), id); errors.Is(err, store.ErrSiteNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.sites.Clean(r.Context())
	s.sitesChanged()
	writeOK(w)
}

func (s *Server) handleShareSitePeer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	site, err := s.store.GetSite(r.Context(), id)
	if errors.Is(err, store.ErrSiteNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("groups relay service is unavailable"))
		return
	}
	var req struct {
		ChannelID string `json:"channel_id"`
		Mode      string `json:"mode"` // "view" | "edit"
		Note      string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "view" && mode != "edit" {
		mode = "view"
	}
	chID, err := uuid.Parse(req.ChannelID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid channel_id"))
		return
	}
	ch, err := s.store.GetPeerChannel(r.Context(), chID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	cc := s.getSiteCloudConfig(r.Context())
	hosted := cc.Enabled && cc.BaseURL != ""
	if !hosted && mode == "view" {
		writeErr(w, http.StatusBadRequest, errors.New("view-only sharing needs public hosting, because group members cannot reach this server's preview"))
		return
	}
	// Members view the site at its public address, so sharing publishes it. Without hosting there is no such address.
	// Remember prior visibility and grant so we can roll back if posting the Relay message fails.
	prevVisibility := site.Visibility
	visibilityChanged := false
	if hosted && site.Visibility != "public" {
		pub := "public"
		updated, err := s.store.UpdateSiteMeta(r.Context(), site.ID, nil, nil, &pub, nil)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		site = updated
		visibilityChanged = true
	}
	scopeType, scopeID := "channel", ch.RemoteID
	if ch.Kind == "dm" && ch.PeerMemberID != "" {
		scopeType, scopeID = "user", ch.PeerMemberID
	}
	var prevGrant *store.SitePeerGrant
	if existing, err := s.store.ListSitePeerGrants(r.Context(), site.ID); err == nil {
		for _, g := range existing {
			if g.ServerID == ch.ServerID && g.ScopeType == scopeType && g.ScopeID == scopeID {
				cp := g
				prevGrant = &cp
				break
			}
		}
	}
	grant, err := s.store.UpsertSitePeerGrant(r.Context(), store.SitePeerGrant{
		SiteID:    site.ID,
		ServerID:  ch.ServerID,
		ScopeType: scopeType,
		ScopeID:   scopeID,
		Mode:      mode,
	})
	if err != nil {
		if visibilityChanged {
			_, _ = s.store.UpdateSiteMeta(r.Context(), site.ID, nil, nil, &prevVisibility, nil)
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	shareURL := ""
	if hosted {
		shareURL = cc.BaseURL + "/" + site.ID + "/"
	}
	modeLabel := "view-only"
	if mode == "edit" {
		modeLabel = "edit mode"
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "Shared app: **%s** (%s)", site.Title, modeLabel)
	if shareURL != "" {
		msg.WriteString("\n" + shareURL)
	}
	if note := strings.TrimSpace(req.Note); note != "" {
		fmt.Fprintf(&msg, "\n\n%s", note)
	}
	if err := s.peers.SendHumanMessage(r.Context(), ch.ID, msg.String()); err != nil {
		// Roll back grant and visibility so a failed share leaves no dangling public exposure or edit access.
		if prevGrant != nil {
			_, _ = s.store.UpsertSitePeerGrant(r.Context(), *prevGrant)
		} else {
			_ = s.store.DeleteSitePeerGrant(r.Context(), site.ID, grant.ID)
		}
		if visibilityChanged {
			_, _ = s.store.UpdateSiteMeta(r.Context(), site.ID, nil, nil, &prevVisibility, nil)
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.sitesChanged()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"url":   shareURL,
		"mode":  mode,
		"grant": grant,
	})
}

func (s *Server) handleDeleteSiteGrant(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	grantID, err := uuid.Parse(r.PathValue("grantId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid grant id"))
		return
	}
	if err := s.store.DeleteSitePeerGrant(r.Context(), id, grantID); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	s.sitesChanged()
	writeOK(w)
}

// handleSitePreview serves an authenticated, sandboxed creator preview under /s/{id}/*, and one of an earlier version
// under /s/{id}@{number}/*.
func (s *Server) handleSitePreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rest := r.PathValue("rest")
	// Redirect bare /s/{id} to /s/{id}/ so relative assets resolve properly.
	if rest == "" && !strings.HasSuffix(r.URL.Path, "/") {
		target := "/s/" + id + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
		return
	}
	siteID, number, versioned := strings.Cut(id, "@")
	site, err := s.store.GetSite(r.Context(), siteID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ticket, path := cutSiteTicket(rest)
	if !validSiteTicket(id, ticket, time.Now()) {
		if !s.isAuthorized(r) {
			writeErr(w, http.StatusUnauthorized, errors.New("unauthorized"))
			return
		}
		target := url.URL{Path: "/s/" + id + "/~" + newSiteTicket(id, time.Now()) + "/" + path, RawQuery: r.URL.RawQuery}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, target.String(), http.StatusTemporaryRedirect)
		return
	}
	// Only holders of the ticket get here, and the sandboxed page itself counts as another origin.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	// Sandbox local preview so user JS cannot touch Chaski's own origin/session.
	w.Header().Set("Content-Security-Policy", sitePreviewCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	baseHref := "/s/" + id + "/~" + ticket + "/"
	if versioned {
		n, _ := strconv.Atoi(number)
		version, err := s.store.SiteVersion(r.Context(), siteID, n)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		serveSiteFiles(w, r, site, path, baseHref, func(name string) (*os.File, string, error) { return s.sites.Open(version, name) })
		return
	}
	s.serveSiteRuntime(w, r, site, path, baseHref)
}

func (s *Server) handleListSiteVersions(w http.ResponseWriter, r *http.Request) {
	site, err := s.store.GetSite(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrSiteNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	versions, current, err := s.sites.List(r.Context(), site)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions, "current": current})
}

func (s *Server) handleRestoreSiteVersion(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid version number"))
		return
	}
	site, err := s.store.GetSite(r.Context(), r.PathValue("id"))
	if err == nil {
		_, err = s.sites.Restore(r.Context(), site, number)
		s.sitesChanged() // also after a failure, which may have saved a version
	}
	switch {
	case errors.Is(err, store.ErrSiteNotFound), errors.Is(err, store.ErrSiteVersionNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, sites.ErrNotStatic):
		writeErr(w, http.StatusBadRequest, err)
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err)
	default:
		s.handleGetSite(w, r)
	}
}

// handlePublicSite serves a published site to chaski-cloud (sites.mychaski.dev) via Bearer AppToken.
func (s *Server) handlePublicSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rest := r.PathValue("rest")
	site, err := s.store.GetSite(r.Context(), id)
	if err != nil || site.Visibility != "public" {
		http.NotFound(w, r)
		return
	}
	// No CSP sandbox here: chaski-cloud serves this on the isolated sites.mychaski.dev origin
	// so apps get full localStorage, IndexedDB, and same-origin fetch().
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	baseHref := strings.TrimSpace(r.Header.Get("X-Chaski-Public-Base"))
	if baseHref != "" && !strings.HasSuffix(baseHref, "/") {
		baseHref += "/"
	}
	s.serveSiteRuntime(w, r, site, rest, baseHref)
}

func (s *Server) serveSiteRuntime(w http.ResponseWriter, r *http.Request, site store.Site, rest, baseHref string) {
	if site.Kind == "static" {
		s.serveStaticSite(w, r, site, rest, baseHref)
		return
	}
	s.serveProxySite(w, r, site, rest)
}

func (s *Server) serveStaticSite(w http.ResponseWriter, r *http.Request, site store.Site, rest, baseHref string) {
	if site.RootDir == "" {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(site.RootDir)
	if err != nil {
		http.Error(w, "Site directory is unavailable", http.StatusBadGateway)
		return
	}
	defer root.Close()
	serveSiteFiles(w, r, site, rest, baseHref, func(name string) (*os.File, string, error) {
		f, err := root.Open(name)
		if err == nil {
			if fi, stErr := f.Stat(); stErr == nil && fi.IsDir() {
				_ = f.Close()
				name = strings.TrimSuffix(name, "/") + "/index.html"
				f, err = root.Open(name)
			}
		}
		return f, name, err
	})
}

func hasHiddenSegment(clean string) bool {
	for seg := range strings.SplitSeq(strings.ReplaceAll(clean, "\\", "/"), "/") {
		if strings.HasPrefix(seg, ".") && seg != "." && seg != ".well-known" {
			return true
		}
	}
	return false
}

func (s *Server) isReservedPort(port int) bool {
	if port == 8085 || port == 5432 {
		return true
	}
	if s.cfg == nil {
		return false
	}
	if _, p, err := net.SplitHostPort(s.cfg.Server.ListenAddr); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n == port {
			return true
		}
	}
	if u, err := url.Parse(s.cfg.Database.DSN); err == nil && u.Port() != "" {
		if n, err := strconv.Atoi(u.Port()); err == nil && n == port {
			return true
		}
	}
	return false
}

// serveSiteFiles answers with a file of a static site. open also returns the path of the file it found, which is the
// index.html of a folder.
func serveSiteFiles(w http.ResponseWriter, r *http.Request, site store.Site, rest, baseHref string, open func(name string) (*os.File, string, error)) {
	clean := strings.TrimPrefix(rest, "/")
	if clean == "" {
		clean = "index.html"
	}
	if strings.Contains(clean, "..") || filepath.IsAbs(clean) || strings.HasPrefix(clean, "\\") || hasHiddenSegment(clean) {
		http.NotFound(w, r)
		return
	}
	f, served, err := open(clean)
	if err != nil && site.SPAFallback && !strings.Contains(filepath.Base(served), ".") {
		f, served, err = open("index.html")
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}

	// Builds reuse file names, so browsers must check for a newer file after each publish.
	w.Header().Set("Cache-Control", "no-cache")

	// Inject <base href="..."> into HTML files without an existing <base> tag so
	// relative assets resolve cleanly under both /s/{id}/ and sites.mychaski.dev/{uid}/{id}/.
	if baseHref != "" && strings.HasSuffix(strings.ToLower(served), ".html") && fi.Size() <= maxHTMLInject {
		raw, err := io.ReadAll(io.LimitReader(f, maxHTMLInject+1))
		if err == nil && int64(len(raw)) <= maxHTMLInject {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			out := injectBaseTag(raw, baseHref)
			if strings.HasPrefix(baseHref, "/s/") {
				out = injectPreviewStorageShim(out)
			}
			_, _ = w.Write(out)
			return
		}
	}
	http.ServeContent(w, r, filepath.Base(served), fi.ModTime(), f)
}

func injectBaseTag(html []byte, baseHref string) []byte {
	if baseTagRe.Match(html) {
		return html
	}
	tag := []byte(fmt.Sprintf(`<base href="%s">`, baseHref))
	if loc := headTagRe.FindIndex(html); loc != nil {
		out := make([]byte, 0, len(html)+len(tag))
		out = append(out, html[:loc[1]]...)
		out = append(out, tag...)
		out = append(out, html[loc[1]:]...)
		return out
	}
	return append(tag, html...)
}

// previewStorageShim keeps sandboxed /s/ previews (opaque origin, no allow-same-origin) from throwing
// SecurityError when app scripts access localStorage or sessionStorage.
var previewStorageShim = []byte(`<script>(function(){function make(){var m=Object.create(null);return{get length(){return Object.keys(m).length},key:function(i){return Object.keys(m)[i]??null},getItem:function(k){k=String(k);return Object.prototype.hasOwnProperty.call(m,k)?m[k]:null},setItem:function(k,v){m[String(k)]=String(v)},removeItem:function(k){delete m[String(k)]},clear:function(){m=Object.create(null)}}}["localStorage","sessionStorage"].forEach(function(n){try{var s=window[n];s.getItem("__chaski_probe__")}catch(e){try{Object.defineProperty(window,n,{value:make(),configurable:true})}catch(_){}}})})();</script>`)

func injectPreviewStorageShim(html []byte) []byte {
	if loc := headTagRe.FindIndex(html); loc != nil {
		out := make([]byte, 0, len(html)+len(previewStorageShim))
		out = append(out, html[:loc[1]]...)
		out = append(out, previewStorageShim...)
		out = append(out, html[loc[1]:]...)
		return out
	}
	return append(append([]byte(nil), previewStorageShim...), html...)
}

func (s *Server) serveProxySite(w http.ResponseWriter, r *http.Request, site store.Site, rest string) {
	if site.Port < 1024 || site.Port > 65535 || site.Port == 8085 || site.Port == 5432 {
		http.Error(w, "Invalid site server port", http.StatusBadGateway)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(15 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Minute))

	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", site.Port)}
	proxy := httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.URL.Path = "/" + strings.TrimPrefix(rest, "/")
			p.Out.URL.RawPath = ""
			// Never leak Chaski credentials or cookies into user apps.
			p.Out.Header.Del("Authorization")
			p.Out.Header.Del("Cookie")
			p.Out.Header.Del("X-Chaski-Public-Base")
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			if w.Header().Get("Access-Control-Allow-Origin") != "" {
				resp.Header.Del("Access-Control-Allow-Origin") // browsers refuse the header twice
			}
			return nil
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Site server is not running on port "+fmt.Sprint(site.Port), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

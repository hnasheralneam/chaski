package api

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"chaski/internal/logs"
)

const authCookieName = "chaski_auth"

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := s.cfg.AuthToken()
		protected := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/s/") || strings.HasPrefix(r.URL.Path, "/internal/public-site/")
		if token == "" || !protected || r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/logout" || r.URL.Path == "/api/auth/status" || r.URL.Path == "/api/devices/pair/exchange" || r.URL.Path == "/api/bootstrap" || (isPluginVNCPath(r.URL.Path) && strings.TrimSpace(r.URL.Query().Get("ticket")) != "") {
			next.ServeHTTP(w, r)
			return
		}
		if s.isAuthorized(r) || hasSiteTicket(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if tok, ok := s.matchScopedSessionToken(r); ok {
			next.ServeHTTP(w, r.WithContext(withScopedToken(r.Context(), tok)))
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	})
}

func (s *Server) isAuthorized(r *http.Request) bool {
	expected := s.cfg.AuthToken()
	if expected == "" {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		got := strings.TrimPrefix(auth, "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1 {
			return true
		}
	}
	if c, err := r.Cookie(authCookieName); err == nil {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(url.QueryEscape(expected))) == 1 {
			return true
		}
	}
	return false
}

func setAuthCookie(w http.ResponseWriter, r *http.Request, token string) {
	cookie := &http.Cookie{
		Name:     authCookieName,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
	if token == "" {
		cookie.Value = ""
		cookie.MaxAge = -1
	} else {
		cookie.Value = url.QueryEscape(token) // cookies cannot hold every character a token may have
		cookie.MaxAge = int((365 * 24 * time.Hour).Seconds())
	}
	http.SetCookie(w, cookie)
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"required":   s.cfg.AuthToken() != "",
		"authorized": s.isAuthorized(r),
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	ip := requestClientIP(r)
	if !s.loginLimiter.Allow(ip) {
		w.Header().Set("Retry-After", "60")
		log.Printf("auth: too many login attempts from %s", ip)
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many login attempts; try again shortly"})
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	expected := s.cfg.AuthToken()
	if expected != "" && subtle.ConstantTimeCompare([]byte(body.Token), []byte(expected)) != 1 {
		log.Printf("auth: failed login from %s", ip)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return
	}
	s.loginLimiter.Reset(ip)
	if expected != "" {
		logs.Info("auth: signed in from %s", ip)
	}
	setAuthCookie(w, r, body.Token)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	setAuthCookie(w, r, "")
	logs.Info("auth: signed out from %s", requestClientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetAuthToken(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.Server.Managed {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "access token is managed externally"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": s.cfg.AuthToken()})
}

func (s *Server) handleSetAuthToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if err := s.cfg.SetAuthToken(body.Token); err != nil {
		writeSettingsErr(w, err)
		return
	}
	// Keep the current browser signed in with the new token, or clear the cookie if removed.
	setAuthCookie(w, r, body.Token)
	mode := "cleared"
	if body.Token != "" {
		mode = "set"
	}
	logs.Info("auth: access token %s from %s", mode, requestClientIP(r))
	writeJSON(w, http.StatusOK, s.settingsResponse())
}

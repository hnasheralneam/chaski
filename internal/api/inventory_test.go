package api

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/plugins"
)

// anonymousAPIRoutes is the complete list of routes the auth middleware lets through without a token or cookie.
// Every other route, including future ones, must be added here with a reason before it can become public.
var anonymousAPIRoutes = map[string]bool{
	"/api/auth/login":            true,
	"/api/auth/status":           true,
	"/api/auth/logout":           true,
	"/api/bootstrap":             true,
	"/api/devices/pair/exchange": true, // single-use short-lived pairing code, non-browser only (rejects Origin)
}

var routePlaceholder = regexp.MustCompile(`\{[^}]+\}`)

// TestEveryAPIRouteRequiresAuthExceptThePublicFour walks every registered API pattern and sends it an
// unauthenticated request. A new endpoint is protected by the middleware by default; this fails if it is not, and
// fails when an anonymous route disappears without updating the allowlist.
func TestEveryAPIRouteRequiresAuthExceptThePublicFour(t *testing.T) {
	pluginManager, err := plugins.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Server: config.ServerConfig{AuthToken: "inventory-token"}}
	s := &Server{cfg: cfg, plugins: pluginManager}
	mux := newRouteMux()
	s.routes(mux)
	handler := s.guard(s.authMiddleware(compress(mux)))

	seen := map[string]bool{}
	for _, pattern := range mux.patterns {
		method, path := "", pattern
		if i := strings.IndexByte(pattern, ' '); i >= 0 {
			method, path = pattern[:i], pattern[i+1:]
		}
		if !strings.HasPrefix(path, "/api/") {
			continue
		}
		if anonymousAPIRoutes[path] {
			seen[path] = true
			continue
		}
		if method == "" {
			method = http.MethodGet
		}
		concrete := routePlaceholder.ReplaceAllString(path, "x")
		request := httptest.NewRequest(method, concrete, nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("%s answered an unauthenticated %s %s with %d, want 401", pattern, method, concrete, recorder.Code)
		}
	}
	for path := range anonymousAPIRoutes {
		if !seen[path] {
			t.Errorf("anonymous route %s is not registered; remove it from the allowlist", path)
		}
	}
}

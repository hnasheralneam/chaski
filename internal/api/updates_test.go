package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/team"
	"chaski/internal/updates"
)

func TestUpdateAccess(t *testing.T) {
	t.Setenv("CHASKI_UPDATE_CHECKS", "no")
	for _, tc := range []struct {
		name    string
		managed bool
		info    team.Info
		want    int
	}{
		{"unmanaged", false, team.Info{}, 200},
		{"signed out", true, team.Info{}, 403},
		{"member", true, team.Info{Username: "user"}, 403},
		{"admin", true, team.Info{Username: "user", IsAdmin: true}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Server.Managed = tc.managed
			if tc.info.Username != "" {
				relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(tc.info) }))
				defer relay.Close()
				t.Setenv("CHASKI_TEAM_URL", relay.URL)
				cfg.LiteLLM.APIKey = "token"
			}
			s := &Server{cfg: cfg, team: team.New(cfg), updates: updates.New(t.Context(), t.TempDir(), "dev", tc.managed)}
			if s.team != nil {
				synced := make(chan struct{}, 1)
				s.team.Start(t.Context(), func(team.Info) { synced <- struct{}{} })
				select {
				case <-synced:
				case <-time.After(2 * time.Second):
					t.Fatal("team sync timed out")
				}
			}
			refused := http.StatusBadRequest // nothing to upgrade to
			if tc.managed {
				refused = http.StatusConflict // Enterprise does it
			}
			for _, tcReq := range []struct {
				method string
				path   string
				want   int
			}{
				{"GET", "/api/updates", tc.want},
				{"POST", "/api/updates/check", tc.want},
				{"POST", "/api/updates/upgrade", map[bool]int{true: refused, false: tc.want}[tc.want == 200]},
				{"POST", "/api/updates/upgrade/cancel", tc.want},
				{"PUT", "/api/updates/automatic", map[bool]int{true: http.StatusBadRequest, false: tc.want}[tc.want == 200]},
			} {
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, httptest.NewRequest(tcReq.method, "http://localhost"+tcReq.path, nil))
				if w.Code != tcReq.want {
					t.Fatalf("%s %s: got %d, want %d: %s", tcReq.method, tcReq.path, w.Code, tcReq.want, w.Body.String())
				}
			}
		})
	}
}

func TestSwitchAutomaticPatches(t *testing.T) {
	t.Setenv("CHASKI_UPDATE_CHECKS", "yes")
	t.Setenv("CHASKI_CHANNEL", "release")
	t.Setenv("CHASKI_PIN", "")
	t.Setenv("CHASKI_AUTO_PATCH", "no")
	t.Setenv("CHASKI_HOST_UPDATER", "yes")
	home := t.TempDir()
	put := func(s *Server, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("PUT", "http://localhost/api/updates/automatic", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.Handler().ServeHTTP(w, r)
		return w
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel() // no real update checks
	s := &Server{cfg: &config.Config{}, updates: updates.New(stopped, home, "v1.2.3", false)}
	for _, on := range []bool{true, false} {
		w := put(s, map[bool]string{true: `{"on":true}`, false: `{"on":false}`}[on])
		var st updates.Status
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK || st.Automatic != on {
			t.Fatalf("on=%v: %d %s", on, w.Code, w.Body)
		}
		raw, _ := os.ReadFile(filepath.Join(home, ".env"))
		if want := map[bool]string{true: "CHASKI_AUTO_PATCH=yes\n", false: "CHASKI_AUTO_PATCH=no\n"}[on]; string(raw) != want {
			t.Fatalf(".env = %q, want %q", raw, want)
		}
	}
	if w := put(s, `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("missing value: %d %s", w.Code, w.Body)
	}
	t.Setenv("CHASKI_PIN", "v1.2.3")
	s = &Server{cfg: &config.Config{}, updates: updates.New(stopped, home, "v1.2.3", false)}
	if w := put(s, `{"on":true}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "pinned to v1.2.3") {
		t.Fatalf("pinned: %d %s", w.Code, w.Body)
	}
}

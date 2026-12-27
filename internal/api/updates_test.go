package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
			s := &Server{cfg: cfg, team: team.New(cfg), updates: updates.New(t.Context(), t.TempDir(), "dev")}
			if s.team != nil {
				synced := make(chan struct{}, 1)
				s.team.Start(t.Context(), func(team.Info) { synced <- struct{}{} })
				select {
				case <-synced:
				case <-time.After(2 * time.Second):
					t.Fatal("team sync timed out")
				}
			}
			for _, tcReq := range []struct {
				method string
				path   string
				want   int
			}{
				{"GET", "/api/updates", tc.want},
				{"POST", "/api/updates/check", tc.want},
				{"POST", "/api/updates/upgrade", map[bool]int{true: http.StatusBadRequest, false: tc.want}[tc.want == 200]},
				{"POST", "/api/updates/upgrade/cancel", tc.want},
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

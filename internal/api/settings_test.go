package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"chaski/internal/config"
)

func TestSettingsEndpoints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := `server: {auth_token: "secret-token-1"}
litellm:
  base_url: "http://gateway.local"
  api_key: "secret-key-1"
  default_alias: main
  models:
    main: {model: big, context_window: 32000}
    code: {model: coder, context_window: 32000}
    spare: {model: other, context_window: 32000}
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: cfg}

	call := func(h http.HandlerFunc, body string, status int) settingsResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodPut, "/api/config/settings", strings.NewReader(body)))
		if rec.Code != status {
			t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "secret-") {
			t.Fatalf("response leaks a secret: %s", rec.Body)
		}
		var res settingsResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return res
	}

	got := call(s.handleGetSettings, "", http.StatusOK)
	if !got.System.AuthRequired || !got.System.GatewayKeySet || got.Settings.Models["main"].Model != "big" {
		t.Fatalf("unexpected settings: %+v", got)
	}

	// Omitted fields keep their value.
	got = call(s.handlePutSettings, `{"max_steps":7}`, http.StatusOK)
	if got.Settings.MaxSteps != 7 || len(got.Settings.Models) != 3 {
		t.Fatalf("partial update: %+v", got.Settings)
	}

	// A models object replaces the whole set.
	got = call(s.handlePutSettings, `{"models":{"main":{"model":"big","context_window":32000},"code":{"model":"coder","context_window":32000}}}`, http.StatusOK)
	if _, ok := got.Settings.Models["spare"]; ok || got.Settings.MaxSteps != 7 {
		t.Fatalf("model removal: %+v", got.Settings)
	}

	call(s.handlePutSettings, `{"default_alias":"gone"}`, http.StatusBadRequest)
	call(s.handlePutSettings, `not json`, http.StatusBadRequest)
}

// Editing a value in place, without changing how many there are, must reach the file.
func TestSettingsEditsAreSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := `litellm:
  base_url: "http://gateway.local"
  default_alias: main
  fallbacks: [code, spare]
  models:
    main: {model: big}
    code: {model: coder}
    spare: {model: other}
approvals:
  - {action: allow, tool: execute, pattern: "^ls"}
ui:
  appearance: {color: chaski, backdrop: "off", hidden: [wiki]}
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: cfg}
	put := func(body string) (live, saved config.Settings) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.handlePutSettings(rec, httptest.NewRequest(http.MethodPut, "/api/config/settings", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		reloaded, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Settings(), reloaded.Settings()
	}

	live, saved := put(`{"appearance":{"color":"#445566","backdrop":"bing","hidden":["tasks"]}}`)
	for name, got := range map[string]config.Settings{"live": live, "saved": saved} {
		if a := got.Appearance; a.Color != "#445566" || a.Backdrop != "bing" || !slices.Equal(a.Hidden, []string{"tasks"}) {
			t.Errorf("%s appearance: %+v", name, a)
		}
	}
	live, saved = put(`{"fallbacks":["spare","code"]}`)
	for name, got := range map[string]config.Settings{"live": live, "saved": saved} {
		if !slices.Equal(got.Fallbacks, []string{"spare", "code"}) {
			t.Errorf("%s fallbacks: %v", name, got.Fallbacks)
		}
	}
	// The new rule leaves out the pattern, which must not carry over from the old one.
	live, saved = put(`{"approvals":[{"action":"deny","tool":"execute"}]}`)
	for name, got := range map[string]config.Settings{"live": live, "saved": saved} {
		if !slices.Equal(got.Approvals, []config.ApprovalRule{{Action: "deny", Tool: "execute"}}) {
			t.Errorf("%s approvals: %+v", name, got.Approvals)
		}
	}
}

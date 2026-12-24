package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

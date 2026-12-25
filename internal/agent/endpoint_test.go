package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

const refusedKey = "data: {\"error\":{\"message\":\"bad key\",\"code\":\"401\"}}\n\n"

// withEndpoint gives the harness an endpoint of its own that leads to the same test server.
func withEndpoint(t *testing.T, h *harness) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "endpoints.json"), []byte(`{"other":{"name":"Other","base_url":"`+h.url+`/v1","api_key":"other-key-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	other, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h.mgr.llm.Endpoints = other.Endpoint
}

func TestRefusedKeyFallsBackToAnotherEndpoint(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(_ int, r wireReq) string {
		if r.Model == "elsewhere" {
			return text("rescued")
		}
		return refusedKey
	})
	withEndpoint(t, h)
	llmCfg := &h.mgr.cfg.LiteLLM
	llmCfg.Models["elsewhere"] = config.ModelConfig{Endpoint: "other", Model: "elsewhere"}
	llmCfg.Fallbacks = []string{"fast", "elsewhere"}

	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindAssistantMessage, "rescued")
	var used []string
	for _, r := range h.reqs {
		used = append(used, r.Model)
	}
	// "fast" is behind the same refused key, so it is not worth a try.
	if !slices.Equal(used, []string{"m", "elsewhere"}) {
		t.Fatalf("models used: %v", used)
	}
}

// Chaski Relay answers 403 for a model none of the user's keys allows.
func TestForbiddenModelFallsBackOnTheSameEndpoint(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(_ int, r wireReq) string {
		if r.Model == "f" {
			return text("rescued")
		}
		return "data: {\"error\":{\"message\":\"no configured key allows model m\",\"code\":\"403\"}}\n\n"
	})
	h.mgr.cfg.LiteLLM.Fallbacks = []string{"fast"}
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindAssistantMessage, "rescued")
}

func TestPiIsToldAboutTheModelsEndpoint(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.yaml")
	files := map[string]string{
		path:                                  "litellm: {base_url: 'http://gateway.local', api_key: gateway-key, default_alias: main, models: {main: {model: m}, far: {endpoint: other, model: f}}}\n",
		filepath.Join(home, "endpoints.json"): `{"other":{"name":"Other","base_url":"https://other.example/v4","api_key":"other-key-1"}}`,
	}
	for name, body := range files {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{cfg: cfg}
	for alias, want := range map[string][2]string{"main": {"litellm", "gateway-key"}, "far": {"chaski-other", "other-key-1"}} {
		_, model, _ := cfg.ResolveModel(alias)
		cmd, err := m.piCommand(context.Background(), home, model)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.Index(cmd.Args, "--provider"); cmd.Args[i+1] != want[0] || !slices.Contains(cmd.Env, "CHASKI_MODEL_KEY="+want[1]) {
			t.Errorf("%s: %v", alias, cmd.Args)
		}
	}
	raw, err := os.ReadFile(filepath.Join(cfg.Workspace.Path, ".chaski", "pi", "models.json"))
	if err != nil || strings.Contains(string(raw), "key-1") {
		t.Fatalf("%s %v", raw, err)
	}
	var got struct {
		Providers map[string]struct{ BaseURL string }
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Providers["litellm"].BaseURL != "http://gateway.local/v1" || got.Providers["chaski-other"].BaseURL != "https://other.example/v4" {
		t.Fatalf("%s %v", raw, err)
	}
}

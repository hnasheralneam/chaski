package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const liveYAML = `# top comment
server:
  auth_token: "${LIVE_TEST_TOKEN}"
litellm:
  default_alias: "main" # used by new sessions
  models:
    main: {model: "big", context_window: 32000}
    fast: {model: "small", context_window: 16000}
coding_agent_model_alias: "main"
search:
  searxng_url: "${LIVE_TEST_SEARX}"
`

func loadLive(t *testing.T) (*Config, string) {
	t.Helper()
	t.Setenv("LIVE_TEST_TOKEN", "sekrit-value")
	t.Setenv("LIVE_TEST_SEARX", "http://searx.local")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(liveYAML), 0o640); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, path
}

func TestUpdateSettingsPersists(t *testing.T) {
	cfg, path := loadLive(t)
	next := cfg.Settings()
	next.Models["code"] = ModelSetting{Model: "coder", ContextWindow: 64000}
	next.DefaultAlias = "code"
	next.MaxSteps = 42
	next.Threshold = 0.6
	next.AutoTitleMode = "off"
	if !next.AutoResume {
		t.Fatal("AutoResume must default to true")
	}
	next.AutoResume = false
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(path)
	for _, want := range []string{"# top comment", "# used by new sessions", "${LIVE_TEST_TOKEN}", "${LIVE_TEST_SEARX}", "resume_off: true"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("saved file lost %q:\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "sekrit-value") {
		t.Error("secret was written to config.yaml")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode changed to %v", info.Mode())
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*Config{"live": cfg, "reloaded": reloaded} {
		got := c.Settings()
		if got.DefaultAlias != "code" || got.MaxSteps != 42 || got.Threshold != 0.6 || got.AutoTitleMode != "off" || got.AutoResume || len(got.Models) != 3 || got.SearXNGURL != "http://searx.local" {
			t.Errorf("%s settings: %+v", name, got)
		}
	}
}

func TestUpdateSettingsRejectsInvalid(t *testing.T) {
	cases := map[string]func(*Settings){
		"default alias missing": func(s *Settings) { s.DefaultAlias = "gone" },
		"coding alias missing":  func(s *Settings) { s.CodingAgentModelAlias = "gone" },
		"invalid key":           func(s *Settings) { s.Models["bad key!"] = ModelSetting{Model: "x"} },
		"env reference":         func(s *Settings) { s.SearXNGURL = "http://$HOME" },
		"not http":              func(s *Settings) { s.FirecrawlURL = "file:///etc/passwd" },
		"title mode":            func(s *Settings) { s.AutoTitleMode = "sometimes" },
		"threshold":             func(s *Settings) { s.Threshold = 1.5 },
		"steps":                 func(s *Settings) { s.MaxSteps = 0 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, path := loadLive(t)
			next := cfg.Settings()
			mutate(&next)
			if err := cfg.UpdateSettings(next); !errors.Is(err, ErrInvalidSettings) {
				t.Fatalf("got %v", err)
			}
			if raw, _ := os.ReadFile(path); string(raw) != liveYAML {
				t.Error("file changed after a rejected update")
			}
		})
	}
}

func TestContextWindowFollowsGateway(t *testing.T) {
	cfg, path := loadLive(t)
	window := func(c *Config, alias string) int {
		_, m, err := c.ResolveModel(alias)
		if err != nil {
			t.Fatal(err)
		}
		return m.ContextWindow
	}
	cfg.SetContextLimits("", map[string]int{"big": 500000, "small": 9000})
	if got := window(cfg, "main"); got != 32000 {
		t.Fatalf("an explicit window must win, got %d", got)
	}
	next := cfg.Settings()
	next.Models["main"] = ModelSetting{Model: "big"}
	next.Models["other"] = ModelSetting{Model: "unlisted"}
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if a, b := window(cfg, "main"), window(cfg, "other"); a != 500000 || b != fallbackContext {
		t.Fatalf("automatic windows: %d, %d", a, b)
	}
	// The detected number stays out of the file, so it can change later.
	reloaded, err := Load(path)
	if err != nil || reloaded.Settings().Models["main"].ContextWindow != 0 {
		t.Fatalf("saved window: %+v, %v", reloaded.Settings().Models, err)
	}
}

func TestFallbacks(t *testing.T) {
	cfg, path := loadLive(t)
	next := cfg.Settings()
	next.Fallbacks = []string{"fast", "main"}
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(path)
	if err != nil || len(reloaded.Settings().Fallbacks) != 2 {
		t.Fatalf("fallbacks were not saved: %v", err)
	}
	old, _, err := cfg.PatchSettings([]byte(`{"fallbacks":["main"]}`))
	if err != nil || old.Fallbacks[0] != "fast" {
		t.Fatalf("a patch changed the old settings: %v %v", old.Fallbacks, err)
	}
	for _, bad := range [][]string{{"gone"}, {"main", "main"}} {
		next.Fallbacks = bad
		if err := cfg.UpdateSettings(next); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
	if alias, _, err := cfg.SessionModel("gone"); err != nil || alias != cfg.Settings().DefaultAlias {
		t.Errorf("a removed model resolved to %q: %v", alias, err)
	}
}

func TestCodingSettings(t *testing.T) {
	cfg, path := loadLive(t)
	if cfg.Settings().CodingAgentModelAlias != "main" {
		t.Fatal("default alias")
	}
	_, next, err := cfg.PatchSettings([]byte(`{"coding_agent_model_alias":"fast","claude_code_gateway":true,"codex_gateway":true}`))
	if err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Settings(); got.CodingAgentModelAlias != "fast" || !got.ClaudeCodeGateway || !got.CodexGateway || got.CodingAgentModelAlias != next.CodingAgentModelAlias {
		t.Fatalf("%+v", got)
	}
	rules := []ApprovalRule{{ActionDeny, "coding_agent", "block", "first"}, {ActionAsk, "coding_agent", "", "second"}, {ActionAllow, "*", "", "third"}}
	cfg.Approvals = &rules
	for prompt, want := range map[string]string{"block": ActionDeny, "try": ActionAsk} {
		got, _ := cfg.CheckApproval(ToolSpec{Name: "coding_agent"}, []byte(`{"prompt":"`+prompt+`"}`))
		if got != want {
			t.Fatalf("%s: %s", prompt, got)
		}
	}
}

func TestHarnessDiscovery(t *testing.T) {
	cfg, _ := loadLive(t)
	t.Setenv("PATH", t.TempDir())
	for _, binary := range []string{"claude", "codex"} {
		path := filepath.Join(os.Getenv("PATH"), binary)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if cfg.UnavailableTools()["coding_agent"] != "" || len(cfg.InstalledHarnesses()) != 1 {
			t.Fatal(binary)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

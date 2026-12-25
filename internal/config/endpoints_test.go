package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func addEndpoint(t *testing.T, cfg *Config, e Endpoint) string {
	t.Helper()
	e, err := e.Clean()
	if err != nil {
		t.Fatal(err)
	}
	id, err := cfg.SaveEndpoint("", e)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestEndpointsPersistPrivately(t *testing.T) {
	cfg, path := loadLive(t)
	work := addEndpoint(t, cfg, Endpoint{Name: "Work", BaseURL: "https://api.example.com/v1/", APIKey: "work-key-123", Provider: "acme"})
	home := addEndpoint(t, cfg, Endpoint{Name: "Home", BaseURL: "https://api.example.com/v1", APIKey: "home-key-123", Provider: "acme"})
	if work != "acme" || home != "acme-2" {
		t.Fatalf("ids %q and %q", work, home)
	}
	file := filepath.Join(filepath.Dir(path), "endpoints.json")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	if got := cfg.Redact("the key is home-key-123"); strings.Contains(got, "home-key") {
		t.Fatal("keys must be redacted")
	}

	next := cfg.Settings()
	next.Models["far"] = ModelSetting{Endpoint: home, Model: "big"}
	next.Fallbacks = []string{"far"}
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	e, err := again.Endpoint(home)
	if err != nil || e.APIKey != "home-key-123" || again.Settings().Models["far"].Endpoint != home {
		t.Fatalf("after a restart: %+v %v", e, err)
	}
	// The same model elsewhere can take over, and each endpoint has its own limits.
	again.SetContextLimits(home, map[string]int{"big": 5000})
	_, main, _ := again.ResolveModel("main")
	if f := again.FallbackModels(main); len(f) != 1 || f[0].Endpoint != home || f[0].ContextWindow != 5000 || main.ContextWindow != 32000 {
		t.Fatalf("fallbacks %+v, main %+v", f, main)
	}

	if err := again.RemoveEndpoint(home); err != nil {
		t.Fatal(err)
	}
	s := again.Settings()
	if _, ok := s.Models["far"]; ok || len(s.Fallbacks) != 0 || len(again.Endpoints()) != 1 {
		t.Fatalf("left behind: %+v", s)
	}
}

func TestEndpointInUseStays(t *testing.T) {
	cfg, _ := loadLive(t)
	id := addEndpoint(t, cfg, Endpoint{Name: "My box", BaseURL: "http://localhost:11434"})
	if e, _ := cfg.Endpoint(id); id != "my-box" || e.BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("%q %+v", id, e)
	}
	next := cfg.Settings()
	next.Models["local"] = ModelSetting{Endpoint: id, Model: "l"}
	next.CodingAgentModelAlias = "local"
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if err := cfg.RemoveEndpoint(id); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("removed coding endpoint: %v", err)
	}
	next.CodingAgentModelAlias = "main"
	next.DefaultAlias = "local"
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	if err := cfg.RemoveEndpoint(id); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("removed the default model's endpoint: %v", err)
	}
	next = cfg.Settings()
	next.Models["lost"] = ModelSetting{Endpoint: "nowhere", Model: "l"}
	if err := cfg.UpdateSettings(next); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("accepted an unknown endpoint: %v", err)
	}
}

func TestEndpointIsChecked(t *testing.T) {
	for _, e := range []Endpoint{
		{Name: "", BaseURL: "https://a.example"},
		{Name: "a"},
		{Name: "a", BaseURL: "ftp://a.example"},
		{Name: "a", BaseURL: "https://${ACCOUNT}.example/v1"},
		{Name: "a", BaseURL: "https://a.example", APIKey: "a\nb"},
	} {
		if _, err := e.Clean(); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%+v: %v", e, err)
		}
	}
}

func TestManagedInstanceHasNoEndpointsOfItsOwn(t *testing.T) {
	cfg, path := loadLive(t)
	addEndpoint(t, cfg, Endpoint{Name: "Own", BaseURL: "https://own.example/v1", APIKey: "own-key-123"})
	t.Setenv("CHASKI_MANAGED", "1")
	managed, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := managed.SaveEndpoint("", Endpoint{Name: "x", BaseURL: "https://x.example/v1"}); !errors.Is(err, ErrManaged) || len(managed.Endpoints()) != 0 {
		t.Fatalf("%v, %v", managed.Endpoints(), err)
	}
}

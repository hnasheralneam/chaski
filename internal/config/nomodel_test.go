package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// loadShipped loads the config.yaml of a new installation, with no gateway in the environment.
func loadShipped(t *testing.T) (*Config, string) {
	t.Helper()
	for _, name := range []string{"LITELLM_BASE_URL", "LITELLM_MODEL", "LITELLM_API_KEY"} {
		t.Setenv(name, "")
	}
	raw, err := os.ReadFile("../defaults/files/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, path
}

func TestNewInstallationHasNoModel(t *testing.T) {
	cfg, _ := loadShipped(t)
	if _, _, err := cfg.SessionModel("main"); !errors.Is(err, ErrNoModel) || !errors.Is(cfg.CheckModel(), ErrNoModel) {
		t.Fatalf("want ErrNoModel, got %v and %v", err, cfg.CheckModel())
	}
	next := cfg.Settings()
	next.MaxSteps = 7
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatalf("other settings must be savable without a model: %v", err)
	}
}

func TestFirstModelBecomesTheDefault(t *testing.T) {
	cfg, path := loadShipped(t)
	id := addEndpoint(t, cfg, Endpoint{Name: "Box", BaseURL: "http://localhost:11434"})
	next := cfg.Settings()
	next.Models["qwen"] = ModelSetting{Endpoint: id, Model: "qwen"}
	if err := cfg.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if s := again.Settings(); s.DefaultAlias != "qwen" || s.CodingAgentModelAlias != "qwen" || again.CheckModel() != nil {
		t.Fatalf("after a restart: default %q, coding agent %q, %v", s.DefaultAlias, s.CodingAgentModelAlias, again.CheckModel())
	}
	next = again.Settings()
	next.Models = map[string]ModelSetting{}
	if err := again.UpdateSettings(next); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("removed the last model: %v", err)
	}
}

func TestModelWithoutGatewayAddress(t *testing.T) {
	cfg, path := loadShipped(t)
	t.Setenv("LITELLM_MODEL", "m")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckModel(); err == nil || errors.Is(err, ErrNoModel) {
		t.Fatalf("want a missing address, got %v", err)
	}
}

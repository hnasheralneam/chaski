package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Database   DatabaseConfig   `yaml:"database"`
	Workspace  WorkspaceConfig  `yaml:"workspace"`
	LiteLLM    LiteLLMConfig    `yaml:"litellm"`
	Compaction CompactionConfig `yaml:"compaction"`
	Sessions   SessionsConfig   `yaml:"sessions"`
	Search     SearchConfig     `yaml:"search"`
	Pi         PiConfig         `yaml:"pi"`
	Discord    DiscordConfig    `yaml:"discord"`
}

type ServerConfig struct {
	ListenAddr string `yaml:"listen_addr"`
	AuthToken  string `yaml:"auth_token"`
}

type DatabaseConfig struct {
	DSN string `yaml:"dsn"`
}

type WorkspaceConfig struct {
	Path      string `yaml:"path"`
	ConfigDir string `yaml:"config_dir"`
}

type LiteLLMConfig struct {
	BaseURL      string                 `yaml:"base_url"`
	APIKey       string                 `yaml:"api_key"`
	DefaultAlias string                 `yaml:"default_alias"`
	Models       map[string]ModelConfig `yaml:"models"`
}

type ModelConfig struct {
	Model         string `yaml:"model"`
	ContextWindow int    `yaml:"context_window"`
}

type CompactionConfig struct {
	Threshold       float64 `yaml:"threshold"`
	KeepRecentTurns int     `yaml:"keep_recent_turns"`
	PruneMinBytes   int     `yaml:"prune_min_bytes"`
}

type SessionsConfig struct {
	AutoTitleMode string `yaml:"auto_title_mode"`
}

type SearchConfig struct {
	SearXNGURL      string `yaml:"searxng_url"`
	FirecrawlURL    string `yaml:"firecrawl_url"`
	FirecrawlAPIKey string `yaml:"firecrawl_api_key"`
}

type PiConfig struct {
	Binary     string `yaml:"binary"`
	Provider   string `yaml:"provider"`
	ModelAlias string `yaml:"model_alias"`
}

type DiscordConfig struct {
	BotToken  string `yaml:"bot_token"`
	ChannelID string `yaml:"channel_id"`
}

// LoadDotEnv populates unset environment variables from a .env file if present.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
	return sc.Err()
}

// LoadFromHome resolves config, .env, tools, and workspace relative to a single CHASKI_HOME directory.
func LoadFromHome(home string) (*Config, error) {
	if home == "" {
		home = os.Getenv("CHASKI_HOME")
	}
	if home == "" {
		home = "./data"
	}
	absHome, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	_ = LoadDotEnv(filepath.Join(absHome, ".env"))
	return loadFromPath(filepath.Join(absHome, "config.yaml"), absHome)
}

// Load reads config.yaml with environment variable expansion and applies defaults.
func Load(path string) (*Config, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return loadFromPath(absPath, filepath.Dir(absPath))
}

func loadFromPath(path, baseDir string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	expanded := os.ExpandEnv(string(raw))
	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	if cfg.Server.ListenAddr == "" {
		cfg.Server.ListenAddr = ":8080"
	}
	if cfg.Workspace.Path == "" {
		cfg.Workspace.Path = "workspace"
	}
	if cfg.Workspace.ConfigDir == "" {
		cfg.Workspace.ConfigDir = "."
	}
	if cfg.LiteLLM.DefaultAlias == "" {
		cfg.LiteLLM.DefaultAlias = "main"
	}
	if cfg.Compaction.Threshold <= 0 {
		cfg.Compaction.Threshold = 0.75
	}
	if cfg.Compaction.KeepRecentTurns <= 0 {
		cfg.Compaction.KeepRecentTurns = 4
	}
	if cfg.Compaction.PruneMinBytes <= 0 {
		cfg.Compaction.PruneMinBytes = 2048
	}
	switch cfg.Sessions.AutoTitleMode {
	case "start", "completion", "off":
	default:
		cfg.Sessions.AutoTitleMode = "completion"
	}
	if cfg.Pi.Binary == "" {
		cfg.Pi.Binary = "pi"
	}
	if cfg.Pi.Provider == "" {
		cfg.Pi.Provider = "litellm"
	}
	if cfg.Pi.ModelAlias == "" {
		cfg.Pi.ModelAlias = "code"
	}

	cfg.Workspace.Path = resolveRelative(baseDir, cfg.Workspace.Path)
	cfg.Workspace.ConfigDir = resolveRelative(baseDir, cfg.Workspace.ConfigDir)
	return &cfg, nil
}

func resolveRelative(baseDir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(baseDir, p))
}

// ResolveModel returns the ModelConfig for an alias, falling back to DefaultAlias.
func (c *Config) ResolveModel(alias string) (string, ModelConfig, error) {
	if alias == "" {
		alias = c.LiteLLM.DefaultAlias
	}
	m, ok := c.LiteLLM.Models[alias]
	if !ok {
		return "", ModelConfig{}, fmt.Errorf("unknown model alias %q", alias)
	}
	if m.ContextWindow <= 0 {
		m.ContextWindow = 131072
	}
	return alias, m, nil
}

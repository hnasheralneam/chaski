package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server                ServerConfig     `yaml:"server"`
	Database              DatabaseConfig   `yaml:"database"`
	Workspace             WorkspaceConfig  `yaml:"workspace"`
	LiteLLM               LiteLLMConfig    `yaml:"litellm"`
	Compaction            CompactionConfig `yaml:"compaction"`
	Agent                 AgentConfig      `yaml:"agent"`
	Sessions              SessionsConfig   `yaml:"sessions"`
	Search                SearchConfig     `yaml:"search"`
	CodingAgentModelAlias string           `yaml:"coding_agent_model_alias"`
	ClaudeCode            CLIConfig        `yaml:"claude_code"`
	Codex                 CLIConfig        `yaml:"codex"`
	Vibe                  BinaryConfig     `yaml:"vibe"`
	OpenCode              BinaryConfig     `yaml:"opencode"`
	Pi                    PiConfig         `yaml:"pi"`
	Discord               DiscordConfig    `yaml:"discord"`
	Browser               BrowserConfig    `yaml:"browser"`
	Memory                MemoryConfig     `yaml:"memory"`
	Sites                 SitesConfig      `yaml:"sites"`
	UI                    UIConfig         `yaml:"ui"`
	// Approvals replaces DefaultApprovals when the key is present, even if the list is empty.
	Approvals *[]ApprovalRule `yaml:"approvals"`

	// ExtraTools adds tools discovered at run time, such as MCP servers and plugins, to new snapshots.
	ExtraTools func() []ToolSpec `yaml:"-"`
	// PluginApprovals supplies the enabled plugins' approval rules that apply to a tool.
	PluginApprovals func(ToolSpec) []ApprovalRule `yaml:"-"`
	// ExtraSecrets supplies additional secret values (plugins, MCP servers) for redaction from tool output.
	ExtraSecrets func() []string `yaml:"-"`
	// PluginContext returns an optional context line listing enabled plugin skills.
	PluginContext func() string `yaml:"-"`
	// PluginInfo returns a plugin's description and skill.md path on demand for use_tool(describe).
	PluginInfo func(pluginID string) (description, skillPath string) `yaml:"-"`
	// TeamContext describes what is shared with the user, for the model.
	TeamContext func() string `yaml:"-"`

	// OnSettings is called after the live settings change.
	OnSettings func() `yaml:"-"`

	path       string
	sessionsMu sync.RWMutex

	snapshotMu sync.Mutex
	snapshot   memoHeader // the last Snapshot built, with the key it was built from

	redactMu       sync.Mutex
	redactPrint    uint64
	redactReplacer *strings.Replacer

	endpoints     map[string]Endpoint       // by ID, guarded by sessionsMu
	contextLimits map[string]map[string]int // reported by each endpoint, by its ID and the model name, guarded by sessionsMu

	credentialsMu sync.RWMutex
	credentials   map[string]Credential // by name
}

type ServerConfig struct {
	ListenAddr string `yaml:"listen_addr"`
	AuthToken  string `yaml:"auth_token"`
	Managed    bool   `yaml:"managed,omitempty"`
	RelayURL   string `yaml:"relay_url,omitempty"`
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
	// Fallbacks are the aliases to try, in order, when a session's model fails.
	Fallbacks []string `yaml:"fallbacks,omitempty"`
}

type ModelConfig struct {
	// Endpoint is the ID of the endpoint that serves the model; empty is the gateway above.
	Endpoint string `yaml:"endpoint,omitempty"`
	Model    string `yaml:"model"`
	// ContextWindow overrides the limit the gateway reports; 0 uses the reported one.
	ContextWindow int `yaml:"context_window,omitempty"`
	// TextOnly marks a model that cannot see images.
	TextOnly bool `yaml:"text_only,omitempty"`
}

type CompactionConfig struct {
	Threshold float64 `yaml:"threshold"`
	// KeepRecent is the share of the context that the newest messages may take in a checkpoint.
	KeepRecent    float64 `yaml:"keep_recent"`
	PruneMinBytes int     `yaml:"prune_min_bytes"`
}

// What a turn does every max_steps steps.
const (
	StepsOff    = "off"    // nothing: a turn takes as many steps as it needs
	StepsRemind = "remind" // the model is asked to check its progress
	StepsPause  = "pause"  // the turn pauses for the user
)

const defaultMaxSteps = 250

// fillSteps sets what the file leaves out. A file with only max_steps is from when that was always a limit.
func (a *AgentConfig) fillSteps() {
	if a.StepCheck == "" {
		a.StepCheck = StepsOff
		if a.MaxSteps > 0 {
			a.StepCheck = StepsPause
		}
	}
	if a.MaxSteps <= 0 {
		a.MaxSteps = defaultMaxSteps
	}
}

func checkStepCheck(s string) error {
	switch s {
	case StepsOff, StepsRemind, StepsPause:
		return nil
	}
	return fmt.Errorf("step_check must be off, remind, or pause, got %q", s)
}

type AgentConfig struct {
	// MaxSteps is after how many steps StepCheck applies, each time.
	MaxSteps int `yaml:"max_steps"`
	// StepCheck is what happens every MaxSteps steps of a turn: StepsOff, StepsRemind, or StepsPause.
	StepCheck string `yaml:"step_check"`
	// AutoContinue goes on past MaxSteps while the plan has unfinished items and is moving.
	AutoContinue bool `yaml:"auto_continue"`
	// MaxSubagents limits how many subagents and coding agents work at the same time; the others wait.
	MaxSubagents int `yaml:"max_subagents"`
}

type SessionsConfig struct {
	AutoTitleMode string `yaml:"auto_title_mode"`
	// ResumeOff stops Chaski from continuing sessions stopped by a restart.
	ResumeOff bool `yaml:"resume_off"`
}

type SearchConfig struct {
	SearXNGURL      string `yaml:"searxng_url"`
	FirecrawlURL    string `yaml:"firecrawl_url"`
	FirecrawlAPIKey string `yaml:"firecrawl_api_key"`
}

type CLIConfig struct {
	Binary  string `yaml:"binary"`
	Gateway bool   `yaml:"gateway"`
}

type PiConfig struct {
	Binary   string `yaml:"binary"`
	Provider string `yaml:"provider"`
}

type DiscordConfig struct {
	BotToken  string `yaml:"bot_token"`
	ChannelID string `yaml:"channel_id"`
}

type BrowserConfig struct {
	Binary string `yaml:"binary"`
}

type BinaryConfig struct {
	Binary string `yaml:"binary"`
}

type MemoryConfig struct {
	// Off stops Chaski from checking quiet sessions for facts worth keeping in the wiki.
	Off bool `yaml:"off"`
}

type SitesConfig struct {
	// Off disables sites: hides the Sites page, strips site tools from new sessions, and rejects site API/preview requests.
	Off bool `yaml:"off"`
}

// SitesEnabled reports whether sites are enabled.
func (c *Config) SitesEnabled() bool {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	return !c.Sites.Off
}

type AppearanceConfig struct {
	Mode         string   `yaml:"mode,omitempty" json:"mode,omitempty"`
	Color        string   `yaml:"color,omitempty" json:"color,omitempty"`
	Style        string   `yaml:"style,omitempty" json:"style,omitempty"`
	Backdrop     string   `yaml:"backdrop,omitempty" json:"backdrop,omitempty"`
	Daily        bool     `yaml:"daily,omitempty" json:"daily,omitempty"`
	PictureColor string   `yaml:"picture_color,omitempty" json:"picture_color,omitempty"`
	Hidden       []string `yaml:"hidden,omitempty" json:"hidden,omitempty"`
}

type UIConfig struct {
	ShowThinking bool              `yaml:"show_thinking"`
	Appearance   *AppearanceConfig `yaml:"appearance,omitempty"`
}

// DefaultMaxSubagents leaves room for people at a gateway that serves only a few requests at a time.
const DefaultMaxSubagents = 10

var secretEnv = []string{"DATABASE_URL", "LITELLM_API_KEY", "AUTH_TOKEN", "DISCORD_BOT_TOKEN", "FIRECRAWL_API_KEY"}

// ResolveHome returns the absolute CHASKI_HOME: the given folder, else the environment's, else ./data.
func ResolveHome(home string) (string, error) {
	return filepath.Abs(cmp.Or(home, os.Getenv("CHASKI_HOME"), "./data"))
}

// ErrNoModel means that no model has been added yet, as on a new installation.
var ErrNoModel = errors.New("no model is set up yet; add one on the Settings page")

// CheckModel says why the default model cannot be used, if it cannot. Chaski runs without one, so that it can be added
// in the browser.
func (c *Config) CheckModel() error {
	_, m, err := c.ResolveModel("")
	if err != nil {
		return err
	}
	e, err := c.Endpoint(m.Endpoint)
	if err == nil && e.BaseURL == "" {
		err = errors.New("the default model is on the main gateway, which has no address; set LITELLM_BASE_URL, or choose another model on the Settings page")
	}
	return err
}

// LoadFromHome resolves config, .env, tools, and workspace relative to a single CHASKI_HOME directory.
func LoadFromHome(home string) (*Config, error) {
	absHome, err := ResolveHome(home)
	if err != nil {
		return nil, err
	}
	if err := LoadDotEnv(filepath.Join(absHome, ".env")); err != nil {
		return nil, fmt.Errorf("read .env: %w", err)
	}
	cfg, err := loadFromPath(filepath.Join(absHome, "config.yaml"), absHome)
	if err != nil {
		return nil, err
	}
	// Commands the agent runs inherit this process's environment, so the secrets must not stay in it.
	for _, name := range secretEnv {
		_ = os.Unsetenv(name)
	}
	return cfg, nil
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

	var cfg Config
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if !doc.IsZero() {
		expandEnv(&doc)
		if err := doc.Decode(&cfg); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", path, err)
		}
	}

	if cfg.Server.ListenAddr == "" {
		cfg.Server.ListenAddr = "127.0.0.1:8085"
	}
	if addr := os.Getenv("CHASKI_LISTEN_ADDR"); addr != "" {
		cfg.Server.ListenAddr = addr
	}
	if os.Getenv("CHASKI_MANAGED") == "1" || os.Getenv("CHASKI_MANAGED") == "true" {
		cfg.Server.Managed = true
	}
	if u := os.Getenv("CHASKI_ENTERPRISE_URL"); u != "" {
		cfg.Server.RelayURL = u
	} else if cfg.Server.Managed && cfg.Server.RelayURL == "" {
		cfg.Server.RelayURL = "/console"
	}
	cfg.Agent.fillSteps()
	if err := checkStepCheck(cfg.Agent.StepCheck); err != nil {
		return nil, fmt.Errorf("agent.%w", err)
	}
	if cfg.Agent.MaxSubagents <= 0 {
		cfg.Agent.MaxSubagents = DefaultMaxSubagents
	}
	if cfg.Workspace.Path == "" {
		cfg.Workspace.Path = "workspace"
	}
	if cfg.Workspace.ConfigDir == "" {
		cfg.Workspace.ConfigDir = "."
	}
	if cfg.Database.DSN == "" {
		cfg.Database.DSN = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	// The shipped config names its model through LITELLM_MODEL, which may be empty until one is added in the browser.
	maps.DeleteFunc(cfg.LiteLLM.Models, func(_ string, m ModelConfig) bool { return strings.TrimSpace(m.Model) == "" })
	if len(cfg.LiteLLM.Models) == 0 {
		if m := strings.TrimSpace(os.Getenv("LITELLM_MODEL")); m != "" {
			if cfg.LiteLLM.Models == nil {
				cfg.LiteLLM.Models = map[string]ModelConfig{}
			}
			cfg.LiteLLM.Models["main"] = ModelConfig{Model: m}
		}
	}
	if cfg.LiteLLM.DefaultAlias == "" {
		cfg.LiteLLM.DefaultAlias = "main"
	}
	if cfg.Compaction.Threshold <= 0 {
		cfg.Compaction.Threshold = 0.75
	}
	if cfg.Compaction.Threshold > 1 {
		return nil, fmt.Errorf("compaction.threshold must be in (0, 1], got %g", cfg.Compaction.Threshold)
	}
	if cfg.Compaction.KeepRecent <= 0 {
		cfg.Compaction.KeepRecent = 0.16
	}
	if cfg.Compaction.KeepRecent >= 1 {
		return nil, fmt.Errorf("compaction.keep_recent must be in (0, 1), got %g", cfg.Compaction.KeepRecent)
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
	cfg.ClaudeCode.Binary = cmp.Or(cfg.ClaudeCode.Binary, "claude")
	cfg.Codex.Binary = cmp.Or(cfg.Codex.Binary, "codex")
	cfg.Vibe.Binary = cmp.Or(cfg.Vibe.Binary, "vibe")
	cfg.OpenCode.Binary = cmp.Or(cfg.OpenCode.Binary, "opencode")
	cfg.CodingAgentModelAlias = cmp.Or(cfg.CodingAgentModelAlias, "code")

	if cfg.Browser.Binary == "" {
		cfg.Browser.Binary = "agent-browser"
	}
	if cfg.Approvals != nil {
		*cfg.Approvals = upgradeApprovals(*cfg.Approvals)
		for _, r := range *cfg.Approvals {
			if err := r.Validate(); err != nil {
				return nil, err
			}
		}
	}

	cfg.Workspace.Path = resolveRelative(baseDir, cfg.Workspace.Path)
	cfg.Workspace.ConfigDir = resolveRelative(baseDir, cfg.Workspace.ConfigDir)
	cfg.path = path
	// A managed instance gets its models through the relay, which decides on keys and counts usage.
	if !cfg.Server.Managed {
		if cfg.endpoints, err = loadEndpoints(filepath.Join(filepath.Dir(path), "endpoints.json")); err != nil {
			return nil, err
		}
	}
	if cfg.credentials, err = loadCredentials(filepath.Join(filepath.Dir(path), "credentials.json")); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// expandEnv fills in ${NAME} after parsing, so that a secret with a quote or backslash in it is still taken literally.
func expandEnv(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode {
		if v := os.ExpandEnv(n.Value); v != n.Value {
			n.Value = v
			if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
				n.Tag = "" // an unquoted value can be a number or a switch
			}
		}
	}
	for _, c := range n.Content {
		expandEnv(c)
	}
}

func resolveRelative(baseDir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(baseDir, p))
}

// ResolveModel returns the ModelConfig for an alias or gateway model name. An empty alias means DefaultAlias.
func (c *Config) ResolveModel(alias string) (string, ModelConfig, error) {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	if len(c.LiteLLM.Models) == 0 {
		return "", ModelConfig{}, ErrNoModel
	}
	if alias == "" {
		alias = c.LiteLLM.DefaultAlias
	}
	m, ok := c.LiteLLM.Models[alias]
	if !ok {
		// Several endpoints can serve a model of the same name, so the choice needs a fixed order.
		for _, k := range slices.Sorted(maps.Keys(c.LiteLLM.Models)) {
			if v := c.LiteLLM.Models[k]; v.Model == alias {
				alias, m, ok = k, v, true
				break
			}
		}
	}
	if !ok {
		return "", ModelConfig{}, fmt.Errorf("unknown model %q", alias)
	}
	m.ContextWindow = c.contextWindowLocked(m)
	return alias, m, nil
}

// SessionModel resolves the model a stored session uses. A model that has since been removed gives way to DefaultAlias,
// so that changing the configured models never strands older sessions.
func (c *Config) SessionModel(alias string) (string, ModelConfig, error) {
	if got, m, err := c.ResolveModel(alias); err == nil {
		return got, m, nil
	}
	return c.ResolveModel("")
}

// FallbackModels returns the models that can take over from the given one, in order.
func (c *Config) FallbackModels(failing ModelConfig) []ModelConfig {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	type served struct{ endpoint, model string }
	seen := map[served]bool{{failing.Endpoint, failing.Model}: true}
	var out []ModelConfig
	for _, alias := range c.LiteLLM.Fallbacks {
		m, ok := c.LiteLLM.Models[alias]
		if !ok || seen[served{m.Endpoint, m.Model}] {
			continue
		}
		seen[served{m.Endpoint, m.Model}] = true
		m.ContextWindow = c.contextWindowLocked(m)
		out = append(out, m)
	}
	return out
}

// fallbackContext applies while the gateway has not said how much a model can take.
const fallbackContext = 131072

func (c *Config) contextWindowLocked(m ModelConfig) int {
	return cmp.Or(max(m.ContextWindow, 0), c.contextLimits[m.Endpoint][m.Model], fallbackContext)
}

// SetContextLimits records the context size of each model of an endpoint, by its name there.
func (c *Config) SetContextLimits(endpoint string, limits map[string]int) {
	c.sessionsMu.Lock()
	defer c.sessionsMu.Unlock()
	if c.contextLimits == nil {
		c.contextLimits = map[string]map[string]int{}
	}
	c.contextLimits[endpoint] = limits
}

// ContextLimits returns what the endpoints reported, by endpoint ID and model name.
func (c *Config) ContextLimits() map[string]map[string]int {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	return maps.Clone(c.contextLimits)
}

// ResolvedModels returns every alias with the context window in effect.
func (c *Config) ResolvedModels() map[string]ModelSetting {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	models := make(map[string]ModelSetting, len(c.LiteLLM.Models))
	for alias, m := range c.LiteLLM.Models {
		m.ContextWindow = c.contextWindowLocked(m)
		models[alias] = ModelSetting(m)
	}
	return models
}

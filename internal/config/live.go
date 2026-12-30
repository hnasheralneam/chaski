package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Settings is the part of Config that can change while the server runs.
type Settings struct {
	DefaultAlias          string                  `json:"default_alias"`
	Models                map[string]ModelSetting `json:"models"`
	Fallbacks             []string                `json:"fallbacks"`
	ClaudeCodeGateway     bool                    `json:"claude_code_gateway"`
	CodexGateway          bool                    `json:"codex_gateway"`
	CodingAgentModelAlias string                  `json:"coding_agent_model_alias"`
	AutoTitleMode         string                  `json:"auto_title_mode"`
	MaxSteps              int                     `json:"max_steps"`
	StepCheck             string                  `json:"step_check"`
	AutoContinue          bool                    `json:"auto_continue"`
	MaxSubagents          int                     `json:"max_subagents"`
	Threshold             float64                 `json:"compaction_threshold"`
	KeepRecent            float64                 `json:"keep_recent"`
	PruneMinBytes         int                     `json:"prune_min_bytes"`
	SearXNGURL            string                  `json:"searxng_url"`
	FirecrawlURL          string                  `json:"firecrawl_url"`
	Approvals             []ApprovalRule          `json:"approvals"`
	AutoMemory            bool                    `json:"auto_memory"`
	SitesEnabled          bool                    `json:"sites_enabled"`
	AutoResume            bool                    `json:"auto_resume"`
	ShowThinking          bool                    `json:"show_thinking"`
	Appearance            *AppearanceConfig       `json:"appearance,omitempty"`
}

// ModelSetting is ModelConfig with the field names the API uses.
type ModelSetting struct {
	// Endpoint is the ID of the endpoint that serves the model; empty is the main gateway.
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	// ContextWindow is 0 when the gateway's own limit applies.
	ContextWindow int  `json:"context_window"`
	TextOnly      bool `json:"text_only"`
}

// ErrInvalidSettings marks errors caused by the submitted values rather than by saving them.
var ErrInvalidSettings = errors.New("invalid settings")

// invalidError matches ErrInvalidSettings but reads as just the problem, since it is shown to the user.
type invalidError struct{ error }

func (invalidError) Is(target error) bool { return target == ErrInvalidSettings }

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// AuthToken returns the configured access token safely.
func (c *Config) AuthToken() string {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	return c.Server.AuthToken
}

// SetAuthToken updates server.auth_token in config.yaml and in memory.
// An empty token disables token authentication.
func (c *Config) SetAuthToken(token string) error {
	c.sessionsMu.Lock()
	if c.Server.Managed {
		c.sessionsMu.Unlock()
		return invalidError{ErrManaged}
	}
	if strings.Contains(token, "$") {
		c.sessionsMu.Unlock()
		return invalidError{errors.New("access token cannot contain $")}
	}
	if c.Server.AuthToken != token {
		if err := c.saveServerKey("auth_token", token); err != nil {
			c.sessionsMu.Unlock()
			return fmt.Errorf("save config.yaml: %w", err)
		}
		c.Server.AuthToken = token
	}
	c.sessionsMu.Unlock()
	if c.OnSettings != nil {
		c.OnSettings()
	}
	return nil
}

// Discord returns the configured Discord bot token and channel ID safely.
func (c *Config) DiscordConfig() (botToken, channelID string) {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	return c.Discord.BotToken, c.Discord.ChannelID
}

// SetDiscord updates discord.bot_token and discord.channel_id in config.yaml and in memory.
func (c *Config) SetDiscord(botToken, channelID string) error {
	c.sessionsMu.Lock()
	if strings.Contains(botToken, "$") || strings.Contains(channelID, "$") {
		c.sessionsMu.Unlock()
		return invalidError{errors.New("discord settings cannot contain $")}
	}
	if c.Discord.BotToken != botToken || c.Discord.ChannelID != channelID {
		if err := c.saveSectionKeys("discord", map[string]any{
			"bot_token":  botToken,
			"channel_id": channelID,
		}); err != nil {
			c.sessionsMu.Unlock()
			return fmt.Errorf("save config.yaml: %w", err)
		}
		c.Discord.BotToken = botToken
		c.Discord.ChannelID = channelID
	}
	c.sessionsMu.Unlock()
	if c.OnSettings != nil {
		c.OnSettings()
	}
	return nil
}

func (c *Config) saveServerKey(key string, value any) error {
	return c.saveSectionKeys("server", map[string]any{key: value})
}

func (c *Config) saveSectionKeys(section string, values map[string]any) error {
	if c.path == "" {
		return errors.New("no config file is loaded")
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("the file is not a YAML mapping")
	}
	parent := child(doc.Content[0], section, yaml.MappingNode)
	for _, key := range slices.Sorted(maps.Keys(values)) {
		var node yaml.Node
		if err := node.Encode(values[key]); err != nil {
			return err
		}
		target := child(parent, key, node.Kind)
		node.LineComment = target.LineComment
		*target = node
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	return replaceFile(c.path, out.Bytes())
}

// Settings returns a consistent copy of the live settings.
func (c *Config) Settings() Settings {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	return c.settingsLocked()
}

func (c *Config) settingsLocked() Settings {
	models := make(map[string]ModelSetting, len(c.LiteLLM.Models))
	for alias, m := range c.LiteLLM.Models {
		models[alias] = ModelSetting(m)
	}
	agent := c.Agent
	agent.fillSteps()
	return Settings{
		DefaultAlias:          c.LiteLLM.DefaultAlias,
		Models:                models,
		Fallbacks:             append([]string{}, c.LiteLLM.Fallbacks...),
		CodingAgentModelAlias: c.CodingAgentModelAlias,
		ClaudeCodeGateway:     c.ClaudeCode.Gateway,
		CodexGateway:          c.Codex.Gateway,
		AutoTitleMode:         c.Sessions.AutoTitleMode,
		MaxSteps:              agent.MaxSteps,
		StepCheck:             agent.StepCheck,
		AutoContinue:          c.Agent.AutoContinue,
		MaxSubagents:          cmp.Or(c.Agent.MaxSubagents, DefaultMaxSubagents),
		Threshold:             c.Compaction.Threshold,
		KeepRecent:            c.Compaction.KeepRecent,
		PruneMinBytes:         c.Compaction.PruneMinBytes,
		SearXNGURL:            c.Search.SearXNGURL,
		FirecrawlURL:          c.Search.FirecrawlURL,
		Approvals:             append([]ApprovalRule{}, c.approvalsLocked()...),
		AutoMemory:            !c.Memory.Off,
		SitesEnabled:          !c.Sites.Off,
		AutoResume:            !c.Sessions.ResumeOff,
		ShowThinking:          c.UI.ShowThinking,
		Appearance:            cloneAppearance(c.UI.Appearance),
	}
}

// UpdateSettings validates next, writes the values that changed to config.yaml, then applies them.
func (c *Config) UpdateSettings(next Settings) error {
	_, _, err := c.changeSettings(func(Settings) (Settings, error) { return next, nil })
	return err
}

// ChangeSettings atomically reads, transforms, validates, writes, and applies live settings.
func (c *Config) ChangeSettings(change func(Settings) (Settings, error)) error {
	_, _, err := c.changeSettings(change)
	return err
}

// changeSettings applies change to the current settings without letting another change in between.
func (c *Config) changeSettings(change func(Settings) (Settings, error)) (old, next Settings, err error) {
	c.sessionsMu.Lock()
	old = c.settingsLocked()
	// change gets its own copy: decoding into the one compared against would hide what changed.
	if next, err = change(c.settingsLocked()); err == nil {
		next.adoptModels(old)
		if len(next.Models) == 0 && len(old.Models) > 0 {
			err = errors.New("at least one model must stay")
		} else {
			err = next.validate()
		}
	}
	if err == nil {
		err = c.checkEndpointsLocked(old, next)
	}
	if err != nil {
		err = invalidError{err}
	} else {
		err = c.applyLocked(old, next)
	}
	c.sessionsMu.Unlock()
	if err == nil && c.OnSettings != nil {
		c.OnSettings()
	}
	return old, next, err
}

// checkEndpointsLocked rejects models put on an endpoint that does not exist. One that lost its endpoint earlier does not
// get in the way of other changes.
func (c *Config) checkEndpointsLocked(old, next Settings) error {
	for alias, m := range next.Models {
		if _, ok := c.endpoints[m.Endpoint]; !ok && m.Endpoint != "" && old.Models[alias] != m {
			return fmt.Errorf("model %q names an unknown endpoint %q", alias, m.Endpoint)
		}
	}
	return nil
}

func (c *Config) applyLocked(old, next Settings) error {
	models := make(map[string]ModelConfig, len(next.Models))
	for alias, m := range next.Models {
		models[alias] = ModelConfig(m)
	}
	if err := c.saveSettings(old, next, models); err != nil {
		return fmt.Errorf("save config.yaml: %w", err)
	}
	c.LiteLLM.DefaultAlias = next.DefaultAlias
	c.LiteLLM.Models = models
	c.LiteLLM.Fallbacks = next.Fallbacks
	c.ClaudeCode.Gateway = next.ClaudeCodeGateway
	c.Codex.Gateway = next.CodexGateway
	c.CodingAgentModelAlias = next.CodingAgentModelAlias
	c.Sessions.AutoTitleMode = next.AutoTitleMode
	c.Agent.MaxSteps = next.MaxSteps
	c.Agent.StepCheck = next.StepCheck
	c.Agent.AutoContinue = next.AutoContinue
	c.Agent.MaxSubagents = next.MaxSubagents
	c.Compaction.Threshold = next.Threshold
	c.Compaction.KeepRecent = next.KeepRecent
	c.Compaction.PruneMinBytes = next.PruneMinBytes
	c.Search.SearXNGURL = next.SearXNGURL
	c.Search.FirecrawlURL = next.FirecrawlURL
	if !slices.Equal(old.Approvals, next.Approvals) {
		c.Approvals = &next.Approvals
	}
	c.Memory.Off = !next.AutoMemory
	c.Sites.Off = !next.SitesEnabled
	c.Sessions.ResumeOff = !next.AutoResume
	c.UI.ShowThinking = next.ShowThinking
	c.UI.Appearance = cloneAppearance(next.Appearance)
	return nil
}

// adoptModels points the default and coding agent models at one that exists when they had none before, so that adding
// the first model is enough to start.
func (s *Settings) adoptModels(old Settings) {
	if len(s.Models) == 0 {
		return
	}
	unset := func(before, now string) bool {
		_, had := old.Models[before]
		_, has := s.Models[now]
		return !had && !has
	}
	if unset(old.DefaultAlias, s.DefaultAlias) {
		s.DefaultAlias = slices.Min(slices.Collect(maps.Keys(s.Models)))
	}
	if unset(old.CodingAgentModelAlias, s.CodingAgentModelAlias) {
		s.CodingAgentModelAlias = s.DefaultAlias
	}
}

func (s Settings) validate() error {
	for alias, m := range s.Models {
		if !aliasPattern.MatchString(alias) {
			return fmt.Errorf("model alias %q may only use letters, digits, dots, slashes, dashes and underscores", alias)
		}
		// Loading config.yaml expands $NAME, so a literal $ would not survive a restart.
		if strings.TrimSpace(m.Model) == "" || strings.Contains(m.Model, "$") {
			return fmt.Errorf("model alias %q needs a model name without $", alias)
		}
		if m.ContextWindow != 0 && m.ContextWindow < 1024 {
			return fmt.Errorf("context window for %q must be at least 1024 tokens", alias)
		}
	}
	// Without any model yet, the other settings can still be changed.
	if _, ok := s.Models[s.DefaultAlias]; !ok && len(s.Models) > 0 {
		return fmt.Errorf("default model %q is not a configured alias", s.DefaultAlias)
	}
	for i, alias := range s.Fallbacks {
		if _, ok := s.Models[alias]; !ok {
			return fmt.Errorf("fallback model %q is not a configured alias", alias)
		}
		if slices.Contains(s.Fallbacks[:i], alias) {
			return fmt.Errorf("fallback model %q is listed twice", alias)
		}
	}
	if _, ok := s.Models[s.CodingAgentModelAlias]; !ok && len(s.Models) > 0 {
		return fmt.Errorf("coding agent model %q is not a configured alias", s.CodingAgentModelAlias)
	}
	switch s.AutoTitleMode {
	case "start", "completion", "off":
	default:
		return errors.New("auto_title_mode must be start, completion, or off")
	}
	if s.MaxSteps < 1 || s.MaxSteps > 1000 {
		return errors.New("steps per turn must be between 1 and 1000")
	}
	if err := checkStepCheck(s.StepCheck); err != nil {
		return err
	}
	if s.MaxSubagents < 1 || s.MaxSubagents > 100 {
		return errors.New("subagents at the same time must be between 1 and 100")
	}
	if !(s.Threshold >= 0.1 && s.Threshold <= 0.95) {
		return errors.New("compaction threshold must be between 10% and 95%")
	}
	if !(s.KeepRecent >= 0.01 && s.KeepRecent <= 0.4) {
		return errors.New("recent messages to keep must be between 1% and 40% of the context")
	}
	if s.PruneMinBytes < 256 {
		return errors.New("tool results can only be shortened from 256 bytes up")
	}
	for _, r := range s.Approvals {
		if err := r.Validate(); err != nil {
			return err
		}
	}
	if err := checkURL("SearXNG", s.SearXNGURL); err != nil {
		return err
	}
	if err := checkURL("Firecrawl", s.FirecrawlURL); err != nil {
		return err
	}
	return s.Appearance.validate()
}

var (
	hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	stylePattern    = regexp.MustCompile(`^[a-z]{1,20}$`)
)

func (a *AppearanceConfig) validate() error {
	if a == nil {
		return nil
	}
	switch a.Mode {
	case "", "system", "light", "dark":
	default:
		return fmt.Errorf("appearance mode %q must be system, light, or dark", a.Mode)
	}
	switch a.Color {
	case "", "chaski", "system", "picture":
	default:
		if !hexColorPattern.MatchString(a.Color) {
			return fmt.Errorf("appearance color %q must be chaski, system, picture, or a hex color", a.Color)
		}
	}
	if a.Style != "" && !stylePattern.MatchString(a.Style) {
		return fmt.Errorf("appearance style %q is invalid", a.Style)
	}
	switch a.Backdrop {
	case "", "off", "bing", "nasa", "any":
	default:
		return fmt.Errorf("appearance backdrop %q must be off, bing, nasa, or any", a.Backdrop)
	}
	if a.PictureColor != "" && !hexColorPattern.MatchString(a.PictureColor) {
		return fmt.Errorf("appearance picture_color %q must be a hex color", a.PictureColor)
	}
	for _, h := range a.Hidden {
		if strings.Contains(h, "$") {
			return errors.New("appearance hidden items cannot contain $")
		}
	}
	return nil
}

func cloneAppearance(a *AppearanceConfig) *AppearanceConfig {
	if a == nil {
		return nil
	}
	cp := *a
	if a.Hidden != nil {
		cp.Hidden = append([]string{}, a.Hidden...)
	}
	return &cp
}

func appearanceEqual(a, b *AppearanceConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Mode == b.Mode &&
		a.Color == b.Color &&
		a.Style == b.Style &&
		a.Backdrop == b.Backdrop &&
		a.Daily == b.Daily &&
		a.PictureColor == b.PictureColor &&
		slices.Equal(a.Hidden, b.Hidden)
}

func checkURL(name, raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Contains(raw, "$") {
		return fmt.Errorf("%s address must be a plain http or https URL", name)
	}
	return nil
}

// saveSettings writes only the keys that changed, so ${VAR} references behind untouched settings survive.
func (c *Config) saveSettings(old, next Settings, models map[string]ModelConfig) error {
	edits := []struct {
		changed      bool
		section, key string
		value        any
	}{
		{old.DefaultAlias != next.DefaultAlias, "litellm", "default_alias", next.DefaultAlias},
		{!maps.Equal(old.Models, next.Models), "litellm", "models", models},
		{!slices.Equal(old.Fallbacks, next.Fallbacks), "litellm", "fallbacks", next.Fallbacks},
		{old.CodingAgentModelAlias != next.CodingAgentModelAlias, "", "coding_agent_model_alias", next.CodingAgentModelAlias},
		{old.ClaudeCodeGateway != next.ClaudeCodeGateway, "claude_code", "gateway", next.ClaudeCodeGateway},
		{old.CodexGateway != next.CodexGateway, "codex", "gateway", next.CodexGateway},
		{old.AutoTitleMode != next.AutoTitleMode, "sessions", "auto_title_mode", next.AutoTitleMode},
		{old.MaxSteps != next.MaxSteps, "agent", "max_steps", next.MaxSteps},
		// Written along with max_steps, which alone would mean a limit.
		{old.MaxSteps != next.MaxSteps || old.StepCheck != next.StepCheck, "agent", "step_check", next.StepCheck},
		{old.AutoContinue != next.AutoContinue, "agent", "auto_continue", next.AutoContinue},
		{old.MaxSubagents != next.MaxSubagents, "agent", "max_subagents", next.MaxSubagents},
		{old.Threshold != next.Threshold, "compaction", "threshold", next.Threshold},
		{old.KeepRecent != next.KeepRecent, "compaction", "keep_recent", next.KeepRecent},
		{old.PruneMinBytes != next.PruneMinBytes, "compaction", "prune_min_bytes", next.PruneMinBytes},
		{old.SearXNGURL != next.SearXNGURL, "search", "searxng_url", next.SearXNGURL},
		{old.FirecrawlURL != next.FirecrawlURL, "search", "firecrawl_url", next.FirecrawlURL},
		{old.AutoMemory != next.AutoMemory, "memory", "off", !next.AutoMemory},
		{old.SitesEnabled != next.SitesEnabled, "sites", "off", !next.SitesEnabled},
		{old.AutoResume != next.AutoResume, "sessions", "resume_off", !next.AutoResume},
		{old.ShowThinking != next.ShowThinking, "ui", "show_thinking", next.ShowThinking},
		{!appearanceEqual(old.Appearance, next.Appearance), "ui", "appearance", next.Appearance},
		{!slices.Equal(old.Approvals, next.Approvals), "", "approvals", next.Approvals},
	}
	if c.path == "" {
		return errors.New("no config file is loaded")
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("the file is not a YAML mapping")
	}
	changed := false
	for _, e := range edits {
		if !e.changed {
			continue
		}
		changed = true
		var value yaml.Node
		if err := value.Encode(e.value); err != nil {
			return err
		}
		parent := doc.Content[0]
		if e.section != "" {
			parent = child(parent, e.section, yaml.MappingNode)
		}
		target := child(parent, e.key, value.Kind)
		value.LineComment = target.LineComment
		*target = value
	}
	if !changed {
		return nil
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	return replaceFile(c.path, out.Bytes())
}

// replaceFile swaps in new content atomically, keeping the file's permissions and following symlinks.
func replaceFile(path string, data []byte) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(info.Mode().Perm()), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

package config

import (
	"net"
	"net/url"
	"os/exec"
	"strings"
)

// Redact replaces configured secrets in tool output, so reading a config file does not copy them into the
// session log or a model request. It guards against accidents, not against a determined agent.
func (c *Config) Redact(text string) string {
	redact := func(secret string) {
		if len(secret) < 8 {
			return
		}
		text = strings.ReplaceAll(text, secret, "[redacted]")
		if escaped := url.QueryEscape(secret); escaped != secret {
			text = strings.ReplaceAll(text, escaped, "[redacted]")
		}
	}
	for _, secret := range []string{c.Database.DSN, c.LiteLLM.APIKey, c.Server.AuthToken, c.Discord.BotToken, c.Search.FirecrawlAPIKey} {
		redact(secret)
	}
	for _, e := range c.Endpoints() {
		redact(e.APIKey)
	}
	if c.ExtraSecrets != nil {
		for _, secret := range c.ExtraSecrets() {
			redact(secret)
		}
	}
	return text
}

// UnavailableTools maps each built-in tool that cannot work on this machine to the reason.
func (c *Config) UnavailableTools() map[string]string {
	out := map[string]string{}
	if _, err := exec.LookPath(c.Pi.Binary); err != nil {
		out["pi_agent"] = "Pi is not installed (npm install -g @earendil-works/pi-coding-agent)"
	}
	if _, err := exec.LookPath(c.Browser.Binary); err != nil {
		out["browser"] = "agent-browser is not installed (npm install -g agent-browser && agent-browser install)"
	}
	s := c.Settings()
	if s.SearXNGURL == "" {
		out["web_search"] = "No SearXNG address is set"
	}
	if s.FirecrawlURL == "" {
		out["web_read"] = "No Firecrawl address is set"
	}
	return out
}

// Snapshot loads the request header for new sessions, leaving out tools that would only fail.
func (c *Config) Snapshot() (*RequestHeader, error) {
	header, err := LoadSnapshot(c.Workspace.ConfigDir)
	if err != nil {
		return nil, err
	}
	var exclude []string
	for name := range c.UnavailableTools() {
		exclude = append(exclude, name)
	}
	if header, err = header.StripTools(exclude...); err != nil || c.ExtraTools == nil {
		return header, err
	}
	return header.WithTools(c.ExtraTools())
}

// IsLoopback reports whether the server is reachable only from this machine.
func (c *Config) IsLoopback() bool {
	host, _, err := net.SplitHostPort(c.Server.ListenAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

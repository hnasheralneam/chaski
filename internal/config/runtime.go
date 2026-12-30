package config

import (
	"cmp"
	"hash/fnv"
	"net"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type pathCacheEntry struct {
	found   bool
	checked time.Time
}

var (
	pathCacheMu  sync.Mutex
	pathCacheEnv string
	pathCache    = map[string]pathCacheEntry{}
)

const pathCacheTTL = 5 * time.Second

func lookPathCached(binary string) bool {
	if binary == "" {
		return false
	}
	now := time.Now()
	envPath := os.Getenv("PATH")
	pathCacheMu.Lock()
	if envPath != pathCacheEnv {
		pathCacheEnv = envPath
		clear(pathCache)
	} else if e, ok := pathCache[binary]; ok && now.Sub(e.checked) < pathCacheTTL {
		pathCacheMu.Unlock()
		return e.found
	}
	pathCacheMu.Unlock()

	_, err := exec.LookPath(binary)
	found := err == nil

	pathCacheMu.Lock()
	if envPath == pathCacheEnv {
		pathCache[binary] = pathCacheEntry{found: found, checked: now}
	}
	pathCacheMu.Unlock()
	return found
}

// Redact replaces configured secrets in tool output, so reading a config file does not copy them into the
// session log or a model request. It guards against accidents, not against a determined agent.
func (c *Config) Redact(text string) string {
	r := c.redactor()
	if r == nil {
		return text
	}
	return r.Replace(text)
}

// redactor is one pass of replacements for every configured secret, rebuilt only when the set of secrets changes.
func (c *Config) redactor() *strings.Replacer {
	pairs := c.secretPairs()
	h := fnv.New64a()
	for _, p := range pairs {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	sum := h.Sum64()
	c.redactMu.Lock()
	defer c.redactMu.Unlock()
	if c.redactReplacer != nil && c.redactPrint == sum {
		return c.redactReplacer
	}
	var r *strings.Replacer
	if len(pairs) > 0 {
		args := make([]string, 0, len(pairs)*2)
		for _, p := range pairs {
			args = append(args, p, "[redacted]")
		}
		r = strings.NewReplacer(args...)
	}
	c.redactReplacer, c.redactPrint = r, sum
	return r
}

// secretPairs lists the secrets to replace, each with its URL-escaped form when that differs. Secrets shorter than 8
// characters are left alone. Every source of secrets is listed, since the redactor is cached by a fingerprint of it.
func (c *Config) secretPairs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(secret string) {
		if len(secret) < 8 || seen[secret] {
			return
		}
		seen[secret] = true
		out = append(out, secret)
		if escaped := url.QueryEscape(secret); escaped != secret && !seen[escaped] {
			seen[escaped] = true
			out = append(out, escaped)
		}
	}
	discordToken, _ := c.DiscordConfig()
	for _, secret := range []string{c.Database.DSN, c.LiteLLM.APIKey, c.AuthToken(), discordToken, c.Search.FirecrawlAPIKey} {
		add(secret)
	}
	for _, e := range c.Endpoints() {
		add(e.APIKey)
	}
	for _, secret := range c.credentialSecrets() {
		add(secret)
	}
	if c.ExtraSecrets != nil {
		for _, secret := range c.ExtraSecrets() {
			add(secret)
		}
	}
	// The replacer prefers earlier entries, so a longer secret comes before one that it starts with. The order is also
	// deterministic, so redactor() does not rebuild strings.Replacer on map iteration order.
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b)) })
	return out
}

// UnavailableTools maps each built-in tool that cannot work on this machine to the reason.
func (c *Config) UnavailableTools() map[string]string {
	out := map[string]string{}
	if len(c.InstalledHarnesses()) == 0 {
		out["coding_agent"] = "Install Pi, Claude Code, Codex, Mistral Vibe or OpenCode"
	}
	if !lookPathCached(c.Browser.Binary) {
		out["browser"] = "agent-browser is not installed (npm install -g agent-browser && agent-browser install)"
	}
	if !c.SitesEnabled() {
		const reason = "Sites are disabled in Settings"
		for _, name := range []string{"site_publish", "site_list", "site_versions", "site_delete"} {
			out[name] = reason
		}
	}
	return out
}

// memoHeader is a snapshot kept while the inputs it was built from stay the same.
type memoHeader struct {
	key    string
	header *RequestHeader
}

// Snapshot loads the request header for new sessions, leaving out tools that would only fail. The last one is kept
// while its inputs are unchanged, because building one canonicalises and hashes every tool schema.
func (c *Config) Snapshot() (*RequestHeader, error) {
	base, err := LoadSnapshot(c.Workspace.ConfigDir)
	if err != nil {
		return nil, err
	}
	unavailable := c.UnavailableTools()
	exclude := make([]string, 0, len(unavailable))
	for name := range unavailable {
		exclude = append(exclude, name)
	}
	sort.Strings(exclude)
	var extra []ToolSpec
	extraKey := ""
	if c.ExtraTools != nil {
		extra = c.ExtraTools()
		raw, err := CanonicalJSON(extra)
		if err != nil {
			return nil, err
		}
		extraKey = string(raw)
	}
	key := base.HeaderHash + "\x00" + strings.Join(exclude, ",") + "\x00" + extraKey

	c.snapshotMu.Lock()
	if m := c.snapshot; m.header != nil && m.key == key {
		c.snapshotMu.Unlock()
		return m.header.copy(), nil
	}
	c.snapshotMu.Unlock()

	header, err := base.StripTools(exclude...)
	if err != nil {
		return nil, err
	}
	if c.ExtraTools != nil {
		if header, err = header.WithTools(extra); err != nil {
			return nil, err
		}
	}
	c.snapshotMu.Lock()
	c.snapshot = memoHeader{key: key, header: header.copy()}
	c.snapshotMu.Unlock()
	return header, nil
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

// HarnessBinary returns an empty string for unknown harnesses.
func (c *Config) HarnessBinary(name string) string {
	switch name {
	case "pi":
		return c.Pi.Binary
	case "claude_code":
		return c.ClaudeCode.Binary
	case "codex":
		return c.Codex.Binary
	case "vibe":
		return c.Vibe.Binary
	case "opencode":
		return c.OpenCode.Binary
	}
	return ""
}

// InstalledHarnesses lists CLIs visible on the server PATH.
func (c *Config) InstalledHarnesses() []string {
	names := []string{}
	for _, name := range []string{"pi", "claude_code", "codex", "vibe", "opencode"} {
		if lookPathCached(c.HarnessBinary(name)) {
			names = append(names, name)
		}
	}
	return names
}

func (s Settings) GatewayEnabled(name string) bool {
	return name == "claude_code" && s.ClaudeCodeGateway || name == "codex" && s.CodexGateway
}

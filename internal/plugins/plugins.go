package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"chaski/internal/config"
	"chaski/internal/store"
)

// Manifest is the plugin.json file inside $CHASKI_HOME/plugins/<id>/.
type Manifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version,omitempty"` // MAJOR.MINOR.PATCH; official plugins must have one
	Icon        string   `json:"icon,omitempty"`
	Nav         string   `json:"nav,omitempty"`
	UI          string   `json:"ui,omitempty"`
	Env         []string `json:"env,omitempty"`
	// Opens lists the file extensions, such as ".pdf", that the plugin's page shows beside a chat.
	Opens []string `json:"opens,omitempty"`
	// Panel says that the plugin's page can also be opened beside a chat, by the user or by a tool whose spec has panel.
	Panel bool `json:"panel,omitempty"`

	// MCP and Network need the user's approval; see access.go.
	MCP     *MCPRequest `json:"mcp,omitempty"`
	Network []string    `json:"network,omitempty"`
}

type loaded struct {
	id         string
	dir        string
	manifest   Manifest
	uiPath     string
	skillPath  string
	tools      []config.ToolSpec
	approvals  []config.ApprovalRule
	env        map[string]string
	access     access
	missingEnv []string
	err        string
}

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	extPattern      = regexp.MustCompile(`^\.[a-z0-9]{1,10}(\.[a-z0-9]{1,10})?$`)
	toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// ErrNotFound is returned for a plugin, page, or action that does not exist or is turned off.
var ErrNotFound = errors.New("is not available")

// Manager discovers and serves directory-based plugins under $CHASKI_HOME/plugins/.
type Manager struct {
	configDir string
	dir       string
	// OnChange is called after the plugins on disk, or which of them are on, have changed.
	OnChange func()

	// Optional overrides for the official plugin catalog source.
	CatalogRepo string
	CatalogRef  string
	CatalogPath string
	CatalogURL  string
	HTTPClient  *http.Client

	// NoNetwork refuses every page the network, whatever was approved.
	NoNetwork bool
	// APIURL is Chaski's local HTTP base URL, passed to plugins as CHASKI_API_URL.
	APIURL string
	// MCPState reports on the MCP server of a plugin.
	MCPState func(id string) (state, problem string)

	scan      sync.Mutex // held while reading or writing the files, so a slow scan cannot undo a newer one
	lastStamp string     // fingerprint of the files, guarded by scan; empty makes the next reload read everything

	catalogMu sync.Mutex
	catalog   *catalogCache

	preinstalling sync.Mutex
	attempts      map[string]attempt // failed ones, guarded by preinstalling

	mu      sync.RWMutex
	plugins map[string]*loaded
	state   state
	seen    []byte // what OnChange last reported
}

// New loads the plugins. The manager is usable after an error, with no plugins until a later scan succeeds.
func New(configDir string) (*Manager, error) {
	m := &Manager{configDir: configDir, dir: filepath.Join(configDir, "plugins")}
	return m, m.Reload()
}

// Reload rescans $CHASKI_HOME/plugins/ and state.json. On an error the plugins stay as they were.
func (m *Manager) Reload() error {
	m.scan.Lock()
	changed, err := m.reload()
	m.scan.Unlock()
	if changed && m.OnChange != nil {
		m.OnChange()
	}
	return err
}

func (m *Manager) reload() (changed bool, err error) {
	stamp, entries, err := m.diskStamp()
	if err != nil {
		return false, err
	}
	if stamp != "" && stamp == m.lastStamp {
		return false, nil
	}
	state, err := loadState(m.statePath())
	if err != nil {
		return false, err
	}
	dotEnv, err := config.ReadDotEnv(filepath.Join(m.configDir, ".env"))
	if err != nil {
		return false, fmt.Errorf("read .env: %w", err)
	}
	next := make(map[string]*loaded)
	for _, e := range entries {
		id, dir := e.Name(), filepath.Join(m.dir, e.Name())
		if strings.HasPrefix(id, ".") {
			continue
		}
		// Following links lets a plugin live in its own repository.
		if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err == nil {
			next[id] = loadPlugin(id, dir, dotEnv)
		}
	}
	changed = m.set(next, state)
	// The stamp from before the load: a file edited while it ran differs from it and is read by the next reload.
	m.lastStamp = stamp
	return changed, nil
}

func appendFileStamp(b *strings.Builder, path string) {
	info, err := os.Stat(path)
	if err != nil {
		b.WriteString(";-")
		return
	}
	b.WriteByte(';')
	b.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
	b.WriteByte(':')
	b.WriteString(strconv.FormatInt(info.Size(), 10))
}

func (m *Manager) diskStamp() (string, []os.DirEntry, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", nil, err
	}
	var b strings.Builder
	appendFileStamp(&b, m.statePath())
	appendFileStamp(&b, filepath.Join(m.configDir, ".env"))
	for _, e := range entries {
		id := e.Name()
		if strings.HasPrefix(id, ".") {
			continue
		}
		dir := filepath.Join(m.dir, id)
		b.WriteByte('|')
		b.WriteString(id)
		appendFileStamp(&b, filepath.Join(dir, "plugin.json"))
		appendFileStamp(&b, filepath.Join(dir, "skill.md"))
		appendFileStamp(&b, filepath.Join(dir, "approvals.yaml"))
		appendFileStamp(&b, filepath.Join(dir, "ui", "index.html"))
		if toolEntries, err := os.ReadDir(filepath.Join(dir, "tools")); err == nil {
			for _, te := range toolEntries {
				if te.IsDir() || !strings.HasSuffix(te.Name(), ".json") {
					continue
				}
				b.WriteByte(',')
				b.WriteString(te.Name())
				appendFileStamp(&b, filepath.Join(dir, "tools", te.Name()))
			}
		}
	}
	m.mu.RLock()
	for _, id := range slices.Sorted(maps.Keys(m.plugins)) {
		p := m.plugins[id]
		for _, k := range p.manifest.Env {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			b.WriteByte('$')
			b.WriteString(k)
			b.WriteByte('=')
			b.WriteString(config.Getenv(k))
		}
		if p.uiPath != "" {
			appendFileStamp(&b, p.uiPath)
		}
	}
	m.mu.RUnlock()
	return b.String(), entries, nil
}

func (m *Manager) set(plugins map[string]*loaded, state state) (changed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plugins, m.state = plugins, state
	// The servers are included for their headers, which a summary leaves out.
	servers := map[string]map[string]string{}
	for id, p := range plugins {
		servers[id] = p.access.headers
	}
	seen, _ := json.Marshal([]any{m.summariesLocked(nil), servers})
	changed = !bytes.Equal(seen, m.seen)
	m.seen = seen
	return changed
}

func (m *Manager) statePath() string { return filepath.Join(m.dir, "state.json") }

// SetEnabled enables or disables a plugin and persists state.json.
func (m *Manager) SetEnabled(id string, enabled bool) error {
	return m.Update(id, &enabled, nil)
}

// Update turns a plugin on or off and records what the user approved for it. What is nil stays as it is.
func (m *Manager) Update(id string, enabled *bool, approve *Grant) error {
	m.scan.Lock()
	changed, err := m.reload()
	if err == nil {
		var updated bool
		updated, err = m.update(id, enabled, approve)
		changed = changed || updated
	}
	m.scan.Unlock()
	if changed && m.OnChange != nil {
		m.OnChange()
	}
	return err
}

func (m *Manager) update(id string, enabled *bool, approve *Grant) (changed bool, err error) {
	m.mu.RLock()
	plugins, next := m.plugins, m.state.clone()
	m.mu.RUnlock()
	p, ok := plugins[id]
	if !ok {
		return false, fmt.Errorf("plugin %q %w", id, ErrNotFound)
	}
	if approve != nil {
		if err := p.access.covers(*approve); err != nil {
			return false, err
		}
		next.approved[id] = *approve
		if approve.empty() {
			delete(next.approved, id)
		}
	}
	if enabled != nil {
		if next.disabled[id] = !*enabled; *enabled {
			delete(next.disabled, id)
		}
	}
	if err := saveState(m.statePath(), next); err != nil {
		return false, err
	}
	m.lastStamp = ""
	return m.set(plugins, next), nil
}

// Tools returns model-visible tools (excluding ui_only actions) from all enabled plugins.
func (m *Manager) Tools() []config.ToolSpec {
	m.rescan()
	var out []config.ToolSpec
	for _, p := range m.enabled() {
		for _, t := range p.tools {
			if !t.UIOnly {
				out = append(out, t)
			}
		}
	}
	return out
}

// Approvals returns the enabled plugins' rules for a tool. A plugin may ask about or deny any call, but allow only
// its own tools.
func (m *Manager) Approvals(spec config.ToolSpec) []config.ApprovalRule {
	var out []config.ApprovalRule
	for _, p := range m.enabled() {
		for _, r := range p.approvals {
			if r.Action != config.ActionAllow || spec.PluginID == p.id {
				out = append(out, r)
			}
		}
	}
	return out
}

// ContextLine returns a compact per-turn context line listing enabled plugins that provide a skill.md.
func (m *Manager) ContextLine() string {
	m.rescan()
	var parts []string
	for _, p := range m.enabled() {
		if p.skillPath == "" {
			continue
		}
		about := "skill: " + p.skillPath
		if desc := strings.Join(strings.Fields(p.manifest.Description), " "); desc != "" {
			about = store.Truncate(desc, 200) + "; " + about
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", p.id, about))
	}
	if len(parts) == 0 {
		return ""
	}
	return "[Plugins: " + strings.Join(parts, " | ") + "]"
}

// UIHTML returns the page of an enabled plugin that has one, and the addresses it may connect to.
func (m *Manager) UIHTML(id string) (name, html string, network []string, err error) {
	m.rescan()
	p, err := m.find(id)
	if err != nil {
		return "", "", nil, err
	}
	if p.uiPath == "" {
		return "", "", nil, fmt.Errorf("page of plugin %q %w", id, ErrNotFound)
	}
	raw, err := os.ReadFile(p.uiPath)
	m.mu.RLock()
	defer m.mu.RUnlock()
	return p.manifest.Name, string(raw), m.grantedLocked(p).Network, err
}

// Action looks up a tool or ui_only action of an enabled plugin and returns its spec and variables.
func (m *Manager) Action(id, action string) (config.ToolSpec, []string, error) {
	m.rescan()
	p, err := m.find(id)
	if err != nil {
		return config.ToolSpec{}, nil, err
	}
	i := slices.IndexFunc(p.tools, func(t config.ToolSpec) bool { return t.Name == action })
	if i < 0 {
		return config.ToolSpec{}, nil, fmt.Errorf("action %q of plugin %q %w", action, id, ErrNotFound)
	}
	return p.tools[i], m.environ(p), nil
}

// Info returns an enabled plugin's description and skill.md path for on-demand tool discovery.
func (m *Manager) Info(id string) (description, skillPath string) {
	p, err := m.find(id)
	if err != nil {
		return "", ""
	}
	return p.manifest.Description, p.skillPath
}

// EnvFor returns the variables for a plugin's tool calls. Sessions keep their tools, so one may call a plugin that
// has since been turned off or removed.
func (m *Manager) EnvFor(id string) ([]string, error) {
	p, err := m.find(id)
	if err != nil {
		return nil, err
	}
	return m.environ(p), nil
}

// Secrets returns the secret-like values plugins declare, for redaction. Turning a plugin off does not make its
// secrets public, so those count too.
func (m *Manager) Secrets() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for _, p := range m.plugins {
		for k, v := range p.env {
			if config.IsSecretName(k) {
				out = append(out, v)
			}
		}
		out = append(out, p.access.secrets...)
	}
	return out
}

// rescan picks up edits made since the last call. When that fails the known plugins stay in use.
func (m *Manager) rescan() {
	if err := m.Reload(); err != nil {
		log.Printf("plugins: %v", err)
	}
}

func (m *Manager) on(p *loaded) bool { return !m.state.disabled[p.id] && p.err == "" }

func (m *Manager) find(id string) (*loaded, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.plugins[id]
	switch {
	case !ok:
		return nil, fmt.Errorf("plugin %q %w", id, ErrNotFound)
	case p.err != "":
		return nil, fmt.Errorf("plugin %q %w: %s", id, ErrNotFound, p.err)
	case m.state.disabled[id]:
		return nil, fmt.Errorf("plugin %q %w: it is turned off", id, ErrNotFound)
	}
	return p, nil
}

// enabled returns the plugins that are on, by ID.
func (m *Manager) enabled() []*loaded {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*loaded
	for _, id := range slices.Sorted(maps.Keys(m.plugins)) {
		if p := m.plugins[id]; m.on(p) {
			out = append(out, p)
		}
	}
	return out
}

func (m *Manager) environ(p *loaded) []string {
	stateDir := filepath.Join(p.dir, "state")
	_ = os.MkdirAll(stateDir, 0o755)
	env := []string{"CHASKI_PLUGIN_DIR=" + p.dir, "CHASKI_PLUGIN_STATE_DIR=" + stateDir}
	if m.APIURL != "" {
		env = append(env, "CHASKI_API_URL="+m.APIURL)
	}
	for k, v := range p.env {
		env = append(env, k+"="+v)
	}
	return env
}

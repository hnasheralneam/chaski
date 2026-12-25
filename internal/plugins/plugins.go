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
	"strings"
	"sync"

	"chaski/internal/config"
	"chaski/internal/store"
)

// Manifest is the plugin.json file inside $CHASKI_HOME/plugins/<id>/.
type Manifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Icon        string   `json:"icon,omitempty"`
	Nav         string   `json:"nav,omitempty"`
	UI          string   `json:"ui,omitempty"`
	Env         []string `json:"env,omitempty"`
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
	missingEnv []string
	err        string
}

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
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

	scan sync.Mutex // held while reading or writing the files, so a slow scan cannot undo a newer one

	catalogMu sync.Mutex
	catalog   *catalogCache

	mu       sync.RWMutex
	plugins  map[string]*loaded
	disabled map[string]bool
	seen     []byte // the summaries OnChange last reported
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
	disabled, err := loadState(m.statePath())
	if err != nil {
		return false, err
	}
	dotEnv, err := config.ReadDotEnv(filepath.Join(m.configDir, ".env"))
	if err != nil {
		return false, fmt.Errorf("read .env: %w", err)
	}
	entries, err := os.ReadDir(m.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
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
	return m.set(next, disabled), nil
}

func (m *Manager) set(plugins map[string]*loaded, disabled map[string]bool) (changed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plugins, m.disabled = plugins, disabled
	seen, _ := json.Marshal(m.summariesLocked(nil))
	changed = !bytes.Equal(seen, m.seen)
	m.seen = seen
	return changed
}

func (m *Manager) statePath() string { return filepath.Join(m.dir, "state.json") }

// SetEnabled enables or disables a plugin and persists state.json.
func (m *Manager) SetEnabled(id string, enabled bool) error {
	m.scan.Lock()
	changed, err := m.reload()
	if err == nil {
		var toggled bool
		toggled, err = m.setEnabled(id, enabled)
		changed = changed || toggled
	}
	m.scan.Unlock()
	if changed && m.OnChange != nil {
		m.OnChange()
	}
	return err
}

func (m *Manager) setEnabled(id string, enabled bool) (changed bool, err error) {
	m.mu.RLock()
	plugins, disabled := m.plugins, maps.Clone(m.disabled)
	m.mu.RUnlock()
	if _, ok := plugins[id]; !ok {
		return false, fmt.Errorf("plugin %q %w", id, ErrNotFound)
	}
	if enabled {
		delete(disabled, id)
	} else {
		disabled[id] = true
	}
	if err := saveState(m.statePath(), slices.Sorted(maps.Keys(disabled))); err != nil {
		return false, err
	}
	return m.set(plugins, disabled), nil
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

// UIHTML returns the page of an enabled plugin that has one.
func (m *Manager) UIHTML(id string) (name, html string, err error) {
	m.rescan()
	p, err := m.find(id)
	if err != nil {
		return "", "", err
	}
	if p.uiPath == "" {
		return "", "", fmt.Errorf("page of plugin %q %w", id, ErrNotFound)
	}
	raw, err := os.ReadFile(p.uiPath)
	return p.manifest.Name, string(raw), err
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
	return p.tools[i], p.environ(), nil
}

// EnvFor returns the variables for a plugin's tool calls. Sessions keep their tools, so one may call a plugin that
// has since been turned off or removed.
func (m *Manager) EnvFor(id string) ([]string, error) {
	p, err := m.find(id)
	if err != nil {
		return nil, err
	}
	return p.environ(), nil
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
	}
	return out
}

// rescan picks up edits made since the last call. When that fails the known plugins stay in use.
func (m *Manager) rescan() {
	if err := m.Reload(); err != nil {
		log.Printf("plugins: %v", err)
	}
}

func (m *Manager) on(p *loaded) bool { return !m.disabled[p.id] && p.err == "" }

func (m *Manager) find(id string) (*loaded, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.plugins[id]
	switch {
	case !ok:
		return nil, fmt.Errorf("plugin %q %w", id, ErrNotFound)
	case p.err != "":
		return nil, fmt.Errorf("plugin %q %w: %s", id, ErrNotFound, p.err)
	case m.disabled[id]:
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

func (p *loaded) environ() []string {
	stateDir := filepath.Join(p.dir, "state")
	_ = os.MkdirAll(stateDir, 0o755)
	env := []string{"CHASKI_PLUGIN_DIR=" + p.dir, "CHASKI_PLUGIN_STATE_DIR=" + stateDir}
	for k, v := range p.env {
		env = append(env, k+"="+v)
	}
	return env
}

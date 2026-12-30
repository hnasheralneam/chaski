package plugins

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"chaski/internal/config"
)

// Summary is the API representation of a discovered plugin.
type Summary struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version,omitempty"`
	Icon        string   `json:"icon"`
	Nav         string   `json:"nav"`
	HasUI       bool     `json:"has_ui"`
	HasSkill    bool     `json:"has_skill"`
	Opens       []string `json:"opens"`
	Panel       bool     `json:"panel"`
	Enabled     bool     `json:"enabled"`
	Tools       []string `json:"tools"`
	Actions     []string `json:"actions"`
	Env         []string `json:"env"`
	MissingEnv  []string `json:"missing_env"`
	Warning     string   `json:"warning,omitempty"`
	Access      *Access  `json:"access,omitempty"` // nil when it asks for nothing
	Error       string   `json:"error,omitempty"`
}

// List rescans and returns all discovered plugins sorted by ID.
func (m *Manager) List() ([]Summary, error) {
	if err := m.Reload(); err != nil {
		return nil, err
	}
	taken := map[string]string{}
	if core, err := config.LoadSnapshot(m.configDir); err == nil {
		for _, t := range core.Tools {
			taken[t.Name] = "tools/"
		}
	}
	m.mu.RLock()
	list := m.summariesLocked(taken)
	m.mu.RUnlock()
	for _, s := range list {
		if s.Access != nil && s.Enabled && s.Access.Approved.MCP != "" && m.MCPState != nil {
			s.Access.MCPState, s.Access.MCPProblem = m.MCPState(s.ID)
		}
	}
	return list, nil
}

// Opens returns the extensions of the files that the enabled plugins show beside a chat.
func (m *Manager) Opens() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var exts []string
	for _, p := range m.plugins {
		if m.on(p) {
			exts = append(exts, p.manifest.Opens...)
		}
	}
	return exts
}

// summariesLocked describes every plugin. taken maps the tool names in use to who has them.
func (m *Manager) summariesLocked(taken map[string]string) []Summary {
	out := make([]Summary, 0, len(m.plugins))
	for _, id := range slices.Sorted(maps.Keys(m.plugins)) {
		p := m.plugins[id]
		s := Summary{
			ID:          p.id,
			Name:        p.manifest.Name,
			Description: p.manifest.Description,
			Version:     p.manifest.Version,
			Icon:        p.manifest.Icon,
			Nav:         p.manifest.Nav,
			HasUI:       p.uiPath != "",
			HasSkill:    p.skillPath != "",
			Opens:       append([]string{}, p.manifest.Opens...),
			Panel:       p.manifest.Panel,
			Enabled:     m.on(p),
			Tools:       []string{},
			Actions:     []string{},
			Env:         append([]string{}, p.manifest.Env...),
			MissingEnv:  append([]string{}, p.missingEnv...),
			Error:       p.err,
			Access:      m.accessLocked(p),
		}
		var hidden []string
		for _, t := range p.tools {
			if t.UIOnly {
				s.Actions = append(s.Actions, t.Name)
				continue
			}
			s.Tools = append(s.Tools, t.Name)
			if owner, dup := taken[t.Name]; dup && s.Enabled {
				hidden = append(hidden, fmt.Sprintf("%s (already in %s)", t.Name, owner))
			} else if s.Enabled && taken != nil {
				taken[t.Name] = id
			}
		}
		if len(hidden) > 0 {
			s.Warning = "The agent cannot see these tools, because their names are taken: " + strings.Join(hidden, ", ")
		}
		out = append(out, s)
	}
	return out
}

package plugins

import (
	"context"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// UpdatedPlugin reports an official plugin that was automatically updated.
type UpdatedPlugin struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}

// autoUpdateEnabled reports whether background updates of installed official plugins are allowed.
func autoUpdateEnabled() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("CHASKI_UPDATE_CHECKS")), "no") {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("CHASKI_PLUGIN_AUTO_UPDATE")), "no") {
		return false
	}
	return true
}

// accessExpanded reports whether next asks for any MCP, network, or env access that current does not already declare.
func accessExpanded(current, next Manifest) bool {
	if next.MCP != nil {
		if current.MCP == nil || strings.TrimSpace(next.MCP.URL) != strings.TrimSpace(current.MCP.URL) {
			return true
		}
		if !maps.Equal(current.MCP.Headers, next.MCP.Headers) {
			return true
		}
	}
	oldNet := make(map[string]bool, len(current.Network))
	for _, n := range current.Network {
		oldNet[strings.ToLower(strings.TrimSpace(n))] = true
	}
	for _, n := range next.Network {
		if !oldNet[strings.ToLower(strings.TrimSpace(n))] {
			return true
		}
	}
	oldEnv := make(map[string]bool, len(current.Env))
	for _, e := range current.Env {
		oldEnv[strings.TrimSpace(e)] = true
	}
	for _, e := range next.Env {
		if !oldEnv[strings.TrimSpace(e)] {
			return true
		}
	}
	return false
}

// AutoUpdate checks installed official plugins and updates those whose permissions have not expanded.
func (m *Manager) AutoUpdate(ctx context.Context) ([]UpdatedPlugin, error) {
	if !autoUpdateEnabled() {
		return nil, nil
	}
	m.mu.RLock()
	installed := make(map[string]Manifest, len(m.plugins))
	for id, p := range m.plugins {
		installed[id] = p.manifest
	}
	m.mu.RUnlock()
	if len(installed) == 0 {
		return nil, nil
	}

	res, err := m.catalogWithin(ctx, updateCheckTTL)
	if err != nil {
		return nil, err
	}
	_, _, subpath, url := m.catalogSource()

	var updated []UpdatedPlugin
	var anyChanged bool
	for _, entry := range res.Plugins {
		if !entry.Installed || !entry.UpdateAvailable {
			continue
		}
		cur, ok := installed[entry.ID]
		if !ok {
			continue
		}
		stageDir, err := os.MkdirTemp(m.dir, ".autoupdate-"+entry.ID+"-*")
		if err != nil {
			log.Printf("plugins: auto-update %s stage error: %v", entry.ID, err)
			continue
		}
		err = m.extractPlugin(ctx, url, subpath, entry.ID, stageDir)
		if err != nil {
			os.RemoveAll(stageDir)
			log.Printf("plugins: auto-update %s download error: %v", entry.ID, err)
			continue
		}
		check := loadPlugin(entry.ID, stageDir, nil)
		if check.err != "" {
			os.RemoveAll(stageDir)
			log.Printf("plugins: auto-update %s invalid: %s", entry.ID, check.err)
			continue
		}
		if accessExpanded(cur, check.manifest) {
			os.RemoveAll(stageDir)
			log.Printf("plugins: skipping auto-update for %s (%s -> %s): permissions expanded", entry.ID, cur.Version, check.manifest.Version)
			continue
		}
		m.scan.Lock()
		changed, err := m.swapInstalled(entry.ID, stageDir)
		m.scan.Unlock()
		os.RemoveAll(stageDir)
		if err != nil {
			log.Printf("plugins: auto-update %s swap error: %v", entry.ID, err)
			continue
		}
		if changed {
			anyChanged = true
			updated = append(updated, UpdatedPlugin{ID: entry.ID, From: cur.Version, To: check.manifest.Version})
			log.Printf("plugins: auto-updated %s from %s to %s", entry.ID, cur.Version, check.manifest.Version)
		}
	}
	if anyChanged && m.OnChange != nil {
		m.OnChange()
	}
	slices.SortFunc(updated, func(a, b UpdatedPlugin) int { return strings.Compare(a.ID, b.ID) })
	return updated, nil
}

// StartAutoUpdate runs AutoUpdate shortly after startup and periodically thereafter until ctx is done.
func (m *Manager) StartAutoUpdate(ctx context.Context) {
	if !autoUpdateEnabled() {
		return
	}
	go func() {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				if _, err := m.AutoUpdate(ctx); err != nil {
					log.Printf("plugins: auto-update check failed: %v", err)
				}
				timer.Reset(updateCheckTTL)
			}
		}
	}()
}

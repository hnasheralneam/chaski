package plugins

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"
)

const (
	preinstallRetry    = time.Minute
	preinstallMaxRetry = time.Hour
)

// attempt says when an installation that failed is tried again.
type attempt struct {
	wait time.Duration
	next time.Time
}

// Preinstall installs the official plugins an organization chose for its users, each of them once: a plugin the user
// removes later stays away, and one that is already there is left as it is. It approves nothing, so what a plugin asks
// to reach is still up to the user. A failed installation is tried again by a later call, after a growing pause because
// each try downloads the whole catalog. A call made while another one is at work does nothing.
func (m *Manager) Preinstall(ctx context.Context, ids []string) {
	if len(ids) == 0 || !m.preinstalling.TryLock() {
		return
	}
	defer m.preinstalling.Unlock()
	if err := m.Reload(); err != nil {
		return // without state.json there is no telling what the user removed
	}
	for _, id := range ids {
		m.mu.RLock()
		done := m.state.preinstalled[id]
		m.mu.RUnlock()
		last := m.attempts[id]
		if done || time.Now().Before(last.next) {
			continue
		}
		err := m.preinstall(ctx, id)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			delete(m.attempts, id)
			continue
		}
		wait := min(max(2*last.wait, preinstallRetry), preinstallMaxRetry)
		if m.attempts == nil {
			m.attempts = map[string]attempt{}
		}
		m.attempts[id] = attempt{wait: wait, next: time.Now().Add(wait)}
		log.Printf("install plugin %q for the organization (trying again in %s): %v", id, wait, err)
	}
}

func (m *Manager) preinstall(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return ErrInvalidID
	}
	if _, err := os.Lstat(filepath.Join(m.dir, id)); err != nil {
		if err := m.InstallOfficial(ctx, id); err != nil {
			return err
		}
		log.Printf("installed plugin %q for the organization", id)
	}
	m.scan.Lock()
	defer m.scan.Unlock()
	state, err := loadState(m.statePath())
	if err != nil {
		return err
	}
	state.preinstalled[id] = true
	if err := saveState(m.statePath(), state); err != nil {
		return err
	}
	_, err = m.reload() // which plugins there are has not changed, so there is nothing to announce
	return err
}

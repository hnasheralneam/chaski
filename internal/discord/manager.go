package discord

import (
	"context"
	"sync"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/store"
)

// Status describes the live Discord bridge state.
type Status struct {
	Connected   bool
	BotUsername string
	ChannelID   string
	Error       string
}

// Manager owns the active Discord bridge so credentials can be connected, updated, or disconnected live.
type Manager struct {
	parent context.Context
	cfg    *config.Config
	store  *store.Store
	agent  *agent.Manager
	blobs  *blobs.Store

	mu     sync.Mutex
	bridge *Bridge
	cancel context.CancelFunc
	status Status
}

func NewManager(parent context.Context, cfg *config.Config, st *store.Store, mgr *agent.Manager, bl *blobs.Store) *Manager {
	return &Manager{
		parent: parent,
		cfg:    cfg,
		store:  st,
		agent:  mgr,
		blobs:  bl,
	}
}

// Start connects the bridge if credentials are already configured.
func (m *Manager) Start() error {
	tok, ch := m.cfg.DiscordConfig()
	if tok == "" || ch == "" {
		return nil
	}
	return m.Apply(tok, ch)
}

// Apply connects a new bridge with the given credentials, or disconnects when empty.
func (m *Manager) Apply(botToken, channelID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if botToken == "" && channelID == "" {
		m.stopLocked()
		m.status = Status{}
		return nil
	}

	b, err := NewWithCredentials(m.cfg, m.store, m.agent, m.blobs, botToken, channelID)
	if err != nil {
		m.status.Error = err.Error()
		return err
	}
	ctx, cancel := context.WithCancel(m.parent)
	if err := b.Start(ctx); err != nil {
		cancel()
		m.status.Error = err.Error()
		return err
	}

	// Only replace the previous bridge once the new connection is up.
	m.stopLocked()
	m.bridge = b
	m.cancel = cancel
	m.status = Status{
		Connected:   true,
		BotUsername: b.BotUsername(),
		ChannelID:   channelID,
	}
	return nil
}

// Stop disconnects any active bridge.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
	m.status = Status{}
}

func (m *Manager) stopLocked() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.bridge = nil
}

// Status returns the current bridge connection status.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.status
	if m.bridge != nil && st.BotUsername == "" {
		st.BotUsername = m.bridge.BotUsername()
	}
	return st
}

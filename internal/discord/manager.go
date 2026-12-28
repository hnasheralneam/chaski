package discord

import (
	"context"
	"log"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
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

	// apply is held while a bridge is being replaced, so that two changes cannot each start one. mu guards the three
	// fields below and is never held while Discord is being contacted, since Status must not wait for that.
	apply sync.Mutex
	mu    sync.Mutex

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

// Start connects the bridge if credentials are already configured. A failure is reported and tried again later, with
// the credentials that are set by then.
func (m *Manager) Start() error {
	_, err := m.startIfOff()
	if err != nil {
		go m.keepStarting()
	}
	return err
}

// startIfOff connects the bridge unless one is running or no credentials are set. off tells whether to try again.
func (m *Manager) startIfOff() (off bool, err error) {
	m.apply.Lock()
	defer m.apply.Unlock()
	m.mu.Lock()
	running := m.bridge != nil
	m.mu.Unlock()
	tok, ch := m.cfg.DiscordConfig()
	if running || tok == "" || ch == "" {
		return false, nil
	}
	err = m.applyLocked(tok, ch)
	return err != nil, err
}

func (m *Manager) keepStarting() {
	const longest = 10 * time.Minute
	for wait := 30 * time.Second; ; wait = min(wait*2, longest) {
		select {
		case <-m.parent.Done():
			return
		case <-time.After(wait):
		}
		if off, err := m.startIfOff(); !off {
			return
		} else {
			log.Printf("start discord: %v", err)
		}
	}
}

// Apply connects a new bridge with the given credentials, or disconnects when empty.
func (m *Manager) Apply(botToken, channelID string) error {
	m.apply.Lock()
	defer m.apply.Unlock()
	return m.applyLocked(botToken, channelID)
}

func (m *Manager) applyLocked(botToken, channelID string) error {

	if botToken == "" && channelID == "" {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.stopLocked()
		m.status = Status{}
		return nil
	}

	b, err := NewWithCredentials(m.cfg, m.store, m.agent, m.blobs, botToken, channelID)
	if err != nil {
		m.report(err)
		return err
	}
	ctx, cancel := context.WithCancel(m.parent)
	if err := b.Start(ctx); err != nil {
		cancel()
		m.report(err)
		return err
	}

	// Only replace the previous bridge once the new connection is up.
	m.mu.Lock()
	defer m.mu.Unlock()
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

// report records why a change found no new bridge. The one in use stays as it is.
func (m *Manager) report(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status.Error = err.Error()
}

// Stop disconnects any active bridge, once a change that is still connecting one is through.
func (m *Manager) Stop() {
	m.apply.Lock()
	defer m.apply.Unlock()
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

// Notify posts text to the session's Discord thread if it has one, or else to the configured channel.
// It reports false when Discord is not connected.
func (m *Manager) Notify(ctx context.Context, sessionID *uuid.UUID, text string) (bool, error) {
	m.mu.Lock()
	b := m.bridge
	m.mu.Unlock()
	if b == nil {
		return false, nil
	}
	return true, b.Notify(ctx, sessionID, text)
}

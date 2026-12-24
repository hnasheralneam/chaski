package agent

import (
	"context"
	"sync"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/tools"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

type StreamEvent struct {
	Type      string          `json:"type"`
	SessionID string          `json:"session_id"`
	Seq       int64           `json:"seq,omitempty"`
	Delta     string          `json:"delta,omitempty"`
	ToolName  string          `json:"tool_name,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Status    string          `json:"status,omitempty"`
	Queue     []QueuedMessage `json:"queue,omitempty"`
	Data      any             `json:"data,omitempty"`
}

type QueuedMessage struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Source string `json:"source"`
}

type Compactor interface {
	MaybeCompact(ctx context.Context, sess *store.Session) (bool, error)
	RepairOverflow(ctx context.Context, sess *store.Session) (bool, error)
	CompactManual(ctx context.Context, sess *store.Session) (bool, error)
}

type Manager struct {
	cfg       *config.Config
	store     *store.Store
	llm       *llm.Client
	tools     *tools.Registry
	wiki      *wiki.Manager
	compactor Compactor

	mu     sync.Mutex
	actors map[uuid.UUID]*SessionActor

	subMu sync.RWMutex
	subs  map[chan StreamEvent]struct{}
}

func NewManager(cfg *config.Config, st *store.Store, client *llm.Client, reg *tools.Registry, w *wiki.Manager) *Manager {
	return &Manager{
		cfg:    cfg,
		store:  st,
		llm:    client,
		tools:  reg,
		wiki:   w,
		actors: make(map[uuid.UUID]*SessionActor),
		subs:   make(map[chan StreamEvent]struct{}),
	}
}

func (m *Manager) SetCompactor(c Compactor) {
	m.compactor = c
}

func (m *Manager) Subscribe() (<-chan StreamEvent, func()) {
	ch := make(chan StreamEvent, 128)
	m.subMu.Lock()
	m.subs[ch] = struct{}{}
	m.subMu.Unlock()
	return ch, func() {
		m.subMu.Lock()
		delete(m.subs, ch)
		m.subMu.Unlock()
	}
}

func (m *Manager) Broadcast(ev StreamEvent) {
	m.subMu.RLock()
	defer m.subMu.RUnlock()
	for ch := range m.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (m *Manager) Actor(sessionID uuid.UUID) *SessionActor {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.actors[sessionID]; ok {
		return a
	}
	a := newSessionActor(m, sessionID)
	m.actors[sessionID] = a
	go a.run()
	return a
}

func (m *Manager) Queue(sessionID uuid.UUID, text, source string) QueuedMessage {
	return m.Actor(sessionID).Enqueue(text, source)
}

func (m *Manager) Interrupt(sessionID uuid.UUID, text, source string) {
	m.Actor(sessionID).Interrupt(text, source)
}

func (m *Manager) Stop(sessionID uuid.UUID) {
	m.Actor(sessionID).Stop()
}

func (m *Manager) Delete(sessionID uuid.UUID) {
	m.mu.Lock()
	a, ok := m.actors[sessionID]
	if ok {
		delete(m.actors, sessionID)
	}
	m.mu.Unlock()
	if ok {
		a.Shutdown()
	}
}

func (m *Manager) Compact(ctx context.Context, sessionID uuid.UUID) error {
	return m.Actor(sessionID).Compact(ctx)
}

func (m *Manager) ReloadTools(ctx context.Context, sessionID uuid.UUID) (*config.RequestHeader, error) {
	header, err := config.LoadSnapshot(m.cfg.Workspace.ConfigDir)
	if err != nil {
		return nil, err
	}
	if err := m.store.UpdateSessionHeader(ctx, sessionID, header); err != nil {
		return nil, err
	}
	_, _ = m.store.AppendEvent(ctx, sessionID, store.EventInput{
		Kind:       store.KindSystemNotice,
		Source:     "system",
		Payload:    map[string]any{"message": "Reloaded system prompt and tools.", "header_hash": header.HeaderHash},
		SearchText: "Reloaded system prompt and tools",
	})
	return header, nil
}

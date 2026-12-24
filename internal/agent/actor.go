package agent

import (
	"context"
	"sync"

	"chaski/internal/tools"

	"github.com/google/uuid"
)

type SessionActor struct {
	mgr       *Manager
	sessionID uuid.UUID
	observer  *tools.FileObserver

	mu          sync.Mutex
	queue       []QueuedMessage
	running     bool
	closed      bool
	cancelTurn  context.CancelFunc
	turnDone    chan struct{}
	wake        chan struct{}
}

func newSessionActor(mgr *Manager, sessionID uuid.UUID) *SessionActor {
	return &SessionActor{
		mgr:       mgr,
		sessionID: sessionID,
		observer:  tools.NewFileObserver(),
		wake:      make(chan struct{}, 1),
	}
}

func (a *SessionActor) Enqueue(text, source string) QueuedMessage {
	if source == "" {
		source = "web"
	}
	msg := QueuedMessage{ID: uuid.NewString()[:8], Text: text, Source: source}
	a.mu.Lock()
	a.queue = append(a.queue, msg)
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()

	a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	a.signal()
	return msg
}

func (a *SessionActor) ListQueue() []QueuedMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.queueCopyLocked()
}

func (a *SessionActor) EditQueued(id, text string) bool {
	a.mu.Lock()
	found := false
	for i := range a.queue {
		if a.queue[i].ID == id {
			a.queue[i].Text = text
			found = true
			break
		}
	}
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()
	if found {
		a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	}
	return found
}

func (a *SessionActor) CancelQueued(id string) bool {
	a.mu.Lock()
	found := false
	for i := range a.queue {
		if a.queue[i].ID == id {
			a.queue = append(a.queue[:i], a.queue[i+1:]...)
			found = true
			break
		}
	}
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()
	if found {
		a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	}
	return found
}

func (a *SessionActor) IsBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

// Interrupt cancels the active turn, preserves partial output, and prioritizes the new message next.
func (a *SessionActor) Interrupt(text, source string) {
	if source == "" {
		source = "web"
	}
	msg := QueuedMessage{ID: uuid.NewString()[:8], Text: text, Source: source}

	a.mu.Lock()
	cancel := a.cancelTurn
	done := a.turnDone
	a.queue = append([]QueuedMessage{msg}, a.queue...)
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	a.signal()
}

// Stop cancels the active turn without enqueuing a new prompt.
func (a *SessionActor) Stop() {
	a.mu.Lock()
	cancel := a.cancelTurn
	done := a.turnDone
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Shutdown clears pending messages, cancels any active turn, and exits the actor loop.
func (a *SessionActor) Shutdown() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	a.queue = nil
	cancel := a.cancelTurn
	done := a.turnDone
	close(a.wake)
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (a *SessionActor) Compact(ctx context.Context) error {
	if a.mgr.compactor == nil {
		return nil
	}
	a.Stop()
	sess, err := a.mgr.store.GetSession(ctx, a.sessionID)
	if err != nil {
		return err
	}
	_ = a.mgr.store.UpdateSessionStatus(ctx, a.sessionID, "compacting")
	defer a.mgr.store.UpdateSessionStatus(ctx, a.sessionID, "idle")
	_, err = a.mgr.compactor.CompactManual(ctx, sess)
	return err
}

func (a *SessionActor) run() {
	for range a.wake {
		for {
			msg, ok := a.popNext()
			if !ok {
				break
			}
			turnCtx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			a.mu.Lock()
			a.running = true
			a.cancelTurn = cancel
			a.turnDone = done
			a.mu.Unlock()

			_ = a.mgr.store.UpdateSessionStatus(context.Background(), a.sessionID, "running")
			a.mgr.Broadcast(StreamEvent{Type: "session_status", SessionID: a.sessionID.String(), Status: "running"})

			a.executeTurn(turnCtx, msg)

			cancel()
			a.mu.Lock()
			a.running = false
			a.cancelTurn = nil
			a.turnDone = nil
			a.mu.Unlock()
			close(done)

			_ = a.mgr.store.UpdateSessionStatus(context.Background(), a.sessionID, "idle")
			a.mgr.Broadcast(StreamEvent{Type: "session_status", SessionID: a.sessionID.String(), Status: "idle"})
		}
	}
}

func (a *SessionActor) popNext() (QueuedMessage, bool) {
	a.mu.Lock()
	if len(a.queue) == 0 {
		a.mu.Unlock()
		return QueuedMessage{}, false
	}
	msg := a.queue[0]
	a.queue = a.queue[1:]
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()
	a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	return msg, true
}

func (a *SessionActor) queueCopyLocked() []QueuedMessage {
	cp := make([]QueuedMessage, len(a.queue))
	copy(cp, a.queue)
	return cp
}

func (a *SessionActor) signal() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

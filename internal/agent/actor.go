package agent

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

type SessionActor struct {
	mgr       *Manager
	sessionID uuid.UUID
	observer  *tools.FileObserver
	repeats   repeatGuard

	// turnMu is held for a whole turn or compaction.
	turnMu sync.Mutex

	mu         sync.Mutex
	queue      []QueuedMessage
	running    bool
	closed     bool
	held       bool // set by Stop: queued messages wait until the user sends again
	cancelTurn context.CancelFunc
	turnDone   chan struct{}
	wake       chan struct{}
}

func newSessionActor(mgr *Manager, sessionID uuid.UUID) *SessionActor {
	return &SessionActor{
		mgr:       mgr,
		sessionID: sessionID,
		observer:  tools.NewFileObserver(),
		wake:      make(chan struct{}, 1),
	}
}

func (a *SessionActor) enqueue(msg QueuedMessage) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		msg.finish(TurnResult{Status: TurnStopped})
		return
	}
	a.queue = append(a.queue, msg)
	if msg.fromPerson() {
		a.held = false
	}
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()

	a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	a.signal()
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
			a.queue[i].finish(TurnResult{Status: TurnStopped})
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

func (a *SessionActor) isClosed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed
}

// Release sends messages that Stop put on hold.
func (a *SessionActor) Release() {
	a.mu.Lock()
	a.held = false
	a.mu.Unlock()
	a.signal()
}

func (a *SessionActor) IsBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

// Interrupt cancels the active turn, preserves partial output, and prioritizes the new message next.
func (a *SessionActor) Interrupt(msg QueuedMessage) {
	a.mu.Lock()
	cancel := a.cancelTurn
	done := a.turnDone
	a.queue = append([]QueuedMessage{msg}, a.queue...)
	a.held = false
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

// Stop cancels the active turn and holds queued messages, so stopping never starts the next one.
func (a *SessionActor) Stop() {
	a.mu.Lock()
	a.held = len(a.queue) > 0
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
	for _, msg := range a.queue {
		msg.finish(TurnResult{Status: TurnStopped})
	}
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

// ErrBusy is returned when an operation needs an idle session.
var ErrBusy = errors.New("this session is busy; wait for the current run to finish or stop it first")

// Compact runs between turns. Messages queued meanwhile wait for it, so the log never has two writers.
func (a *SessionActor) Compact(ctx context.Context) error {
	if a.mgr.compactor == nil {
		return nil
	}
	if !a.turnMu.TryLock() {
		return ErrBusy
	}
	defer a.turnMu.Unlock()
	sess, err := a.mgr.store.GetSession(ctx, a.sessionID)
	if err != nil {
		return err
	}
	_ = a.mgr.store.UpdateSessionStatus(ctx, a.sessionID, "compacting")
	defer a.mgr.store.UpdateSessionStatus(context.Background(), a.sessionID, "idle")
	changed, err := a.mgr.compactor.CompactManual(ctx, sess)
	if err == nil && !changed {
		a.appendNotice("Nothing to compact yet.")
	}
	return err
}

func (a *SessionActor) run() {
	for range a.wake {
		for a.runNext() {
		}
	}
}

// runNext executes the next queued message and reports whether there was one.
func (a *SessionActor) runNext() bool {
	a.turnMu.Lock()
	defer a.turnMu.Unlock()

	turnCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	defer close(done)

	a.mu.Lock()
	if len(a.queue) == 0 || a.closed || a.held {
		a.mu.Unlock()
		return false
	}
	msg := a.queue[0]
	a.queue = a.queue[1:]
	a.running, a.cancelTurn, a.turnDone = true, cancel, done
	snapshot := a.queueCopyLocked()
	a.mu.Unlock()

	a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: snapshot})
	result := TurnResult{Status: TurnOK}
	// The agent may have looked at a job's result itself before this message was its turn.
	if msg.jobID == "" || !a.mgr.tools.Jobs.Reported(msg.jobID) {
		a.setStatus("running")
		started := time.Now()
		result = a.executeTurn(turnCtx, msg)
		a.setStatus("idle")
		a.announce(msg, result, time.Since(started))
	}

	a.mu.Lock()
	a.running, a.cancelTurn, a.turnDone = false, nil, nil
	a.mu.Unlock()
	msg.finish(result)
	return true
}

func (a *SessionActor) setStatus(status string) {
	_ = a.mgr.store.UpdateSessionStatus(context.Background(), a.sessionID, status)
	a.mgr.Broadcast(StreamEvent{Type: "session_status", SessionID: a.sessionID.String(), Status: status})
}

// announce tells the user that a turn ended, unless they stopped it or more work is already queued.
func (a *SessionActor) announce(msg QueuedMessage, r TurnResult, took time.Duration) {
	if r.Status == TurnStopped || msg.Source == SourceAgent || len(a.ListQueue()) > 0 {
		return
	}
	sess, err := a.mgr.store.GetSession(context.Background(), a.sessionID)
	if err != nil || sess.ParentID != nil {
		return
	}
	body := cmp.Or(r.Answer, "Finished without an answer.")
	if r.Status != TurnOK {
		body = r.Problem
	}
	a.mgr.notify(Notice{SessionID: a.sessionID, Title: sess.Title, Body: store.Truncate(body, 300), Took: took})
}

func (a *SessionActor) queueCopyLocked() []QueuedMessage {
	cp := make([]QueuedMessage, 0, len(a.queue))
	for _, msg := range a.queue {
		if !msg.resume {
			cp = append(cp, msg)
		}
	}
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

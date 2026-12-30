package agent

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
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
	// askedReason is set once the model was told to explain a call, until it does, so that it is told only once.
	askedReason atomic.Bool

	// turnMu is held for a whole turn or compaction.
	turnMu sync.Mutex

	mu         sync.Mutex
	queue      []QueuedMessage
	running    bool
	current    string // the message whose turn is running
	closed     bool
	held       bool // set by Stop: queued messages wait until the user sends again
	cancelTurn context.CancelFunc
	turnDone   chan struct{}
	wake       chan struct{}
	// idleSince is when the actor last finished the work it had. The actor may be ended after a while without work.
	idleSince time.Time

	// The goal itself is in the store. Rounds start only while it is armed, and not before goalAfter.
	goalArmed      bool
	goalGen        int // counts how often the user armed it
	goalAfter      time.Time
	inRound        bool   // the running turn is a round
	turnGoal       string // the goal's ID when the turn began; only the turn uses it
	goalLastAnswer string
	goalSameCount  int
}

func newSessionActor(mgr *Manager, sessionID uuid.UUID) *SessionActor {
	return &SessionActor{
		mgr:       mgr,
		sessionID: sessionID,
		observer:  tools.NewFileObserver(),
		repeats:   repeatGuard{look: mgr.tools.Look},
		wake:      make(chan struct{}, 1),
		idleSince: time.Now(),
	}
}

// enqueue adds a message to the queue. It reports false when the actor has ended; the manager then hands the message
// to a new actor.
func (a *SessionActor) enqueue(msg QueuedMessage) bool {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return false
	}
	at := len(a.queue)
	if msg.Steer { // ahead of messages that wait for the turn to end
		for at = 0; at < len(a.queue) && (a.queue[at].resume || a.queue[at].Steer); at++ {
		}
	}
	a.queue = slices.Insert(a.queue, at, msg)
	if msg.fromPerson() {
		a.held = false
	}
	a.broadcastQueueLocked()
	a.mu.Unlock()
	a.signal()
	return true
}

// broadcastQueueLocked sends the queue while a.mu is held, so clients always see its versions in order.
func (a *SessionActor) broadcastQueueLocked() {
	a.mgr.Broadcast(StreamEvent{Type: "queue_updated", SessionID: a.sessionID.String(), Queue: a.queueCopyLocked()})
}

func (a *SessionActor) ListQueue() []QueuedMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.queueCopyLocked()
}

// EditQueued changes a waiting message. It reports false if the message is no longer waiting.
func (a *SessionActor) EditQueued(id, text string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.queue {
		if a.queue[i].ID == id {
			a.queue[i].Text = text
			a.broadcastQueueLocked()
			return true
		}
	}
	return false
}

func (a *SessionActor) CancelQueued(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.queue {
		if a.queue[i].ID == id {
			a.queue[i].finish(TurnResult{Status: TurnStopped})
			a.queue = append(a.queue[:i], a.queue[i+1:]...)
			a.broadcastQueueLocked()
			return true
		}
	}
	return false
}

// takeSteering removes and returns the messages meant for the running turn.
func (a *SessionActor) takeSteering() []QueuedMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.held {
		return nil
	}
	var taken, rest []QueuedMessage
	for _, msg := range a.queue {
		if msg.Steer {
			taken = append(taken, msg)
		} else {
			rest = append(rest, msg)
		}
	}
	if len(taken) > 0 {
		a.queue = rest
		a.broadcastQueueLocked()
	}
	return taken
}

// InterruptQueued cancels the active turn and moves a waiting message to the front so it runs next.
// It reports false if the actor has ended or the message is no longer waiting.
func (a *SessionActor) InterruptQueued(id string) bool {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return false
	}
	idx := -1
	for i := range a.queue {
		if a.queue[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		a.mu.Unlock()
		return false
	}
	if idx > 0 {
		msg := a.queue[idx]
		copy(a.queue[1:idx+1], a.queue[:idx])
		a.queue[0] = msg
	}
	a.held = false
	cancel := a.cancelTurn
	done := a.turnDone
	a.broadcastQueueLocked()
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	waitTurnDone(done)
	a.signal()
	return true
}

const stopWaitTimeout = 10 * time.Second

func waitTurnDone(done <-chan struct{}) {
	if done == nil {
		return
	}
	t := time.NewTimer(stopWaitTimeout)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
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

// Interrupt cancels the active turn, preserves partial output, and prioritizes the new message next. It reports false
// when the actor has ended; the manager then hands the message to a new actor.
func (a *SessionActor) Interrupt(msg QueuedMessage) bool {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return false
	}
	cancel := a.cancelTurn
	done := a.turnDone
	a.queue = append([]QueuedMessage{msg}, a.queue...)
	a.held = false
	a.broadcastQueueLocked()
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	waitTurnDone(done)
	a.signal()
	return true
}

// Stop cancels the active turn and holds queued messages, so stopping never starts the next one.
// It pauses the goal too.
func (a *SessionActor) Stop() {
	a.pauseGoal()
	a.stop("")
}

// stop ends the turn that message id started, or any turn when id is empty.
func (a *SessionActor) stop(id string) {
	a.mu.Lock()
	if id != "" && a.current != id {
		a.mu.Unlock()
		return
	}
	a.held = len(a.queue) > 0
	cancel := a.cancelTurn
	done := a.turnDone
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	waitTurnDone(done)
}

// Shutdown clears pending messages, cancels any active turn, exits the actor loop, and returns the unsent messages.
func (a *SessionActor) Shutdown() []QueuedMessage {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	unsent := a.queue
	a.queue = nil
	for _, msg := range unsent {
		msg.finish(TurnResult{Status: TurnStopped})
	}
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
	return unsent
}

// ErrBusy is returned when an operation needs an idle session.
var ErrBusy = errors.New("this session is busy; wait for the current run to finish or stop it first")

// Compact runs between turns. Messages queued meanwhile wait for it, so the log never has two writers.
func (a *SessionActor) Compact(ctx context.Context) error {
	_, err := a.compact(ctx)
	return err
}

func (a *SessionActor) compact(ctx context.Context) (bool, error) {
	if a.mgr.compactor == nil {
		return true, nil
	}
	if a.isClosed() {
		return false, nil
	}
	if !a.turnMu.TryLock() {
		return true, ErrBusy
	}
	defer a.turnMu.Unlock()
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return false, nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	a.running, a.cancelTurn, a.turnDone = true, cancel, done
	a.mu.Unlock()
	defer cancel()
	defer close(done)
	defer a.endTurn()

	sess, err := a.mgr.store.GetSession(runCtx, a.sessionID)
	if err != nil {
		return true, err
	}
	a.setStatus("compacting")
	defer a.setStatus("idle")
	changed, err := a.mgr.compactor.CompactManual(runCtx, sess, a.aboutSession(sess))
	if runCtx.Err() != nil && ctx.Err() == nil {
		a.appendNotice("Compaction stopped.")
		return true, nil
	}
	if err == nil && !changed {
		a.appendNotice("Nothing to compact yet.")
	}
	return true, err
}

func (a *SessionActor) run() {
	for range a.wake {
		for a.runNext() {
		}
		a.idle()
	}
}

// idle notes that the actor has no work left, so that it may be ended after staying so for a while.
func (a *SessionActor) idle() {
	a.mu.Lock()
	if !a.running && len(a.queue) == 0 {
		a.idleSince = time.Now()
	}
	a.mu.Unlock()
}

// runNext executes the next queued message, or without one the next round of an armed goal, and reports whether there
// was either.
func (a *SessionActor) runNext() bool {
	a.turnMu.Lock()
	defer a.turnMu.Unlock()

	turnCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	defer close(done)

	a.mu.Lock()
	round := len(a.queue) == 0 && a.goalArmed && !time.Now().Before(a.goalAfter)
	if len(a.queue) == 0 && !round || a.closed || a.held {
		a.mu.Unlock()
		return false
	}
	var msg QueuedMessage
	if round {
		msg = newMessage("", SourceGoal, nil)
	} else {
		msg, a.queue = a.queue[0], a.queue[1:]
	}
	a.inRound = round
	a.running, a.current, a.cancelTurn, a.turnDone = true, msg.ID, cancel, done
	a.broadcastQueueLocked()
	a.mu.Unlock()

	if round && !a.startRound(&msg) {
		a.endTurn()
		return true
	}
	result := TurnResult{Status: TurnOK}
	// The agent may have looked at a job's result itself before this message was its turn.
	if msg.jobID == "" || !a.mgr.tools.Jobs.Reported(msg.jobID) {
		a.setStatus("running")
		started := time.Now()
		result = a.executeTurn(turnCtx, msg)
		a.finishTurn(result.Status)
		if goesOn := a.settleGoal(result); !goesOn || msg.fromPerson() {
			a.announce(msg, result, time.Since(started))
		}
	}

	a.endTurn()
	msg.finish(result)
	return true
}

func (a *SessionActor) endTurn() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running, a.inRound, a.current, a.cancelTurn, a.turnDone = false, false, "", nil, nil
}

func (a *SessionActor) setStatus(status string) {
	_ = a.mgr.store.UpdateSessionStatus(context.Background(), a.sessionID, status)
	a.mgr.Broadcast(StreamEvent{Type: "session_status", SessionID: a.sessionID.String(), Status: status})
}

func (a *SessionActor) finishTurn(outcome string) {
	_ = a.mgr.store.FinishSessionTurn(context.Background(), a.sessionID, outcome)
	a.mgr.Broadcast(StreamEvent{Type: "session_status", SessionID: a.sessionID.String(), Status: "idle", Outcome: outcome})
}

// announce tells the user that a turn ended, unless they stopped it or more work is already queued.
func (a *SessionActor) announce(msg QueuedMessage, r TurnResult, took time.Duration) {
	if r.Status == TurnStopped || msg.Source == SourceAgent || len(a.ListQueue()) > 0 {
		return
	}
	sess, err := a.mgr.store.GetSessionMeta(context.Background(), a.sessionID)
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

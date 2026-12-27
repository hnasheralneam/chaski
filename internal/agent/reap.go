package agent

import (
	"time"

	"github.com/google/uuid"
)

// defaultActorIdle is how long a session's actor may stay without work before it ends, and defaultReapEvery how often
// idle actors are looked for. A Manager copies them so tests can shorten them.
const (
	defaultActorIdle = 10 * time.Minute
	defaultReapEvery = time.Minute
)

// reapLoop ends actors that have been idle for a while, until the manager shuts down.
func (m *Manager) reapLoop() {
	tick := time.NewTicker(m.reapEvery)
	defer tick.Stop()
	for {
		select {
		case <-m.done:
			return
		case <-tick.C:
			m.reapIdle()
		}
	}
}

func (m *Manager) reapIdle() {
	m.mu.Lock()
	actors := make([]*SessionActor, 0, len(m.actors))
	for _, a := range m.actors {
		actors = append(actors, a)
	}
	m.mu.Unlock()
	for _, a := range actors {
		if m.reap(a) {
			m.tools.ForgetSession(a.sessionID)
		}
	}
}

// reap ends an idle actor, so that its goroutine and the per-session state it keeps do not stay for the life of the
// server. It reports false when the actor has any work, or might get some.
func (m *Manager) reap(a *SessionActor) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.actors[a.sessionID] != a {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// An armed goal starts its next round by itself, and background work reports back to the actor.
	if a.closed || a.running || len(a.queue) > 0 || a.goalArmed || time.Since(a.idleSince) < m.idleFor {
		return false
	}
	if m.helpers.inBackground(a.sessionID) || m.runningJob(a.sessionID) {
		return false
	}
	a.closed = true
	delete(m.actors, a.sessionID)
	close(a.wake) // run returns
	return true
}

// runningJob reports whether a session has a background job still running.
func (m *Manager) runningJob(id uuid.UUID) bool {
	for _, j := range m.tools.Jobs.List(id) {
		if j.Status == "running" {
			return true
		}
	}
	return false
}

// lookup returns a session's actor without starting one.
func (m *Manager) lookup(id uuid.UUID) *SessionActor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.actors[id]
}

func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// dispatch hands work to a session's actor, starting a new one when an idle actor was reaped meanwhile. It reports
// the actor that took the work, and false when the manager is shut down. work returns false when the actor has ended.
func (m *Manager) dispatch(id uuid.UUID, work func(*SessionActor) bool) (*SessionActor, bool) {
	for range 3 {
		a := m.Actor(id)
		if work(a) {
			return a, true
		}
		if m.isClosed() {
			return nil, false
		}
	}
	return nil, false
}

// EditQueued changes a waiting message. It reports false if the message is no longer waiting or the session has no actor.
func (m *Manager) EditQueued(sessionID uuid.UUID, id, text string) bool {
	a := m.lookup(sessionID)
	return a != nil && a.EditQueued(id, text)
}

// CancelQueued drops a waiting message. It reports false if the message is no longer waiting or the session has no actor.
func (m *Manager) CancelQueued(sessionID uuid.UUID, id string) bool {
	a := m.lookup(sessionID)
	return a != nil && a.CancelQueued(id)
}

// InterruptQueued cancels the active turn and moves a waiting message to the front so it runs next.
// It reports false if the message is no longer waiting or the session has no actor.
func (m *Manager) InterruptQueued(sessionID uuid.UUID, id string) bool {
	a := m.lookup(sessionID)
	return a != nil && a.InterruptQueued(id)
}

// IsBusy reports whether the session has a turn running. A session without an actor has none.
func (m *Manager) IsBusy(sessionID uuid.UUID) bool {
	a := m.lookup(sessionID)
	return a != nil && a.IsBusy()
}

// ActiveCount returns the number of sessions currently running a turn.
func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	actors := make([]*SessionActor, 0, len(m.actors))
	for _, a := range m.actors {
		actors = append(actors, a)
	}
	m.mu.Unlock()
	n := 0
	for _, a := range actors {
		if a.IsBusy() {
			n++
		}
	}
	return n
}

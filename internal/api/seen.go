package api

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// seenEvery is how often opening a session may write seen_at. The row it writes is the one every event append locks.
const seenEvery = 2 * time.Second

// seenGate limits how often seen_at is written. A client watching a running session asks for new events after each
// one, and each of those used to write the session row.
type seenGate struct {
	mu    sync.Mutex
	last  map[uuid.UUID]time.Time
	swept time.Time
	now   func() time.Time // tests replace it
}

// allow reports whether the session may be marked seen now, and records the moment when it says yes.
func (g *seenGate) allow(id uuid.UUID) bool {
	now := time.Now()
	if g.now != nil {
		now = g.now()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.last == nil {
		g.last = map[uuid.UUID]time.Time{}
	}
	if t, ok := g.last[id]; ok && now.Sub(t) < seenEvery {
		return false
	}
	g.last[id] = now
	// Sessions not opened for an hour are forgotten, at most once a minute.
	if now.Sub(g.swept) > time.Minute {
		g.swept = now
		for k, t := range g.last {
			if now.Sub(t) > time.Hour {
				delete(g.last, k)
			}
		}
	}
	return true
}

// forget drops the record of a mark, so a failed write is retried on the next call.
func (g *seenGate) forget(id uuid.UUID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.last, id)
}

// markSeen records that the session was opened. Writes are limited to one per seenEvery per session; callers still
// report seen_at as now, and a later call carries the stored value to it.
func (s *Server) markSeen(ctx context.Context, id uuid.UUID) error {
	if !s.seen.allow(id) {
		return nil
	}
	if err := s.store.MarkSessionSeen(ctx, id); err != nil {
		s.seen.forget(id)
		return err
	}
	return nil
}

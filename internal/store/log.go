package store

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	logBudget = 32 << 20 // bytes of payload kept for all sessions together
	logIdle   = 5 * time.Minute
)

// logCache keeps the event logs in use in memory. A running session's log is read several times per step, and events
// never change, so only the new ones are fetched and each payload is decoded once.
type logCache struct {
	mu   sync.Mutex
	logs map[uuid.UUID]*sessionLog
}

type sessionLog struct {
	mu     sync.Mutex // held while fetching, so that readers of one session share the work
	events []Event
	size   atomic.Int64

	used   time.Time   // guarded by logCache.mu
	expiry *time.Timer // guarded by logCache.mu
}

func (c *logCache) open(id uuid.UUID) *sessionLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.logs[id]
	if l == nil {
		l = &sessionLog{}
		l.expiry = time.AfterFunc(logIdle, func() { c.drop(id, l) })
		c.logs[id] = l
	}
	l.used = time.Now()
	l.expiry.Reset(logIdle)
	return l
}

// drop forgets a log; a nil log stands for whichever is there.
func (c *logCache) drop(id uuid.UUID, l *sessionLog) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if have := c.logs[id]; have != nil && (l == nil || l == have) {
		have.expiry.Stop()
		delete(c.logs, id)
	}
}

// trim drops the logs that were not used for longest until the rest fits the budget.
func (c *logCache) trim() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		var total int64
		var oldest uuid.UUID
		var at time.Time
		for id, l := range c.logs {
			total += l.size.Load()
			if at.IsZero() || l.used.Before(at) {
				oldest, at = id, l.used
			}
		}
		if total <= logBudget {
			return
		}
		c.logs[oldest].expiry.Stop()
		delete(c.logs, oldest)
	}
}

// ListEvents returns a session's whole log. The events are shared: callers must not change them.
func (s *Store) ListEvents(ctx context.Context, sessionID uuid.UUID) ([]Event, error) {
	l := s.logs.open(sessionID)
	l.mu.Lock()
	defer l.mu.Unlock()
	var last int64
	if n := len(l.events); n > 0 {
		last = l.events[n-1].Seq
	}
	fresh, err := s.ReadEventsRange(ctx, sessionID, last+1, 0)
	if err != nil {
		return nil, err
	}
	if len(fresh) > 0 {
		var size int64
		for i := range fresh {
			fresh[i].decoded = new(atomic.Value)
			size += int64(len(fresh[i].Payload)+len(fresh[i].Telemetry)) + 200
		}
		l.events = append(l.events, fresh...)
		l.size.Add(size)
		s.logs.trim()
	}
	// Without spare capacity, a caller that appends gets a copy.
	return l.events[:len(l.events):len(l.events)], nil
}

// payloadOf decodes an event's payload, once for events that stay in memory. Each kind has one type.
func payloadOf[T any](ev *Event) T {
	if ev.decoded != nil {
		if p, ok := ev.decoded.Load().(T); ok {
			return p
		}
	}
	var p T
	_ = json.Unmarshal(ev.Payload, &p)
	if ev.decoded != nil {
		ev.decoded.Store(p)
	}
	return p
}

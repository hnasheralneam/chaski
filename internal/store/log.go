package store

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	logBudget = 32 << 20 // bytes of payload kept for all sessions together
	logIdle   = 5 * time.Minute
)

// logCache keeps the event logs in use in memory. A running session's log is read several times per step, and events
// never change, so only the new ones are fetched and each payload is decoded once.
type logCache struct {
	mu   sync.Mutex
	logs map[logKey]*sessionLog
}

// logKey tells a session's whole log from its live part, which is all that the agent needs.
type logKey struct {
	session uuid.UUID
	live    bool
}

type sessionLog struct {
	mu     sync.Mutex // held while fetching, so that readers of one session share the work
	events []Event
	size   atomic.Int64

	// A live log starts at event from, the first one that the checkpoint at sumSeq does not stand for.
	from, sumSeq int64

	used   time.Time   // guarded by logCache.mu
	expiry *time.Timer // guarded by logCache.mu
}

func (c *logCache) open(id logKey) *sessionLog {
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

// forget drops both logs of a session.
func (c *logCache) forget(session uuid.UUID) {
	c.drop(logKey{session, false}, nil)
	c.drop(logKey{session, true}, nil)
}

// drop forgets a log; a nil log stands for whichever is there.
func (c *logCache) drop(id logKey, l *sessionLog) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if have := c.logs[id]; have != nil && (l == nil || l == have) {
		have.expiry.Stop()
		delete(c.logs, id)
	}
}

// trim drops the logs that were not used for longest until the rest fits the budget. The log being read stays even if
// it exceeds the budget alone: without it, every read would fetch it again.
func (c *logCache) trim(reading *sessionLog) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		var total int64
		var oldest logKey
		var at time.Time
		for id, l := range c.logs {
			total += l.size.Load()
			if l != reading && (at.IsZero() || l.used.Before(at)) {
				oldest, at = id, l.used
			}
		}
		if total <= logBudget || at.IsZero() {
			return
		}
		c.logs[oldest].expiry.Stop()
		delete(c.logs, oldest)
	}
}

// ListEvents returns a session's whole log. The events are shared: callers must not change them.
func (s *Store) ListEvents(ctx context.Context, sessionID uuid.UUID) ([]Event, error) {
	l := s.logs.open(logKey{sessionID, false})
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := s.fetch(ctx, sessionID, l); err != nil {
		return nil, err
	}
	return l.shared(), nil
}

// LiveEvents returns the events that still shape the conversation: those that no checkpoint stands for. A session that
// has lived for months then costs no more than its current context. The events are shared, as with ListEvents.
func (s *Store) LiveEvents(ctx context.Context, sessionID uuid.UUID) ([]Event, error) {
	l := s.logs.open(logKey{sessionID, true})
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.from > 0 {
		fresh, err := s.fetch(ctx, sessionID, l)
		if err != nil {
			return nil, err
		}
		if !l.moved(fresh) {
			return l.shared(), nil
		}
	}
	from, sumSeq, err := s.liveStart(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	l.events, l.from, l.sumSeq = nil, from, sumSeq
	l.size.Store(0)
	if _, err := s.fetch(ctx, sessionID, l); err != nil {
		l.from = 0
		return nil, err
	}
	return l.shared(), nil
}

// moved reports whether new events changed where the live part starts: with a newer checkpoint, or a rewind to before
// the one it starts at.
func (l *sessionLog) moved(fresh []Event) bool {
	for i := range fresh {
		switch ev := &fresh[i]; ev.Kind {
		case KindCompactionSum:
			if ev.Seq > l.sumSeq && payloadOf[Checkpoint](ev).SurfaceOp.EndSeq >= l.from {
				return true
			}
		case KindRewind:
			if ev.Seq > l.sumSeq && payloadOf[rewindPayload](ev).FromSeq <= l.sumSeq {
				return true
			}
		}
	}
	return false
}

// liveStart finds the newest checkpoint that was not taken back, and the first event it does not stand for.
func (s *Store) liveStart(ctx context.Context, sessionID uuid.UUID) (from, sumSeq int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT (c.payload->'surfaceOp'->>'endSeq')::bigint + 1, c.seq FROM session_events c
		WHERE c.session_id = $1 AND c.kind = 'compaction/summary' AND c.payload->'surfaceOp'->>'op' = 'replace'
		  AND NOT EXISTS (SELECT 1 FROM session_events r WHERE r.session_id = $1 AND r.kind = 'session/rewind'
			AND r.seq > c.seq AND (r.payload->>'from_seq')::bigint <= c.seq)
		ORDER BY c.seq DESC LIMIT 1`, sessionID).Scan(&from, &sumSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return 1, 0, nil
	}
	return from, sumSeq, err
}

// fetch adds the events that l does not have yet, and returns them.
func (s *Store) fetch(ctx context.Context, sessionID uuid.UUID, l *sessionLog) ([]Event, error) {
	next := max(l.from, 1)
	if n := len(l.events); n > 0 {
		next = l.events[n-1].Seq + 1
	}
	fresh, err := s.ReadEventsRange(ctx, sessionID, next, 0)
	if err != nil || len(fresh) == 0 {
		return nil, err
	}
	var size int64
	for i := range fresh {
		fresh[i].decoded = new(atomic.Value)
		size += int64(len(fresh[i].Payload)+len(fresh[i].Telemetry)) + 200
	}
	l.events = append(l.events, fresh...)
	l.size.Add(size)
	s.logs.trim(l)
	return fresh, nil
}

// shared returns the events without spare capacity, so a caller that appends gets a copy.
func (l *sessionLog) shared() []Event { return l.events[:len(l.events):len(l.events)] }

// payloadOf decodes an event's payload, once for events that stay in memory. Each kind has one type.
func payloadOf[T any](ev *Event) T {
	if ev.decoded != nil {
		if p, ok := ev.decoded.Load().(T); ok {
			return p
		}
	}
	var p T
	if err := json.Unmarshal(ev.Payload, &p); err == nil && ev.decoded != nil {
		ev.decoded.Store(p)
	}
	return p
}

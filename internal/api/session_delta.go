package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"chaski/internal/compaction"
	"chaski/internal/store"

	"github.com/google/uuid"
)

// handleSessionDelta answers a client that already holds the log up to after: only newer events go back, and the
// work that reads the whole log or asks the database about other things is done only when it can have changed.
func (s *Server) handleSessionDelta(w http.ResponseWriter, r *http.Request, id uuid.UUID, after int64) {
	ctx := r.Context()
	q := r.URL.Query()
	meta, err := s.store.GetSessionMeta(ctx, id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	events, err := s.store.ReadEventsRange(ctx, id, after+1, 0)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	last := after
	if len(events) > 0 {
		last = events[len(events)-1].Seq
	}
	if last > after {
		if err := s.markSeen(ctx, id); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		meta.SeenAt = &now
	}
	stats, err := s.measure(ctx, id, meta.HeaderHash, after, last, events)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	alias, modelCfg, err := s.cfg.SessionModel(meta.ModelAlias)
	if err == nil {
		meta.ModelAlias = alias // the model the next message goes to
	}

	// The client keeps the header it already has; a header it does not have goes along.
	headerChanged := q.Get("header") != meta.HeaderHash
	var session any = meta
	if headerChanged {
		full, err := s.store.GetSession(ctx, id)
		if err != nil {
			writeStoreErr(w, err)
			return
		}
		full.SeenAt = meta.SeenAt
		full.ModelAlias = meta.ModelAlias
		session = full
	}
	rest := map[string]any{
		"session":       session,
		"queue":         s.agent.ListQueue(id),
		"token_stats":   stats,
		"context_limit": modelCfg.ContextWindow,
		"effort_levels": s.agent.EffortLevels(modelCfg.Endpoint, modelCfg.Model),
		"jobs":          s.agent.Jobs(id),
		"approvals":     s.agent.Approvals(id),
		"has_more":      false,
	}
	// The prompt and tools change with the settings or a plugin change, which the client hears about itself,
	// or when the session's own header changes (e.g. after reloading tools).
	if q.Get("check") == "1" || headerChanged {
		rest["header_outdated"] = s.headerOutdated(meta)
	}
	if q.Get("children") == "1" {
		children, err := s.store.ChildSessions(ctx, id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		rest["children"] = children
	}
	writeDetail(w, events, rest)
}

// measure returns the token measurement for the session's log. A memoised measurement is reused while the new
// events cannot have changed what it counts and the request header is the same; otherwise the whole log is measured.
func (s *Server) measure(ctx context.Context, id uuid.UUID, hash string, after, seq int64, fresh []store.Event) (compaction.TokenStats, error) {
	if stats, ok := s.stats.cached(id, hash, after); ok && !remeasures(fresh) {
		return stats, nil
	}
	header, err := s.headerTokens(ctx, id, hash)
	if err != nil {
		return compaction.TokenStats{}, err
	}
	events, err := s.store.ListEvents(ctx, id)
	if err != nil {
		return compaction.TokenStats{}, err
	}
	stats := compaction.Measure(events, store.BuildSurface(events), header)
	s.stats.put(id, seq, hash, stats)
	return stats, nil
}

// headerTokens returns the size of the session's request header, reading the header only once per hash.
func (s *Server) headerTokens(ctx context.Context, id uuid.UUID, hash string) (int, error) {
	if n, ok := s.stats.header(hash); ok {
		return n, nil
	}
	sess, err := s.store.GetSession(ctx, id)
	if err != nil {
		return 0, err
	}
	n := compaction.HeaderTokens(sess.RequestHeader)
	if sess.RequestHeader != nil {
		s.stats.putHeader(sess.RequestHeader.HeaderHash, n)
	}
	return n, nil
}

// statsMemo keeps the last token measurement of each session, and the header sizes they were measured with. The
// number shown for the context then moves once per step instead of once per event.
type statsMemo struct {
	mu       sync.Mutex
	sessions map[uuid.UUID]statsEntry
	headers  map[string]int // request header hash -> HeaderTokens
	swept    time.Time
}

type statsEntry struct {
	seq     int64
	hash    string // the request header hash the measurement belongs to
	touched time.Time
	stats   compaction.TokenStats
}

// cached returns the measurement of a session, when one was made for the session's current request header at or after
// the given sequence number.
func (m *statsMemo) cached(id uuid.UUID, hash string, after int64) (compaction.TokenStats, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.sessions[id]
	if !ok || e.hash != hash || e.seq < after {
		return compaction.TokenStats{}, false
	}
	e.touched = time.Now()
	m.sessions[id] = e
	return e.stats, true
}

func (m *statsMemo) put(id uuid.UUID, seq int64, hash string, stats compaction.TokenStats) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions == nil {
		m.sessions = map[uuid.UUID]statsEntry{}
	}
	m.sessions[id] = statsEntry{seq: seq, hash: hash, touched: now, stats: stats}
	// Sessions not measured for an hour are forgotten, at most once a minute, along with unused header sizes.
	if now.Sub(m.swept) > time.Minute {
		m.swept = now
		activeHeaders := make(map[string]struct{}, len(m.sessions))
		for k, e := range m.sessions {
			if now.Sub(e.touched) > time.Hour {
				delete(m.sessions, k)
			} else if e.hash != "" {
				activeHeaders[e.hash] = struct{}{}
			}
		}
		for h := range m.headers {
			if _, ok := activeHeaders[h]; !ok {
				delete(m.headers, h)
			}
		}
	}
}

func (m *statsMemo) header(hash string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.headers[hash]
	return n, ok
}

func (m *statsMemo) putHeader(hash string, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.headers == nil {
		m.headers = map[string]int{}
	}
	m.headers[hash] = n
}

// remeasures reports whether new events can change what the token measurement counts: a step's answer, an
// interruption that leaves a partial one, a compaction, or a rewind. Tool calls and results are not listed, so the
// number shown moves with the steps.
func remeasures(fresh []store.Event) bool {
	for i := range fresh {
		switch fresh[i].Kind {
		case store.KindAssistantMessage, store.KindRunInterrupted, store.KindCompactionStart,
			store.KindCompactionPrune, store.KindCompactionSum, store.KindCompactionEnd, store.KindRewind:
			return true
		}
	}
	return false
}

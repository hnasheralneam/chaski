package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	KindUserMessage      = "user/message"
	KindAssistantMessage = "assistant/message"
	KindToolCall         = "tool/call"
	KindToolResult       = "tool/result"
	KindCompactionStart  = "compaction/start"
	KindCompactionPrune  = "compaction/prune"
	KindCompactionSum    = "compaction/summary"
	KindCompactionEnd    = "compaction/end"
	KindSubagentEvent    = "subagent/event"
	KindCodingAgentEvent = "coding_agent/event"
	KindPiEvent          = "pi/event"
	KindSystemNotice     = "system/notice"
	KindRunInterrupted   = "run/interrupted"
	KindRunResumed       = "run/resumed"
	KindApprovalRequest  = "approval/request"
	KindApprovalDecision = "approval/decision"
	KindFileUndo         = "file/undo"
	KindFileEdit         = "file/edit" // by the user, on a plugin's page
)

type Event struct {
	ID        int64           `json:"id"`
	SessionID uuid.UUID       `json:"session_id"`
	Seq       int64           `json:"seq"`
	Kind      string          `json:"kind"`
	Source    string          `json:"source"`
	Payload   json.RawMessage `json:"payload"`
	Telemetry json.RawMessage `json:"telemetry,omitempty"`
	CreatedAt time.Time       `json:"created_at"`

	decoded *atomic.Value // set for events in the log cache; see payloadOf
}

type EventInput struct {
	Kind       string
	Source     string
	Payload    any
	Telemetry  any
	SearchText string
}

// AppendEvent locks the session row, assigns the next contiguous seq, inserts the event, and notifies listeners.
func (s *Store) AppendEvent(ctx context.Context, sessionID uuid.UUID, in EventInput) (*Event, error) {
	if in.Source == "" {
		in.Source = "web"
	}
	payloadBytes, err := marshalRaw(in.Payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}
	payloadBytes = cleanJSON(payloadBytes)
	searchText := Truncate(cleanText(in.SearchText), maxSearchText)
	var telemetryBytes []byte
	if in.Telemetry != nil {
		telemetryBytes, err = marshalRaw(in.Telemetry)
		if err != nil {
			return nil, fmt.Errorf("marshal telemetry: %w", err)
		}
	}

	// One statement, so the append holds a pooled connection and the session row's lock for a single round trip.
	// Appenders to one session queue on the UPDATE's row lock, and each reads the last_seq the previous one left.
	// pg_notify reaches listeners when the statement commits, together with the event.
	var ev Event
	var ignored string // pg_notify returns void; it sits in the list so that it runs with the statement
	err = s.pool.QueryRow(ctx, `
		WITH s AS (
			UPDATE sessions SET last_seq = last_seq + 1, updated_at = now(), seen_at = NULL
			WHERE id = $1
			RETURNING id, last_seq
		), e AS (
			INSERT INTO session_events (session_id, seq, kind, source, payload, telemetry, search_text)
			SELECT s.id, s.last_seq, $2, $3, $4, $5, $6 FROM s
			RETURNING id, session_id, seq, kind, source, payload, telemetry, created_at
		)
		SELECT e.id, e.session_id, e.seq, e.kind, e.source, e.payload, e.telemetry, e.created_at,
			pg_notify($7, format('{"kind":%s,"seq":%s,"session_id":%s,"type":"event"}',
				to_json(e.kind), e.seq, to_json(e.session_id::text)))
		FROM e
	`, sessionID, in.Kind, in.Source, payloadBytes, telemetryBytes, searchText, NotifyChannel).Scan(
		&ev.ID, &ev.SessionID, &ev.Seq, &ev.Kind, &ev.Source,
		&ev.Payload, &ev.Telemetry, &ev.CreatedAt, &ignored,
	)
	if err != nil {
		// No row comes back only for a session that does not exist, which callers tell by ErrNoRows.
		return nil, fmt.Errorf("lock session %s: %w", sessionID, err)
	}
	return &ev, nil
}

// MaxEventsRangeLimit is a safe default row cap for range reads requested by API and tool callers.
const MaxEventsRangeLimit = 5000

// ReadEventsRange returns events in seq order from the database.
// An optional positive limit caps the number of rows returned.
func (s *Store) ReadEventsRange(ctx context.Context, sessionID uuid.UUID, startSeq, endSeq int64, limit ...int) ([]Event, error) {
	if startSeq < 1 {
		startSeq = 1
	}
	query := `
		SELECT id, session_id, seq, kind, source, payload, telemetry, created_at
		FROM session_events
		WHERE session_id = $1 AND seq >= $2`
	args := []any{sessionID, startSeq}
	if endSeq > 0 {
		args = append(args, endSeq)
		query += fmt.Sprintf(` AND seq <= $%d`, len(args))
	}
	query += ` ORDER BY seq ASC`
	if len(limit) > 0 && limit[0] > 0 {
		args = append(args, limit[0])
		query += fmt.Sprintf(` LIMIT $%d`, len(args))
	}

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []Event
	for rows.Next() {
		var ev Event
		if err := rows.Scan(
			&ev.ID, &ev.SessionID, &ev.Seq, &ev.Kind, &ev.Source,
			&ev.Payload, &ev.Telemetry, &ev.CreatedAt,
		); err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, rows.Err()
}

func marshalRaw(v any) ([]byte, error) {
	if raw, ok := v.(json.RawMessage); ok {
		return raw, nil
	}
	if raw, ok := v.([]byte); ok {
		return raw, nil
	}
	return json.Marshal(v)
}

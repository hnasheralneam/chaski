package store

import (
	"context"
	"encoding/json"
	"fmt"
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
	KindPiEvent          = "pi/event"
	KindSystemNotice     = "system/notice"
	KindRunInterrupted   = "run/interrupted"
	KindRunResumed       = "run/resumed"
	KindApprovalRequest  = "approval/request"
	KindApprovalDecision = "approval/decision"
	KindFileUndo         = "file/undo"
)

type Event struct {
	ID         int64           `json:"id"`
	SessionID  uuid.UUID       `json:"session_id"`
	Seq        int64           `json:"seq"`
	Kind       string          `json:"kind"`
	Source     string          `json:"source"`
	Payload    json.RawMessage `json:"payload"`
	Telemetry  json.RawMessage `json:"telemetry,omitempty"`
	SearchText string          `json:"-"`
	CreatedAt  time.Time       `json:"created_at"`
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

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var lastSeq int64
	if err := tx.QueryRow(ctx, `SELECT last_seq FROM sessions WHERE id = $1 FOR UPDATE`, sessionID).Scan(&lastSeq); err != nil {
		return nil, fmt.Errorf("lock session %s: %w", sessionID, err)
	}
	nextSeq := lastSeq + 1

	var ev Event
	err = tx.QueryRow(ctx, `
		INSERT INTO session_events (session_id, seq, kind, source, payload, telemetry, search_text)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, session_id, seq, kind, source, payload, telemetry, search_text, created_at
	`, sessionID, nextSeq, in.Kind, in.Source, payloadBytes, telemetryBytes, searchText).Scan(
		&ev.ID, &ev.SessionID, &ev.Seq, &ev.Kind, &ev.Source,
		&ev.Payload, &ev.Telemetry, &ev.SearchText, &ev.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sessions SET last_seq = $2, updated_at = now(), seen_at = NULL
		WHERE id = $1 AND last_seq = $3`, sessionID, nextSeq, lastSeq); err != nil {
		return nil, err
	}

	note, _ := json.Marshal(map[string]any{
		"type":       "event",
		"session_id": sessionID.String(),
		"seq":        nextSeq,
		"kind":       in.Kind,
	})
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, string(note)); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &ev, nil
}

func (s *Store) ListEvents(ctx context.Context, sessionID uuid.UUID) ([]Event, error) {
	return s.ReadEventsRange(ctx, sessionID, 1, 0)
}

// ReadEventsRange returns events in seq order. Request bodies are omitted because they are rebuilt from the log on demand.
func (s *Store) ReadEventsRange(ctx context.Context, sessionID uuid.UUID, startSeq, endSeq int64) ([]Event, error) {
	if startSeq < 1 {
		startSeq = 1
	}
	query := `
		SELECT id, session_id, seq, kind, source, payload - 'request_json', telemetry, search_text, created_at
		FROM session_events
		WHERE session_id = $1 AND seq >= $2`
	args := []any{sessionID, startSeq}
	if endSeq > 0 {
		query += ` AND seq <= $3`
		args = append(args, endSeq)
	}
	query += ` ORDER BY seq ASC`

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
			&ev.Payload, &ev.Telemetry, &ev.SearchText, &ev.CreatedAt,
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

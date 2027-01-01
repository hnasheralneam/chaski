package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// KindRewind hides every earlier event from its from_seq on, so an edited message replaces what followed it.
const KindRewind = "session/rewind"

type rewindPayload struct {
	FromSeq int64 `json:"from_seq"`
}

// ActiveEvents drops the events that later rewinds took back, and the rewinds themselves.
func ActiveEvents(events []Event) []Event {
	rewound := false
	for _, ev := range events {
		if ev.Kind == KindRewind {
			rewound = true
			break
		}
	}
	if !rewound {
		return events
	}
	out := make([]Event, 0, len(events))
	for _, ev := range events {
		if ev.Kind != KindRewind {
			out = append(out, ev)
			continue
		}
		p := payloadOf[rewindPayload](&ev)
		for len(out) > 0 && out[len(out)-1].Seq >= p.FromSeq {
			out = out[:len(out)-1]
		}
	}
	return out
}

// Rewind takes back a user message and everything after it. The events stay in the log.
func (s *Store) Rewind(ctx context.Context, id uuid.UUID, fromSeq int64) error {
	events, err := s.ListEvents(ctx, id)
	if err != nil {
		return err
	}
	for _, ev := range ActiveEvents(events) {
		if ev.Seq == fromSeq && ev.Kind == KindUserMessage {
			_, err := s.AppendEvent(ctx, id, EventInput{Kind: KindRewind, Source: "system", Payload: rewindPayload{FromSeq: fromSeq}})
			return err
		}
	}
	return fmt.Errorf("message %d is not part of the current conversation", fromSeq)
}

// Branch copies a session up to and including one event into a new session with the same settings.
func (s *Store) Branch(ctx context.Context, id uuid.UUID, seq int64) (*Session, error) {
	src, err := s.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if seq < 1 || seq > src.LastSeq {
		return nil, fmt.Errorf("session has no event %d", seq)
	}
	headerJSON, err := json.Marshal(src.RequestHeader)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// The original cannot be deleted before the copy is there, so the files both mention stay.
	if err := tx.QueryRow(ctx, `SELECT id FROM sessions WHERE id = $1 FOR KEY SHARE`, id).Scan(&id); err != nil {
		return nil, err
	}
	var foldersJSON []byte
	if len(src.LocalFolders) > 0 {
		foldersJSON, err = json.Marshal(src.LocalFolders)
		if err != nil {
			return nil, err
		}
	}
	sess, err := s.scanSession(tx.QueryRow(ctx, `
		INSERT INTO sessions (title, model_alias, workspace_path, request_header, effort, approval, last_seq, branch_seq, memory_seq, local_folders)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7, $8)
		RETURNING `+sessionColumns, Truncate(src.Title, 90)+" (branch)", src.ModelAlias, src.WorkspacePath, headerJSON, src.Effort, src.Approval, seq, foldersJSON))
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO session_events (session_id, seq, kind, source, payload, telemetry, search_text, created_at)
		SELECT $1, seq, kind, source, payload, telemetry, search_text, created_at
		FROM session_events WHERE session_id = $2 AND seq <= $3`, sess.ID, id, seq); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.notify(ctx, "session_created", sess.ID)
	return sess, nil
}

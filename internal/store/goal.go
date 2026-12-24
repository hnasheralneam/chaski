package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// Goal statuses.
const (
	GoalActive  = "active"
	GoalPaused  = "paused"
	GoalBlocked = "blocked" // the agent needs the user
	GoalDone    = "done"
)

// Goal is what a session works toward on its own, one turn ("round") after another.
type Goal struct {
	// ID changes with the objective, so a round never reports on a goal that replaced its own.
	ID        string `json:"id"`
	Objective string `json:"objective"`
	Status    string `json:"status"`
	Rounds    int    `json:"rounds"`
	MaxRounds int    `json:"max_rounds"`
	// Note says why the goal is paused or blocked, if there is more to say than that.
	Note string `json:"note,omitempty"`
	// Attachments go out with the first round.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// UpdateGoal replaces a session's goal with what change makes of it; both may be nil. An error from change leaves the
// goal as it is.
func (s *Store) UpdateGoal(ctx context.Context, id uuid.UUID, change func(*Goal) (*Goal, error)) (*Goal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT goal FROM sessions WHERE id = $1 FOR UPDATE`, id).Scan(&raw); err != nil {
		return nil, err
	}
	var goal *Goal
	if raw != nil {
		if err := json.Unmarshal(raw, &goal); err != nil {
			return nil, err
		}
	}
	if goal, err = change(goal); err != nil {
		return nil, err
	}
	raw = nil
	if goal != nil {
		if raw, err = json.Marshal(goal); err != nil {
			return nil, err
		}
		raw = cleanJSON(raw)
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET goal = $2 WHERE id = $1`, id, raw); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.notify(ctx, "session_updated", id)
	return goal, nil
}

// PauseActiveGoals pauses every goal a previous process was working on.
func (s *Store) PauseActiveGoals(ctx context.Context, note string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET goal = goal || jsonb_build_object('status', $1::text, 'note', $2::text)
		WHERE goal->>'status' = $3`, GoalPaused, note, GoalActive)
	return err
}

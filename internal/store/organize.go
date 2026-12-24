package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) SetSessionArchived(ctx context.Context, id uuid.UUID, archived bool) error {
	var q string
	if archived {
		q = `UPDATE sessions SET archived_at = COALESCE(archived_at, now()), updated_at = now() WHERE id = $1`
	} else {
		q = `UPDATE sessions SET archived_at = NULL, updated_at = now() WHERE id = $1`
	}
	tag, err := s.pool.Exec(ctx, q, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	s.notify(ctx, "session_updated", id)
	return nil
}

// SetSessionPinned leaves updated_at alone, because pinning is not activity.
func (s *Store) SetSessionPinned(ctx context.Context, id uuid.UUID, pinned bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET pinned_at = CASE WHEN $2 THEN COALESCE(pinned_at, now()) END WHERE id = $1`, id, pinned)
	if err == nil {
		s.notify(ctx, "session_updated", id)
	}
	return err
}

package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// keptNotices is how many notices are kept; older ones are deleted as new ones arrive.
const keptNotices = 100

// Notice is something the user was notified about. Title is the session's current title.
type Notice struct {
	ID        int64      `json:"id"`
	SessionID uuid.UUID  `json:"session_id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Urgent    bool       `json:"urgent"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at,omitempty"`
}

func (s *Store) AddNotice(ctx context.Context, sessionID uuid.UUID, body string, urgent bool) error {
	if _, err := s.pool.Exec(ctx, `INSERT INTO notices (session_id, body, urgent) VALUES ($1, $2, $3)`,
		sessionID, cleanText(body), urgent); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM notices WHERE id <= (SELECT id FROM notices ORDER BY id DESC OFFSET $1 LIMIT 1)`, keptNotices)
	s.notify(ctx, "notices_updated", sessionID)
	return err
}

// Notices lists what the user was notified about, newest first.
func (s *Store) Notices(ctx context.Context) ([]Notice, error) {
	return collect[Notice](ctx, s, `SELECT n.id, n.session_id, s.title, n.body, n.urgent, n.created_at, n.read_at
		FROM notices n JOIN sessions s ON s.id = n.session_id ORDER BY n.id DESC LIMIT $1`, keptNotices)
}

func (s *Store) MarkNoticesRead(ctx context.Context, ids []int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE notices SET read_at = now() WHERE id = ANY($1) AND read_at IS NULL`, ids)
	if err == nil && tag.RowsAffected() > 0 {
		s.notify(ctx, "notices_updated", uuid.Nil)
	}
	return err
}

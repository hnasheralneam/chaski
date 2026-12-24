package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type SearchOptions struct {
	SessionID *uuid.UUID
	Since     *time.Time
	Limit     int
}

type SearchHit struct {
	SessionID uuid.UUID `json:"session_id"`
	Title     string    `json:"title"`
	Seq       int64     `json:"seq"`
	Kind      string    `json:"kind"`
	Snippet   string    `json:"snippet"`
	Rank      float64   `json:"rank"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
}

// SearchSessions runs Postgres full-text search across raw session_events.
func (s *Store) SearchSessions(ctx context.Context, query string, opts SearchOptions) ([]SearchHit, error) {
	if opts.Limit <= 0 {
		opts.Limit = 10
	}
	sqlStr := `
		SELECT e.session_id, s.title, e.seq, e.kind,
		       ts_headline('english', e.search_text, q, 'MaxFragments=2, MaxWords=24, MinWords=8'),
		       ts_rank_cd(e.search_tsv, q) AS rank,
		       (s.archived_at IS NOT NULL) AS archived,
		       e.created_at
		FROM session_events e
		JOIN sessions s ON s.id = e.session_id,
		     websearch_to_tsquery('english', $1) q
		WHERE e.search_tsv @@ q`
	args := []any{query}
	idx := 2
	if opts.SessionID != nil {
		sqlStr += fmt.Sprintf(" AND e.session_id = $%d", idx)
		args = append(args, *opts.SessionID)
		idx++
	}
	if opts.Since != nil {
		sqlStr += fmt.Sprintf(" AND e.created_at >= $%d", idx)
		args = append(args, *opts.Since)
		idx++
	}
	sqlStr += fmt.Sprintf(" ORDER BY rank DESC, e.created_at DESC LIMIT $%d", idx)
	args = append(args, opts.Limit)

	rows, err := s.pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.SessionID, &h.Title, &h.Seq, &h.Kind, &h.Snippet, &h.Rank, &h.Archived, &h.CreatedAt); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

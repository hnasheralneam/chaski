package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type SearchOptions struct {
	SessionID *uuid.UUID
	// ExcludeSession hides one session, so an agent searching its history does not find its own question.
	ExcludeSession *uuid.UUID
	Since          *time.Time
	Limit          int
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

const searchSelect = `
	SELECT e.session_id, s.title, e.seq, e.kind, %s, %s AS rank,
	       (s.archived_at IS NOT NULL) AS archived, e.created_at
	FROM session_events e
	JOIN sessions s ON s.id = e.session_id%s
	WHERE %s
	  AND NOT (e.kind IN ('tool/call', 'tool/result') AND e.payload->>'name' IN ('session_search', 'session_read'))`

// Conversation text outranks tool traffic, which repeats terms without saying much. Of similar matches the newer one
// wins, since facts change; an old match keeps a fifth of its rank, so what was only said once is still found. The root
// keeps a text that merely repeats the terms from winning over a newer one.
const searchRank = `sqrt(ts_rank(e.search_tsv, q, 1)) * (CASE WHEN e.kind IN ('user/message', 'assistant/message') THEN 2 ELSE 1 END)
	* (0.2 + 0.8 / (1 + extract(epoch FROM now() - e.created_at) / 86400 / 14))::float8`

const searchHeadline = `ts_headline('english', e.search_text, q, 'MaxFragments=2, MaxWords=24, MinWords=8')`

// SearchSessions runs full-text search over raw session_events. It widens step by step until something matches:
// all terms, any term, then a literal substring of conversation text (for queries made only of stop words).
func (s *Store) SearchSessions(ctx context.Context, query string, opts SearchOptions) ([]SearchHit, error) {
	query = strings.TrimSpace(cleanText(query))
	if query == "" {
		return nil, nil
	}
	if opts.Limit <= 0 {
		opts.Limit = 10
	}
	opts.Limit = min(opts.Limit, 100)
	attempts := []string{
		fmt.Sprintf(searchSelect, searchHeadline, searchRank, `, websearch_to_tsquery('english', $1) q`, `e.search_tsv @@ q`),
		fmt.Sprintf(searchSelect, searchHeadline, searchRank,
			`, (SELECT replace(plainto_tsquery('english', $1)::text, ' & ', ' | ')::tsquery AS q) any_term`, `e.search_tsv @@ q`),
	}
	allowLiteral := true
	if strings.Contains(query, `"`) || strings.HasPrefix(query, "-") || strings.Contains(query, " -") {
		// Quotes and exclusions are explicit; widening would return what the user ruled out.
		attempts = attempts[:1]
		allowLiteral = false
	}
	for _, sqlStr := range attempts {
		hits, err := s.runSearch(ctx, sqlStr, query, opts)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
	}
	if allowLiteral {
		// Only fall back to the unindexed substring scan when the query consists solely of stop words.
		var empty bool
		if err := s.pool.QueryRow(ctx, `SELECT plainto_tsquery('english', $1) = ''::tsquery`, query).Scan(&empty); err != nil {
			return nil, err
		}
		if empty {
			literal := fmt.Sprintf(searchSelect, `substr(e.search_text, greatest(1, strpos(lower(e.search_text), lower($1)) - 60), 200)`, `1.0::float8`,
				``, `e.kind IN ('user/message', 'assistant/message') AND strpos(lower(e.search_text), lower($1)) > 0`)
			return s.runSearch(ctx, literal, query, opts)
		}
	}
	return nil, nil
}

func (s *Store) runSearch(ctx context.Context, sqlStr, query string, opts SearchOptions) ([]SearchHit, error) {
	args := []any{query}
	where := func(cond string, v any) {
		args = append(args, v)
		sqlStr += fmt.Sprintf(" AND "+cond, len(args))
	}
	if opts.SessionID != nil {
		where("e.session_id = $%d", *opts.SessionID)
	}
	if opts.ExcludeSession != nil {
		where("e.session_id <> $%d", *opts.ExcludeSession)
	}
	if opts.Since != nil {
		where("e.created_at >= $%d", *opts.Since)
	}
	args = append(args, opts.Limit)
	sqlStr += fmt.Sprintf(" ORDER BY rank DESC, e.created_at DESC LIMIT $%d", len(args))

	rows, err := s.pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SearchHit])
}

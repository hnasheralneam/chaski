package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// UsageRow totals one model's calls on one day, or over the whole period when grouped by model only.
type UsageRow struct {
	Day              string  `json:"day,omitempty"`
	Model            string  `json:"model"`
	Calls            int64   `json:"calls"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CachedTokens     int64   `json:"cached_tokens"`
	CompletionTokens int64   `json:"completion_tokens"`
	TTFTMs           float64 `json:"ttft_ms"`
	PrefillTPS       float64 `json:"prefill_tps"`
	DecodeTPS        float64 `json:"decode_tps"`
}

// UsageCall is one model call, named so the UI can open it in the Turn Inspector.
type UsageCall struct {
	SessionID        uuid.UUID `json:"session_id"`
	Title            string    `json:"title"`
	Seq              int64     `json:"seq"`
	Model            string    `json:"model"`
	PromptTokens     int64     `json:"prompt_tokens"`
	CachedTokens     int64     `json:"cached_tokens"`
	CompletionTokens int64     `json:"completion_tokens"`
	TTFTMs           int64     `json:"ttft_ms"`
	TotalMs          int64     `json:"total_ms"`
	CreatedAt        time.Time `json:"created_at"`
}

// UsageSession totals the calls of one session.
type UsageSession struct {
	SessionID        uuid.UUID `json:"session_id"`
	Title            string    `json:"title"`
	Calls            int64     `json:"calls"`
	PromptTokens     int64     `json:"prompt_tokens"`
	CachedTokens     int64     `json:"cached_tokens"`
	CompletionTokens int64     `json:"completion_tokens"`
}

type Usage struct {
	Days     []UsageRow     `json:"days"`
	Models   []UsageRow     `json:"models"`
	Sessions []UsageSession `json:"sessions"`
	Slowest  []UsageCall    `json:"slowest"`
}

// Events copied into a branch were already counted in the session they came from.
const usageCalls = `
	WITH calls AS (
		SELECT e.session_id, COALESCE(p.title, s.title) AS title, COALESCE(p.id, s.id) AS root_id, e.seq, e.kind, e.created_at,
		       COALESCE(NULLIF(e.payload->>'model', ''), 'unknown') AS model,
		       COALESCE((e.telemetry->>'prompt_tokens')::bigint, 0) AS prompt,
		       COALESCE((e.telemetry->>'cached_tokens')::bigint, 0) AS cached,
		       COALESCE((e.telemetry->>'completion_tokens')::bigint, 0) AS completion,
		       COALESCE((e.telemetry->>'ttft_ms')::float8, 0) AS ttft,
		       COALESCE((e.telemetry->>'total_ms')::float8, 0) AS total,
		       COALESCE((e.telemetry->>'prefill_tps')::float8, 0) AS prefill,
		       COALESCE((e.telemetry->>'decode_tps')::float8, 0) AS decode
		FROM session_events e
		JOIN sessions s ON s.id = e.session_id
		LEFT JOIN sessions p ON p.id = s.parent_id
		WHERE e.telemetry IS NOT NULL AND e.kind IN ('assistant/message', 'compaction/summary')
		  AND e.seq > s.branch_seq AND e.created_at >= $1
	)`

const usageTotals = `model, count(*), sum(prompt)::bigint, sum(cached)::bigint, sum(completion)::bigint,
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY ttft), 0),
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY prefill) FILTER (WHERE prefill > 0), 0),
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY decode) FILTER (WHERE decode > 0), 0)`

// Usage totals model calls since the given time. Days follow the given time zone; speeds are medians.
func (s *Store) Usage(ctx context.Context, since time.Time, zone string) (*Usage, error) {
	if zone == "" || zone == "Local" {
		zone = "UTC"
	}
	var u Usage
	var err error
	if u.Days, err = collect[UsageRow](ctx, s, usageCalls+`
		SELECT to_char(created_at AT TIME ZONE $2, 'YYYY-MM-DD') AS day, `+usageTotals+`
		FROM calls GROUP BY day, model ORDER BY day, model`, since, zone); err != nil {
		return nil, err
	}
	if u.Models, err = collect[UsageRow](ctx, s, usageCalls+`
		SELECT '', `+usageTotals+` FROM calls GROUP BY model ORDER BY sum(prompt + completion) DESC`, since); err != nil {
		return nil, err
	}
	if u.Sessions, err = collect[UsageSession](ctx, s, usageCalls+`
		SELECT root_id, max(title), count(*), sum(prompt)::bigint, sum(cached)::bigint, sum(completion)::bigint
		FROM calls GROUP BY root_id ORDER BY sum(prompt + completion) DESC LIMIT 10`, since); err != nil {
		return nil, err
	}
	u.Slowest, err = collect[UsageCall](ctx, s, usageCalls+`
		SELECT session_id, title, seq, model, prompt, cached, completion, ttft::bigint, total::bigint, created_at
		FROM calls WHERE kind = 'assistant/message' ORDER BY total DESC LIMIT 10`, since)
	return &u, err
}

func collect[T any](ctx context.Context, s *Store, sql string, args ...any) ([]T, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

package store

import (
	"context"
	"encoding/json"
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
	WITH calls AS MATERIALIZED (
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

const usageTotals = `model, count(*) AS calls, sum(prompt)::bigint AS prompt_tokens, sum(cached)::bigint AS cached_tokens, sum(completion)::bigint AS completion_tokens,
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY ttft), 0) AS ttft_ms,
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY prefill) FILTER (WHERE prefill > 0), 0) AS prefill_tps,
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY decode) FILTER (WHERE decode > 0), 0) AS decode_tps`

// Usage totals model calls since the given time. Days follow the given time zone; speeds are medians.
func (s *Store) Usage(ctx context.Context, since time.Time, zone string) (*Usage, error) {
	if zone == "" || zone == "Local" {
		zone = "UTC"
	}
	var daysJSON, modelsJSON, sessionsJSON, slowestJSON []byte
	err := s.pool.QueryRow(ctx, usageCalls+`
		SELECT
			COALESCE((
				SELECT json_agg(row_to_json(d) ORDER BY d.day, d.model)
				FROM (
					SELECT to_char(created_at AT TIME ZONE $2, 'YYYY-MM-DD') AS day, `+usageTotals+`
					FROM calls GROUP BY day, model
				) d
			), '[]'::json),
			COALESCE((
				SELECT json_agg(row_to_json(m) ORDER BY m.total_tokens DESC)
				FROM (
					SELECT '' AS day, `+usageTotals+`, sum(prompt + completion) AS total_tokens
					FROM calls GROUP BY model
				) m
			), '[]'::json),
			COALESCE((
				SELECT json_agg(row_to_json(ss) ORDER BY ss.total_tokens DESC)
				FROM (
					SELECT root_id AS session_id, max(title) AS title, count(*) AS calls,
					       sum(prompt)::bigint AS prompt_tokens, sum(cached)::bigint AS cached_tokens, sum(completion)::bigint AS completion_tokens,
					       sum(prompt + completion) AS total_tokens
					FROM calls GROUP BY root_id ORDER BY total_tokens DESC LIMIT 10
				) ss
			), '[]'::json),
			COALESCE((
				SELECT json_agg(row_to_json(sl) ORDER BY sl.total_ms DESC)
				FROM (
					SELECT session_id, title, seq, model, prompt AS prompt_tokens, cached AS cached_tokens, completion AS completion_tokens,
					       ttft::bigint AS ttft_ms, total::bigint AS total_ms, created_at
					FROM calls WHERE kind = 'assistant/message' ORDER BY total DESC LIMIT 10
				) sl
			), '[]'::json)`, since, zone).Scan(&daysJSON, &modelsJSON, &sessionsJSON, &slowestJSON)
	if err != nil {
		return nil, err
	}
	var u Usage
	if err := json.Unmarshal(daysJSON, &u.Days); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(modelsJSON, &u.Models); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(sessionsJSON, &u.Sessions); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(slowestJSON, &u.Slowest); err != nil {
		return nil, err
	}
	return &u, nil
}

func collect[T any](ctx context.Context, s *Store, sql string, args ...any) ([]T, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

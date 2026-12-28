package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

func (s *Store) SavePushSubscription(ctx context.Context, sub PushSubscription) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, p256dh, auth) VALUES ($1, $2, $3)
		ON CONFLICT (endpoint) DO UPDATE SET p256dh = $2, auth = $3`, sub.Endpoint, sub.P256dh, sub.Auth)
	return err
}

func (s *Store) DeletePushSubscription(ctx context.Context, endpoint string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE endpoint = $1`, endpoint)
	return err
}

func (s *Store) PushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	return collect[PushSubscription](ctx, s, `SELECT endpoint, p256dh, auth FROM push_subscriptions`)
}

// InitState returns the value stored under key, first storing what create makes if there is none.
func InitState[T any](ctx context.Context, s *Store, key string, create func() (T, error)) (T, error) {
	var raw []byte
	var v T
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_state WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		if v, err = create(); err != nil {
			return v, err
		}
		if raw, err = json.Marshal(v); err != nil {
			return v, err
		}
		// Another process may have stored one first; the stored value wins.
		err = s.pool.QueryRow(ctx, `INSERT INTO app_state (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = app_state.value RETURNING value`, key, raw).Scan(&raw)
	}
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(raw, &v)
	return v, err
}

// LoadState reads a JSON value stored under key in app_state. ok is false when no entry exists.
func LoadState[T any](ctx context.Context, s *Store, key string) (v T, ok bool, err error) {
	var raw []byte
	err = s.pool.QueryRow(ctx, `SELECT value FROM app_state WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, false, nil
	}
	if err != nil {
		return v, false, err
	}
	err = json.Unmarshal(raw, &v)
	return v, err == nil, err
}

// SaveState writes a JSON value under key in app_state.
func SaveState[T any](ctx context.Context, s *Store, key string, v T) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO app_state (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = $2`, key, raw)
	return err
}

// SessionsToReview lists sessions that went quiet before the given time with messages not yet checked for lasting facts.
func (s *Store) SessionsToReview(ctx context.Context, quietSince time.Time, skip []uuid.UUID) ([]Session, error) {
	return s.listSessions(ctx, `SELECT `+sessionColumns+` FROM sessions s
		WHERE NOT hidden AND status = 'idle' AND updated_at < $1 AND NOT (id = ANY(COALESCE($2::uuid[], '{}'))) AND EXISTS (
			SELECT 1 FROM session_events e WHERE e.session_id = s.id AND e.seq > s.memory_seq
			  AND e.kind = 'user/message' AND e.source IN ('web', 'discord'))
		ORDER BY updated_at LIMIT 5`, quietSince, skip)
}

// MarkReviewed records that messages up to seq were checked for lasting facts.
func (s *Store) MarkReviewed(ctx context.Context, id uuid.UUID, seq int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET memory_seq = $2 WHERE id = $1`, id, seq)
	return err
}

package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const sessionTokenPrefix = "chk_st_"

// SessionToken describes a scoped external message token without its plaintext secret.
type SessionToken struct {
	ID        uuid.UUID  `json:"id"`
	SessionID uuid.UUID  `json:"session_id"`
	Label     string     `json:"label"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CreateSessionToken mints a scoped token for a single session, returning the plaintext once.
func (s *Store) CreateSessionToken(ctx context.Context, sessionID uuid.UUID, label string, expiresAt *time.Time) (*SessionToken, string, error) {
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, "", err
	}
	raw := sessionTokenPrefix + hex.EncodeToString(buf[:])
	t := &SessionToken{
		ID:        uuid.New(),
		SessionID: sessionID,
		Label:     cleanText(label),
		ExpiresAt: expiresAt,
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO session_tokens (id, session_id, label, token_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at
	`, t.ID, t.SessionID, t.Label, hashSessionToken(raw), t.ExpiresAt).Scan(&t.CreatedAt)
	if err != nil {
		return nil, "", err
	}
	return t, raw, nil
}

// ListSessionTokens returns metadata for all tokens belonging to a session.
func (s *Store) ListSessionTokens(ctx context.Context, sessionID uuid.UUID) ([]SessionToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id, label, expires_at, revoked_at, created_at
		FROM session_tokens
		WHERE session_id = $1
		ORDER BY created_at DESC
	`, sessionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SessionToken])
}

// RevokeSessionToken marks a token revoked if it belongs to sessionID.
func (s *Store) RevokeSessionToken(ctx context.Context, sessionID, tokenID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE session_tokens SET revoked_at = now()
		WHERE id = $1 AND session_id = $2 AND revoked_at IS NULL
	`, tokenID, sessionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// LookupSessionToken returns the active token metadata for a raw Bearer token, or pgx.ErrNoRows if invalid/revoked/expired.
func (s *Store) LookupSessionToken(ctx context.Context, raw string) (*SessionToken, error) {
	if len(raw) <= len(sessionTokenPrefix) || raw[:len(sessionTokenPrefix)] != sessionTokenPrefix {
		return nil, errors.New("invalid token prefix")
	}
	var t SessionToken
	err := s.pool.QueryRow(ctx, `
		SELECT id, session_id, label, expires_at, revoked_at, created_at
		FROM session_tokens
		WHERE token_hash = $1
		  AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > now())
	`, hashSessionToken(raw)).Scan(&t.ID, &t.SessionID, &t.Label, &t.ExpiresAt, &t.RevokedAt, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

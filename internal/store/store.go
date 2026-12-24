package store

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"chaski/internal/config"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const NotifyChannel = "chaski_events"

type Store struct {
	pool *pgxpool.Pool
	dsn  string
}

type Session struct {
	ID              uuid.UUID            `json:"id"`
	Title           string               `json:"title"`
	ModelAlias      string               `json:"model_alias"`
	WorkspacePath   string               `json:"workspace_path"`
	DiscordMsgID    *string              `json:"discord_msg_id,omitempty"`
	DiscordThreadID *string              `json:"discord_thread_id,omitempty"`
	RequestHeader   config.RequestHeader `json:"request_header"`
	LastSeq         int64                `json:"last_seq"`
	Status          string               `json:"status"`
	ArchivedAt      *time.Time           `json:"archived_at,omitempty"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
}

func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	s := &Store{pool: pool, dsn: dsn}
	if err := s.Migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) Migrate(ctx context.Context) error {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		sqlBytes, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, string(sqlBytes)); err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
	}
	return nil
}

func (s *Store) CreateSession(ctx context.Context, title, modelAlias, workspacePath string, header *config.RequestHeader) (*Session, error) {
	if title == "" {
		title = "New Session"
	}
	if modelAlias == "" {
		modelAlias = "main"
	}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}

	var sess Session
	var rawHeader []byte
	err = s.pool.QueryRow(ctx, `
		INSERT INTO sessions (title, model_alias, workspace_path, request_header)
		VALUES ($1, $2, $3, $4)
		RETURNING id, title, model_alias, workspace_path, discord_msg_id, discord_thread_id,
		          request_header, last_seq, status, archived_at, created_at, updated_at
	`, title, modelAlias, workspacePath, headerJSON).Scan(
		&sess.ID, &sess.Title, &sess.ModelAlias, &sess.WorkspacePath,
		&sess.DiscordMsgID, &sess.DiscordThreadID, &rawHeader,
		&sess.LastSeq, &sess.Status, &sess.ArchivedAt, &sess.CreatedAt, &sess.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawHeader, &sess.RequestHeader); err != nil {
		return nil, err
	}
	_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
		fmt.Sprintf(`{"type":"session_created","session_id":"%s"}`, sess.ID))
	return &sess, nil
}

func (s *Store) GetSession(ctx context.Context, id uuid.UUID) (*Session, error) {
	return s.scanSession(s.pool.QueryRow(ctx, `
		SELECT id, title, model_alias, workspace_path, discord_msg_id, discord_thread_id,
		       request_header, last_seq, status, archived_at, created_at, updated_at
		FROM sessions WHERE id = $1
	`, id))
}

func (s *Store) GetSessionByDiscordThread(ctx context.Context, threadID string) (*Session, error) {
	return s.scanSession(s.pool.QueryRow(ctx, `
		SELECT id, title, model_alias, workspace_path, discord_msg_id, discord_thread_id,
		       request_header, last_seq, status, archived_at, created_at, updated_at
		FROM sessions WHERE discord_thread_id = $1
	`, threadID))
}

func (s *Store) ListSessions(ctx context.Context, limit int, includeArchived ...bool) ([]Session, error) {
	if limit <= 0 {
		limit = 100
	}
	incArchived := len(includeArchived) > 0 && includeArchived[0]
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, model_alias, workspace_path, discord_msg_id, discord_thread_id,
		       request_header, last_seq, status, archived_at, created_at, updated_at
		FROM sessions
		WHERE ($2 OR archived_at IS NULL)
		ORDER BY updated_at DESC LIMIT $1
	`, limit, incArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		sess, err := s.scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sess)
	}
	return out, rows.Err()
}

func (s *Store) UpdateSessionStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET status = $2, updated_at = now() WHERE id = $1`, id, status)
	if err == nil {
		_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
			fmt.Sprintf(`{"type":"session_status","session_id":"%s","status":"%s"}`, id, status))
	}
	return err
}

func (s *Store) UpdateSessionTitle(ctx context.Context, id uuid.UUID, title string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET title = $2, updated_at = now() WHERE id = $1`, id, title)
	if err == nil {
		_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
			fmt.Sprintf(`{"type":"session_updated","session_id":"%s"}`, id))
	}
	return err
}

func (s *Store) UpdateSessionModel(ctx context.Context, id uuid.UUID, modelAlias string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET model_alias = $2, updated_at = now() WHERE id = $1`, id, modelAlias)
	return err
}

func (s *Store) UpdateSessionHeader(ctx context.Context, id uuid.UUID, header *config.RequestHeader) error {
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE sessions SET request_header = $2, updated_at = now() WHERE id = $1`, id, headerJSON)
	return err
}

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
	_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
		fmt.Sprintf(`{"type":"session_updated","session_id":"%s"}`, id))
	return nil
}

func (s *Store) DeleteSession(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
		fmt.Sprintf(`{"type":"session_deleted","session_id":"%s"}`, id))
	return nil
}

func (s *Store) LinkDiscordThread(ctx context.Context, id uuid.UUID, msgID, threadID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET discord_msg_id = $2, discord_thread_id = $3, updated_at = now()
		WHERE id = $1
	`, id, msgID, threadID)
	return err
}

func (s *Store) PutBlob(ctx context.Context, sha256Hex, mimeType string, byteSize int64, diskPath string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO session_blobs (sha256, mime_type, byte_size, disk_path)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (sha256) DO NOTHING
	`, sha256Hex, mimeType, byteSize, diskPath)
	return err
}

func (s *Store) scanSession(row pgx.Row) (*Session, error) {
	var sess Session
	var rawHeader []byte
	err := row.Scan(
		&sess.ID, &sess.Title, &sess.ModelAlias, &sess.WorkspacePath,
		&sess.DiscordMsgID, &sess.DiscordThreadID, &rawHeader,
		&sess.LastSeq, &sess.Status, &sess.ArchivedAt, &sess.CreatedAt, &sess.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawHeader, &sess.RequestHeader); err != nil {
		return nil, err
	}
	return &sess, nil
}

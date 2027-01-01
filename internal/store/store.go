package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"

	"chaski/internal/config"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const NotifyChannel = "chaski_events"

// DefaultTitle marks a session that has not been named by the user or the title generator.
const DefaultTitle = "New Session"

const sessionFields = `last_seq, status, archived_at, created_at, updated_at,
	effort, approval, hidden, parent_id, parent_call_id, branch_seq, memory_seq, seen_at, pinned_at, goal, last_outcome, local_folders`

// Both column lists share their order, and the header comes last, so that the two reads scan into the same targets.
const metaColumns = `id, title, model_alias, workspace_path, discord_msg_id, discord_thread_id, ` + sessionFields

const sessionColumns = metaColumns + `, request_header`

// Approval modes: ApprovalAsk applies the approval rules, ApprovalFull runs every allowed call without asking,
// ApprovalPlan explores read-only and ends with a plan before executing.
const (
	ApprovalAsk  = "ask"
	ApprovalFull = "full"
	ApprovalPlan = "plan"
)

type Store struct {
	pool *pgxpool.Pool
	dsn  string
	logs logCache
}

// LocalFolder is a folder on the user's computer opened in a session via the desktop app.
type LocalFolder struct {
	ClientID     string `json:"client_id"`
	ComputerName string `json:"computer_name"`
	Path         string `json:"path"`
}

// SessionMeta is a session without its request header, which is large and only a model request needs.
type SessionMeta struct {
	ID              uuid.UUID  `json:"id"`
	Title           string     `json:"title"`
	ModelAlias      string     `json:"model_alias"`
	WorkspacePath   string     `json:"workspace_path"`
	DiscordMsgID    *string    `json:"discord_msg_id,omitempty"`
	DiscordThreadID *string    `json:"discord_thread_id,omitempty"`
	LastSeq         int64      `json:"last_seq"`
	Status          string     `json:"status"`
	ArchivedAt      *time.Time `json:"archived_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	Effort          string     `json:"effort"`
	Approval        string     `json:"approval"`
	// Hidden keeps subagents and scheduled runs out of the session list.
	Hidden       bool       `json:"hidden,omitempty"`
	ParentID     *uuid.UUID `json:"parent_id,omitempty"`
	ParentCallID string     `json:"parent_call_id,omitempty"`
	// Turns counts the model responses of a subagent. Only ChildSessions sets it, and only while the subagent works.
	Turns int `json:"turns,omitempty"`
	// SubagentsWorking says that background subagents work for the session, which may itself be idle. Only the API's
	// session lists set it.
	SubagentsWorking bool `json:"subagents_working,omitempty"`
	// BranchSeq is the last event copied from the session this one was branched from.
	BranchSeq int64 `json:"branch_seq,omitempty"`
	MemorySeq int64 `json:"-"`
	// SeenAt is the moment the session was last opened. A session with events after it is unread.
	SeenAt *time.Time `json:"seen_at,omitempty"`
	// PinnedAt is set while the session is kept at the top of the list.
	PinnedAt *time.Time `json:"pinned_at,omitempty"`
	Goal     *Goal      `json:"goal,omitempty"`
	// LastOutcome records how the session's last finished turn ended: ok, failed, paused, or stopped.
	LastOutcome string `json:"last_outcome,omitempty"`
	// LocalFolders lists folders on the user's computer opened in this session.
	LocalFolders []LocalFolder `json:"local_folders,omitempty"`
	// HeaderHash names the request header the session was frozen with, and HasHeader says one is there at all.
	HeaderHash string `json:"-"`
	HasHeader  bool   `json:"-"`

	rawGoal         []byte
	rawLocalFolders []byte
}

type Session struct {
	SessionMeta
	RequestHeader *config.RequestHeader `json:"request_header,omitempty"`
}

// NewSession holds the choices made when a session is created. Zero values mean the defaults.
type NewSession struct {
	Title         string
	ModelAlias    string
	WorkspacePath string
	Header        *config.RequestHeader
	Effort        string
	Approval      string
	LocalFolders  []LocalFolder
	Hidden        bool
	ParentID      *uuid.UUID
	ParentCallID  string
	// The Discord message and thread the session was started from, if any.
	DiscordMsgID    string
	DiscordThreadID string
}

// maxConns is the size of the connection pool: what the environment asks for, or else what suits the machine without
// taking up most of the 100 connections that PostgreSQL allows by default.
func maxConns(asked string, cpus int) int32 {
	const least = 4 // a transaction, the listener, and room for requests made meanwhile
	if n, err := strconv.ParseInt(asked, 10, 32); err == nil && n > 0 {
		return int32(max(n, least))
	}
	return int32(min(max(16, 4*cpus), 40))
}

func New(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	cfg.MaxConnIdleTime = 2 * time.Minute // each open connection holds memory in PostgreSQL
	// Enough for ten subagents to append to and read from their sessions at the same time.
	cfg.MaxConns = maxConns(os.Getenv("CHASKI_DB_MAX_CONNS"), runtime.NumCPU())
	cfg.MinConns = 2
	// Times come back in UTC whatever the server's zone is; pgx uses time.Local otherwise.
	cfg.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	s := &Store{pool: pool, dsn: dsn, logs: logCache{logs: make(map[logKey]*sessionLog)}}
	if err := s.Migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) CreateSession(ctx context.Context, n NewSession) (*Session, error) {
	if n.Title == "" {
		n.Title = DefaultTitle
	}
	if n.ModelAlias == "" {
		n.ModelAlias = "main"
	}
	if n.Approval == "" {
		n.Approval = ApprovalAsk
	}
	headerJSON, err := json.Marshal(n.Header)
	if err != nil {
		return nil, err
	}
	var foldersJSON []byte
	if len(n.LocalFolders) > 0 {
		foldersJSON, err = json.Marshal(n.LocalFolders)
		if err != nil {
			return nil, err
		}
	}
	sess, err := s.scanSession(s.pool.QueryRow(ctx, `
		INSERT INTO sessions (title, model_alias, workspace_path, request_header, effort, approval, hidden, parent_id, parent_call_id,
			discord_msg_id, discord_thread_id, local_folders)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''), NULLIF($11, ''), $12)
		RETURNING `+sessionColumns, cleanText(n.Title), n.ModelAlias, n.WorkspacePath, headerJSON,
		n.Effort, n.Approval, n.Hidden, n.ParentID, n.ParentCallID, n.DiscordMsgID, n.DiscordThreadID, foldersJSON))
	if err != nil {
		return nil, err
	}
	s.notify(ctx, "session_created", sess.ID)
	return sess, nil
}

func (s *Store) notify(ctx context.Context, kind string, id uuid.UUID) {
	_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
		fmt.Sprintf(`{"type":"%s","session_id":"%s"}`, kind, id))
}

func (s *Store) GetSession(ctx context.Context, id uuid.UUID) (*Session, error) {
	return s.scanSession(s.pool.QueryRow(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE id = $1`, id))
}

// GetSessionMeta reads a session without its request header, which only a model request needs.
func (s *Store) GetSessionMeta(ctx context.Context, id uuid.UUID) (*SessionMeta, error) {
	m := &SessionMeta{}
	err := s.pool.QueryRow(ctx, `SELECT `+metaColumns+`, request_header IS NOT NULL, COALESCE(request_header->>'header_hash', '')
		FROM sessions WHERE id = $1`, id).Scan(append(m.targets(), &m.HasHeader, &m.HeaderHash)...)
	if err != nil {
		return nil, err
	}
	return m, m.decodeGoal()
}

func (s *Store) GetSessionByDiscordThread(ctx context.Context, threadID string) (*Session, error) {
	return s.scanSession(s.pool.QueryRow(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE discord_thread_id = $1`, threadID))
}

// ListSessions returns the pinned and the most recent sessions without their request_header, which only a single-session read needs.
func (s *Store) ListSessions(ctx context.Context, limit int, includeArchived ...bool) ([]Session, error) {
	incArchived := len(includeArchived) > 0 && includeArchived[0]
	return s.ListSessionsPage(ctx, limit, 0, incArchived)
}

// ListSessionsPage returns a page of pinned and most recent sessions without their request_header.
func (s *Store) ListSessionsPage(ctx context.Context, limit, offset int, includeArchived bool) ([]Session, error) {
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	return s.listSessions(ctx, `SELECT `+metaColumns+`, NULL::jsonb FROM sessions
		WHERE NOT hidden AND ($3 OR archived_at IS NULL)
		ORDER BY pinned_at IS NULL, updated_at DESC LIMIT $1 OFFSET $2
	`, limit, offset, includeArchived)
}

// MarkSessionSeen records that the session was opened now, clearing its unread state.
func (s *Store) MarkSessionSeen(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET seen_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) UpdateSessionStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET status = $2, updated_at = now() WHERE id = $1`, id, status)
	if err == nil {
		_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel,
			fmt.Sprintf(`{"type":"session_status","session_id":"%s","status":"%s"}`, id, status))
	}
	return err
}

// FinishSessionTurn marks the session idle and records how its last turn ended (ok, failed, paused, or stopped).
func (s *Store) FinishSessionTurn(ctx context.Context, id uuid.UUID, outcome string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET status = 'idle', last_outcome = $2, updated_at = now() WHERE id = $1`, id, outcome)
	if err == nil {
		payload, _ := json.Marshal(map[string]string{
			"type":         "session_status",
			"session_id":   id.String(),
			"status":       "idle",
			"last_outcome": outcome,
		})
		_, _ = s.pool.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, string(payload))
	}
	return err
}

func (s *Store) UpdateSessionTitle(ctx context.Context, id uuid.UUID, title string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET title = $2, updated_at = now() WHERE id = $1`, id, cleanText(title))
	if err == nil {
		s.notify(ctx, "session_updated", id)
	}
	return err
}

// SetGeneratedTitle names a session only while it still has the default title, so a user's rename always wins.
func (s *Store) SetGeneratedTitle(ctx context.Context, id uuid.UUID, title string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET title = $2 WHERE id = $1 AND title = $3`, id, cleanText(title), DefaultTitle)
	if err == nil && tag.RowsAffected() > 0 {
		s.notify(ctx, "session_updated", id)
	}
	return err
}

// ActiveSessionIDs lists sessions whose stored status indicates an in-flight turn or compaction.
func (s *Store) ActiveSessionIDs(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM sessions WHERE status IN ('running', 'waiting', 'compacting')`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// RestartedSessionIDs lists top-level, non-archived sessions whose last turn step was interrupted by a restart.
func (s *Store) RestartedSessionIDs(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.id
		FROM sessions s
		WHERE s.parent_id IS NULL
			AND s.archived_at IS NULL
			AND EXISTS (
				SELECT 1
				FROM (
					SELECT kind, payload
					FROM session_events e
					WHERE e.session_id = s.id
						AND (
							e.kind IN ('user/message', 'assistant/message', 'tool/call', 'tool/result', 'run/interrupted', 'run/resumed')
							OR (e.kind = 'system/notice' AND COALESCE(e.payload->>'problem', '') <> '')
						)
					ORDER BY e.seq DESC
					LIMIT 1
				) last_step
				WHERE last_step.kind = 'run/interrupted'
					AND last_step.payload->>'reason' = 'restart'
			)
		ORDER BY s.updated_at ASC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// UpdateSessionOptions changes how the next turns run. Empty model and approval, and nil effort, stay as they are.
func (s *Store) UpdateSessionOptions(ctx context.Context, id uuid.UUID, modelAlias, approval string, effort *string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET model_alias = COALESCE(NULLIF($2, ''), model_alias),
			approval = COALESCE(NULLIF($3, ''), approval), effort = COALESCE($4, effort), updated_at = now()
		WHERE id = $1`, id, modelAlias, approval, effort)
	if err == nil {
		s.notify(ctx, "session_updated", id)
	}
	return err
}

// UpdateSessionLocalFolders replaces the list of computer folders opened in a session.
func (s *Store) UpdateSessionLocalFolders(ctx context.Context, id uuid.UUID, folders []LocalFolder) error {
	var raw []byte
	var err error
	if len(folders) > 0 {
		raw, err = json.Marshal(folders)
		if err != nil {
			return err
		}
	}
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET local_folders = $2, updated_at = now() WHERE id = $1`, id, raw)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	s.notify(ctx, "session_updated", id)
	return nil
}

// ShowSession lists a hidden top-level session, once the user has joined it.
func (s *Store) ShowSession(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET hidden = false WHERE id = $1 AND hidden AND parent_id IS NULL`, id)
	if err == nil && tag.RowsAffected() > 0 {
		s.notify(ctx, "session_updated", id)
	}
	return err
}

// ChildSessions lists the subagent sessions a session started, oldest first, without their headers. Those at work
// carry the number of turns they have taken.
func (s *Store) ChildSessions(ctx context.Context, id uuid.UUID) ([]Session, error) {
	children, err := s.listSessions(ctx, `SELECT `+metaColumns+`, NULL::jsonb FROM sessions WHERE parent_id = $1 ORDER BY created_at`, id)
	if err != nil {
		return nil, err
	}
	working := map[uuid.UUID]*Session{}
	var ids []uuid.UUID
	for i := range children {
		if c := &children[i]; c.Status != "idle" {
			working[c.ID] = c
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return children, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT session_id, count(*) FROM session_events
		WHERE session_id = ANY($1) AND kind = $2 GROUP BY session_id`, ids, KindAssistantMessage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var child uuid.UUID
		var turns int
		if err := rows.Scan(&child, &turns); err != nil {
			return nil, err
		}
		working[child].Turns = turns
	}
	return children, rows.Err()
}

func (s *Store) listSessions(ctx context.Context, sql string, args ...any) ([]Session, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		sess, err := s.scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sess)
	}
	return out, rows.Err()
}

func (s *Store) UpdateSessionHeader(ctx context.Context, id uuid.UUID, header *config.RequestHeader) error {
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE sessions SET request_header = $2, updated_at = now() WHERE id = $1`, id, headerJSON)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	s.logs.forget(id)
	s.notify(ctx, "session_deleted", id)
	return nil
}

func (s *Store) LinkDiscordThread(ctx context.Context, id uuid.UUID, msgID, threadID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET discord_msg_id = $2, discord_thread_id = $3, updated_at = now()
		WHERE id = $1
	`, id, msgID, threadID)
	return err
}

// PutBlob records a stored file. It counts as in use until a message that mentions it is removed.
func (s *Store) PutBlob(ctx context.Context, sha256Hex, mimeType string, byteSize int64, diskPath string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO session_blobs (sha256, mime_type, byte_size, disk_path, pending_since)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (sha256) DO UPDATE SET pending_since = now()
	`, sha256Hex, mimeType, byteSize, diskPath)
	return err
}

func (s *Store) scanSession(row pgx.Row) (*Session, error) {
	sess := &Session{}
	var rawHeader []byte
	if err := row.Scan(append(sess.targets(), &rawHeader)...); err != nil {
		return nil, err
	}
	if err := sess.decodeGoal(); err != nil {
		return nil, err
	}
	if rawHeader != nil {
		sess.HasHeader = true
		if err := json.Unmarshal(rawHeader, &sess.RequestHeader); err != nil {
			return nil, err
		}
		if sess.RequestHeader != nil {
			sess.HeaderHash = sess.RequestHeader.HeaderHash
		}
	}
	return sess, nil
}

// targets lists where the columns of metaColumns are scanned into.
func (m *SessionMeta) targets() []any {
	return []any{
		&m.ID, &m.Title, &m.ModelAlias, &m.WorkspacePath, &m.DiscordMsgID, &m.DiscordThreadID,
		&m.LastSeq, &m.Status, &m.ArchivedAt, &m.CreatedAt, &m.UpdatedAt,
		&m.Effort, &m.Approval, &m.Hidden, &m.ParentID, &m.ParentCallID, &m.BranchSeq, &m.MemorySeq, &m.SeenAt, &m.PinnedAt, &m.rawGoal, &m.LastOutcome, &m.rawLocalFolders,
	}
}

func (m *SessionMeta) decodeGoal() error {
	if m.rawGoal != nil {
		if err := json.Unmarshal(m.rawGoal, &m.Goal); err != nil {
			return err
		}
	}
	if m.rawLocalFolders != nil {
		if err := json.Unmarshal(m.rawLocalFolders, &m.LocalFolders); err != nil {
			return err
		}
	}
	return nil
}

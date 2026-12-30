package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Schedule kinds distinguish LLM prompt tasks from direct shell command cron jobs.
const (
	ScheduleKindPrompt  = "prompt"
	ScheduleKindCommand = "command"
)

// Schedule is a prompt or command that runs at NextRun, and again after that if Cron is set.
type Schedule struct {
	ID      uuid.UUID `json:"id"`
	Title   string    `json:"title"`
	Kind    string    `json:"kind"`
	Prompt  string    `json:"prompt"`
	Command string    `json:"command"`
	Cron    string    `json:"cron"`
	// SessionID is the session each prompt run continues. Without it, every run gets its own session.
	SessionID     *uuid.UUID `json:"session_id,omitempty"`
	ModelAlias    string     `json:"model_alias"`
	WorkspacePath string     `json:"workspace_path"`
	Enabled       bool       `json:"enabled"`
	NextRun       *time.Time `json:"next_run,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	// LastStatus is the status of the most recent run, or empty before the first.
	LastStatus string     `json:"last_status"`
	LastRun    *time.Time `json:"last_run,omitempty"`
}

type ScheduleRun struct {
	ID         int64      `json:"id"`
	ScheduleID uuid.UUID  `json:"schedule_id"`
	SessionID  *uuid.UUID `json:"session_id,omitempty"`
	Trigger    string     `json:"trigger"`
	Status     string     `json:"status"`
	Summary    string     `json:"summary"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

const scheduleSelect = `
	SELECT s.id, s.title, s.kind, s.prompt, s.command, s.cron, s.session_id, s.model_alias, s.workspace_path, s.enabled, s.next_run,
	       s.created_at, s.updated_at, COALESCE(r.status, ''), r.started_at
	FROM schedules s
	LEFT JOIN LATERAL (SELECT status, started_at FROM schedule_runs WHERE schedule_id = s.id ORDER BY id DESC LIMIT 1) r ON true`

func (s *Store) querySchedules(ctx context.Context, where string, args ...any) ([]Schedule, error) {
	rows, err := s.pool.Query(ctx, scheduleSelect+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Schedule])
}

// ListSchedules returns active schedules by next run, then the rest.
func (s *Store) ListSchedules(ctx context.Context) ([]Schedule, error) {
	return s.querySchedules(ctx, ` ORDER BY NOT s.enabled, s.next_run NULLS LAST, s.created_at DESC`)
}

func (s *Store) GetSchedule(ctx context.Context, id uuid.UUID) (*Schedule, error) {
	list, err := s.querySchedules(ctx, ` WHERE s.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, pgx.ErrNoRows
	}
	return &list[0], nil
}

// DueSchedules returns enabled schedules whose next run is at or before now.
func (s *Store) DueSchedules(ctx context.Context, now time.Time) ([]Schedule, error) {
	return s.querySchedules(ctx, ` WHERE s.enabled AND s.next_run <= $1 ORDER BY s.next_run`, now)
}

// SaveSchedule inserts sc when its ID is empty and otherwise replaces its editable fields.
func (s *Store) SaveSchedule(ctx context.Context, sc *Schedule) error {
	if sc.Kind == "" {
		sc.Kind = ScheduleKindPrompt
	}
	if sc.ID == uuid.Nil {
		return s.pool.QueryRow(ctx, `
			INSERT INTO schedules (title, kind, prompt, command, cron, session_id, model_alias, workspace_path, enabled, next_run)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id, created_at, updated_at`,
			cleanText(sc.Title), sc.Kind, cleanText(sc.Prompt), cleanText(sc.Command), sc.Cron, sc.SessionID, sc.ModelAlias, sc.WorkspacePath, sc.Enabled, sc.NextRun,
		).Scan(&sc.ID, &sc.CreatedAt, &sc.UpdatedAt)
	}
	return s.pool.QueryRow(ctx, `
		UPDATE schedules SET title = $2, kind = $3, prompt = $4, command = $5, cron = $6, session_id = $7, model_alias = $8, workspace_path = $9,
			enabled = $10, next_run = $11, updated_at = now()
		WHERE id = $1 RETURNING updated_at`,
		sc.ID, cleanText(sc.Title), sc.Kind, cleanText(sc.Prompt), cleanText(sc.Command), sc.Cron, sc.SessionID, sc.ModelAlias, sc.WorkspacePath, sc.Enabled, sc.NextRun,
	).Scan(&sc.UpdatedAt)
}

// AdvanceSchedule moves a schedule past the occurrence at from. It reports false if that occurrence is already taken.
func (s *Store) AdvanceSchedule(ctx context.Context, id uuid.UUID, from time.Time, next *time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE schedules SET next_run = $3, enabled = ($3::timestamptz IS NOT NULL)
		WHERE id = $1 AND next_run = $2 AND enabled`, id, from, next)
	return err == nil && tag.RowsAffected() == 1, err
}

func (s *Store) DeleteSchedule(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM schedules WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func (s *Store) StartScheduleRun(ctx context.Context, scheduleID uuid.UUID, sessionID *uuid.UUID, trigger string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO schedule_runs (schedule_id, session_id, trigger) VALUES ($1, $2, $3) RETURNING id`,
		scheduleID, sessionID, trigger).Scan(&id)
	return id, err
}

func (s *Store) FinishScheduleRun(ctx context.Context, id int64, status, summary string) error {
	_, err := s.pool.Exec(ctx, `UPDATE schedule_runs SET status = $2, summary = $3, finished_at = now() WHERE id = $1`,
		id, status, cleanText(Truncate(summary, 2000)))
	return err
}

// CloseScheduleRuns settles runs that a stopped server left open.
func (s *Store) CloseScheduleRuns(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `UPDATE schedule_runs SET status = 'stopped', summary = 'The server stopped during this run.',
		finished_at = now() WHERE status = 'running'`)
	return err
}

func (s *Store) ListScheduleRuns(ctx context.Context, scheduleID uuid.UUID, limit int) ([]ScheduleRun, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, schedule_id, session_id, trigger, status, summary, started_at, finished_at
		FROM schedule_runs WHERE schedule_id = $1 ORDER BY id DESC LIMIT $2`, scheduleID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ScheduleRun])
}

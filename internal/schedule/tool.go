package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type toolArgs struct {
	Action     string `json:"action"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Prompt     string `json:"prompt"`
	Command    string `json:"command"`
	InMinutes  int    `json:"in_minutes"`
	At         string `json:"at"`
	Cron       string `json:"cron"`
	NewSession *bool  `json:"new_session"`
	Enabled    *bool  `json:"enabled"`
}

const timeLayout = "Mon 2006-01-02 15:04 MST"

// Tool is the agent's access to schedules.
func (s *Service) Tool(ctx context.Context, ec tools.ExecContext, a toolArgs) (tools.Output, error) {
	switch a.Action {
	case "create":
		sess, err := s.store.GetSession(ctx, ec.SessionID)
		if err != nil {
			return tools.Output{}, err
		}
		sc := &store.Schedule{SessionID: &sess.ID, ModelAlias: sess.ModelAlias, WorkspacePath: sess.WorkspacePath, Enabled: true}
		if err := s.apply(ctx, sc, a, sess.ID); err != nil {
			return tools.Output{}, err
		}
		return tools.Output{Text: "Created. " + describe(*sc)}, nil
	case "list":
		list, err := s.store.ListSchedules(ctx)
		if err != nil || len(list) == 0 {
			return tools.Text("(no scheduled tasks)", err)
		}
		lines := make([]string, len(list))
		for i, sc := range list {
			lines[i] = describe(sc)
		}
		return tools.Output{Text: strings.Join(lines, "\n")}, nil
	case "update", "delete":
		id, err := uuid.Parse(a.ID)
		if err != nil {
			return tools.Output{}, errors.New("id must be a task id from schedule list")
		}
		sc, err := s.store.GetSchedule(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return tools.Output{}, fmt.Errorf("there is no scheduled task %s", a.ID)
		}
		if err != nil {
			return tools.Output{}, err
		}
		if a.Action == "delete" {
			err := s.store.DeleteSchedule(ctx, id)
			s.changed()
			return tools.Text("Deleted "+sc.Title, err)
		}
		if err := s.apply(ctx, sc, a, ec.SessionID); err != nil {
			return tools.Output{}, err
		}
		return tools.Output{Text: "Updated. " + describe(*sc)}, nil
	}
	return tools.Output{}, fmt.Errorf("unknown action %q; use create, list, update, or delete", a.Action)
}

func (s *Service) apply(ctx context.Context, sc *store.Schedule, a toolArgs, current uuid.UUID) error {
	if a.Title != "" {
		sc.Title = a.Title
	}
	if a.Kind != "" {
		sc.Kind = a.Kind
	}
	if a.Prompt != "" {
		sc.Prompt = a.Prompt
	}
	if a.Command != "" {
		sc.Command = a.Command
	}
	if a.NewSession != nil {
		sc.SessionID = &current
		if *a.NewSession {
			sc.SessionID = nil
		}
	}
	var at *time.Time
	switch {
	case a.Cron != "":
		sc.Cron = a.Cron
	case a.InMinutes > 0:
		t := time.Now().Add(time.Duration(a.InMinutes) * time.Minute)
		at, sc.Cron = &t, ""
	case a.At != "":
		t, err := parseTime(a.At)
		if err != nil {
			return err
		}
		at, sc.Cron = &t, ""
	}
	switch {
	case a.Enabled != nil:
		sc.Enabled = *a.Enabled
	case at != nil && sc.NextRun == nil:
		sc.Enabled = true // a finished task was given a new time
	}
	defer s.changed()
	return s.Save(ctx, sc, at)
}

func parseTime(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot read time %q; write it as 2026-01-31T17:00", raw)
}

func describe(sc store.Schedule) string {
	when := "finished"
	switch {
	case sc.Enabled && sc.NextRun != nil:
		when = "next run " + sc.NextRun.Local().Format(timeLayout)
	case sc.Cron != "" || sc.NextRun != nil:
		when = "paused"
	}
	if sc.Cron != "" {
		when += ", repeats " + sc.Cron
	}
	kind := ""
	if sc.Kind == store.ScheduleKindCommand {
		kind = " [command]"
	}
	return fmt.Sprintf("id=%s%s %q: %s. Now it is %s.", sc.ID, kind, sc.Title, when, time.Now().Format("15:04"))
}

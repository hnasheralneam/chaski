// Package schedule runs prompts at set times and keeps a history of the runs.
package schedule

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
)

const pollInterval = 5 * time.Second

type Service struct {
	cfg   *config.Config
	store *store.Store
	agent *agent.Manager
	ctx   context.Context

	mu      sync.Mutex
	running map[uuid.UUID]bool
	closed  bool
	runs    sync.WaitGroup
	notify  func(sc store.Schedule, sessionID *uuid.UUID, status, summary string)
}

func New(ctx context.Context, cfg *config.Config, st *store.Store, mgr *agent.Manager) *Service {
	return &Service{cfg: cfg, store: st, agent: mgr, ctx: ctx, running: make(map[uuid.UUID]bool)}
}

// SetNotifier registers a callback invoked after a schedule run finishes.
func (s *Service) SetNotifier(fn func(sc store.Schedule, sessionID *uuid.UUID, status, summary string)) {
	s.mu.Lock()
	s.notify = fn
	s.mu.Unlock()
}

// FormatRunNotice formats a finished schedule run for chat delivery.
func FormatRunNotice(title, status, summary string) string {
	header := fmt.Sprintf("**Scheduled task: %s** (%s)", title, status)
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return header
	}
	return header + "\n" + summary
}

func (s *Service) sendNotice(sc store.Schedule, sessionID *uuid.UUID, status, summary string) {
	s.mu.Lock()
	fn := s.notify
	s.mu.Unlock()
	if fn != nil {
		fn(sc, sessionID, status, summary)
	}
}

// Start settles runs a stopped server left open, then runs due schedules until the context ends.
func (s *Service) Start() error {
	if err := s.store.CloseScheduleRuns(s.ctx); err != nil {
		return err
	}
	go func() {
		tick := time.NewTicker(pollInterval)
		defer tick.Stop()
		for {
			if err := s.runDue(time.Now()); err != nil && s.ctx.Err() == nil {
				log.Printf("schedule: %v", err)
			}
			select {
			case <-s.ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return nil
}

// Next returns the first time after t that a cron expression names, in the server's time zone.
func Next(expr string, t time.Time) (time.Time, error) {
	sched, err := cron.ParseStandard(expr)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid cron schedule %q: %w", expr, err)
	}
	next := sched.Next(t)
	if next.IsZero() {
		return next, fmt.Errorf("cron schedule %q never runs", expr)
	}
	return next, nil
}

// Save validates a schedule, works out its next run, and stores it. at is the time of a one-time run; it is
// ignored when the schedule repeats, and nil keeps the time already set.
func (s *Service) Save(ctx context.Context, sc *store.Schedule, at *time.Time) error {
	sc.Title = strings.TrimSpace(sc.Title)
	sc.Kind = strings.TrimSpace(sc.Kind)
	sc.Prompt = strings.TrimSpace(sc.Prompt)
	sc.Command = strings.TrimSpace(sc.Command)
	sc.Cron = strings.TrimSpace(sc.Cron)
	if sc.Kind == "" {
		sc.Kind = store.ScheduleKindPrompt
	}
	switch sc.Kind {
	case store.ScheduleKindCommand:
		if sc.Command == "" {
			return errors.New("a command task needs a command")
		}
		if sc.Title == "" {
			sc.Title = store.Truncate(sc.Command, 60)
		}
		sc.SessionID = nil
		sc.ModelAlias = ""
	case store.ScheduleKindPrompt:
		if sc.Prompt == "" {
			return errors.New("a scheduled task needs a prompt")
		}
		if sc.Title == "" {
			sc.Title = store.Truncate(sc.Prompt, 60)
		}
		if sc.ModelAlias != "" {
			if _, _, err := s.cfg.ResolveModel(sc.ModelAlias); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unknown scheduled task kind %q", sc.Kind)
	}
	if sc.WorkspacePath == "" {
		sc.WorkspacePath = s.cfg.Workspace.Path
	}
	now := time.Now()
	recomputeNext := sc.ID == uuid.Nil || sc.NextRun == nil || at != nil
	if sc.ID != uuid.Nil {
		prev, err := s.store.GetSchedule(ctx, sc.ID)
		if err != nil {
			return err
		}
		if prev.Cron != sc.Cron || (sc.Enabled && !prev.Enabled) {
			recomputeNext = true
		}
	}
	if recomputeNext {
		switch {
		case sc.Cron != "":
			next, err := Next(sc.Cron, now)
			if err != nil {
				return err
			}
			sc.NextRun = &next
		case at != nil:
			sc.NextRun = at
		}
		if sc.Enabled && (sc.NextRun == nil || !sc.NextRun.After(now)) {
			return errors.New("a scheduled task needs a time in the future or a cron schedule")
		}
	}
	return s.store.SaveSchedule(ctx, sc)
}

// runDue starts every schedule whose time has come. After downtime only the latest missed time runs.
func (s *Service) runDue(now time.Time) error {
	due, err := s.store.DueSchedules(s.ctx, now)
	if err != nil {
		return err
	}
	for _, sc := range due {
		var next *time.Time
		if sc.Cron != "" {
			if t, err := Next(sc.Cron, now); err == nil {
				next = &t
			}
		}
		if ok, err := s.store.AdvanceSchedule(s.ctx, sc.ID, *sc.NextRun, next); err != nil || !ok {
			continue
		}
		if err := s.start(sc, "schedule"); err != nil {
			log.Printf("schedule %s: %v", sc.ID, err)
		}
	}
	return nil
}

// RunNow starts a schedule at once without changing when it runs next.
func (s *Service) RunNow(ctx context.Context, id uuid.UUID) error {
	sc, err := s.store.GetSchedule(ctx, id)
	if err != nil {
		return err
	}
	return s.start(*sc, "manual")
}

// Wait lets no more runs start and returns once the results of the current ones are saved. The agent manager must be
// shut down first, which ends their turns.
func (s *Service) Wait() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.runs.Wait()
}

var errStillRunning = errors.New("the previous run has not finished yet")

func (s *Service) start(sc store.Schedule, trigger string) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("the server is shutting down")
	}
	if s.running[sc.ID] {
		s.mu.Unlock()
		if trigger == "schedule" {
			if run, err := s.store.StartScheduleRun(s.ctx, sc.ID, nil, trigger); err == nil {
				_ = s.store.FinishScheduleRun(s.ctx, run, "skipped", errStillRunning.Error())
			}
		}
		return errStillRunning
	}
	s.running[sc.ID] = true
	s.runs.Add(1)
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		delete(s.running, sc.ID)
		s.mu.Unlock()
		s.changed()
		s.runs.Done()
	}

	if sc.Kind == store.ScheduleKindCommand {
		run, err := s.store.StartScheduleRun(s.ctx, sc.ID, nil, trigger)
		if err != nil {
			release()
			return err
		}
		s.changed()
		go func() {
			defer release()
			status, summary := runCommand(s.ctx, sc.WorkspacePath, sc.Command)
			if err := s.store.FinishScheduleRun(context.Background(), run, status, summary); err != nil {
				log.Printf("schedule %s: save result: %v", sc.ID, err)
			}
			s.sendNotice(sc, nil, status, summary)
		}()
		return nil
	}

	sessionID, err := s.session(sc)
	if err != nil {
		if run, rerr := s.store.StartScheduleRun(s.ctx, sc.ID, nil, trigger); rerr == nil {
			_ = s.store.FinishScheduleRun(s.ctx, run, agent.TurnFailed, err.Error())
		}
		s.sendNotice(sc, nil, agent.TurnFailed, err.Error())
		release()
		return err
	}
	run, err := s.store.StartScheduleRun(s.ctx, sc.ID, &sessionID, trigger)
	if err != nil {
		release()
		return err
	}
	s.changed()
	go func() {
		defer release()
		// Shutdown stops the turn itself, so this waits for the turn rather than for the context.
		res := s.agent.Run(context.Background(), sessionID, "[Scheduled task: "+sc.Title+"]\n"+sc.Prompt, agent.SourceSchedule)
		summary := cmp.Or(res.Problem, res.Answer)
		if err := s.store.FinishScheduleRun(context.Background(), run, res.Status, summary); err != nil {
			log.Printf("schedule %s: save result: %v", sc.ID, err)
		}
		s.sendNotice(sc, &sessionID, res.Status, summary)
	}()
	return nil
}

// session returns the session a run belongs to, creating one unless the schedule continues an existing session.
func (s *Service) session(sc store.Schedule) (uuid.UUID, error) {
	if sc.SessionID != nil {
		return *sc.SessionID, nil
	}
	alias, _, err := s.cfg.SessionModel(sc.ModelAlias)
	if err != nil {
		return uuid.Nil, err
	}
	header, err := s.cfg.Snapshot()
	if err != nil {
		return uuid.Nil, err
	}
	// A run must not schedule more runs.
	if header, err = header.StripTools("schedule"); err != nil {
		return uuid.Nil, err
	}
	sess, err := s.store.CreateSession(s.ctx, store.NewSession{
		Title: sc.Title, ModelAlias: alias, WorkspacePath: sc.WorkspacePath, Header: header, Hidden: true,
	})
	if err != nil {
		return uuid.Nil, err
	}
	return sess.ID, nil
}

func (s *Service) changed() {
	s.agent.Broadcast(agent.StreamEvent{Type: "schedules_updated"})
}

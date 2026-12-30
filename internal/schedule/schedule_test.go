package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

func newService(t *testing.T) (*Service, *store.Store) {
	st := storetest.New(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Stand up!\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	t.Cleanup(srv.Close)
	ws := t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"},
		LiteLLM:   config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}},
	}
	mgr := agent.NewManager(cfg, st, llm.NewClient(srv.URL, ""), tools.NewRegistry(cfg, st, w, blobs.New(t.TempDir(), st)), w)
	t.Cleanup(mgr.Shutdown)
	return New(context.Background(), cfg, st, mgr), st
}

func TestScheduleLifecycle(t *testing.T) {
	s, st := newService(t)
	ctx := context.Background()
	sess, err := st.CreateSession(ctx, store.NewSession{WorkspacePath: t.TempDir(), Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	ec := tools.ExecContext{SessionID: sess.ID}
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "create", Prompt: "x"}); err == nil {
		t.Fatal("a task without a time must be refused")
	}
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "create", Prompt: "x", Cron: "nonsense"}); err == nil {
		t.Fatal("a bad cron schedule must be refused")
	}
	out, err := s.Tool(ctx, ec, toolArgs{Action: "create", Title: "Stretch", Prompt: "Tell me to stretch", InMinutes: 5})
	if err != nil || !strings.Contains(out.Text, "next run") {
		t.Fatalf("%q %v", out.Text, err)
	}
	every := true
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "create", Title: "Report", Prompt: "Report", Cron: "0 9 * * *", NewSession: &every}); err != nil {
		t.Fatal(err)
	}

	// Two days later both are due; the repeating one runs once and moves on.
	later := time.Now().Add(48 * time.Hour)
	if err := s.runDue(later); err != nil {
		t.Fatal(err)
	}
	list, _ := st.ListSchedules(ctx)
	for _, sc := range list {
		var runs []store.ScheduleRun
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			runs, _ = st.ListScheduleRuns(ctx, sc.ID, 10)
			if len(runs) == 1 && runs[0].Status == agent.TurnOK {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: runs = %+v", sc.Title, runs)
			}
		}
		if runs[0].Summary != "Stand up!" {
			t.Fatalf("summary = %q", runs[0].Summary)
		}
		repeats := sc.Cron != ""
		if sc.Enabled != repeats || (sc.NextRun != nil) != repeats || (*runs[0].SessionID == sess.ID) == repeats {
			t.Fatalf("schedule = %+v run = %+v", sc, runs[0])
		}
		if repeats && !sc.NextRun.After(later) {
			t.Fatal("missed times must not pile up")
		}
	}
	if visible, _ := st.ListSessions(ctx, 10); len(visible) != 1 {
		t.Fatalf("runs must stay out of the session list, got %d", len(visible))
	}
}

func TestFinishedAndPausedTasks(t *testing.T) {
	s, st := newService(t)
	ctx := context.Background()
	sess, _ := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w", Header: &config.RequestHeader{}})
	ec := tools.ExecContext{SessionID: sess.ID}
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "create", Title: "Bread", Prompt: "Bread", InMinutes: 5}); err != nil {
		t.Fatal(err)
	}
	list, _ := st.ListSchedules(ctx)
	id := list[0].ID
	off := false
	if out, err := s.Tool(ctx, ec, toolArgs{Action: "update", ID: id.String(), Enabled: &off}); err != nil || !strings.Contains(out.Text, "paused") {
		t.Fatalf("%q %v", out.Text, err)
	}
	// Changing a paused task does not start it again.
	if out, err := s.Tool(ctx, ec, toolArgs{Action: "update", ID: id.String(), InMinutes: 9}); err != nil || !strings.Contains(out.Text, "paused") {
		t.Fatalf("%q %v", out.Text, err)
	}
	if err := s.RunNow(ctx, id); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if runs, _ := st.ListScheduleRuns(ctx, id, 5); len(runs) == 1 && runs[0].Status == agent.TurnOK && runs[0].Trigger == "manual" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the manual run never finished")
		}
	}

	on := true
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "update", ID: id.String(), Enabled: &on, InMinutes: 5}); err != nil {
		t.Fatal(err)
	}
	if err := s.runDue(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if out, _ := s.Tool(ctx, ec, toolArgs{Action: "list"}); !strings.Contains(out.Text, "finished") {
		t.Fatalf("%q", out.Text)
	}
	if out, err := s.Tool(ctx, ec, toolArgs{Action: "update", ID: id.String(), InMinutes: 5}); err != nil || !strings.Contains(out.Text, "next run") {
		t.Fatalf("a finished task with a new time must run: %q %v", out.Text, err)
	}
	for raw, ok := range map[string]bool{"2030-01-31T17:00": true, "2030-01-31 17:00": true, "2030-01-31T17:00:00Z": true, "tomorrow": false} {
		if _, err := parseTime(raw); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestStartSettlesOldRuns(t *testing.T) {
	s, st := newService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ctx = ctx
	sc := &store.Schedule{Title: "t", Prompt: "p", Cron: "0 9 * * *", WorkspacePath: "/w"}
	if err := s.Save(ctx, sc, nil); err != nil {
		t.Fatal(err)
	}
	_, _ = st.StartScheduleRun(ctx, sc.ID, nil, "schedule")
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if runs, _ := st.ListScheduleRuns(ctx, sc.ID, 5); len(runs) != 1 || runs[0].Status != "stopped" {
		t.Fatalf("%+v", runs)
	}
}

func TestScheduleNotifierAndFormat(t *testing.T) {
	if got := FormatRunNotice("Backup", "ok", "All good"); got != "**Scheduled task: Backup** (ok)\nAll good" {
		t.Fatalf("unexpected formatted notice: %q", got)
	}
	if got := FormatRunNotice("Backup", "failed", "  "); got != "**Scheduled task: Backup** (failed)" {
		t.Fatalf("unexpected empty-summary notice: %q", got)
	}

	s, st := newService(t)
	ctx := context.Background()
	type notice struct {
		title   string
		status  string
		summary string
		sessID  *uuid.UUID
	}
	gotCh := make(chan notice, 1)
	s.SetNotifier(func(sc store.Schedule, sessionID *uuid.UUID, status, summary string) {
		gotCh <- notice{title: sc.Title, status: status, summary: summary, sessID: sessionID}
	})
	sc := &store.Schedule{Title: "Ping", Prompt: "Say hi", Cron: "0 9 * * *", WorkspacePath: "/w", Enabled: true}
	if err := s.Save(ctx, sc, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RunNow(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-gotCh:
		if n.title != "Ping" || n.status != agent.TurnOK || n.summary != "Stand up!" || n.sessID == nil {
			t.Fatalf("unexpected notice: %+v", n)
		}
	case <-time.After(10 * time.Second):
		runs, _ := st.ListScheduleRuns(ctx, sc.ID, 5)
		t.Fatalf("notifier was not called; runs=%+v", runs)
	}
}

func TestCommandScheduleLifecycle(t *testing.T) {
	s, st := newService(t)
	ctx := context.Background()
	sess, err := st.CreateSession(ctx, store.NewSession{WorkspacePath: t.TempDir(), Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	ec := tools.ExecContext{SessionID: sess.ID}

	if _, err := s.Tool(ctx, ec, toolArgs{Action: "create", Kind: store.ScheduleKindCommand, Cron: "0 9 * * *"}); err == nil {
		t.Fatal("a command task without a command must be refused")
	}
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "create", Kind: "bogus", Prompt: "x", Cron: "0 9 * * *"}); err == nil {
		t.Fatal("an unknown schedule kind must be refused")
	}

	gotNotice := make(chan string, 1)
	s.SetNotifier(func(sc store.Schedule, sessionID *uuid.UUID, status, summary string) {
		if sessionID != nil {
			t.Errorf("command task should not have a session_id, got %v", *sessionID)
		}
		gotNotice <- status + ":" + summary
	})

	out, err := s.Tool(ctx, ec, toolArgs{Action: "create", Title: "Echo job", Kind: store.ScheduleKindCommand, Command: "echo hello-cron", Cron: "0 9 * * *"})
	if err != nil || !strings.Contains(out.Text, "[command]") {
		t.Fatalf("%q %v", out.Text, err)
	}
	list, _ := st.ListSchedules(ctx)
	if len(list) != 1 || list[0].Kind != store.ScheduleKindCommand || list[0].SessionID != nil || list[0].ModelAlias != "" {
		t.Fatalf("unexpected command schedule: %+v", list)
	}
	id := list[0].ID

	// Run via RunNow and verify output and no new session.
	if err := s.RunNow(ctx, id); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-gotNotice:
		if n != agent.TurnOK+":hello-cron" {
			t.Fatalf("unexpected notice: %q", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("command task did not finish")
	}
	runs, _ := st.ListScheduleRuns(ctx, id, 5)
	if len(runs) != 1 || runs[0].Status != agent.TurnOK || runs[0].Summary != "hello-cron" || runs[0].SessionID != nil {
		t.Fatalf("unexpected runs: %+v", runs)
	}
	if visible, _ := st.ListSessions(ctx, 10); len(visible) != 1 {
		t.Fatalf("command task must not create sessions, got %d", len(visible))
	}

	// Failing command records failure and output.
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "update", ID: id.String(), Command: "echo oops >&2; exit 3"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RunNow(ctx, id); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-gotNotice:
		if !strings.HasPrefix(n, agent.TurnFailed+":oops") {
			t.Fatalf("unexpected failure notice: %q", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("failing command task did not finish")
	}

	// Cancelling the service context stops a running command cleanly.
	cancelCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ctx = cancelCtx
	if _, err := s.Tool(ctx, ec, toolArgs{Action: "update", ID: id.String(), Command: "sleep 30"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RunNow(ctx, id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	s.Wait()
	runs, _ = st.ListScheduleRuns(ctx, id, 1)
	if len(runs) != 1 || runs[0].Status != "stopped" {
		t.Fatalf("expected stopped run after cancel, got %+v", runs)
	}
}

func TestRunCommandUnit(t *testing.T) {
	dir := t.TempDir()
	status, out := runCommand(context.Background(), dir, "pwd && echo ok")
	if status != agent.TurnOK || !strings.Contains(out, dir) || !strings.Contains(out, "ok") {
		t.Fatalf("status=%q out=%q", status, out)
	}

	status, out = runCommand(context.Background(), dir, "echo boom >&2; exit 2")
	if status != agent.TurnFailed || !strings.Contains(out, "boom") || !strings.Contains(out, "exit status 2") {
		t.Fatalf("status=%q out=%q", status, out)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan [2]string, 1)
	go func() {
		st, o := runCommand(ctx, dir, "sleep 30")
		done <- [2]string{st, o}
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case res := <-done:
		if res[0] != "stopped" {
			t.Fatalf("expected stopped, got %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled command did not exit promptly")
	}
}

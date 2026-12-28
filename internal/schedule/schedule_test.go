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
	sess, err := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w", Header: &config.RequestHeader{}})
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

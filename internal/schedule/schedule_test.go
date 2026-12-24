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
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../../data"},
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

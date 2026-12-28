package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestResumeKeepsFinishedSteps(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		switch n {
		case 1:
			return call("execute", `{"command":"echo step one"}`)
		case 2:
			return "data: {\"error\":{\"message\":\"bad request from litellm\",\"code\":\"400\"}}\n\n"
		}
		return text("finished")
	})
	ctx := context.Background()
	if r := h.mgr.Run(ctx, h.sess.ID, "go", "web"); r.Status != TurnFailed || strings.Contains(r.Problem, "litellm") {
		t.Fatalf("people need a readable problem: %+v", r)
	}
	h.waitFor(store.KindSystemNotice, `"detail": "model gateway returned 400: bad request from litellm"`)
	if err := h.mgr.Resume(ctx, h.sess.ID, "web"); err != nil {
		t.Fatal(err)
	}
	evs := h.waitFor(store.KindAssistantMessage, "finished")
	if count(evs, store.KindUserMessage, "") != 1 || count(evs, store.KindToolCall, "") != 1 {
		t.Fatal("continuing must not repeat the message or its steps")
	}
	// The failed request is sent again unchanged.
	if a, b := h.reqs[1].Messages, h.reqs[2].Messages; len(a) != len(b) || b[len(b)-1].Role != "tool" {
		t.Fatalf("unexpected request: %+v", b)
	}
	h.wait("idle", func([]store.Event) bool { return !h.mgr.Actor(h.sess.ID).IsBusy() })
	if err := h.mgr.Resume(ctx, h.sess.ID, "web"); !errors.Is(err, ErrNothingToResume) {
		t.Fatalf("a finished turn cannot be continued, got %v", err)
	}
}

func TestResumeAfterStopRunsBeforeHeldMessages(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		if n == 1 {
			return "data: {\"choices\":[{\"delta\":{\"content\":\"The answer is\"}}]}\n\nHANG"
		}
		return text(" 42")
	})
	deltas, unsub := h.mgr.Subscribe()
	defer unsub()
	h.mgr.Queue(h.sess.ID, "first", "web")
	for ev := range deltas {
		if ev.Type == "assistant_delta" {
			break
		}
	}
	h.mgr.Queue(h.sess.ID, "second", "web")
	h.mgr.Stop(h.sess.ID)
	if err := h.mgr.Resume(context.Background(), h.sess.ID, "web"); err != nil {
		t.Fatal(err)
	}
	h.wait("both answers", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, "42") == 2 })
	msgs := h.reqs[1].Messages
	if n := len(msgs); msgs[n-2].Content != "The answer is" || msgs[n-1].Role != "user" || msgs[n-1].Content != resumePrompt {
		t.Fatalf("unexpected request: %+v", msgs)
	}
	if msgs := h.reqs[2].Messages; !strings.HasSuffix(msgs[len(msgs)-1].Content, "second") {
		t.Fatal("the held message must follow")
	}
}

func TestReleaseSendsHeldMessages(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(_ int, r wireReq) string {
		if strings.HasSuffix(r.last().Content, "first") {
			return "HANG"
		}
		return text("ok")
	})
	h.mgr.Queue(h.sess.ID, "first", "web")
	h.waitFor(store.KindUserMessage, "first")
	h.mgr.Queue(h.sess.ID, "second", "web")
	h.mgr.Stop(h.sess.ID)
	h.waitFor(store.KindRunInterrupted, "stopped")
	h.mgr.Release(h.sess.ID)
	h.waitFor(store.KindAssistantMessage, "ok")
}

func TestShutdownCanBeResumed(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return "HANG" })
	h.mgr.Queue(h.sess.ID, "first", "web")
	h.waitFor(store.KindUserMessage, "first")
	h.mgr.Queue(h.sess.ID, "never sent", "web")
	h.mgr.Shutdown()
	evs := h.waitFor(store.KindRunInterrupted, "restart")
	if count(evs, store.KindSystemNotice, `"unsent"`) != 1 || !resumable(evs) {
		t.Fatal("both the run and the unsent message must be recoverable")
	}
}

func TestResumeRestartedContinuesAndRespectsSetting(t *testing.T) {
	ctx := context.Background()

	t.Run("resumes when enabled", func(t *testing.T) {
		h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("resumed answer") })
		if _, err := h.st.AppendEvent(ctx, h.sess.ID, store.EventInput{
			Kind:    store.KindUserMessage,
			Source:  "web",
			Payload: map[string]any{"content": "start"},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.st.AppendEvent(ctx, h.sess.ID, store.EventInput{
			Kind:    store.KindRunInterrupted,
			Source:  "system",
			Payload: map[string]any{"partial_content": "", "reason": "restart"},
		}); err != nil {
			t.Fatal(err)
		}
		// User-stopped session must not be resumed.
		stopped, err := h.st.CreateSession(ctx, store.NewSession{Title: "stopped", ModelAlias: "main"})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = h.st.AppendEvent(ctx, stopped.ID, store.EventInput{
			Kind:    store.KindUserMessage,
			Source:  "web",
			Payload: map[string]any{"content": "hi"},
		})
		_, _ = h.st.AppendEvent(ctx, stopped.ID, store.EventInput{
			Kind:    store.KindRunInterrupted,
			Source:  "system",
			Payload: map[string]any{"partial_content": "", "reason": "stopped"},
		})

		h.mgr.ResumeRestarted(ctx)
		h.waitFor(store.KindAssistantMessage, "resumed answer")
		h.idle()

		stoppedEvs, err := h.st.ListEvents(ctx, stopped.ID)
		if err != nil {
			t.Fatal(err)
		}
		if count(stoppedEvs, store.KindRunResumed, "") != 0 {
			t.Fatal("user-stopped session must not be auto-resumed")
		}
	})

	t.Run("skips when disabled", func(t *testing.T) {
		h := newHarness(t, &config.Config{Sessions: config.SessionsConfig{ResumeOff: true}}, func(int, wireReq) string { return text("should not run") })
		if _, err := h.st.AppendEvent(ctx, h.sess.ID, store.EventInput{
			Kind:    store.KindUserMessage,
			Source:  "web",
			Payload: map[string]any{"content": "start"},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.st.AppendEvent(ctx, h.sess.ID, store.EventInput{
			Kind:    store.KindRunInterrupted,
			Source:  "system",
			Payload: map[string]any{"partial_content": "", "reason": "restart"},
		}); err != nil {
			t.Fatal(err)
		}
		h.mgr.ResumeRestarted(ctx)
		ids, err := h.st.RestartedSessionIDs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != 1 || ids[0] != h.sess.ID {
			t.Fatalf("expected session to remain pending, got %v", ids)
		}
		evs, err := h.st.ListEvents(ctx, h.sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if count(evs, store.KindRunResumed, "") != 0 {
			t.Fatal("session must not resume when auto_resume is disabled")
		}
	})
}

func TestRecoverNotifiesParentOfInterruptedSubagent(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("unused") })

	child, err := h.st.CreateSession(ctx, store.NewSession{
		Title:        "researcher",
		ModelAlias:   "main",
		Hidden:       true,
		ParentID:     &h.sess.ID,
		ParentCallID: "call_sub_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.UpdateSessionStatus(ctx, child.ID, "running"); err != nil {
		t.Fatal(err)
	}

	if err := h.mgr.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	gotChild, err := h.st.GetSession(ctx, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotChild.Status != "idle" {
		t.Fatalf("expected child idle after Recover, got %q", gotChild.Status)
	}
	childEvs, err := h.st.ListEvents(ctx, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if count(childEvs, store.KindRunInterrupted, `"restart"`) != 1 {
		t.Fatalf("expected child run/interrupted event, got %v", childEvs)
	}

	parentEvs, err := h.st.ListEvents(ctx, h.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if count(parentEvs, store.KindSubagentEvent, `"interrupted"`) != 1 {
		t.Fatalf("expected parent subagent/event interrupted, got %v", parentEvs)
	}
	if count(parentEvs, store.KindSystemNotice, "researcher") != 1 {
		t.Fatalf("expected parent system/notice mentioning child title, got %v", parentEvs)
	}
}

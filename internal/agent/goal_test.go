package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

// goal waits until the session's goal has a status.
func (h *harness) goal(status string) *store.Goal {
	h.t.Helper()
	var g *store.Goal
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if s, err := h.st.GetSession(context.Background(), h.sess.ID); err == nil {
			if g = s.Goal; g != nil && g.Status == status {
				return g
			}
		}
	}
	h.t.Fatalf("the goal never became %s: %+v", status, g)
	return nil
}

func (h *harness) command(command string) {
	h.t.Helper()
	if _, err := h.mgr.Goal(context.Background(), h.sess.ID, command); err != nil {
		h.t.Fatal(err)
	}
}

func TestGoalRunsRoundsUntilComplete(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch n {
		case 1, 2:
			return text("some progress")
		case 3:
			return call("goal", `{"status":"complete"}`)
		}
		return text("all done")
	})
	notices := make(chan Notice, 10)
	h.mgr.Notify = func(n Notice) { notices <- n }
	// A session from before the goal tool existed gets it with its first goal.
	old, err := h.sess.RequestHeader.StripTools("goal")
	if err != nil {
		t.Fatal(err)
	}
	_ = h.st.UpdateSessionHeader(context.Background(), h.sess.ID, old)

	h.command("make the tests pass")
	evs := h.waitFor(store.KindAssistantMessage, "all done")
	h.idle()
	if g := h.goal(store.GoalDone); g.Rounds != 3 {
		t.Fatalf("goal = %+v", g)
	}
	if n := count(evs, store.KindUserMessage, "make the tests pass"); n != 3 {
		t.Fatalf("%d rounds were recorded", n)
	}
	if c := h.reqs[0].last().Content; !strings.Contains(c, "[Goal round 1 of 50]\nmake the tests pass") || !strings.HasSuffix(c, goalPrompt) {
		t.Fatalf("round = %q", c)
	}
	if n := <-notices; n.Body != "all done" || len(notices) > 0 {
		t.Fatalf("only the end of the goal is worth a notice, got %+v", n)
	}
	if _, err := h.mgr.Goal(context.Background(), h.sess.ID, "resume"); !errors.Is(err, errNoGoal) {
		t.Fatalf("a finished goal cannot be resumed: %v", err)
	}
}

func TestGoalPauseStopAndMessages(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		// Keyed on the message, because a round can be stopped before its request arrives.
		switch c := r.last().Content; {
		case r.last().Role == "tool":
			return text("I need a key")
		case strings.Contains(c, "a question"):
			return text("an answer")
		case strings.Contains(c, "[Goal round 4"):
			return call("goal", `{"status":"blocked","note":"needs a key"}`)
		}
		return "HANG"
	})
	round := func(n int) {
		t.Helper()
		h.wait("round", func(evs []store.Event) bool { return count(evs, store.KindUserMessage, "[Goal round") == n })
	}
	h.command("ship it")
	round(1)
	h.mgr.Queue(h.sess.ID, "a question", "web")
	h.command("pause")
	h.waitFor(store.KindAssistantMessage, "an answer") // pausing ends the round, not the queue
	h.idle()
	h.goal(store.GoalPaused)

	h.command("resume")
	round(2)
	h.mgr.Stop(h.sess.ID)
	h.goal(store.GoalPaused)
	time.Sleep(100 * time.Millisecond)
	round(2)

	h.command("resume")
	round(3)
	h.mgr.Interrupt(h.sess.ID, "a question", "web") // the goal goes on after the answer
	if g := h.goal(store.GoalBlocked); g.Note != "needs a key" || g.Rounds != 4 {
		t.Fatalf("goal = %+v", g)
	}
	h.command("clear")
	if s, _ := h.st.GetSession(context.Background(), h.sess.ID); s.Goal != nil {
		t.Fatalf("goal = %+v", s.Goal)
	}
}

func TestGoalPausesOnFailureLimitAndRestart(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if n == 1 {
			return "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
		}
		return text("more")
	})
	h.command("try")
	if g := h.goal(store.GoalPaused); !strings.Contains(g.Note, "empty answer") {
		t.Fatalf("goal = %+v", g)
	}
	h.idle()
	if _, err := h.st.UpdateGoal(ctx, h.sess.ID, func(g *store.Goal) (*store.Goal, error) { g.MaxRounds = 3; return g, nil }); err != nil {
		t.Fatal(err)
	}
	h.command("resume")
	if g := h.goal(store.GoalPaused); g.Rounds != 3 {
		t.Fatalf("goal = %+v", g)
	}
	h.waitFor(store.KindSystemNotice, "rounds are used up")
	h.idle()

	_, _ = h.st.UpdateGoal(ctx, h.sess.ID, func(g *store.Goal) (*store.Goal, error) { g.Status = store.GoalActive; return g, nil })
	if err := h.mgr.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	h.goal(store.GoalPaused)
}

func TestGoalWaitsForBackgroundWork(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch {
		case n == 1:
			return call("execute", `{"command":"sleep 0.5; echo built","run_in_background":true}`)
		case strings.Contains(r.last().Content, "built"):
			return call("goal", `{"status":"complete"}`)
		}
		return text("waiting")
	})
	h.command("build it")
	if g := h.goal(store.GoalDone); g.Rounds != 1 {
		t.Fatalf("rounds must not spin while a job runs: %+v", g)
	}
}

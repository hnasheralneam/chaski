package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestSteeringReachesTheRunningTurn(t *testing.T) {
	var h *harness
	ready := make(chan struct{})
	h = newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		<-ready
		switch n {
		case 1: // sent while the model works
			h.mgr.Queue(h.sess.ID, "afterwards", "web")
			h.mgr.Steer(h.sess.ID, "make it blue", "web")
			h.mgr.Steer(h.sess.ID, "and round", "web")
			return call("wiki_list", `{}`, "wiki_list", `{}`)
		case 2:
			var got []string
			for _, m := range r.Messages[len(r.Messages)-4:] {
				got = append(got, m.Role)
			}
			if strings.Join(got, " ") != "tool tool user user" || !strings.Contains(r.last().Content, "and round") || !strings.Contains(r.last().Content, "while you were working") {
				t.Errorf("roles %v, last %q", got, r.last().Content)
			}
			// Too late for this turn, so it starts the next one, ahead of what was queued before.
			h.mgr.Steer(h.sess.ID, "too late", "web")
		}
		return text("done")
	})
	h.mgr.Queue(h.sess.ID, "draw", "web")
	close(ready)
	evs := h.wait("three answers", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, `"done"`) == 3 })
	var order []string
	for _, ev := range evs {
		var p struct {
			Content string `json:"content"`
		}
		if ev.Kind == store.KindUserMessage && json.Unmarshal(ev.Payload, &p) == nil {
			order = append(order, p.Content)
		}
	}
	if got := strings.Join(order, ", "); got != "draw, make it blue, and round, too late, afterwards" {
		t.Fatal(got)
	}
	if count(evs, store.KindRunInterrupted, "") != 0 {
		t.Fatal("steering must not interrupt")
	}
}

func TestStopHoldsSteering(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return "HANG" })
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.asked(1)
	h.mgr.Steer(h.sess.ID, "more", "web")
	h.mgr.Stop(h.sess.ID)
	h.idle()
	if q := h.mgr.Actor(h.sess.ID).ListQueue(); len(q) != 1 || !q[0].Steer {
		t.Fatalf("queue = %+v", q)
	}
}

func TestStepChecks(t *testing.T) {
	const steps = 7
	run := func(agent config.AgentConfig) (TurnResult, []store.Event) {
		h := newHarness(t, &config.Config{Agent: agent}, func(n int, _ wireReq) string {
			if n > steps {
				return text("done")
			}
			return call("todo_write", `{"todos":[{"content":"`+strings.Repeat("x", n)+`","status":"pending"}]}`)
		})
		r := h.mgr.Run(t.Context(), h.sess.ID, "go", "web")
		evs, _ := h.st.ListEvents(t.Context(), h.sess.ID)
		return r, evs
	}
	for name, c := range map[string]struct {
		agent     config.AgentConfig
		status    string
		reminders int
	}{
		"off":          {config.AgentConfig{MaxSteps: 3, StepCheck: config.StepsOff}, TurnOK, 0},
		"default":      {config.AgentConfig{}, TurnOK, 0},
		"remind":       {config.AgentConfig{MaxSteps: 3, StepCheck: config.StepsRemind}, TurnOK, 2},
		"pause":        {config.AgentConfig{MaxSteps: 3, StepCheck: config.StepsPause}, TurnPaused, 0},
		"an old limit": {config.AgentConfig{MaxSteps: 3}, TurnPaused, 0},
	} {
		r, evs := run(c.agent)
		if got := count(evs, store.KindToolResult, "Check your progress"); r.Status != c.status || got != c.reminders {
			t.Errorf("%s: %+v with %d reminders", name, r, got)
		}
	}
}

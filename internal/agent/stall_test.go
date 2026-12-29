package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"
)

const samePlan = `I now have the complete picture. Root cause: uploads are saved under their own name and announced, but images
are scaled into the blob folder and their location is never announced. Fix: keep the original bytes, record the path, and
announce images just like files. Let me check the last %d details before writing code:`

func namedCall(name, args string) (tc store.WireToolCall) {
	tc.Function.Name, tc.Function.Arguments = name, args
	return tc
}

func TestSamePlanWithoutActionPauses(t *testing.T) {
	var g repeatGuard
	step := func(i int, plan, thought string, kind callKind, res tools.Result) (note, problem string) {
		g.announce(plan, thought)
		note = g.note(namedCall("grep", fmt.Sprint(i)), kind, fmt.Sprint("new line ", i), res, false)
		return note, g.endStep()
	}
	for _, thinks := range []bool{false, true} {
		g.begin(fmt.Sprint(thinks))
		for i := 1; i <= planPause; i++ {
			plan, thought := fmt.Sprintf(samePlan, i), ""
			if thinks {
				plan, thought = "Checking.", plan
			}
			note, problem := step(i, plan, thought, looksUp, tools.Result{})
			if reminded := strings.Contains(note, "announced this same step"); reminded != (i == 3 || i == 5) {
				t.Fatalf("announcement %d: note %q", i, note)
			}
			if (problem == planProblem) != (i == planPause) {
				t.Fatalf("announcement %d: problem %q", i, problem)
			}
		}
	}

	g.begin("the plan is carried out")
	for i := range 30 {
		res := tools.Result{}
		if i%4 == 3 {
			res.Change = &tools.FileChange{Path: "/f", After: fmt.Sprint(i)}
		}
		if _, problem := step(i, fmt.Sprintf(samePlan, i), "", acts, res); problem != "" {
			t.Fatalf("step %d: %s", i, problem)
		}
	}
	g.begin("short and differing texts")
	for i := range 30 {
		plan := "Let me check the next file."
		if i%2 == 0 {
			plan = strings.Repeat(fmt.Sprintf("word%d other%d ", i, i), 20)
		}
		if note, problem := step(i, plan, "", looksUp, tools.Result{}); note != "" || problem != "" {
			t.Fatalf("step %d: %q %s", i, note, problem)
		}
	}
}

func TestStepsWithoutNewsPause(t *testing.T) {
	const missing = "Page not found\n====\nReturn to the home page"
	run := func(steps int, step func(g *repeatGuard, i int) string) (reminders, paused int) {
		var g repeatGuard
		for i := 1; i <= steps; i++ {
			if strings.Contains(step(&g, i), "nothing you had not already seen") {
				reminders++
			}
			if problem := g.endStep(); problem == stallProblem {
				return reminders, i
			} else if problem != "" {
				t.Fatalf("step %d: %s", i, problem)
			}
		}
		return reminders, 0
	}
	numbered := func(from, to int) string {
		var b strings.Builder
		for i := from; i <= to; i++ {
			fmt.Fprintf(&b, "%d: line number %d of the file\n", i, i)
		}
		return b.String()
	}
	for name, step := range map[string]func(g *repeatGuard, i int) string{
		"a missing page under ever new addresses": func(g *repeatGuard, i int) string {
			return g.note(namedCall("web_read", fmt.Sprint("?utm=", i)), looksUp, missing, tools.Result{}, false)
		},
		"shifting ranges of a file that was read": func(g *repeatGuard, i int) string {
			if i == 1 {
				return g.note(namedCall("read", "all"), looksUp, numbered(1, 100), tools.Result{}, false)
			}
			return g.note(namedCall("execute", fmt.Sprint("sed ", i)), runsCommand, numbered(i, i+20), tools.Result{}, false)
		},
	} {
		if reminders, paused := run(40, step); reminders != 2 || paused != stallPause+1 {
			t.Errorf("%s: %d reminders, paused at step %d", name, reminders, paused)
		}
	}
	for name, step := range map[string]func(g *repeatGuard, i int) string{
		"actions that all answer the same": func(g *repeatGuard, i int) string {
			return g.note(namedCall("browser", fmt.Sprint(i)), acts, "Active window: Editor", tools.Result{}, false)
		},
		"commands that only say ok": func(g *repeatGuard, i int) string {
			return g.note(namedCall("execute", fmt.Sprint(i)), runsCommand, "ok\n", tools.Result{}, false)
		},
		"new images with the same text": func(g *repeatGuard, i int) string {
			return g.note(namedCall("shot", fmt.Sprint(i)), looksUp, "shot", tools.Result{Images: []store.Attachment{{SHA256: fmt.Sprint(i)}}}, false)
		},
		"one new line now and then": func(g *repeatGuard, i int) string {
			return g.note(namedCall("grep", fmt.Sprint(i)), looksUp, missing+fmt.Sprint("\nhit ", i/4), tools.Result{}, false)
		},
		"a compaction in between": func(g *repeatGuard, i int) string {
			if i%4 == 0 {
				g.forget()
			}
			return g.note(namedCall("read", fmt.Sprint(i)), looksUp, missing, tools.Result{}, false)
		},
	} {
		if reminders, paused := run(40, step); reminders != 0 || paused != 0 {
			t.Errorf("%s: %d reminders, paused at step %d", name, reminders, paused)
		}
	}
}

func TestStalledTurnPausesAndContinuesWithAWarning(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if strings.Contains(r.last().Content, loopResumePrompt) {
			return text("I am blocked by the missing file.")
		}
		// Two files in turn, or the pause for calls that fail alike would come first.
		return call("read", fmt.Sprintf(`{"path":"missing-%c.txt","offset":%d}`, 'a'+n%2, n))
	})
	ctx := context.Background()
	r := h.mgr.Run(ctx, h.sess.ID, "go", "web")
	if r.Status != TurnPaused || !r.Looped || r.Problem != stallProblem || len(h.reqs) != stallPause+2 {
		t.Fatalf("result = %+v after %d requests", r, len(h.reqs))
	}
	if evs := h.waitFor(store.KindSystemNotice, stallProblem); count(evs, store.KindToolResult, "nothing you had not already seen") != 2 {
		t.Fatal("the model must be told before the turn pauses")
	}
	if err := h.mgr.Resume(ctx, h.sess.ID, "web"); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "I am blocked")
}

func TestRunawayAnswerPauses(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		return text("Here it is. " + strings.Repeat("And so on, and on. ", 1000))
	})
	r := h.mgr.Run(context.Background(), h.sess.ID, "go", "web")
	if r.Status != TurnPaused || !r.Looped || r.Problem != runawayProblem || len(h.reqs) != 1 {
		t.Fatalf("result = %+v after %d requests", r, len(h.reqs))
	}
	if len(r.Answer) > 60 || !strings.HasPrefix(r.Answer, "Here it is. And so on") {
		t.Fatalf("the repeated end must be cut: %q", r.Answer)
	}
	h.waitFor(store.KindRunInterrupted, "Here it is.")
}

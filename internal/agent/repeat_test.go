package agent

import (
	"fmt"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"
)

func TestAlternatingCallsPauseTheTurn(t *testing.T) {
	loop := func(n int, _ wireReq) string {
		return call("execute", fmt.Sprintf(`{"command":"echo %d"}`, n%2))
	}
	h := newHarness(t, &config.Config{}, loop)
	r := h.mgr.Run(t.Context(), h.sess.ID, "go", "web")
	if r.Status != TurnPaused || !r.Looped || len(h.reqs) != 11 {
		t.Fatalf("result = %+v after %d requests", r, len(h.reqs))
	}
	evs := h.waitFor(store.KindSystemNotice, loopProblem)
	if count(evs, store.KindToolResult, "same call 3 times") != 2 || count(evs, store.KindToolResult, "") != 11 {
		t.Fatal("both calls need a reminder, and every call a result")
	}
	// Continuing gives the model a fresh start.
	if r := h.mgr.Run(t.Context(), h.sess.ID, "again", "web"); !r.Looped || len(h.reqs) != 22 {
		t.Fatalf("result = %+v after %d requests", r, len(h.reqs))
	}

	h = newHarness(t, &config.Config{}, loop)
	h.command("make the tests pass")
	if g := h.goal(store.GoalPaused); g.Rounds != 1 || g.Note != loopProblem {
		t.Fatalf("a loop must pause the goal: %+v", g)
	}
}

func TestRepeatGuardIgnoresProgress(t *testing.T) {
	var tc store.WireToolCall
	tc.Function.Name, tc.Function.Arguments = "browser", `{"action":"screenshot"}`
	quiet := func(name string, result func(i int) (string, tools.Result), between func(g *repeatGuard, i int)) {
		t.Helper()
		var g repeatGuard
		for i := range 30 {
			text, res := result(i)
			if note := g.note(tc, looksUp, text, res); note != "" || g.endStep() != "" {
				t.Fatalf("%s: call %d was flagged: %q", name, i, note)
			}
			if between != nil {
				between(&g, i)
			}
		}
	}
	quiet("changing text", func(i int) (string, tools.Result) { return strings.Repeat("x", i), tools.Result{} }, nil)
	quiet("changing image", func(i int) (string, tools.Result) {
		return "shot", tools.Result{Images: []store.Attachment{{SHA256: fmt.Sprint(i)}}}
	}, nil)
	same := func(int) (string, tools.Result) { return "FAIL", tools.Result{} }
	change := func(i int) tools.Result {
		return tools.Result{Change: &tools.FileChange{Path: "/f", Before: "start", After: fmt.Sprint("state ", i)}}
	}
	edit := func(args string) store.WireToolCall {
		var e store.WireToolCall
		e.Function.Name, e.Function.Arguments = "edit", args
		return e
	}
	quiet("edits in between", same, func(g *repeatGuard, i int) {
		g.note(edit(fmt.Sprint(i)), acts, "ok", change(i))
	})
	quiet("real work in between", same, func(g *repeatGuard, i int) {
		for k := range 3 {
			g.note(edit("read"), looksUp, strings.Repeat("x", i)+strings.Repeat("y", k), tools.Result{})
		}
	})

	var g repeatGuard
	reminded := false
	for i := range 12 { // the same two edits, back and forth
		reminded = strings.Contains(g.note(edit(fmt.Sprint(i%2)), acts, "ok", change(i%2)), "back and forth") || reminded
	}
	if !reminded || g.endStep() == "" {
		t.Fatal("repeated edits are a loop too")
	}

	loops := func(name string, most int, step func(g *repeatGuard, i int)) {
		t.Helper()
		var g repeatGuard
		for i := range most {
			if step(&g, i); g.endStep() != "" {
				return
			}
		}
		t.Fatalf("%s: not noticed in %d steps", name, most)
	}
	loops("a cycle of six calls", 36, func(g *repeatGuard, i int) { g.note(edit(fmt.Sprint(i%6)), looksUp, "FAIL", tools.Result{}) })
	loops("a clock in the output", 20, func(g *repeatGuard, i int) {
		g.note(tc, looksUp, fmt.Sprintf("FAIL in %d ms", 100+i*7), tools.Result{})
	})
	loops("a check between two edits", 24, func(g *repeatGuard, i int) {
		if i%2 == 0 {
			g.note(edit(fmt.Sprint(i)), acts, "ok", change(i/2%2))
		} else {
			g.note(tc, looksUp, "FAIL", tools.Result{})
		}
	})
	loops("one flip in each round of a goal", 12, func(g *repeatGuard, i int) {
		g.begin("goal")
		g.note(edit(fmt.Sprint(i)), acts, "ok", change(i%2))
	})
}

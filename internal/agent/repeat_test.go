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
			if note := g.note(tc, text, res); note != "" || g.looping() {
				t.Fatalf("%s: call %d was flagged: %q", name, i, note)
			}
			if between != nil {
				between(&g, i)
			}
		}
	}
	quiet("changing text", func(i int) (string, tools.Result) { return fmt.Sprint(i), tools.Result{} }, nil)
	quiet("changing image", func(i int) (string, tools.Result) {
		return "shot", tools.Result{Images: []store.Attachment{{SHA256: fmt.Sprint(i)}}}
	}, nil)
	same := func(int) (string, tools.Result) { return "FAIL", tools.Result{} }
	edit := func(args string) store.WireToolCall {
		var e store.WireToolCall
		e.Function.Name, e.Function.Arguments = "edit", args
		return e
	}
	quiet("edits in between", same, func(g *repeatGuard, i int) {
		g.note(edit(fmt.Sprint(i)), "ok", tools.Result{Change: &tools.FileChange{}})
	})

	var g repeatGuard
	reminded := false
	for i := range 12 { // the same two edits, back and forth
		reminded = strings.Contains(g.note(edit(fmt.Sprint(i%2)), "ok", tools.Result{Change: &tools.FileChange{}}), "same call") || reminded
	}
	if !reminded || !g.looping() {
		t.Fatal("repeated edits are a loop too")
	}
}

package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"
)

func TestLookupsRunInParallelAndKeepTheirOrder(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		if n == 1 {
			return call("web_read", `{"url":"a"}`, "web_read", `{"url":"b"}`,
				"write", `{"path":"new.txt","content":"fresh"}`, "read", `{"path":"new.txt"}`)
		}
		return text("done")
	})
	second := make(chan struct{})
	h.mgr.tools.Register("web_read", tools.Typed(func(ctx context.Context, _ tools.ExecContext, a struct {
		URL string `json:"url"`
	}) (tools.Output, error) {
		if a.URL == "b" {
			close(second)
			return tools.Output{Text: "page b"}, nil
		}
		select { // the first call ends only after the second has run
		case <-second:
			time.Sleep(50 * time.Millisecond)
			return tools.Output{Text: "page a"}, nil
		case <-time.After(5 * time.Second):
			return tools.Output{Text: "ran alone"}, nil
		}
	}))
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindAssistantMessage, `"done"`)
	var got []string
	for _, m := range h.reqs[1].Messages {
		if m.Role == "tool" {
			got = append(got, m.ToolCallID+" "+strings.TrimSpace(m.Content))
		}
	}
	want := "c0 page a|c1 page b|c2 wrote 5 bytes to new.txt|c3 1: fresh"
	if strings.Join(got, "|") != want {
		t.Fatalf("results = %q", got)
	}
}

func TestBatchKind(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("ok") })
	a := h.mgr.Actor(h.sess.ID)
	h.sess.RequestHeader.Tools = append(h.sess.RequestHeader.Tools,
		config.ToolSpec{Name: "look", Handler: "mcp", ReadOnly: true}, config.ToolSpec{Name: "change", Handler: "mcp"})
	for _, c := range []struct {
		name, args string
		want       batchKind
	}{
		{"read", `{"path":"a.go"}`, readsOnly},
		{"read", `{"path":".env"}`, runsAlone}, // asks first
		{"look", `{}`, readsOnly},
		{"change", `{}`, runsAlone},
		{"execute", `{"command":"ls"}`, runsAlone},
		{"edit", `{"path":"a.go"}`, runsAlone},
		{"unknown", `{}`, runsAlone},
		{"subagent", `{}`, delegated},
	} {
		tc := store.WireToolCall{Function: store.WireToolFunction{Name: c.name, Arguments: c.args}}
		if got := a.batchKind(h.sess, tc); got != c.want {
			t.Errorf("%s %s: kind %d, want %d", c.name, c.args, got, c.want)
		}
	}
}

func TestCodingAgentPiInBackground(t *testing.T) {
	pi := filepath.Join(t.TempDir(), "pi.sh")
	script := `#!/usr/bin/env bash
read -r line
echo '{"type":"tool_execution_start","toolName":"edit","args":{"path":"a.go"}}'
if [[ "$line" == *"HANG"* ]]; then echo $$ > pid; exec sleep 60; fi
sleep 0.3
echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Implemented fix."}],"stopReason":"stop"}}'
echo '{"type":"agent_settled"}'
`
	if err := os.WriteFile(pi, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &config.Config{Approvals: &[]config.ApprovalRule{}, Pi: config.PiConfig{Binary: pi, Provider: "other", ModelAlias: "main"}}
	h := newHarness(t, c, func(n int, r wireReq) string {
		switch {
		case n == 1:
			return call("coding_agent", `{"prompt":"Fix it","model_alias":"main","run_in_background":true}`)
		case strings.Contains(r.last().Content, "Implemented fix."):
			return text("saw the report")
		}
		return text("carrying on")
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	evs := h.waitFor(store.KindAssistantMessage, "saw the report")
	if count(evs, store.KindAssistantMessage, "carrying on") != 1 || count(evs, store.KindToolResult, "Implemented") != 0 {
		t.Fatal("the turn must not wait for Pi")
	}

	// A stopped run ends its process and does not wake the session.
	ec := tools.ExecContext{SessionID: h.sess.ID, CallID: "x", Workspace: h.sess.WorkspacePath}
	if _, err := h.mgr.RunCodingAgent(context.Background(), ec, codingArgs{Prompt: "HANG", ModelAlias: "main", RunInBackground: true}); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(h.sess.WorkspacePath, "pid")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if raw, _ := os.ReadFile(pidFile); strings.HasSuffix(string(raw), "\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pi never started")
		}
	}
	var running string
	for _, j := range h.mgr.Jobs(h.sess.ID) {
		if j.Status == "running" {
			running = j.ID
		}
	}
	if err := h.mgr.KillJob(h.sess.ID, running); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(pidFile)
	if _, err := os.Stat("/proc/" + strings.TrimSpace(string(raw))); err == nil {
		t.Fatal("pi outlived its job")
	}
	evs, _ = h.st.ListEvents(context.Background(), h.sess.ID)
	if n := count(evs, store.KindUserMessage, "Background job"); n != 1 {
		t.Fatalf("%d reports, want only the first run's", n)
	}
	for _, j := range h.mgr.Jobs(h.sess.ID) {
		if j.Status == "running" {
			t.Fatalf("job = %+v", j)
		}
	}
}

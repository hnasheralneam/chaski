package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/llmtest"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

type wireReq struct {
	Model    string              `json:"model"`
	Messages []store.WireMessage `json:"messages"`
}

func (r wireReq) last() store.WireMessage { return r.Messages[len(r.Messages)-1] }

type harness struct {
	t    *testing.T
	st   *store.Store
	mgr  *Manager
	sess *store.Session
	url  string
	mu   sync.Mutex
	reqs []wireReq
	gw   *llmtest.Gateway
}

// newHarness runs a manager against a scripted model. Title requests are answered without reaching reply.
func newHarness(t *testing.T, c *config.Config, reply func(n int, r wireReq) string) *harness {
	h := &harness{t: t, st: storetest.New(t)}
	h.gw = llmtest.New(func(req llmtest.Request) llmtest.Reply {
		body := wireReq{Model: req.Model, Messages: req.Messages}
		if strings.HasPrefix(body.last().Content, "Generate a crisp") {
			return llmtest.Reply{SSE: text("A fine title")}
		}
		h.mu.Lock()
		h.reqs = append(h.reqs, body)
		n := len(h.reqs)
		h.mu.Unlock()
		return llmtest.Reply{SSE: reply(n, body)}
	})
	srv := httptest.NewServer(h.gw)
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		if bad := h.gw.Invalid(); len(bad) > 0 {
			t.Errorf("scripted gateway rejected malformed requests: %v", bad)
		}
	})
	h.url = srv.URL
	ws := t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	c.Workspace = config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"}
	c.LiteLLM = config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}, "fast": {Model: "f"}}}
	header, err := config.LoadSnapshot("../defaults/files")
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(c, h.st, w, blobs.New(t.TempDir(), h.st))
	h.mgr = NewManager(c, h.st, llm.NewClient(srv.URL, ""), reg, w)
	if h.sess, err = h.st.CreateSession(context.Background(), store.NewSession{Title: "", WorkspacePath: ws, Header: header}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.mgr.Shutdown)
	return h
}

func text(s string) string {
	raw, _ := json.Marshal(s)
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", raw)
}

func call(args ...string) string { // name, arguments pairs
	var tcs []map[string]any
	for i := 0; i < len(args); i += 2 {
		tcs = append(tcs, map[string]any{"index": i / 2, "id": fmt.Sprintf("c%d", i/2), "type": "function",
			"function": map[string]string{"name": args[i], "arguments": args[i+1]}})
	}
	raw, _ := json.Marshal(tcs)
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":%s},\"finish_reason\":\"tool_calls\"}]}\n\n", raw)
}

func (h *harness) wait(what string, cond func([]store.Event) bool) []store.Event {
	h.t.Helper()
	var evs []store.Event
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		evs, _ = h.st.ListEvents(context.Background(), h.sess.ID)
		if cond(evs) {
			return evs
		}
	}
	for _, e := range evs {
		h.t.Logf("%d %s %s", e.Seq, e.Kind, e.Payload)
	}
	h.t.Fatalf("timed out waiting for %s", what)
	return nil
}

func count(evs []store.Event, kind, contains string) (n int) {
	for _, e := range evs {
		if e.Kind == kind && strings.Contains(string(e.Payload), contains) {
			n++
		}
	}
	return n
}

func (h *harness) waitFor(kind, contains string) []store.Event {
	h.t.Helper()
	return h.wait(kind+" "+contains, func(evs []store.Event) bool { return count(evs, kind, contains) > 0 })
}

func TestStopDuringToolHoldsQueueAndKeepsHistoryValid(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		if n == 1 {
			return call("execute", `{"command":"echo partial; touch started; sleep 30"}`, "wiki_list", `{}`)
		}
		return text("ok")
	})
	h.mgr.Queue(h.sess.ID, "first", "web")
	h.waitFor(store.KindToolCall, "sleep 30")
	h.mgr.Queue(h.sess.ID, "second", "web")
	started := filepath.Join(h.sess.WorkspacePath, "started")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the command never started")
		}
	}
	time.Sleep(100 * time.Millisecond) // lets the pipe reader catch up
	h.mgr.Stop(h.sess.ID)
	evs := h.waitFor(store.KindRunInterrupted, "")
	if count(evs, store.KindToolResult, "partial") != 1 {
		t.Fatal("the stopped tool's output was lost")
	}
	time.Sleep(150 * time.Millisecond)
	if q := h.mgr.ListQueue(h.sess.ID); len(q) != 1 {
		t.Fatalf("Stop must hold queued messages, queue = %+v", q)
	}
	h.mgr.Queue(h.sess.ID, "third", "web")
	h.wait("both messages", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, `"ok"`) == 2 })
	open := map[string]bool{}
	for _, m := range h.reqs[1].Messages {
		if m.Role == "tool" {
			delete(open, m.ToolCallID)
			continue
		}
		if len(open) > 0 {
			t.Fatalf("calls without results before %+v", m)
		}
		for _, tc := range m.ToolCalls {
			open[tc.ID] = true
		}
	}
}

func TestInterruptKeepsPartialAnswer(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if n == 1 {
			return "data: {\"choices\":[{\"delta\":{\"content\":\"The answer is\"}}]}\n\nHANG"
		}
		return text("new course")
	})
	deltas, unsub := h.mgr.Subscribe()
	defer unsub()
	h.mgr.Queue(h.sess.ID, "first", "web")
	for ev := range deltas {
		if ev.Type == "assistant_delta" {
			break
		}
	}
	h.mgr.Interrupt(h.sess.ID, "do this instead", "web")
	h.waitFor(store.KindAssistantMessage, "new course")
	msgs := h.reqs[1].Messages
	if n := len(msgs); msgs[n-2].Content != "The answer is" || !strings.HasSuffix(msgs[n-1].Content, "do this instead") {
		t.Fatalf("unexpected request: %+v", msgs)
	}
}

func TestBadModelOutputDoesNotBreakTheSession(t *testing.T) {
	h := newHarness(t, &config.Config{Agent: config.AgentConfig{MaxSteps: 3}}, func(n int, _ wireReq) string {
		return call("execute", `{"command": "printf 'nul \\0 \\377 done'"}`, "read", `{"path": unquoted`)
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	evs := h.waitFor(store.KindSystemNotice, "Paused after 3 steps")
	if count(evs, store.KindToolResult, "nul") != 3 || count(evs, store.KindToolResult, "") != 6 {
		t.Fatal("every call needs a stored result")
	}
	for _, tc := range h.reqs[1].Messages[len(h.reqs[1].Messages)-3].ToolCalls {
		if !json.Valid([]byte(tc.Function.Arguments)) {
			t.Fatalf("invalid arguments were replayed: %s", tc.Function.Arguments)
		}
	}
}

func TestSubagentsRunInParallel(t *testing.T) {
	var both sync.WaitGroup
	both.Add(2)
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch {
		case n == 1:
			return call("subagent", `{"task":"job A"}`, "subagent", `{"task":"job B"}`)
		case strings.Contains(r.last().Content, "\n\njob "):
			both.Done()
			both.Wait() // deadlocks unless both are in flight together
			return text("report for " + r.last().Content[len(r.last().Content)-5:])
		}
		return text("all done")
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	evs := h.waitFor(store.KindAssistantMessage, "all done")
	if count(evs, store.KindSubagentEvent, `"c0"`) == 0 || count(evs, store.KindSubagentEvent, `"c1"`) == 0 {
		t.Fatal("activity must name the call it belongs to")
	}
	msgs := h.reqs[3].Messages
	if n := len(msgs); !strings.Contains(msgs[n-1].Content+msgs[n-2].Content, "job A") || !strings.Contains(msgs[n-1].Content+msgs[n-2].Content, "job B") {
		t.Fatalf("missing reports: %+v", msgs)
	}
}

func TestTitleAndRecovery(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("hello") })
	h.mgr.Queue(h.sess.ID, "hi", "web")
	h.wait("title", func([]store.Event) bool {
		s, _ := h.st.GetSession(context.Background(), h.sess.ID)
		return s.Title == "A fine title" && s.Status == "idle"
	})
	_ = h.st.UpdateSessionStatus(context.Background(), h.sess.ID, "running")
	if err := h.mgr.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindRunInterrupted, "restart")
	if s, _ := h.st.GetSession(context.Background(), h.sess.ID); s.Status != "idle" {
		t.Fatalf("status = %s", s.Status)
	}
	if got := cleanTitle("\n**\"Hello\"**\nmore"); got != "Hello" {
		t.Fatalf("cleanTitle = %q", got)
	}
}

func TestShutdownRecordsUnsentMessages(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return "HANG" })
	h.mgr.Queue(h.sess.ID, "first", "web")
	h.waitFor(store.KindUserMessage, "first")
	h.mgr.Queue(h.sess.ID, "never sent", "web")
	h.mgr.Shutdown()
	h.waitFor(store.KindSystemNotice, "never sent")
	h.waitFor(store.KindRunInterrupted, "")
}

package compaction

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
)

func TestCompactionPruneFoldBalancedAndSearchable(t *testing.T) {
	ctx := context.Background()
	st := storetest.New(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Folded summary of earlier turns."}}]}`)
		fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":15}}`)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	cfg := &config.Config{
		LiteLLM: config.LiteLLMConfig{
			BaseURL:      srv.URL,
			DefaultAlias: "main",
			Models:       map[string]config.ModelConfig{"main": {Model: "mock-main", ContextWindow: 32000}},
		},
		Compaction: config.CompactionConfig{
			Threshold:     0.75,
			KeepRecent:    0.16,
			PruneMinBytes: 512,
		},
	}

	header, err := config.LoadSnapshot("../defaults/files")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.CreateSession(ctx, store.NewSession{Title: "Compaction Test", WorkspacePath: t.TempDir(), Header: header})
	if err != nil {
		t.Fatal(err)
	}

	uniqueNeedle := fmt.Sprintf("precompactionneedle%d", time.Now().UnixNano())
	bigToolOut := uniqueNeedle + "\n" + strings.Repeat("payload-line\n", 120)

	// Turn 1 with tool call + oversized tool result
	_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Payload: map[string]any{"content": "Inspect file"}, SearchText: "Inspect file"})
	_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{
		Kind: store.KindAssistantMessage,
		Payload: map[string]any{
			"content":    "",
			"tool_calls": []store.WireToolCall{{ID: "tc_1", Type: "function", Function: store.WireToolFunction{Name: "read", Arguments: `{"path":"a.go"}`}}},
		},
	})
	_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{
		Kind:       store.KindToolResult,
		Payload:    map[string]any{"tool_call_id": "tc_1", "name": "read", "content": bigToolOut},
		SearchText: bigToolOut,
	})
	_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindAssistantMessage, Payload: map[string]any{"content": "Inspected a.go"}, SearchText: "Inspected a.go"})

	// Turns 2 and 3 (kept recent)
	for i := 2; i <= 3; i++ {
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Payload: map[string]any{"content": fmt.Sprintf("Turn %d", i)}, SearchText: fmt.Sprintf("Turn %d", i)})
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindAssistantMessage, Payload: map[string]any{"content": fmt.Sprintf("Reply %d", i)}, SearchText: fmt.Sprintf("Reply %d", i)})
	}

	svc := New(cfg, st, llm.NewClient(srv.URL, ""))
	ok, err := svc.CompactManual(ctx, sess, noContext)
	if err != nil || !ok {
		t.Fatalf("CompactManual failed: ok=%v err=%v", ok, err)
	}

	surf, err := st.DeriveSurface(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ToolPairingBalanced(surf.Entries) {
		t.Fatalf("derived surface has unbalanced tool calls after compaction")
	}
	if surf.HasUnmatchedCompact {
		t.Fatalf("expected compaction/end to close compaction/start")
	}
	if len(surf.Entries) == 0 || surf.Entries[0].Kind != store.KindCompactionSum {
		t.Fatalf("expected leading compaction/summary entry, got %+v", surf.Entries)
	}

	// Raw pre-compaction event must still be searchable via Postgres FTS.
	hits, err := st.SearchSessions(ctx, uniqueNeedle, store.SearchOptions{SessionID: &sess.ID, Limit: 5})
	if err != nil || len(hits) == 0 {
		t.Fatalf("expected pre-compaction FTS hit for %s, got %+v (%v)", uniqueNeedle, hits, err)
	}
}

func noContext() Context { return Context{} }

// lab is a session of a model with an 8000-token context, whose summary requests are answered by reply.
type lab struct {
	t      *testing.T
	st     *store.Store
	svc    *Service
	sess   *store.Session
	bodies []string
	calls  int
}

func newLab(t *testing.T, reply func(n int, body string) (text string, status int)) *lab {
	l := &lab{t: t, st: storetest.New(t)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		l.bodies = append(l.bodies, string(raw))
		answer, status := reply(len(l.bodies), string(raw))
		if status != http.StatusOK {
			http.Error(w, answer, status)
			return
		}
		chunk, _ := json.Marshal(answer)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":5}}\n\n", chunk, len(raw)/4)
	}))
	t.Cleanup(srv.Close)
	cfg := &config.Config{
		LiteLLM:    config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m", ContextWindow: 8000}}},
		Compaction: config.CompactionConfig{Threshold: 0.75, KeepRecent: 0.16, PruneMinBytes: 2048},
	}
	l.svc = New(cfg, l.st, llm.NewClient(srv.URL, ""))
	header := &config.RequestHeader{SystemPrompt: "sys", Tools: []config.ToolSpec{{Name: "session_read"}}}
	var err error
	if l.sess, err = l.st.CreateSession(t.Context(), store.NewSession{WorkspacePath: "/w", Header: header}); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lab) add(kind string, payload map[string]any) {
	l.t.Helper()
	if _, err := l.st.AppendEvent(l.t.Context(), l.sess.ID, store.EventInput{Kind: kind, Payload: payload}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) user(text string) {
	l.add(store.KindUserMessage, map[string]any{"content": text, "wire_content": "[Context]\n" + text})
}
func (l *lab) say(text string) { l.add(store.KindAssistantMessage, map[string]any{"content": text}) }

func (l *lab) call(name, args, result string) {
	l.calls++
	id := fmt.Sprint("c", l.calls)
	l.add(store.KindAssistantMessage, map[string]any{"content": "", "tool_calls": []store.WireToolCall{{ID: id, Type: "function", Function: store.WireToolFunction{Name: name, Arguments: args}}}})
	l.add(store.KindToolCall, map[string]any{"tool_call_id": id, "name": name, "arguments": args})
	l.add(store.KindToolResult, map[string]any{"tool_call_id": id, "name": name, "content": result})
}

func (l *lab) surface() *store.Surface {
	l.t.Helper()
	s, err := l.st.DeriveSurface(l.t.Context(), l.sess.ID)
	if err != nil {
		l.t.Fatal(err)
	}
	return s
}

func (l *lab) count(kind string) (n int) {
	events, _ := l.st.ListEvents(l.t.Context(), l.sess.ID)
	for _, ev := range events {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

func good(int, string) (string, int) { return "SUMMARY of what was done.", http.StatusOK }

func about() Context {
	return Context{Text: "[Context: today] RULES", Hash: "h1", Instructions: map[string]string{"/w/wiki/user.md": "v1"}}
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Fatalf("missing %q in:\n%s", p, text)
		}
	}
}

func TestCheckpointInTheMiddleOfATurn(t *testing.T) {
	l := newLab(t, good)
	l.user("REQUEST: check every module, but leave m3 alone " + strings.Repeat("please ", 700))
	l.call("todo_write", `{"todos":[{"content":"Check m1","status":"completed"},{"content":"Check m2","status":"in_progress"}]}`, "ok")
	for i := range 11 {
		l.call("read", fmt.Sprintf(`{"path":"m%d"}`, i), fmt.Sprintf("module %d\n", i)+strings.Repeat("code\n", 380))
	}
	before := l.surface()
	if ok, err := l.svc.MaybeCompact(t.Context(), l.sess, about); err != nil || !ok {
		t.Fatalf("compact: %v %v", ok, err)
	}
	s := l.surface()
	if len(l.bodies) != 1 || len(s.Entries) != 3 {
		t.Fatalf("%d requests, %d entries", len(l.bodies), len(s.Entries))
	}
	cp := s.Messages[0].Content
	has(t, cp, "RULES", "<summary>\nSUMMARY", "- [in_progress] Check m2", "<current-request>", "REQUEST: check every module", "<recent-messages>", "module 9")
	if strings.Contains(cp, "[Context]\nREQUEST") {
		t.Fatal("the request must be quoted without the context sent along with it")
	}
	if last := s.Messages[2]; last.Content != before.Messages[len(before.Messages)-1].Content {
		t.Fatalf("a result nobody has read must stay as it was: %+v", last)
	}
	if s.LastContextHash != "h1" || !s.Given[store.InstructionKey("/w/wiki/user.md", "v1")] {
		t.Fatalf("the checkpoint must count as having given its context: %+v", s)
	}
	live, _ := l.st.LiveEvents(t.Context(), l.sess.ID)
	has(t, store.LatestTodos(live), "Check m2")
	if live[0].Seq == 1 {
		t.Fatal("folded events must not be loaded again")
	}

	// A second checkpoint still knows the request, although only the first one holds it.
	for i := range 11 {
		l.call("read", fmt.Sprintf(`{"path":"n%d"}`, i), strings.Repeat("more\n", 400))
	}
	if ok, err := l.svc.MaybeCompact(t.Context(), l.sess, about); err != nil || !ok {
		t.Fatalf("compact again: %v %v", ok, err)
	}
	has(t, l.surface().Messages[0].Content, "REQUEST: check every module", "- [in_progress] Check m2")
	has(t, l.bodies[1], "[Compaction checkpoint")
}

func TestUnansweredMessageStays(t *testing.T) {
	l := newLab(t, good)
	for i := range 12 {
		l.user(fmt.Sprintf("question %d", i))
		l.say(strings.Repeat("a long answer ", 160))
	}
	l.user("NEWEST question")
	if ok, err := l.svc.MaybeCompact(t.Context(), l.sess, about); err != nil || !ok {
		t.Fatalf("compact: %v %v", ok, err)
	}
	s := l.surface()
	if len(s.Messages) != 2 || s.Messages[1].Content != "[Context]\nNEWEST question" {
		t.Fatalf("%+v", s.Messages)
	}
	has(t, s.Messages[0].Content, "question 11")
	if strings.Contains(s.Messages[0].Content, "<current-request>") {
		t.Fatal("answered requests are not current")
	}
	has(t, l.bodies[0], `{"role":"user","content":"[Context]\nquestion 0"}`)
	if ok, err := l.svc.MaybeCompact(t.Context(), l.sess, about); err != nil || ok || len(l.bodies) != 1 {
		t.Fatalf("compaction must not trigger itself again: %v %v", ok, err)
	}
}

func TestHistoryBeyondTheContextIsFoldedInParts(t *testing.T) {
	l := newLab(t, func(_ int, body string) (string, int) {
		if len(body) > 8000*4 {
			return "maximum context length exceeded", http.StatusBadRequest
		}
		return "SUMMARY", http.StatusOK
	})
	for i := range 40 {
		l.user(fmt.Sprintf("MARK%02d ", i) + strings.Repeat("pasted text ", 200))
		l.say("noted")
	}
	if ok, err := l.svc.CompactManual(t.Context(), l.sess, about); err != nil || !ok {
		t.Fatalf("compact: %v %v", ok, err)
	}
	all := strings.Join(l.bodies, "\n")
	for i := range 40 {
		has(t, all, fmt.Sprintf("MARK%02d", i))
	}
	if s := l.surface(); len(s.Messages) != 1 {
		t.Fatalf("%d messages left", len(s.Messages))
	}
	if l.count(store.KindCompactionStart) != l.count(store.KindCompactionEnd) {
		t.Fatal("every start needs an end")
	}
}

func TestFailingSummariesAreNotAskedForAtEveryStep(t *testing.T) {
	l := newLab(t, func(int, string) (string, int) { return "", http.StatusOK })
	for i := range 12 {
		l.user(fmt.Sprintf("question %d", i))
		l.say(strings.Repeat("a long answer ", 170))
	}
	l.user("next")
	failures := 0
	for range 10 {
		if _, err := l.svc.MaybeCompact(t.Context(), l.sess, about); err != nil {
			failures++
		}
	}
	if len(l.bodies) != 1 || failures != 1 || l.count(store.KindCompactionSum) != 0 {
		t.Fatalf("%d requests, %d failures", len(l.bodies), failures)
	}
	// When the model refuses the conversation, a checkpoint without a summary keeps the session alive.
	if ok, err := l.svc.RepairOverflow(t.Context(), l.sess, about); err != nil || !ok {
		t.Fatalf("repair: %v %v", ok, err)
	}
	s := l.surface()
	has(t, s.Messages[0].Content, "No summary could be written", "session_read", "question 11")
	if last := s.Messages[len(s.Messages)-1].Content; last != "[Context]\nnext" {
		t.Fatalf("last = %q", last)
	}
}

func TestLongOldResultsAreShortenedFirst(t *testing.T) {
	l := newLab(t, good)
	l.user("read the logs")
	l.call("read", `{"path":"big"}`, "START "+strings.Repeat("x", 18_000)+" END")
	for range 3 {
		l.say("fine")
		l.user("go on")
	}
	l.call("read", `{"path":"new"}`, strings.Repeat("y", 6000))
	if ok, err := l.svc.MaybeCompact(t.Context(), l.sess, about); err != nil || !ok || len(l.bodies) != 0 {
		t.Fatalf("%v %v, %d requests", ok, err, len(l.bodies))
	}
	s := l.surface()
	old, recent := s.Messages[2].Content, s.Messages[len(s.Messages)-1].Content
	has(t, old, "START", " END", `session_read with session_id "current", start_seq 4 and end_seq 4`)
	if len(old) > 2048 || len(recent) != 6000 {
		t.Fatalf("%d and %d bytes left", len(old), len(recent))
	}
}

func TestOneMessageBeyondTheContextIsShortened(t *testing.T) {
	l := newLab(t, good)
	l.user("FIRST " + strings.Repeat("pasted text ", 3000) + " LAST")
	l.say("noted")
	if ok, err := l.svc.CompactManual(t.Context(), l.sess, about); err != nil || !ok || len(l.bodies) != 1 {
		t.Fatalf("compact: %v %v", ok, err)
	}
	has(t, l.bodies[0], "FIRST", "LAST")
}

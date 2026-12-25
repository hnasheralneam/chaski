package compaction

import (
	"context"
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
			Models:       map[string]config.ModelConfig{"main": {Model: "mock-main", ContextWindow: 4000}},
		},
		Compaction: config.CompactionConfig{
			Threshold:       0.75,
			KeepRecentTurns: 2,
			PruneMinBytes:   512,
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
	ok, err := svc.CompactManual(ctx, sess)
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

func TestCompactionReusesPrefixAndSettles(t *testing.T) {
	ctx := context.Background()
	st := storetest.New(t)
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		if len(bodies) == 1 {
			http.Error(w, "maximum context length exceeded", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"checkpoint\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3900,\"completion_tokens\":5}}\n\n")
	}))
	defer srv.Close()
	cfg := &config.Config{
		LiteLLM:    config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m", ContextWindow: 4000}}},
		Compaction: config.CompactionConfig{Threshold: 0.75, KeepRecentTurns: 2, PruneMinBytes: 512},
	}
	sess, err := st.CreateSession(ctx, store.NewSession{Title: "", WorkspacePath: "/w", Header: &config.RequestHeader{SystemPrompt: "sys"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Payload: map[string]any{"content": fmt.Sprintf("q%d", i)}})
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindAssistantMessage, Payload: map[string]any{"content": fmt.Sprintf("a%d", i)},
			Telemetry: llm.Telemetry{PromptTokens: 3500, CompletionTokens: 10}})
	}
	svc := New(cfg, st, llm.NewClient(srv.URL, ""))
	if ok, err := svc.MaybeCompact(ctx, sess); err != nil || !ok {
		t.Fatalf("compact: %v %v", ok, err)
	}
	if len(bodies) != 2 || !strings.Contains(bodies[1], `{"content":"q0","role":"user"},{"content":"a0","role":"assistant"}`) {
		t.Fatalf("the summary request must replay the original messages after shrinking: %v", bodies)
	}
	if ok, err := svc.MaybeCompact(ctx, sess); err != nil || ok || len(bodies) != 2 {
		t.Fatalf("compaction must not trigger itself again: %v %v, %d calls", ok, err, len(bodies))
	}
}

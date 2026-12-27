package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"chaski/internal/store"
)

func TestStreamChatTelemetryAndToolCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Hello "}}]}`)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Chaski","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":"}}]}}]}`)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a.txt\"}"}}]}}]}`)
		fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":800}},"timings":{"prompt_per_second":1450.5,"predicted_per_second":72.3}}`)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "test-key")
	var streamed string
	resp, err := c.StreamChat(context.Background(), ChatRequest{
		Model:        "main",
		SystemPrompt: "System.",
		Messages:     []store.WireMessage{{Role: "user", Content: "hi"}},
	}, func(d StreamDelta) {
		streamed += d.ContentDelta
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "Hello Chaski" || streamed != "Hello Chaski" {
		t.Fatalf("unexpected content: %q / %q", resp.Content, streamed)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Function.Name != "read" || resp.ToolCalls[0].Function.Arguments != `{"path":"a.txt"}` {
		t.Fatalf("unexpected tool calls: %+v", resp.ToolCalls)
	}
	if resp.Telemetry.PromptTokens != 1000 || resp.Telemetry.CachedTokens != 800 || resp.Telemetry.PrefillTPS != 1450.5 || resp.Telemetry.DecodeTPS != 72.3 {
		t.Fatalf("unexpected telemetry: %+v", resp.Telemetry)
	}
}

func TestStreamChatReasoningTimingAccuracy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"reasoning_content":"think"}}]}`)
		flusher.Flush()
		time.Sleep(120 * time.Millisecond)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"answer"}}]}`)
		flusher.Flush()
		time.Sleep(40 * time.Millisecond)
		fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":13,"completion_tokens_details":{"reasoning_tokens":10}}}`)
		fmt.Fprintln(w, `data: [DONE]`)
		flusher.Flush()
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "")
	resp, err := c.StreamChat(context.Background(), ChatRequest{Model: "main"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Telemetry.ReasoningTokens != 10 {
		t.Fatalf("expected reasoning_tokens=10, got %d", resp.Telemetry.ReasoningTokens)
	}
	// firstToken is stamped on reasoning_content, so ttft_ms and ttft_reasoning_ms must be well below the 120ms reasoning delay,
	// while ttft_content_ms captures the delay until visible content begins.
	if resp.Telemetry.TTFTMs >= 80 {
		t.Fatalf("expected ttft_ms < 80ms (not including reasoning), got %dms", resp.Telemetry.TTFTMs)
	}
	if resp.Telemetry.TTFTReasoningMs != resp.Telemetry.TTFTMs {
		t.Fatalf("expected ttft_reasoning_ms (%d) == ttft_ms (%d)", resp.Telemetry.TTFTReasoningMs, resp.Telemetry.TTFTMs)
	}
	if resp.Telemetry.TTFTContentMs < 100 {
		t.Fatalf("expected ttft_content_ms >= 100ms, got %dms", resp.Telemetry.TTFTContentMs)
	}
	// decode_ms covers firstToken -> lastToken (~120ms), excluding the trailing 40ms usage delay.
	if resp.Telemetry.DecodeMs < 100 || resp.Telemetry.DecodeMs > 155 {
		t.Fatalf("expected decode_ms around 120ms, got %dms", resp.Telemetry.DecodeMs)
	}
	// (13 - 1) / ~0.12s = ~100 tok/s
	if resp.Telemetry.DecodeTPS < 75 || resp.Telemetry.DecodeTPS > 125 {
		t.Fatalf("expected decode_tps around 100, got %.1f", resp.Telemetry.DecodeTPS)
	}
}

func TestStreamChatContextOverflow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":"context_length_exceeded","message":"maximum context length exceeded"}}`, http.StatusBadRequest)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "")
	_, err := c.StreamChat(context.Background(), ChatRequest{Model: "main"}, nil)
	if !errors.Is(err, ErrContextOverflow) {
		t.Fatalf("expected ErrContextOverflow, got %v", err)
	}
}

func TestContextOverflowIsRecognized(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"litellm.ContextWindowExceededError: litellm.BadRequestError: x","code":"400"}}`,
		`{"error":{"message":"prompt is too long: 210000 tokens > 200000 maximum"}}`,
		`{"error":{"message":"The input token count (99) exceeds the maximum number of tokens allowed (9)."}}`,
		`{"error":{"message":"This model's maximum context length is 8192 tokens."}}`,
	} {
		if err := newAPIError(400, body); !errors.Is(err, ErrContextOverflow) {
			t.Errorf("%s: %v", body, err)
		}
	}
	if err := newAPIError(400, `{"error":{"message":"bad tool"}}`); errors.Is(err, ErrContextOverflow) {
		t.Error("an unrelated refusal is not an overflow")
	}
}

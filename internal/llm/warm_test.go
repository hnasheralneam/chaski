package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"chaski/internal/config"
)

func TestIsWarmableEndpoint(t *testing.T) {
	cases := []struct {
		ep   config.Endpoint
		want bool
	}{
		{config.Endpoint{BaseURL: "http://localhost:8080/v1"}, true},
		{config.Endpoint{BaseURL: "http://127.0.0.1:4000/v1"}, true},
		{config.Endpoint{BaseURL: "http://10.0.0.50:8000/v1"}, true},
		{config.Endpoint{BaseURL: "http://192.168.1.20:8000/v1"}, true},
		{config.Endpoint{BaseURL: "http://100.80.1.5:8000/v1"}, true},
		{config.Endpoint{BaseURL: "http://gateway.internal:8000/v1"}, true},
		{config.Endpoint{BaseURL: "http://[fd00::1]:8000/v1"}, true},
		{config.Endpoint{BaseURL: "https://litellm.example.com/v1"}, false},
		{config.Endpoint{BaseURL: "http://8.8.8.8:8000/v1"}, false},
		{config.Endpoint{BaseURL: "http://[2001:db8::1]:8000/v1"}, false},
		{config.Endpoint{BaseURL: "http://localhost.:8000/v1"}, true},
		{config.Endpoint{BaseURL: "https://api.openai.com/v1"}, false},
		{config.Endpoint{BaseURL: "https://api.openai.com/v1", Provider: "openai"}, false},
		{config.Endpoint{BaseURL: "http://localhost:8080/v1", Provider: "openai"}, false},
	}
	for _, tc := range cases {
		if got := isWarmableEndpoint(tc.ep); got != tc.want {
			t.Errorf("isWarmableEndpoint(%+v) = %v, want %v", tc.ep, got, tc.want)
		}
	}
}

func TestWarmPrefixSendsOnceAndDeduplicates(t *testing.T) {
	var calls atomic.Int32
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"."}}]}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "")
	req := ChatRequest{
		Model:        "mock-model",
		SystemPrompt: "You are Chaski.",
		ToolsJSON:    json.RawMessage(`[{"type":"function","function":{"name":"read"}}]`),
	}
	if !c.WarmPrefix(context.Background(), req, "hash1") {
		t.Fatal("expected first WarmPrefix to send request")
	}
	if c.WarmPrefix(context.Background(), req, "hash1") {
		t.Fatal("expected second WarmPrefix within TTL to be deduplicated")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", calls.Load())
	}
	if gotBody["max_tokens"] != float64(1) || gotBody["stream"] != false || gotBody["model"] != "mock-model" {
		t.Fatalf("unexpected warmup body: %+v", gotBody)
	}
	// A different header hash warms again.
	if !c.WarmPrefix(context.Background(), req, "hash2") {
		t.Fatal("expected WarmPrefix with new header hash to send request")
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 HTTP calls, got %d", calls.Load())
	}
}

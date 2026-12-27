package llmtest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"chaski/internal/store"
)

func post(t *testing.T, client *http.Client, url, body string) *http.Response {
	t.Helper()
	response, err := client.Post(url+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return response
}

func TestGatewayRecordsTheRequestAndScriptsStructuredReplies(t *testing.T) {
	gw := New(func(req Request) Reply {
		if req.Index == 0 {
			return Do("read", map[string]any{"path": "notes.txt"})
		}
		return Reply{Text: "done", Reasoning: "thinking", Usage: &Usage{Prompt: 12, Completion: 3, Cached: 5}}
	})
	gw.Model = "m"
	server := httptest.NewServer(gw)
	defer server.Close()

	first := post(t, http.DefaultClient, server.URL, `{"model":"m","stream":true,"stream_options":{"include_usage":true},"tools":[{"type":"function","function":{"name":"read"}}],"messages":[{"role":"system","content":"sys"},{"role":"user","content":"hi"}]}`)
	firstBody, _ := io.ReadAll(first.Body)
	if first.StatusCode != 200 {
		t.Fatalf("status = %d: %s", first.StatusCode, firstBody)
	}
	if !strings.Contains(string(firstBody), `"tool_calls"`) || !strings.Contains(string(firstBody), "data: [DONE]") {
		t.Fatalf("tool call response = %s", firstBody)
	}

	// Pair the tool call with its result, then ask again for the final text.
	reqs := gw.Requests()
	if len(reqs) != 1 || reqs[0].Model != "m" || !reqs[0].Stream || reqs[0].Last().Content != "hi" {
		t.Fatalf("recorded requests = %+v", reqs)
	}
	if !strings.Contains(string(reqs[0].ToolsJSON), `"name":"read"`) {
		t.Fatalf("tools = %s", reqs[0].ToolsJSON)
	}
	if got := reqs[0].Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("Content-Type = %q", got)
	}
	if !strings.Contains(string(reqs[0].StreamOptions), "include_usage") {
		t.Fatalf("stream options = %s", reqs[0].StreamOptions)
	}

	callID := parseCallID(t, firstBody)
	secondBody := `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[{"id":"` + callID + `","type":"function","function":{"name":"read","arguments":"{}"}}]},{"role":"tool","tool_call_id":"` + callID + `","content":"file"}]}`
	second := post(t, http.DefaultClient, server.URL, secondBody)
	secondRaw, _ := io.ReadAll(second.Body)
	if second.StatusCode != 200 || !strings.Contains(string(secondRaw), `"reasoning_content":"thinking"`) || !strings.Contains(string(secondRaw), `"cached_tokens":5`) {
		t.Fatalf("final response = %d %s", second.StatusCode, secondRaw)
	}
	if len(gw.Invalid()) != 0 {
		t.Fatalf("valid requests were rejected: %v", gw.Invalid())
	}
}

func parseCallID(t *testing.T, body []byte) string {
	t.Helper()
	for _, line := range strings.Split(string(body), "\n") {
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					ToolCalls []struct {
						ID string `json:"id"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk); err != nil {
			t.Fatal(err)
		}
		for _, choice := range chunk.Choices {
			for _, call := range choice.Delta.ToolCalls {
				return call.ID
			}
		}
	}
	t.Fatal("response has no tool call id")
	return ""
}

func TestGatewayRejectsMalformedHistories(t *testing.T) {
	gw := New(func(Request) Reply { return Say("should not run") })
	server := httptest.NewServer(gw)
	defer server.Close()

	cases := map[string]string{
		"missing model":     `{"messages":[{"role":"user","content":"hi"}]}`,
		"no messages":       `{"model":"m","messages":[]}`,
		"unknown role":      `{"model":"m","messages":[{"role":"wizard","content":"hi"}]}`,
		"unknown tool call": `{"model":"m","messages":[{"role":"tool","tool_call_id":"x","content":"r"}]}`,
		"unanswered call":   `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"read","arguments":"{}"}}]}]}`,
		"call then text":    `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"read","arguments":"{}"}}]},{"role":"assistant","content":"nope"}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			response := post(t, http.DefaultClient, server.URL, body)
			if response.StatusCode != http.StatusBadRequest {
				raw, _ := io.ReadAll(response.Body)
				t.Fatalf("status = %d: %s", response.StatusCode, raw)
			}
		})
	}
	if len(gw.Invalid()) != len(cases) {
		t.Fatalf("invalid requests recorded = %v", gw.Invalid())
	}
	if got := len(gw.Requests()); got != len(cases) {
		t.Fatalf("recorded %d requests, want %d", got, len(cases))
	}
}

func TestGatewayBehaviors(t *testing.T) {
	t.Run("rate limit", func(t *testing.T) {
		gw := New(func(Request) Reply { return Reply{Status: 429, Body: `{"error":{"message":"slow down"}}`} })
		server := httptest.NewServer(gw)
		defer server.Close()
		response := post(t, http.DefaultClient, server.URL, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`)
		if response.StatusCode != 429 {
			t.Fatalf("status = %d", response.StatusCode)
		}
	})

	t.Run("context overflow", func(t *testing.T) {
		gw := New(func(Request) Reply { return Say("ok") })
		gw.Window = 1
		server := httptest.NewServer(gw)
		defer server.Close()
		response := post(t, http.DefaultClient, server.URL, `{"model":"m","messages":[{"role":"user","content":"`+strings.Repeat("x", 200)+`"}]}`)
		raw, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "context_length_exceeded") {
			t.Fatalf("status = %d body = %s", response.StatusCode, raw)
		}
		if gw.Overflowed.Load() != 1 {
			t.Fatalf("overflowed = %d", gw.Overflowed.Load())
		}
	})

	t.Run("cut before done", func(t *testing.T) {
		gw := New(func(Request) Reply { return Reply{Text: "partial", Cut: true} })
		server := httptest.NewServer(gw)
		defer server.Close()
		response := post(t, http.DefaultClient, server.URL, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`)
		raw, _ := io.ReadAll(response.Body)
		if !strings.Contains(string(raw), "partial") || strings.Contains(string(raw), "[DONE]") {
			t.Fatalf("body = %s", raw)
		}
	})

	t.Run("stalled stream ends on cancel", func(t *testing.T) {
		gw := New(func(Request) Reply { return Reply{Text: "first", Stall: true} })
		server := httptest.NewServer(gw)
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		request, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/chat/completions", bytes.NewBufferString(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if _, err := io.ReadAll(response.Body); err == nil {
			t.Fatal("stalled stream did not end when the client cancelled")
		}
	})
}

func TestGatewayListsModelsAndRecordsDiscovery(t *testing.T) {
	gw := New(nil)
	gw.Model = "m"
	gw.MaxInputTokens = 9000
	server := httptest.NewServer(gw)
	defer server.Close()
	response, err := http.Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var out struct {
		Data []struct {
			ModelName string `json:"model_name"`
			ModelInfo struct {
				MaxInputTokens int `json:"max_input_tokens"`
			} `json:"model_info"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 1 || out.Data[0].ModelName != "m" || out.Data[0].ModelInfo.MaxInputTokens != 9000 {
		t.Fatalf("models = %+v", out)
	}
	requests := gw.Requests()
	if len(requests) != 1 || !strings.HasSuffix(requests[0].Path, "/models") || requests[0].Chat {
		t.Fatalf("recorded = %+v", requests)
	}
}

func TestGatewayIsSafeForConcurrentRequests(t *testing.T) {
	gw := New(func(req Request) Reply {
		return Reply{Calls: []Call{{Name: "read", Args: `{"path":"x"}`}}}
	})
	server := httptest.NewServer(gw)
	defer server.Close()

	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response, err := http.Post(server.URL+"/v1/chat/completions", "application/json",
				strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
		}()
	}
	wg.Wait()
	requests := gw.Requests()
	if len(requests) != 20 {
		t.Fatalf("recorded %d requests", len(requests))
	}
	seen := map[int]bool{}
	for _, req := range requests {
		if seen[req.Index] {
			t.Fatalf("duplicate request index %d", req.Index)
		}
		seen[req.Index] = true
	}
}

func TestValidationAcceptsAWireMessageSurface(t *testing.T) {
	if got := validate(Request{Model: "m", Messages: []store.WireMessage{
		{Role: "system", Content: "s"},
		{Role: "user", Content: "u"},
	}}); got != "" {
		t.Fatalf("validate healthy request: %s", got)
	}
}

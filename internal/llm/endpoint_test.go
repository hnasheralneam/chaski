package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestRequestsGoToTheirEndpoint(t *testing.T) {
	var path, key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, key = r.URL.Path, r.Header.Get("Authorization")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()
	c := NewClient(srv.URL+"/gateway", "main-key")
	c.Endpoints = func(id string) (config.Endpoint, error) {
		if id != "other" {
			return config.Endpoint{}, fmt.Errorf("unknown")
		}
		return config.Endpoint{BaseURL: srv.URL + "/api/v4", APIKey: "other-key"}, nil
	}
	for _, tc := range []struct{ endpoint, path, key string }{
		{"", "/gateway/v1/chat/completions", "Bearer main-key"},
		{"other", "/api/v4/chat/completions", "Bearer other-key"},
	} {
		if _, err := c.StreamChat(context.Background(), ChatRequest{Endpoint: tc.endpoint, Model: "m"}, nil); err != nil || path != tc.path || key != tc.key {
			t.Errorf("%q: %s %s %v", tc.endpoint, path, key, err)
		}
	}
	path = ""
	if _, err := c.StreamChat(context.Background(), ChatRequest{Endpoint: "gone", Model: "m"}, nil); err == nil || path != "" {
		t.Errorf("a missing endpoint must not fall through to the gateway: %v", err)
	}
}

func TestThoughtSignatureOnlyReturnsToGoogle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","extra_content":{"google":{"thought_signature":"sig"}},"function":{"name":"f","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
	}))
	defer srv.Close()
	resp, err := NewClient(srv.URL, "").StreamChat(context.Background(), ChatRequest{Model: "m"}, nil)
	if err != nil || len(resp.ToolCalls) != 1 {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(resp.ToolCalls) // as the session log keeps it
	var calls []store.WireToolCall
	_ = json.Unmarshal(raw, &calls)
	for _, google := range []bool{true, false} {
		body, err := BuildRequest(ChatRequest{Model: "m", Messages: []store.WireMessage{{Role: "assistant", ToolCalls: calls}}, keepExtra: google}, nil)
		if err != nil || strings.Contains(string(body), `"thought_signature":"sig"`) != google {
			t.Errorf("google %v: %s %v", google, body, err)
		}
	}
	if !isGoogle("https://generativelanguage.googleapis.com/v1beta/openai") {
		t.Error("Google is not recognized")
	}
}

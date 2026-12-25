package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/store/storetest"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMain doubles as the MCP server under test when started by one.
func TestMain(m *testing.M) {
	if os.Getenv("MCP_TEST_SERVER") == "" {
		os.Exit(m.Run())
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "test"}, nil)
	type in struct {
		Text string `json:"text"`
	}
	sdk.AddTool(s, &sdk.Tool{Name: "say.it", Description: "Echo", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}},
		func(_ context.Context, _ *sdk.CallToolRequest, a in) (*sdk.CallToolResult, any, error) {
			if a.Text == "die" {
				os.Exit(1)
			}
			var buf bytes.Buffer
			_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
			return &sdk.CallToolResult{Content: []sdk.Content{
				&sdk.TextContent{Text: a.Text + " " + os.Getenv("TOKEN")},
				&sdk.ImageContent{Data: buf.Bytes(), MIMEType: "image/png"},
			}}, nil, nil
		})
	_ = s.Run(context.Background(), &sdk.StdioTransport{})
}

func TestServerLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	m := New(context.Background(), path, t.TempDir(), blobs.New(t.TempDir(), storetest.New(t)))
	t.Cleanup(m.Close)
	exe, _ := os.Executable()
	srv := Server{Command: exe, Env: map[string]string{"MCP_TEST_SERVER": "1", "TOKEN": "s3cret"}}
	if err := m.Save("bad name", srv); err == nil {
		t.Fatal("invalid names must be refused")
	}
	if err := m.Save("demo", srv); err != nil {
		t.Fatal(err)
	}
	st := m.List()[0]
	if st.State != "ready" || st.Server.Env["TOKEN"] != Hidden || len(st.Tools) != 1 {
		t.Fatalf("status = %+v", st)
	}
	gateway := m.Tools()[0]
	if len(m.Tools()) != 1 || gateway.Name != "mcp__demo" || !strings.Contains(gateway.Description, "say.it") || strings.Contains(string(gateway.Parameters), `"text"`) {
		t.Fatalf("gateway = %+v", gateway)
	}
	for args, want := range map[string]string{`{}`: "say.it: Echo", `{"describe":["say.it"]}`: `"text"`, `{"describe":["nope"]}`: "no such tool"} {
		spec, raw, err := m.Resolve(gateway, json.RawMessage(args))
		if err != nil || !spec.ReadOnly || spec.Name != gateway.Name {
			t.Fatalf("%s: %+v %v", args, spec, err)
		}
		if out, err := m.Call(context.Background(), spec.Name, raw); err != nil || !strings.Contains(out.Text, want) {
			t.Fatalf("%s: %q %v", args, out.Text, err)
		}
	}
	for _, args := range []string{`{"tool":"nope"}`, `{"tool":"say.it","arguments":[1]}`, `{"arguments":{"text":"hi"}}`, `{"tool":"say.it","describe":["say.it"]}`} {
		if _, _, err := m.Resolve(gateway, json.RawMessage(args)); err == nil {
			t.Errorf("%s must be refused", args)
		}
	}
	for _, args := range []string{`{"tool":"say.it","arguments":{"text":"hi"}}`, `{"tool":"say.it","arguments":"{\"text\":\"hi\"}"}`} {
		if _, raw, err := m.Resolve(gateway, json.RawMessage(args)); err != nil || string(raw) != `{"text":"hi"}` {
			t.Fatalf("%s: %s %v", args, raw, err)
		}
	}
	spec, _, err := m.Resolve(gateway, json.RawMessage(`{"tool":"say.it"}`))
	if err != nil {
		t.Fatal(err)
	}
	if spec.Name != "mcp__demo__say_it" || !spec.ReadOnly || !strings.Contains(string(spec.Parameters), `"text"`) {
		t.Fatalf("spec = %+v", spec)
	}
	call := func(text string) (string, int, error) {
		args, _ := json.Marshal(map[string]string{"text": text})
		out, err := m.Call(context.Background(), spec.Name, args)
		return out.Text, len(out.Images), err
	}
	if text, images, err := call("hi"); err != nil || text != "hi s3cret" || images != 1 {
		t.Fatalf("%q %d %v", text, images, err)
	}
	// Saving the hidden value back must keep the secret, and a dead server must come back.
	if err := m.Save("demo", m.List()[0].Server); err != nil {
		t.Fatal(err)
	}
	if _, _, err := call("die"); err == nil {
		t.Fatal("expected an error from the dying server")
	}
	if text, _, err := call("back"); err != nil || text != "back s3cret" {
		t.Fatalf("%q %v", text, err)
	}
	if err := m.Remove("demo"); err != nil || len(m.List()) != 0 {
		t.Fatalf("err = %v", err)
	}
	if err := m.Save("gone", Server{Command: "/no/such/program"}); err != nil || m.List()[0].State != "failed" {
		t.Fatalf("a server that cannot start must be shown as failed: %v %+v", err, m.List())
	}
}

func TestConcurrentSavesAllCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	m := New(context.Background(), path, t.TempDir(), nil)
	t.Cleanup(m.Close)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := m.Save(fmt.Sprintf("s%d", i), Server{Command: "x", Disabled: true}); err != nil {
				t.Error(err)
			}
			_ = m.List()
		})
	}
	wg.Wait()
	if saved, err := load(path); err != nil || len(saved) != 20 {
		t.Fatalf("%d servers were kept, %v", len(saved), err)
	}
	if err := m.Remove("s0"); err != nil || len(m.List()) != 19 || m.List()[0].State != "disabled" {
		t.Fatalf("%v %+v", err, m.List()[0])
	}
}

func TestWebServerGetsItsHeaders(t *testing.T) {
	s := sdk.NewServer(&sdk.Implementation{Name: "web"}, nil)
	sdk.AddTool(s, &sdk.Tool{Name: "ping"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "pong"}}}, nil, nil
	})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t0ken" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MCP_TEST_TOKEN", "t0ken")
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := save(path, map[string]Server{"web": {URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer ${MCP_TEST_TOKEN}"}}}); err != nil {
		t.Fatal(err)
	}
	m := New(context.Background(), path, t.TempDir(), nil)
	t.Cleanup(m.Close)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); m.List()[0].State != "ready"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", m.List())
		}
	}
	if out, err := m.Call(context.Background(), "mcp__web__ping", json.RawMessage("{}")); err != nil || out.Text != "pong" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestSecretsAreHiddenAndCollected(t *testing.T) {
	t.Setenv("MCP_ONLY_TOKEN", "env-secret-12345")
	path := filepath.Join(t.TempDir(), "mcp.json")
	err := save(path, map[string]Server{
		"off": {
			URL:      "https://example.com/mcp",
			Headers:  map[string]string{"Authorization": "Bearer ${MCP_ONLY_TOKEN}", "X-API-Key": "literal-key-67890"},
			Env:      map[string]string{"DB_PASSWORD": "literal-pass-99999", "NODE_ENV": "production"},
			Disabled: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := New(context.Background(), path, t.TempDir(), nil)
	t.Cleanup(m.Close)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	if _, ok := os.LookupEnv("MCP_ONLY_TOKEN"); ok {
		t.Error("MCP_ONLY_TOKEN should have been removed from the shared process environment")
	}
	if got := config.Getenv("MCP_ONLY_TOKEN"); got != "env-secret-12345" {
		t.Fatalf("config.Getenv(MCP_ONLY_TOKEN) = %q", got)
	}
	secrets := m.Secrets()
	for _, want := range []string{"env-secret-12345", "Bearer env-secret-12345", "literal-key-67890", "literal-pass-99999"} {
		if !slices.Contains(secrets, want) {
			t.Errorf("Secrets() missing %q: %v", want, secrets)
		}
	}
	if slices.Contains(secrets, "production") {
		t.Errorf("Secrets() should not include non-secret env value: %v", secrets)
	}
}

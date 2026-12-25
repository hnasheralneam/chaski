package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never happened: " + what)
		}
	}
}

func TestPluginServers(t *testing.T) {
	defer func(d time.Duration) { retryPlugins = d }(retryPlugins)
	retryPlugins = 50 * time.Millisecond
	t.Setenv("MCP_OTHER", "not for plugins")

	var up atomic.Bool
	var mu sync.Mutex
	seen := ""
	s := sdk.NewServer(&sdk.Implementation{Name: "desk"}, nil)
	sdk.AddTool(s, &sdk.Tool{Name: "look", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "seen"}}}, nil, nil
	})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		mu.Lock()
		seen = r.Header.Get("X-Key")
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := save(path, map[string]Server{"mine": {Command: "x", Disabled: true}}); err != nil {
		t.Fatal(err)
	}
	m := New(context.Background(), path, t.TempDir(), nil)
	t.Cleanup(m.Close)
	want := map[string]Server{"desk": PluginServer(srv.URL, map[string]string{"X-Key": "${MCP_OTHER}"}), "mine": PluginServer(srv.URL, nil)}
	m.PluginServers = func() map[string]Server { mu.Lock(); defer mu.Unlock(); return want }
	set := func(next map[string]Server) { mu.Lock(); want = next; mu.Unlock(); m.SyncPlugins() }
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	m.SyncPlugins()
	state := func(name string) string { s, _ := m.PluginState(name); return s }

	// A server that starts after Chaski is found without anybody's help.
	until(t, "a failure", func() bool { return state("desk") == "failed" })
	up.Store(true)
	until(t, "a retry", func() bool { return state("desk") == "ready" })
	mu.Lock()
	if seen != "${MCP_OTHER}" {
		t.Errorf("a plugin read a variable it did not declare: %q", seen)
	}
	mu.Unlock()

	spec := m.Tools()[0]
	if len(m.Tools()) != 1 || spec.Name != "mcp__desk" || spec.PluginID != "desk" {
		t.Fatalf("%+v", m.Tools())
	}
	inner, args, err := m.Resolve(spec, json.RawMessage(`{"tool":"look"}`))
	if err != nil || inner.PluginID != "desk" || !inner.ReadOnly {
		t.Fatalf("%+v %v", inner, err)
	}
	if out, err := m.Call(context.Background(), inner.Name, args); err != nil || out.Text != "seen" {
		t.Fatalf("%+v %v", out, err)
	}

	// The user's own server keeps its name, and is the only one listed and saved.
	if s, problem := m.PluginState("mine"); s != "failed" || !strings.Contains(problem, "mcp.json already has") {
		t.Fatalf("%s %s", s, problem)
	}
	if l := m.List(); len(l) != 1 || l[0].Name != "mine" || l[0].State != "disabled" {
		t.Fatalf("%+v", l)
	}
	if err := m.Remove("desk"); err != nil || state("desk") != "ready" {
		t.Fatalf("removing a server of mcp.json ended a plugin's: %v", err)
	}
	if err := m.Remove("mine"); err != nil {
		t.Fatal(err)
	}
	until(t, "the freed name is used", func() bool { return state("mine") == "ready" })
	if err := m.Save("mine", Server{Command: "x", Disabled: true}); err != nil {
		t.Fatal(err)
	}
	m.SyncPlugins()
	if s := state("mine"); s != "failed" || m.List()[0].State != "disabled" {
		t.Fatalf("a plugin replaced the user's server: %s", s)
	}

	set(nil)
	if len(m.Tools()) != 0 || state("desk") != "" {
		t.Fatal("still connected after the plugin was turned off")
	}
	if _, err := m.Call(context.Background(), inner.Name, args); err == nil {
		t.Fatal("a call reached a server that is off")
	}
	set(map[string]Server{"desk": PluginServer(srv.URL, nil)})
	until(t, "on again", func() bool { return state("desk") == "ready" })
}

func TestPluginHeadersStayWithTheirHost(t *testing.T) {
	leaked := atomic.Bool{}
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked.Store(true) }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	m := New(context.Background(), filepath.Join(t.TempDir(), "mcp.json"), t.TempDir(), nil)
	t.Cleanup(m.Close)
	m.PluginServers = func() map[string]Server {
		return map[string]Server{"desk": PluginServer(srv.URL, map[string]string{"X-Key": "k"})}
	}
	m.SyncPlugins()
	until(t, "a refused redirect", func() bool {
		_, problem := m.PluginState("desk")
		return strings.Contains(problem, "redirects to another address")
	})
	if leaked.Load() {
		t.Fatal("the redirect was followed")
	}
}

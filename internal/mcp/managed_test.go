package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestManagedServers(t *testing.T) {
	server := sdk.NewServer(&sdk.Implementation{Name: "shared", Version: "1"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "ping"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "pong"}}}, nil, nil
	})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer container-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer relay.Close()

	path := filepath.Join(t.TempDir(), "mcp.json")
	m := New(context.Background(), path, t.TempDir(), nil)
	defer m.Close()
	shared := map[string]Server{"team-shared": {URL: relay.URL, Headers: map[string]string{"Authorization": "Bearer container-token"}}}
	m.SetManaged(shared)
	deadline := time.Now().Add(10 * time.Second)
	for len(m.Tools()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	list := m.List()
	if len(list) != 1 || !list[0].Managed || list[0].State != "ready" {
		t.Fatalf("list: %+v", list)
	}
	out, err := m.Call(context.Background(), "mcp__team-shared__ping", []byte("{}"))
	if err != nil || out.Text != "pong" {
		t.Fatalf("call: %+v, %v", out, err)
	}
	if err := m.Remove("team-shared"); err == nil {
		t.Fatal("removed a managed server")
	}
	// Saving only reconnects: it neither changes the server nor writes it to the user's file.
	if err := m.Save("team-shared", Server{URL: "https://elsewhere.example"}); err != nil {
		t.Fatal(err)
	}
	if got := m.List()[0]; got.Server.URL != relay.URL || !got.Managed {
		t.Fatalf("after save: %+v", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("mcp.json was written: %v", err)
	}
	m.SetManaged(nil)
	if len(m.List()) != 0 {
		t.Fatal("a server that is no longer shared stayed")
	}
}

package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestPreinstall(t *testing.T) {
	ctx := context.Background()
	archive := makeRepoTarball(t, []tarFile{
		{name: "chaski-main/plugins/notes/plugin.json", body: `{"name":"Notes","version":"1.1.0"}`},
		{name: "chaski-main/plugins/remote/plugin.json", body: `{"name":"Remote","version":"1.0.0","mcp":{"url":"https://mcp.example/mcp"}}`},
	})
	var hits atomic.Int32
	var offline atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if offline.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	home := t.TempDir()
	open := func() *Manager {
		t.Helper()
		m, err := New(home)
		if err != nil {
			t.Fatal(err)
		}
		m.CatalogURL = srv.URL
		return m
	}
	installed := func(m *Manager) map[string]Summary {
		t.Helper()
		list, err := m.List()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Summary{}
		for _, p := range list {
			out[p.ID] = p
		}
		return out
	}

	// Being offline is not final, but does not lead to a download every minute either.
	m := open()
	offline.Store(true)
	m.Preinstall(ctx, []string{"notes"})
	m.Preinstall(ctx, []string{"notes"})
	if hits.Load() != 1 || len(installed(m)) != 0 {
		t.Fatalf("offline: %d downloads, installed %v", hits.Load(), installed(m))
	}
	offline.Store(false)
	m.attempts["notes"] = attempt{wait: preinstallRetry, next: time.Now().Add(-time.Second)}
	m.Preinstall(ctx, []string{"notes", "remote", "../escape", "unknown"})
	got := installed(m)
	if len(got) != 2 || !got["notes"].Enabled || !got["remote"].Enabled {
		t.Fatalf("installed: %+v", got)
	}
	// The organization cannot answer for the user what a plugin may reach.
	if a := got["remote"].Access; a == nil || !a.Pending || a.Approved.MCP != "" {
		t.Fatalf("access: %+v", a)
	}

	// What the user does afterwards stays, also after a restart and other changes to the state.
	if err := m.Uninstall("notes"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled("remote", false); err != nil {
		t.Fatal(err)
	}
	m = open()
	before := hits.Load()
	m.Preinstall(ctx, []string{"notes", "remote"})
	got = installed(m)
	if _, back := got["notes"]; back || got["remote"].Enabled || hits.Load() != before {
		t.Fatalf("after the user's changes: %+v, %d downloads", got, hits.Load()-before)
	}
}

func TestPreinstallKeepsWhatIsThere(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "plugins", "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"My notes"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	m.CatalogURL = "http://127.0.0.1:1" // must not be asked
	m.Preinstall(context.Background(), []string{"notes"})
	list, err := m.List()
	if err != nil || len(list) != 1 || list[0].Name != "My notes" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if !m.state.preinstalled["notes"] {
		t.Fatal("removing the plugin later would bring it back")
	}
}

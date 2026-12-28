package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/plugins"

	"github.com/gorilla/websocket"
)

func TestDesktopViewTargets(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want []string
	}{
		{
			name: "prefers DESKTOP_URL host with DESKTOP_VIEW_URL port",
			env:  []string{"DESKTOP_URL=http://desktop:9000", "DESKTOP_VIEW_URL=ws://10.0.0.238:6080"},
			want: []string{"ws://desktop:6080", "ws://10.0.0.238:6080"},
		},
		{
			name: "preserves custom view port",
			env:  []string{"DESKTOP_URL=http://127.0.0.1:9000", "DESKTOP_VIEW_URL=ws://localhost:6085"},
			want: []string{"ws://127.0.0.1:6085", "ws://localhost:6085"},
		},
		{
			name: "deduplicates identical target",
			env:  []string{"DESKTOP_URL=http://127.0.0.1:9000", "DESKTOP_VIEW_URL=ws://127.0.0.1:6080/"},
			want: []string{"ws://127.0.0.1:6080"},
		},
		{
			name: "falls back to default port when only DESKTOP_URL set",
			env:  []string{"DESKTOP_URL=https://desktop.internal:9000"},
			want: []string{"wss://desktop.internal:6080"},
		},
		{
			name: "uses DESKTOP_VIEW_URL when only view URL set",
			env:  []string{"DESKTOP_VIEW_URL=wss://desktop.example.com"},
			want: []string{"wss://desktop.example.com"},
		},
		{
			name: "empty when neither set",
			env:  nil,
			want: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := desktopViewTargets(tc.env)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("desktopViewTargets(%v) = %v, want %v", tc.env, got, tc.want)
			}
		})
	}
}

func TestIsPluginVNCPath(t *testing.T) {
	if !isPluginVNCPath("/api/plugins/desktop/vnc") {
		t.Fatal("expected /api/plugins/desktop/vnc to match")
	}
	for _, bad := range []string{"/api/plugins/vnc", "/api/plugins//vnc", "/api/plugins/a/b/vnc", "/api/plugins/desktop/ui"} {
		if isPluginVNCPath(bad) {
			t.Fatalf("did not expect %q to match", bad)
		}
	}
}

func TestDesktopVNCProxy(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin:  func(*http.Request) bool { return true },
		Subprotocols: []string{"binary"},
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vnc" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("ticket") != "valid-ticket" {
			http.Error(w, "bad ticket", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.WriteMessage(mt, append([]byte("echo:"), data...))
	}))
	defer upstream.Close()
	upstreamWS := "ws" + strings.TrimPrefix(upstream.URL, "http")

	home := t.TempDir()
	pDir := filepath.Join(home, "plugins", "desktop")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "plugin.json"), []byte(`{"name":"Desktop","env":["DESKTOP_VIEW_URL"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".env"), []byte("DESKTOP_VIEW_URL="+upstreamWS+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESKTOP_VIEW_URL", upstreamWS)

	pm, err := plugins.New(home)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		cfg:     &config.Config{Server: config.ServerConfig{AuthToken: "secret-token"}},
		plugins: pm,
		ws:      NewWSHub(),
	}
	chaski := httptest.NewServer(srv.Handler())
	defer chaski.Close()
	chaskiWS := "ws" + strings.TrimPrefix(chaski.URL, "http")

	// Missing ticket is rejected with 401.
	resp, err := http.Get(chaski.URL + "/api/plugins/desktop/vnc")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing ticket status = %d, want 401", resp.StatusCode)
	}

	// Non-desktop plugin returns 404.
	resp, err = http.Get(chaski.URL + "/api/plugins/other/vnc?ticket=valid-ticket")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("other plugin status = %d, want 404", resp.StatusCode)
	}

	// Invalid ticket propagates 401 without upgrading.
	_, badResp, err := websocket.DefaultDialer.Dial(chaskiWS+"/api/plugins/desktop/vnc?ticket=wrong", http.Header{"Origin": {"null"}})
	if err == nil {
		t.Fatal("expected invalid ticket dial to fail")
	}
	if badResp == nil || badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid ticket status = %v, want 401", badResp)
	}

	// Valid ticket with opaque Origin: null connects and relays frames bidirectionally.
	dialer := websocket.Dialer{Subprotocols: []string{"binary"}}
	conn, _, err := dialer.Dial(chaskiWS+"/api/plugins/desktop/vnc?ticket=valid-ticket", http.Header{"Origin": {"null"}})
	if err != nil {
		t.Fatalf("valid ticket dial failed: %v", err)
	}
	defer conn.Close()
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("ping")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	mt, got, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if mt != websocket.BinaryMessage || string(got) != "echo:ping" {
		t.Fatalf("got (%d, %q), want (binary, echo:ping)", mt, got)
	}
}

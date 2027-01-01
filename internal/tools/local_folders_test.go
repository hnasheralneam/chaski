package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/device"
	"chaski/internal/store"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func TestLocalFolderRouting(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	remoteDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(remoteDir, "notes.md"), []byte("alpha\nbudget is 4200\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	serverWS := t.TempDir()
	r := NewRegistry(&config.Config{Workspace: config.WorkspaceConfig{Path: serverWS}}, nil, nil, nil)
	defer r.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rreq *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, rreq, nil)
		if err != nil {
			t.Error(err)
			return
		}
		r.Computers.ServeClientWithFolders(device.New(conn), "my-mac", "mac-1", true, false, true)
	}))
	defer srv.Close()

	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	link := device.New(conn)
	go link.Read(func(m device.Message) {
		var reply device.Message
		reply.Type = "done"
		reply.ID = m.ID
		switch m.Type {
		case "read_file":
			var req device.FileReadRequest
			_ = json.Unmarshal([]byte(m.Data), &req)
			res, err := device.ReadFile(req)
			if err != nil {
				reply.Text = err.Error()
			} else {
				raw, _ := json.Marshal(res)
				reply.Data = string(raw)
			}
		case "glob_files":
			var req device.SearchRequest
			_ = json.Unmarshal([]byte(m.Data), &req)
			text, err := device.Glob(ctx, req)
			if err != nil {
				reply.Text = err.Error()
			} else {
				raw, _ := json.Marshal(map[string]string{"text": text})
				reply.Data = string(raw)
			}
		case "grep_files":
			var req device.SearchRequest
			_ = json.Unmarshal([]byte(m.Data), &req)
			text, err := device.Grep(ctx, req)
			if err != nil {
				reply.Text = err.Error()
			} else {
				raw, _ := json.Marshal(map[string]string{"text": text})
				reply.Data = string(raw)
			}
		}
		_ = link.Send(reply)
	})

	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if r.Computers.FindByClientID("mac-1") != nil {
			break
		}
	}
	if r.Computers.FindByClientID("mac-1") == nil {
		t.Fatal("computer did not register")
	}

	ec := ExecContext{
		SessionID: uuid.New(),
		Workspace: serverWS,
		LocalFolders: []store.LocalFolder{
			{ClientID: "mac-1", ComputerName: "my-mac", Path: remoteDir},
		},
		Observer: NewFileObserver(),
	}

	// Read via relative path (falls back to single open computer folder).
	out, err := r.runRead(ctx, ec, readArgs{Path: "notes.md"})
	if err != nil || !strings.Contains(out.Text, "2: budget is 4200") {
		t.Fatalf("read = %q, err=%v", out.Text, err)
	}

	// Glob via absolute path on computer.
	globOut, err := r.builtins["glob"](ctx, ec, json.RawMessage(`{"pattern":"*.md","path":"`+filepath.ToSlash(remoteDir)+`"}`))
	if err != nil || !strings.Contains(globOut.Text, "notes.md") {
		t.Fatalf("glob = %q, err=%v", globOut.Text, err)
	}

	// Grep via absolute path on computer.
	grepOut, err := r.builtins["grep"](ctx, ec, json.RawMessage(`{"pattern":"4200","path":"`+filepath.ToSlash(remoteDir)+`"}`))
	if err != nil || !strings.Contains(grepOut.Text, "notes.md:2:budget is 4200") {
		t.Fatalf("grep = %q, err=%v", grepOut.Text, err)
	}

	// Offline computer gives a helpful error.
	offlineEC := ExecContext{
		SessionID: uuid.New(),
		Workspace: serverWS,
		LocalFolders: []store.LocalFolder{
			{ClientID: "missing", ComputerName: "work-pc", Path: `C:\Users\alice\docs`},
		},
		Observer: NewFileObserver(),
	}
	if _, err := r.runRead(ctx, offlineEC, readArgs{Path: `C:\Users\alice\docs\notes.txt`}); err == nil || !strings.Contains(err.Error(), "work-pc") {
		t.Fatalf("expected offline error naming work-pc, got %v", err)
	}
}

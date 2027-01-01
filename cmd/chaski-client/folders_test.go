package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chaski/internal/device"
	"github.com/gorilla/websocket"
)

func TestDesktopFolderRPCs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	shared := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(shared, "hello.txt"), []byte("hello from laptop\nsecond line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("do not leak"), 0o644); err != nil {
		t.Fatal(err)
	}

	origPick := pickFolderDialog
	t.Cleanup(func() { pickFolderDialog = origPick })

	var hub device.Hub
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		hub.ServeClientWithFolders(device.New(conn), "laptop", "cid-1", true, false, true)
	}))
	defer srv.Close()

	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var persisted []string
	store := newFolderStore(nil, func(paths []string) { persisted = paths })
	go serveWithFolders(ctx, device.New(conn), srv.URL, "laptop", func(context.Context, string, string) (string, error) {
		t.Fatal("folder RPCs should not prompt for shell approval")
		return "", nil
	}, nil, nil, store)

	var computer *device.Computer
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if c := hub.FindByClientID("cid-1"); c != nil {
			computer = c
			break
		}
	}
	if computer == nil {
		t.Fatal("desktop computer did not connect")
	}

	// Cancelled pick should not grant access.
	pickFolderDialog = func(context.Context, string) (string, bool, error) {
		return "", true, nil
	}
	pickRes, err := computer.PickFolder(ctx, "")
	if err != nil || !pickRes.Cancelled || pickRes.Path != "" {
		t.Fatalf("cancelled pick = %+v, err=%v", pickRes, err)
	}
	if len(persisted) != 0 {
		t.Fatalf("expected no persisted folders after cancel, got %v", persisted)
	}

	// Access outside any picked folder must fail.
	if _, err := computer.ReadFile(ctx, device.FileReadRequest{Path: filepath.Join(outside, "secret.txt")}); err == nil {
		t.Fatal("expected read outside shared folders to fail")
	}

	// Pick shared folder.
	pickFolderDialog = func(context.Context, string) (string, bool, error) {
		return shared, false, nil
	}
	pickRes, err = computer.PickFolder(ctx, "")
	if err != nil || pickRes.Cancelled || pickRes.Path != shared {
		t.Fatalf("pick = %+v, err=%v", pickRes, err)
	}
	if len(persisted) != 1 || persisted[0] != shared {
		t.Fatalf("persisted = %v, want [%s]", persisted, shared)
	}

	listing, err := computer.ListDir(ctx, shared)
	if err != nil || len(listing.Entries) != 1 || listing.Entries[0].Name != "hello.txt" {
		t.Fatalf("ListDir = %+v, err=%v", listing, err)
	}

	readRes, err := computer.ReadFile(ctx, device.FileReadRequest{Path: filepath.Join(shared, "hello.txt")})
	if err != nil || !strings.Contains(readRes.Text, "hello from laptop") {
		t.Fatalf("ReadFile = %+v, err=%v", readRes, err)
	}

	globText, err := computer.Glob(ctx, device.SearchRequest{Root: shared, Pattern: "*.txt"})
	if err != nil || globText != "hello.txt" {
		t.Fatalf("Glob = %q, err=%v", globText, err)
	}

	grepText, err := computer.Grep(ctx, device.SearchRequest{Root: shared, Pattern: "laptop"})
	if err != nil || !strings.Contains(grepText, "hello.txt:1:hello from laptop") {
		t.Fatalf("Grep = %q, err=%v", grepText, err)
	}

	// Outside file must still be rejected after picking shared folder.
	if _, err := computer.ReadFile(ctx, device.FileReadRequest{Path: filepath.Join(outside, "secret.txt")}); err == nil {
		t.Fatal("expected read outside shared folder to remain rejected")
	}
}

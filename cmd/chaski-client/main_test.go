package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"chaski/internal/device"
	"github.com/gorilla/websocket"
)

func TestEndpoint(t *testing.T) {
	for _, raw := range []string{"http://example.org", "https://user:pass@example.org", "https://example.org/?token=secret", "file:///tmp", "https://example.org:", "http://localhost:", "http://[::1]:"} {
		if _, err := endpoint(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"https://example.org/", "http://[::1]:8090", "http://localhost:8090"} {
		if _, err := endpoint(raw); err != nil {
			t.Error(err)
		}
	}
}

func TestStreamOutputUTF8(t *testing.T) {
	received := make(chan device.Message, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		var m device.Message
		if err := conn.ReadJSON(&m); err != nil {
			t.Error(err)
			return
		}
		received <- m
	}))
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	input := append([]byte("café"), 0xff)
	if _, err := (stream{device.New(conn), "id"}).Write(input); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-received:
		if m.Text != "café\uFFFD" {
			t.Fatalf("output = %q, want %q", m.Text, "café\uFFFD")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("output message was not received")
	}
}

type signalOutput chan string

func (s signalOutput) Write(p []byte) (int, error) { s <- string(p); return len(p), nil }

func TestComputerLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	var hub device.Hub
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		hub.Serve(device.New(conn), "test")
	}))
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	link := device.New(conn)
	go serve(ctx, link, srv.URL, "test", func(ctx context.Context, kind, prompt string) (string, error) {
		if strings.Contains(prompt, "denied") {
			return "", errors.New("declined")
		}
		return "", nil
	})
	for len(hub.List("chat")) == 0 {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	id := hub.List("chat")[0].ID
	if err := hub.Access(ctx, id, "denied", "", true); err == nil {
		t.Fatal("accepted denial")
	}
	if err := hub.Access(ctx, id, "chat", "", true); err != nil {
		t.Fatal(err)
	}
	key := hub.List("chat")[0].Machine
	if _, err := hub.Lookup("other", key); err == nil {
		t.Fatal("grant crossed sessions")
	}
	computer, err := hub.Lookup("chat", key)
	if err != nil {
		t.Fatal(err)
	}
	valueCommand, waitCommand := "printf '%s' \"$CHASKI_TEST_VALUE\"", "echo ready; sleep 30"
	if runtime.GOOS == "windows" {
		valueCommand, waitCommand = "[Console]::Write($env:CHASKI_TEST_VALUE)", "Write-Output ready; Start-Sleep 30"
	}
	var result strings.Builder
	if err := computer.Run(ctx, "chat", key, valueCommand, "", []string{"CHASKI_TEST_VALUE=hello"}, &result); err != nil || result.String() != "hello" {
		t.Fatalf("output %q, err %v", result.String(), err)
	}
	started := make(signalOutput, 1)
	finished := make(chan error, 1)
	go func() { finished <- computer.Run(ctx, "chat", key, waitCommand, "", nil, started) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := hub.Access(ctx, id, "chat", "", false); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("command survived revocation")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := hub.Lookup("chat", key); err == nil {
		t.Fatal("grant survived revocation")
	}
}

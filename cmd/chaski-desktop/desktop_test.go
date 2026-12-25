package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func post(t *testing.T, url, body string, want int) map[string]any {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s: %d, want %d: %s", url, resp.StatusCode, want, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func TestLiveView(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "vnc.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { // a display that repeats what it hears
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c) }()
		}
	}()
	v := newViewers(sock)
	mux := http.NewServeMux()
	mux.Handle("POST /ticket", authorized("secret-secret-secret", http.HandlerFunc(v.handleTicket)))
	mux.Handle("POST /control", authorized("secret-secret-secret", http.HandlerFunc(v.handleControl)))
	mux.HandleFunc("GET /vnc", v.serve)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	post(t, srv.URL+"/ticket?key=wrong", "", 401)
	post(t, srv.URL+"/ticket", "", 401)
	ticket := post(t, srv.URL+"/ticket?key=secret-secret-secret", "", 200)["ticket"].(string)
	control := func(ticket, on string, want int) {
		t.Helper()
		post(t, srv.URL+"/control?key=secret-secret-secret", `{"ticket":"`+ticket+`","on":`+on+`}`, want)
	}
	control(ticket, "true", 409) // not connected yet

	view := "ws" + strings.TrimPrefix(srv.URL, "http") + "/vnc?ticket="
	if _, _, err := websocket.DefaultDialer.Dial(view+"made-up", nil); err == nil {
		t.Fatal("let in with a made-up ticket")
	}
	ws, _, err := websocket.DefaultDialer.Dial(view+ticket, http.Header{"Origin": {"null"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := websocket.DefaultDialer.Dial(view+ticket, nil); err == nil {
		t.Fatal("a ticket worked twice")
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, got, err := ws.ReadMessage(); err != nil || string(got) != "hello" {
		t.Fatalf("%q %v", got, err)
	}

	control(ticket, "true", 200)
	if !v.taken() {
		t.Fatal("control was not taken")
	}
	ws.Close()
	for deadline := time.Now().Add(5 * time.Second); v.taken(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("closing the page must give control back")
		}
	}
}

func TestPlan(t *testing.T) {
	steps, _, err := plan(computerArgs{Action: "type", Text: "--help $(id)"})
	if err != nil || strings.Join(steps[0], "|") != "type|--delay|12|--|--help $(id)" {
		t.Fatalf("%v %v", steps, err)
	}
	for _, bad := range []computerArgs{{}, {Action: "key", Text: "--window"}, {Action: "key"}, {Action: "type"}, {Action: "click", X: -1}, {Action: "click", Button: "4"}, {Action: "wait", Text: "NaN"}, {Action: "scroll", Direction: "in"}} {
		if _, _, err := plan(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestRun(t *testing.T) {
	for want, a := range map[string]runArgs{
		"hi":                      {Command: "echo hi"},
		"exit status 3":           {Command: "exit 3"},
		"stopped after 1 seconds": {Command: "sleep 20 & wait", TimeoutSec: 1},
		"Started, process group":  {Command: "sleep 1.5", Background: true},
		"It ended right away":     {Command: "no-such-program-here", Background: true},
	} {
		if out, err := run(context.Background(), a); err != nil || !strings.Contains(out, want) {
			t.Errorf("%q: %q %v", want, out, err)
		}
	}
}

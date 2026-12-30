package device

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type testHub struct {
	hub    Hub
	server *httptest.Server
}

func newTestHub(t *testing.T) *testHub {
	t.Helper()
	h := &testHub{}
	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		h.hub.Serve(New(conn), "test computer")
	}))
	t.Cleanup(func() {
		h.hub.Close()
		h.server.Close()
	})
	return h
}

func (h *testHub) connect(t *testing.T) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(h.server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (h *testHub) computer(t *testing.T, session string) Target {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if computers := h.hub.List(session); len(computers) == 1 {
			return computers[0]
		}
	}
	t.Fatal("computer did not register")
	return Target{}
}

func readTestMessage(t *testing.T, conn *websocket.Conn) Message {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var m Message
		if err := conn.ReadJSON(&m); err != nil {
			t.Fatal(err)
		}
		if m.Type != "heartbeat" {
			return m
		}
	}
}

func TestRevokeSessionRejectsLateApproval(t *testing.T) {
	h := newTestHub(t)
	conn := h.connect(t)
	session := uuid.NewString()
	computer := h.computer(t, session)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- h.hub.Access(ctx, computer.ID, session, "Test", true) }()

	ask := readTestMessage(t, conn)
	if ask.Type != "ask" || ask.Session == "" {
		t.Fatalf("expected an access request, got %+v", ask)
	}
	h.hub.RevokeSession(session)
	revoke := readTestMessage(t, conn)
	if revoke.Type != "revoke" || revoke.Session != ask.Session {
		t.Fatalf("expected revocation of %q, got %+v", ask.Session, revoke)
	}
	// A desktop can answer after the revocation arrived. The late answer must
	// not recreate the grant for the deleted session.
	if err := conn.WriteJSON(Message{Type: "done", ID: ask.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("late approval survived session revocation")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for _, c := range h.hub.List(session) {
		if c.Machine != "" {
			t.Fatalf("revoked grant is visible: %+v", c)
		}
	}
	if err := h.hub.Access(ctx, computer.ID, session, "Test", true); err == nil {
		t.Fatal("a revoked session accepted a new grant")
	}
}

func TestCloseDisconnectsComputers(t *testing.T) {
	h := newTestHub(t)
	conn := h.connect(t)
	session := uuid.NewString()
	h.computer(t, session)
	h.hub.Close()
	if !h.hub.Closed() {
		t.Fatal("hub did not enter closed state")
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var m Message
		if err := conn.ReadJSON(&m); err != nil {
			break
		}
		if m.Type != "heartbeat" {
			t.Fatalf("received a message after close: %+v", m)
		}
	}
	if computers := h.hub.List(session); len(computers) != 0 {
		t.Fatalf("closed hub still lists computers: %+v", computers)
	}
	late := h.connect(t)
	_ = late.SetReadDeadline(time.Now().Add(5 * time.Second))
	var m Message
	if err := late.ReadJSON(&m); err == nil {
		t.Fatalf("post-close computer received a message instead of closing: %+v", m)
	}
}

func TestApprovedComputerAutoGrantsFutureSessions(t *testing.T) {
	var hub Hub
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		hub.ServeClient(New(conn), "my laptop", "client-1", true, false)
	}))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	s1 := uuid.NewString()
	var comp Target
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if list := hub.List(s1); len(list) == 1 {
			comp = list[0]
			break
		}
	}
	if comp.ID == "" || comp.Machine != "" {
		t.Fatalf("expected unapproved computer initially, got %+v", comp)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- hub.Access(ctx, comp.ID, s1, "First chat", true) }()
	ask := readTestMessage(t, conn)
	if ask.Type != "ask" {
		t.Fatalf("expected ask, got %+v", ask)
	}
	if err := conn.WriteJSON(Message{Type: "done", ID: ask.ID}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("initial access failed: %v", err)
	}

	// A brand new session should automatically receive a grant without asking again.
	s2 := uuid.NewString()
	list := hub.List(s2)
	if len(list) != 1 || list[0].Machine == "" || !list[0].Trusted {
		t.Fatalf("expected auto-grant for second session, got %+v", list)
	}
	grant := readTestMessage(t, conn)
	if grant.Type != "grant" || grant.Session != list[0].Machine {
		t.Fatalf("expected grant message %q, got %+v", list[0].Machine, grant)
	}

	// Explicitly turning it off for s2 must keep it off for s2.
	if err := hub.Access(ctx, comp.ID, s2, "Second chat", false); err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	list = hub.List(s2)
	if len(list) != 1 || list[0].Machine != "" {
		t.Fatalf("expected denied session to stay off, got %+v", list)
	}
}

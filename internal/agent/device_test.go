package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/device"
	"chaski/internal/store"

	"github.com/gorilla/websocket"
)

func readAgentDeviceMessage(t *testing.T, conn *websocket.Conn) device.Message {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var m device.Message
		if err := conn.ReadJSON(&m); err != nil {
			t.Fatal(err)
		}
		if m.Type != "heartbeat" {
			return m
		}
	}
}

func TestSubagentUsesParentDesktopGrant(t *testing.T) {
	allow := []config.ApprovalRule{{Action: config.ActionAllow, Tool: "*"}}
	h := newHarness(t, &config.Config{Approvals: &allow}, func(int, wireReq) string { return text("unused") })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child, err := h.st.CreateSession(ctx, store.NewSession{
		Title: "child", WorkspacePath: h.sess.WorkspacePath, Header: h.sess.RequestHeader,
		Hidden: true, ParentID: &h.sess.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var up websocket.Upgrader
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		h.mgr.Computers().Serve(device.New(conn), "test computer")
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var computer device.Target
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if computers := h.mgr.Computers().List(h.sess.ID.String()); len(computers) == 1 {
			computer = computers[0]
			break
		}
	}
	if computer.ID == "" {
		t.Fatal("computer did not register")
	}
	access := make(chan error, 1)
	go func() { access <- h.mgr.Computers().Access(ctx, computer.ID, h.sess.ID.String(), "Test", true) }()
	ask := readAgentDeviceMessage(t, conn)
	if ask.Type != "ask" {
		t.Fatalf("expected access request, got %+v", ask)
	}
	if err := conn.WriteJSON(device.Message{Type: "done", ID: ask.ID}); err != nil {
		t.Fatal(err)
	}
	if err := <-access; err != nil {
		t.Fatal(err)
	}
	var key string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && key == ""; time.Sleep(time.Millisecond) {
		for _, c := range h.mgr.Computers().List(h.sess.ID.String()) {
			if c.Machine != "" {
				key = c.Machine
			}
		}
	}
	if key == "" {
		t.Fatal("access was not granted")
	}

	actor := newSessionActor(h.mgr, child.ID)
	if contextLine := actor.volatileContext(child); !strings.Contains(contextLine, key) {
		t.Fatalf("child context does not contain the parent desktop grant: %s", contextLine)
	}
	result := make(chan store.EventInput, 1)
	go func() {
		result <- actor.runToolCall(ctx, child, store.WireToolCall{
			ID: "call", Function: store.WireToolFunction{Name: "execute", Arguments: fmt.Sprintf(`{"machine":%q,"command":"echo child"}`, key)},
		})
	}()
	run := readAgentDeviceMessage(t, conn)
	if run.Type != "run" || run.Session != key {
		t.Fatalf("child command did not use the parent grant key %q: %+v", key, run)
	}
	if err := conn.WriteJSON(device.Message{Type: "output", ID: run.ID, Text: "child output"}); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(device.Message{Type: "done", ID: run.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-result:
		payload, ok := event.Payload.(map[string]any)
		if !ok {
			t.Fatalf("unexpected tool result payload: %+v", event.Payload)
		}
		if failed, _ := payload["is_error"].(bool); failed {
			t.Fatalf("child command failed: %+v", payload)
		}
		if content, _ := payload["content"].(string); !strings.Contains(content, "child output") {
			t.Fatalf("child command output is missing: %+v", payload)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"chaski/internal/device"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func TestDeviceRoutes(t *testing.T) {
	s := newSite(t, "secret")
	at := s.session()
	sessionID, err := uuid.Parse(strings.TrimPrefix(at, "/api/sessions/"))
	if err != nil {
		t.Fatal(err)
	}

	s.do("GET", at+"/devices", "", http.StatusUnauthorized)
	s.do("POST", "/api/auth/login", `{"token":"secret"}`, http.StatusOK)
	s.do("GET", "/api/sessions/"+uuid.NewString()+"/devices", "", http.StatusNotFound)
	s.do("GET", "/api/sessions/not-a-uuid/devices", "", http.StatusBadRequest)
	s.do("POST", at+"/devices/"+uuid.NewString()+"?enable=true", "", http.StatusBadRequest)

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.url, "http")+"/api/devices/connect?name=test", http.Header{"Authorization": {"Bearer secret"}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if computers := s.mgr.Computers().List(sessionID.String()); len(computers) == 1 {
			raw := s.do("GET", at+"/devices", "", http.StatusOK)
			if !strings.Contains(raw, "test") {
				t.Fatalf("device list does not contain the computer: %s", raw)
			}
			return
		}
	}
	t.Fatal("websocket computer did not register")
}

func readAPIDeviceMessage(t *testing.T, conn *websocket.Conn) device.Message {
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

func TestDeleteSessionRevokesPendingDeviceApproval(t *testing.T) {
	s := newSite(t, "secret")
	s.do("POST", "/api/auth/login", `{"token":"secret"}`, http.StatusOK)
	at := s.session()
	sessionID, err := uuid.Parse(strings.TrimPrefix(at, "/api/sessions/"))
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.url, "http")+"/api/devices/connect?name=test", http.Header{"Authorization": {"Bearer secret"}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var computer device.Target
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if computers := s.mgr.Computers().List(sessionID.String()); len(computers) == 1 {
			computer = computers[0]
			break
		}
	}
	if computer.ID == "" {
		t.Fatal("websocket computer did not register")
	}

	req, err := http.NewRequest(http.MethodPost, s.url+at+"/devices/"+computer.ID+"?enable=true", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Chaski-Device", "1")
	type response struct {
		resp *http.Response
		err  error
	}
	responses := make(chan response, 1)
	go func() {
		resp, err := s.cl.Do(req)
		responses <- response{resp, err}
	}()
	ask := readAPIDeviceMessage(t, conn)
	if ask.Type != "ask" {
		t.Fatalf("expected access request, got %+v", ask)
	}

	s.do("DELETE", at, "", http.StatusOK)
	revoke := readAPIDeviceMessage(t, conn)
	if revoke.Type != "revoke" || revoke.Session != ask.Session {
		t.Fatalf("expected revocation, got %+v", revoke)
	}
	// Answer after deletion; the in-flight HTTP request must still fail.
	if err := conn.WriteJSON(device.Message{Type: "done", ID: ask.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-responses:
		if result.err != nil {
			t.Fatal(result.err)
		}
		defer result.resp.Body.Close()
		if result.resp.StatusCode != http.StatusConflict {
			t.Fatalf("access response = %d, want 409", result.resp.StatusCode)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("access request did not finish")
	}
	for _, c := range s.mgr.Computers().List(sessionID.String()) {
		if c.Machine != "" {
			t.Fatalf("deleted session retained a grant: %+v", c)
		}
	}
	s.do("GET", at+"/devices", "", http.StatusNotFound)
}

func TestDevicePairExchange(t *testing.T) {
	s := newSite(t, "secret")
	s.do("POST", "/api/devices/pair", "", http.StatusUnauthorized)
	s.do("POST", "/api/auth/login", `{"token":"secret"}`, http.StatusOK)

	raw := s.do("POST", "/api/devices/pair", "", http.StatusOK)
	var pair struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(raw), &pair); err != nil || pair.Code == "" {
		t.Fatalf("invalid pair response: %s (%v)", raw, err)
	}

	// Reject exchange from a browser origin.
	req, _ := http.NewRequest(http.MethodPost, s.url+"/api/devices/pair/exchange", strings.NewReader(`{"code":"`+pair.Code+`"}`))
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for browser Origin, got %d", resp.StatusCode)
	}

	// Valid non-browser exchange returns token once.
	req, _ = http.NewRequest(http.MethodPost, s.url+"/api/devices/pair/exchange", strings.NewReader(`{"code":"`+pair.Code+`"}`))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ex struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ex); err != nil || resp.StatusCode != http.StatusOK || ex.Token != "secret" {
		t.Fatalf("exchange failed: status=%d token=%q err=%v", resp.StatusCode, ex.Token, err)
	}
	resp.Body.Close()

	// Single-use: second exchange must fail.
	req, _ = http.NewRequest(http.MethodPost, s.url+"/api/devices/pair/exchange", strings.NewReader(`{"code":"`+pair.Code+`"}`))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on reused code, got %d", resp.StatusCode)
	}
}

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chaski/internal/config"

	"github.com/gorilla/websocket"
)

func TestGuard(t *testing.T) {
	s := &Server{cfg: &config.Config{}}
	h := s.guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		method, host, origin, site, token string
		want                              int
	}{
		{"POST", "localhost:8085", "", "", "", 204},
		{"POST", "localhost:8085", "http://localhost:8085", "same-origin", "", 204},
		{"POST", "localhost:8085", "https://evil.example", "cross-site", "", 403},
		{"POST", "localhost:8085", "https://evil.example", "", "", 403},
		{"GET", "evil.example:8085", "", "same-origin", "", 403},
		{"GET", "chat.example.com", "", "same-origin", "secret", 204},
		{"GET", "[::1]:8085", "", "", "", 204},
		{"GET", "box.tail1.ts.net", "", "", "", 204},
		{"GET", "10.0.0.5:8085", "", "", "", 204},
		{"GET", "192.168.1.5:8085", "", "", "", 204},
		{"GET", "100.80.1.5:8085", "", "", "", 204},
		{"GET", "8.8.8.8:8085", "", "", "", 403},
		{"GET", "[2001:db8::1]:8085", "", "", "", 403},
		{"GET", "8.8.8.8:8085", "", "", "secret", 204},
	} {
		s.cfg.Server.AuthToken = tc.token
		r := httptest.NewRequest(tc.method, "/api/sessions", nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v: got %d", tc, w.Code)
		}
	}

	// X-Forwarded-Host behind a local/private reverse proxy or Cloudflare Tunnel.
	for _, tc := range []struct {
		name, method, host, xfh, origin, site, remote, token string
		want                                                 int
	}{
		{"unauth blocks public xfh", "GET", "localhost:8085", "agent.example.com", "", "", "127.0.0.1:4000", "", 403},
		{"auth allows origin matching xfh from loopback", "POST", "127.0.0.1:8085", "agent.example.com", "https://agent.example.com", "", "127.0.0.1:4000", "secret", 204},
		{"auth allows origin matching first xfh from private net", "POST", "127.0.0.1:8085", "agent.example.com, internal.local", "https://agent.example.com", "", "10.0.0.5:4000", "secret", 204},
		{"rejects xfh from untrusted public peer", "POST", "127.0.0.1:8085", "agent.example.com", "https://agent.example.com", "", "203.0.113.10:4000", "secret", 403},
		{"rejects cross-site even with matching xfh", "POST", "127.0.0.1:8085", "agent.example.com", "https://agent.example.com", "cross-site", "127.0.0.1:4000", "secret", 403},
		{"rejects mismatched origin with xfh", "POST", "127.0.0.1:8085", "agent.example.com", "https://evil.example", "", "127.0.0.1:4000", "secret", 403},
	} {
		s.cfg.Server.AuthToken = tc.token
		r := httptest.NewRequest(tc.method, "/api/sessions", nil)
		r.Host = tc.host
		r.RemoteAddr = tc.remote
		if tc.xfh != "" {
			r.Header.Set("X-Forwarded-Host", tc.xfh)
		}
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, w.Code, tc.want)
		}
	}

	// WebSocket sameOrigin respects X-Forwarded-Host only from a trusted proxy.
	wsReq := httptest.NewRequest("GET", "/api/ws", nil)
	wsReq.Host = "127.0.0.1:8085"
	wsReq.RemoteAddr = "127.0.0.1:5000"
	wsReq.Header.Set("X-Forwarded-Host", "agent.example.com")
	wsReq.Header.Set("Origin", "https://agent.example.com")
	if !sameOrigin(wsReq) {
		t.Error("sameOrigin should allow Origin matching X-Forwarded-Host from loopback")
	}
	wsReq.RemoteAddr = "203.0.113.10:5000"
	if sameOrigin(wsReq) {
		t.Error("sameOrigin must reject X-Forwarded-Host from untrusted public IP")
	}
}

func TestWSHubRejectsForeignOriginAndSurvivesDisconnects(t *testing.T) {
	hub := NewWSHub()
	srv := httptest.NewServer(http.HandlerFunc(hub.ServeWS))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	if _, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {"https://evil.example"}}); err == nil {
		t.Fatal("a foreign origin must not connect")
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				hub.Broadcast(map[string]string{"type": strings.Repeat("x", 512)})
			}
		}
	}()
	for range 200 {
		c, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	close(stop)
	<-done
}

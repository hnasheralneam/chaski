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

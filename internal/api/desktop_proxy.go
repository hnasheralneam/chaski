package api

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultDesktopViewPort = "6080"
	vncDialTimeout         = 10 * time.Second
	vncMaxMessageBytes     = 1 << 20
)

var vncUpgrader = websocket.Upgrader{
	// The sandboxed plugin iframe has an opaque origin ("null"). Access is gated by the one-time ticket.
	CheckOrigin:     func(*http.Request) bool { return true },
	Subprotocols:    []string{"binary"},
	ReadBufferSize:  32 << 10,
	WriteBufferSize: 32 << 10,
}

func isPluginVNCPath(path string) bool {
	if !strings.HasPrefix(path, "/api/plugins/") || !strings.HasSuffix(path, "/vnc") {
		return false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/plugins/"), "/vnc")
	return id != "" && !strings.Contains(id, "/")
}

// handlePluginVNC proxies the desktop live-view WebSocket through Chaski so browsers on any
// machine can view the desktop over Chaski's own origin without direct access to port 6080.
func (s *Server) handlePluginVNC(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id != "desktop" {
		writeErr(w, http.StatusNotFound, errors.New("not found"))
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if ticket == "" {
		writeErr(w, http.StatusUnauthorized, errors.New("missing ticket"))
		return
	}
	env, err := s.plugins.EnvFor(id)
	if err != nil {
		writePluginErr(w, err)
		return
	}
	targets := desktopViewTargets(env)
	if len(targets) == 0 {
		writeErr(w, http.StatusBadGateway, errors.New("desktop view address is not configured"))
		return
	}

	upstream, resp, err := dialDesktopVNC(r.Context(), targets, ticket)
	if err != nil {
		status := http.StatusBadGateway
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			status = resp.StatusCode
		}
		writeErr(w, status, err)
		return
	}
	defer upstream.Close()
	upstream.SetReadLimit(vncMaxMessageBytes * 8)

	client, err := vncUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer client.Close()
	client.SetReadLimit(vncMaxMessageBytes)

	done := make(chan struct{}, 2)
	go relayWS(upstream, client, done)
	go relayWS(client, upstream, done)
	<-done
}

func dialDesktopVNC(ctx context.Context, targets []string, ticket string) (*websocket.Conn, *http.Response, error) {
	dialer := websocket.Dialer{
		Subprotocols:     []string{"binary"},
		HandshakeTimeout: vncDialTimeout,
		ReadBufferSize:   32 << 10,
		WriteBufferSize:  32 << 10,
	}
	var lastErr error
	var lastResp *http.Response
	for _, base := range targets {
		u, err := url.Parse(base)
		if err != nil {
			lastErr = err
			continue
		}
		u.Path = strings.TrimRight(u.Path, "/") + "/vnc"
		q := u.Query()
		q.Set("ticket", ticket)
		u.RawQuery = q.Encode()

		conn, resp, err := dialer.DialContext(ctx, u.String(), nil)
		if err == nil {
			return conn, resp, nil
		}
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		lastErr = err
		lastResp = resp
		// If the desktop itself rejected the ticket, don't retry other addresses.
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("could not connect to desktop live view")
	}
	return nil, lastResp, lastErr
}

func relayWS(dst, src *websocket.Conn, done chan<- struct{}) {
	defer func() {
		done <- struct{}{}
	}()
	for {
		msgType, data, err := src.ReadMessage()
		if err != nil {
			return
		}
		if err := dst.WriteMessage(msgType, data); err != nil {
			if !errors.Is(err, websocket.ErrCloseSent) {
				log.Printf("desktop proxy write: %v", err)
			}
			return
		}
	}
}

// desktopViewTargets returns deduplicated candidate WebSocket base URLs for reaching chaski-desktop
// from inside the Chaski server process.
func desktopViewTargets(env []string) []string {
	var desktopURL, viewURL string
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "DESKTOP_URL":
			desktopURL = strings.TrimSpace(v)
		case "DESKTOP_VIEW_URL":
			viewURL = strings.TrimSpace(v)
		}
	}

	viewPort := defaultDesktopViewPort
	if viewURL != "" {
		if u, err := url.Parse(viewURL); err == nil && u.Port() != "" {
			viewPort = u.Port()
		}
	}

	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimRight(strings.TrimSpace(raw), "/")
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}

	// Prefer the host of DESKTOP_URL (e.g. "desktop" inside Docker Compose or "127.0.0.1" locally)
	// so server-side proxying works even when DESKTOP_VIEW_URL names an external IP or localhost.
	if desktopURL != "" {
		if u, err := url.Parse(desktopURL); err == nil && u.Hostname() != "" {
			scheme := "ws"
			if strings.EqualFold(u.Scheme, "https") {
				scheme = "wss"
			}
			add(scheme + "://" + net.JoinHostPort(u.Hostname(), viewPort))
		}
	}
	if viewURL != "" {
		add(viewURL)
	}
	return out
}

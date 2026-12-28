package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"chaski/internal/agent"
	"chaski/internal/store"

	"github.com/gorilla/websocket"
)

const (
	wsWriteTimeout = 10 * time.Second
	wsPingInterval = 30 * time.Second
)

// WSHub fans events out to connected browsers.
type WSHub struct {
	mu       sync.Mutex
	clients  map[*wsClient]struct{}
	upgrader websocket.Upgrader
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

func NewWSHub() *WSHub {
	return &WSHub{
		clients:  make(map[*wsClient]struct{}),
		upgrader: websocket.Upgrader{CheckOrigin: sameOrigin},
	}
}

// sameOrigin trusts the browser's own verdict when present, because a dev proxy may rewrite Host.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if xfh := forwardedHost(r); xfh != "" && isTrustedProxyAddr(r.RemoteAddr) {
		return strings.EqualFold(u.Host, xfh)
	}
	return false
}

// Broadcast never blocks. A client that falls too far behind is disconnected; it reconnects and reloads,
// which is safer than silently missing events.
func (h *WSHub) Broadcast(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- data:
		default:
			h.removeLocked(c)
		}
	}
}

// removeLocked is the only place that closes send, always together with leaving the map.
func (h *WSHub) removeLocked(c *wsClient) {
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
}

func (h *WSHub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &wsClient{conn: conn, send: make(chan []byte, 1024)}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	go c.writeLoop()

	conn.SetReadLimit(4096)
	extend := func(string) error { return conn.SetReadDeadline(time.Now().Add(2 * wsPingInterval)) }
	_ = extend("")
	conn.SetPongHandler(extend)
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	h.mu.Lock()
	h.removeLocked(c)
	h.mu.Unlock()
}

func (c *wsClient) writeLoop() {
	defer c.conn.Close()
	ping := time.NewTicker(wsPingInterval)
	defer ping.Stop()
	for {
		kind, msg := websocket.PingMessage, []byte(nil)
		select {
		case data, ok := <-c.send:
			if !ok {
				return
			}
			kind, msg = websocket.TextMessage, data
		case <-ping.C:
		}
		_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
		if err := c.conn.WriteMessage(kind, msg); err != nil {
			return
		}
	}
}

// DisconnectAll closes every connected client so they reconnect and reload after a dropped event stream.
func (h *WSHub) DisconnectAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		h.removeLocked(c)
	}
}

func (s *Server) startEventFanout(ctx context.Context) {
	var pluginReloading atomic.Bool
	go func() {
		for ctx.Err() == nil {
			streamCh, unsub := s.agent.Subscribe()
			for {
				select {
				case <-ctx.Done():
					unsub()
					return
				case ev, ok := <-streamCh:
					if !ok {
						unsub()
						s.ws.DisconnectAll()
						goto resubscribe
					}
					if ev.Type == "session_status" && ev.Status == "idle" && s.plugins != nil {
						// The turn may have written a plugin. A change is announced by the manager.
						if pluginReloading.CompareAndSwap(false, true) {
							go func() {
								defer pluginReloading.Store(false)
								_ = s.plugins.Reload()
							}()
						}
					}
					s.ws.Broadcast(ev)
				}
			}
		resubscribe:
		}
	}()
	go s.store.Listen(ctx, func(n store.Notification) {
		s.ws.Broadcast(agent.StreamEvent{
			Type:      "pg_" + n.Type,
			SessionID: n.SessionID,
			Seq:       n.Seq,
			Status:    n.Status,
			Data:      n,
		})
	})
}

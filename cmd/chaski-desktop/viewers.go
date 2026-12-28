package main

import (
	"crypto/rand"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const ticketLife = 30 * time.Second

// viewers streams the desktop to browsers. A page signs in with a ticket that works once, so it never holds the token.
type viewers struct {
	vnc string // the display's VNC socket

	mu      sync.Mutex
	tickets map[string]time.Time
	open    map[string]bool // connected viewers, by their ticket
	holder  string          // the viewer whose user has taken control, if any
}

func newViewers(vnc string) *viewers {
	return &viewers{vnc: vnc, tickets: map[string]time.Time{}, open: map[string]bool{}}
}

// taken reports whether a person is using the desktop. The agent then neither acts nor looks.
func (v *viewers) taken() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.holder != ""
}

func (v *viewers) handleTicket(w http.ResponseWriter, _ *http.Request) {
	ticket := rand.Text()
	v.mu.Lock()
	for t, until := range v.tickets {
		if time.Now().After(until) {
			delete(v.tickets, t)
		}
	}
	v.tickets[ticket] = time.Now().Add(ticketLife)
	v.mu.Unlock()
	writeJSON(w, map[string]any{"ticket": ticket})
}

func (v *viewers) redeem(ticket string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	until, ok := v.tickets[ticket]
	delete(v.tickets, ticket)
	if ok = ok && time.Now().Before(until); ok {
		v.open[ticket] = true
	}
	return ok
}

// leave forgets a viewer. Closing the page gives control back.
func (v *viewers) leave(ticket string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.open, ticket)
	if v.holder == ticket {
		v.holder = ""
	}
}

// handleControl takes control for a connected viewer, or gives it back.
func (v *viewers) handleControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ticket string `json:"ticket"`
		On     bool   `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case !v.open[body.Ticket]:
		http.Error(w, "the live view is not connected", http.StatusConflict)
		return
	case v.holder != "" && v.holder != body.Ticket:
		http.Error(w, "someone else has control", http.StatusConflict)
		return
	case body.On:
		v.holder = body.Ticket
	default:
		v.holder = ""
	}
	writeJSON(w, map[string]any{"on": v.holder != ""})
}

// The page has no origin of its own. The ticket is what lets it in.
var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }, Subprotocols: []string{"binary"}, ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10}

// serve connects a browser to the display.
func (v *viewers) serve(w http.ResponseWriter, r *http.Request) {
	ticket := r.URL.Query().Get("ticket")
	if !v.redeem(ticket) {
		http.Error(w, "this ticket is used up or too old", http.StatusUnauthorized)
		return
	}
	defer v.leave(ticket)
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(1 << 20)
	display, err := net.Dial("unix", v.vnc)
	if err != nil {
		log.Printf("live view: %v", err)
		_ = ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "the desktop is starting"))
		return
	}
	defer display.Close()

	// A browser that went away without a word must not keep control.
	const patience = 45 * time.Second
	alive := func(string) error { return ws.SetReadDeadline(time.Now().Add(patience)) }
	_ = alive("")
	ws.SetPongHandler(alive)
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(patience / 3)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_ = ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			}
		}
	}()
	go func() {
		defer ws.Close()
		buf := make([]byte, 32<<10)
		for {
			n, err := display.Read(buf)
			if err != nil {
				return
			}
			_ = ws.SetWriteDeadline(time.Now().Add(patience))
			if ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
				return
			}
		}
	}()
	for {
		_, data, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if _, err := display.Write(data); err != nil {
			return
		}
	}
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

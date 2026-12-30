// Package device carries session-scoped shell calls over an outbound desktop connection.
package device

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type Message struct {
	Type    string
	ID      string
	Session string
	Text    string
	Cwd     string
	Env     []string
}

type Link struct {
	conn  *websocket.Conn
	write sync.Mutex
	Done  chan struct{}
}

func New(conn *websocket.Conn) *Link {
	conn.SetReadLimit(2 << 20)
	return &Link{conn: conn, Done: make(chan struct{})}
}

func (l *Link) Send(m Message) error {
	l.write.Lock()
	defer l.write.Unlock()
	_ = l.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := l.conn.WriteJSON(m)
	if err != nil {
		l.conn.Close()
	}
	return err
}

func (l *Link) Read(handle func(Message)) {
	defer l.conn.Close()
	defer close(l.Done)
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-l.Done:
				return
			case <-tick.C:
				if l.Send(Message{Type: "heartbeat"}) != nil {
					return
				}
			}
		}
	}()
	for {
		var m Message
		_ = l.conn.SetReadDeadline(time.Now().Add(35 * time.Second))
		if l.conn.ReadJSON(&m) != nil {
			return
		}
		if m.Type != "heartbeat" {
			handle(m)
		}
	}
}

type Computer struct {
	*Link
	ID        string
	Name      string
	ClientID  string
	autoGrant bool
	mu        sync.Mutex
	trusted   bool
	grants    map[string]string
	requests  map[string]string
	denied    map[string]bool
	pending   map[string]chan Message
}

type Hub struct {
	mu        sync.Mutex
	computers map[string]*Computer
	// trusted remembers client IDs that the user approved once, so future
	// sessions and reconnects receive access automatically unless explicitly denied.
	trusted map[string]bool
	// revoked prevents an approval already in flight when a session is deleted
	// from installing a grant afterwards. Session UUIDs are never reused.
	revoked map[string]struct{}
	closed  bool
	workers sync.WaitGroup
}

func (h *Hub) Serve(link *Link, name string) {
	h.ServeClient(link, name, "", false, false)
}

// ServeClient registers a desktop connection. When clientID is set and was
// previously approved (or preApproved is true), the computer is trusted
// immediately. When autoGrant is true, the client accepts "grant" messages for
// auto-approved sessions.
func (h *Hub) ServeClient(link *Link, name, clientID string, autoGrant, preApproved bool) {
	c := &Computer{
		Link:      link,
		ID:        uuid.NewString(),
		Name:      name,
		ClientID:  clientID,
		autoGrant: autoGrant,
		grants:    map[string]string{},
		requests:  map[string]string{},
		denied:    map[string]bool{},
		pending:   map[string]chan Message{},
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = link.conn.Close()
		return
	}
	if h.computers == nil {
		h.computers = map[string]*Computer{}
	}
	if preApproved || (clientID != "" && h.trusted[clientID]) {
		c.trusted = true
		if clientID != "" {
			if h.trusted == nil {
				h.trusted = map[string]bool{}
			}
			h.trusted[clientID] = true
		}
	}
	h.computers[c.ID] = c
	h.workers.Add(1)
	h.mu.Unlock()
	defer h.workers.Done()
	defer func() { h.mu.Lock(); delete(h.computers, c.ID); h.mu.Unlock() }()
	link.Read(func(m Message) {
		c.mu.Lock()
		ch := c.pending[m.ID]
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- m:
			case <-time.After(5 * time.Second):
				link.conn.Close()
			}
		}
	})
}

// Closed reports whether the hub has begun shutting down.
func (h *Hub) Closed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed
}

// Close disconnects every computer and waits for their readers to exit.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	computers := make([]*Computer, 0, len(h.computers))
	for _, c := range h.computers {
		computers = append(computers, c)
	}
	h.mu.Unlock()
	for _, c := range computers {
		_ = c.conn.Close()
	}
	h.workers.Wait()
}

// RevokeSession removes a session's grants and pending approvals from every computer.
func (h *Hub) RevokeSession(session string) {
	h.mu.Lock()
	if h.revoked == nil {
		h.revoked = map[string]struct{}{}
	}
	h.revoked[session] = struct{}{}
	type revocation struct {
		computer *Computer
		key      string
	}
	var revocations []revocation
	for _, c := range h.computers {
		c.mu.Lock()
		key := c.grants[session]
		if key == "" {
			key = c.requests[session]
		}
		delete(c.grants, session)
		delete(c.requests, session)
		c.mu.Unlock()
		if key != "" {
			revocations = append(revocations, revocation{c, key})
		}
	}
	h.mu.Unlock()
	for _, r := range revocations {
		_ = r.computer.Send(Message{Type: "revoke", Session: r.key})
	}
}

type Target struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Machine string `json:"machine"`
	Trusted bool   `json:"trusted,omitempty"`
}

// Connected lists all currently connected computers regardless of session.
func (h *Hub) Connected() []Target {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []Target{}
	for _, c := range h.computers {
		c.mu.Lock()
		out = append(out, Target{ID: c.ID, Name: c.Name, Trusted: c.trusted})
		c.mu.Unlock()
	}
	return out
}

func (h *Hub) List(session string) []Target {
	type pendingGrant struct {
		computer *Computer
		key      string
	}
	var toSend []pendingGrant

	h.mu.Lock()
	_, revoked := h.revoked[session]
	out := []Target{}
	for _, c := range h.computers {
		c.mu.Lock()
		key := c.grants[session]
		if key == "" && !revoked && c.trusted && c.autoGrant && !c.denied[session] && c.requests[session] == "" {
			key = uuid.NewString()
			c.grants[session] = key
			toSend = append(toSend, pendingGrant{computer: c, key: key})
		}
		out = append(out, Target{ID: c.ID, Name: c.Name, Machine: key, Trusted: c.trusted})
		c.mu.Unlock()
	}
	h.mu.Unlock()

	for _, g := range toSend {
		_ = g.computer.Send(Message{Type: "grant", Session: g.key})
	}
	return out
}

var errUnavailable = errors.New("computer disconnected or access expired; command outcome may be unknown")

func (h *Hub) Access(ctx context.Context, id, session, title string, enable bool) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errUnavailable
	}
	if _, revoked := h.revoked[session]; revoked {
		h.mu.Unlock()
		return errUnavailable
	}
	c := h.computers[id]
	if c == nil {
		h.mu.Unlock()
		return errUnavailable
	}
	// Keep the hub lock until the computer lock is held. RevokeSession uses the
	// same order, so deletion cannot slip between checking and installing a grant.
	c.mu.Lock()
	if !enable {
		c.denied[session] = true
		key := c.grants[session]
		if key == "" {
			key = c.requests[session]
		}
		delete(c.grants, session)
		delete(c.requests, session)
		c.mu.Unlock()
		h.mu.Unlock()
		if key == "" {
			return nil
		}
		return c.Send(Message{Type: "revoke", Session: key})
	}
	if c.grants[session] != "" || c.requests[session] != "" {
		c.mu.Unlock()
		h.mu.Unlock()
		return errors.New("access already granted or pending")
	}
	delete(c.denied, session)
	if c.trusted && c.autoGrant {
		key := uuid.NewString()
		c.grants[session] = key
		c.mu.Unlock()
		h.mu.Unlock()
		return c.Send(Message{Type: "grant", Session: key})
	}
	key := uuid.NewString()
	c.requests[session] = key
	c.mu.Unlock()
	h.mu.Unlock()
	err := c.call(ctx, Message{Type: "ask", Session: key, Text: title + " (" + session + ")"}, io.Discard)
	h.mu.Lock()
	c.mu.Lock()
	if _, revoked := h.revoked[session]; revoked || h.closed || c.requests[session] != key {
		if c.requests[session] == key {
			delete(c.requests, session)
		}
		c.mu.Unlock()
		h.mu.Unlock()
		return errUnavailable
	}
	delete(c.requests, session)
	if err == nil {
		c.grants[session] = key
		c.trusted = true
		if c.ClientID != "" {
			if h.trusted == nil {
				h.trusted = map[string]bool{}
			}
			h.trusted[c.ClientID] = true
		}
	}
	c.mu.Unlock()
	h.mu.Unlock()
	return err
}

func (h *Hub) Lookup(session, key string) (*Computer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.computers {
		c.mu.Lock()
		ok := key != "" && c.grants[session] == key
		c.mu.Unlock()
		if ok {
			return c, nil
		}
	}
	return nil, errUnavailable
}

func (c *Computer) Run(ctx context.Context, session, key, cmd, cwd string, env []string, out io.Writer) error {
	c.mu.Lock()
	ok := c.grants[session] == key && key != ""
	c.mu.Unlock()
	if !ok {
		return errUnavailable
	}
	return c.call(ctx, Message{Type: "run", Session: key, Text: cmd, Cwd: cwd, Env: env}, out)
}

func (c *Computer) call(ctx context.Context, m Message, out io.Writer) error {
	m.ID = uuid.NewString()
	ch := make(chan Message, 64)
	c.mu.Lock()
	c.pending[m.ID] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, m.ID); c.mu.Unlock() }()
	if err := c.Send(m); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			_ = c.Send(Message{Type: "cancel", ID: m.ID})
			return ctx.Err()
		case <-c.Done:
			return errUnavailable
		case reply := <-ch:
			switch reply.Type {
			case "output":
				_, _ = io.WriteString(out, reply.Text)
			case "done":
				if reply.Text != "" {
					return fmt.Errorf("%s", reply.Text)
				}
				return nil
			}
		}
	}
}

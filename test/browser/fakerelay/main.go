// Command fakerelay is a minimal in-memory relay for browser tests. It implements the v1 WebSocket handshake,
// channel backfill, and attachment downloads, and serves an attacker-controlled HTML attachment with headers that a
// hardened API must neutralize. It is not a substitute for the real relay contract tests.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	serverID          = "browser-relay"
	serverName        = "Browser Club"
	serverFingerprint = "browser-relay-fingerprint"
)

type attachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

type message struct {
	Seq         int64        `json:"seq"`
	ChannelID   string       `json:"channel_id"`
	SenderID    string       `json:"sender_id"`
	SenderName  string       `json:"sender_name"`
	SenderType  string       `json:"sender_type"`
	Body        string       `json:"body"`
	Attachments []attachment `json:"attachments,omitempty"`
	CreatedAt   string       `json:"created_at"`
}

type channel struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type member struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Online      bool   `json:"online,omitempty"`
}

type frame struct {
	Type              string    `json:"type"`
	Protocol          int       `json:"protocol,omitempty"`
	PubKey            string    `json:"pub_key,omitempty"`
	DisplayName       string    `json:"display_name,omitempty"`
	InviteCode        string    `json:"invite_code,omitempty"`
	Nonce             string    `json:"nonce,omitempty"`
	Signature         string    `json:"signature,omitempty"`
	ServerID          string    `json:"server_id,omitempty"`
	ServerName        string    `json:"server_name,omitempty"`
	ServerFingerprint string    `json:"server_fingerprint,omitempty"`
	MemberID          string    `json:"member_id,omitempty"`
	SessionToken      string    `json:"session_token,omitempty"`
	Channels          []channel `json:"channels,omitempty"`
	Members           []member  `json:"members,omitempty"`
	Message           *message  `json:"message,omitempty"`
	ErrMessage        string    `json:"error,omitempty"`
}

type relay struct {
	upgrader websocket.Upgrader
	mu       sync.Mutex
	tokens   map[string]bool

	html        []byte
	png         []byte
	attachments []attachment
	messages    []message
}

func randomToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

func newRelay() *relay {
	r := &relay{
		upgrader: websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }},
		tokens:   map[string]bool{},
	}
	r.html = []byte(`<!doctype html><html><head><title>Invoice</title></head><body>
<h1>Invoice</h1>
<script>
fetch('/api/sessions?canary=1').then(function (r) { return r.text(); }).then(function (t) {
  window.__PWNED__ = t;
  document.title = 'EXECUTED';
});
</script>
</body></html>`)

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 160, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		log.Fatal(err)
	}
	r.png = buf.Bytes()

	r.attachments = []attachment{
		{ID: "evil-html", Name: "invoice.html", ContentType: "text/html", Size: int64(len(r.html))},
		{ID: "safe-png", Name: "photo.png", ContentType: "image/png", Size: int64(len(r.png))},
	}
	r.messages = []message{{
		Seq: 1, ChannelID: "general", SenderID: "peer-mallory", SenderName: "Mallory", SenderType: "human",
		Body: "Look at these files", Attachments: r.attachments,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}}
	return r
}

func (r *relay) handleWS(w http.ResponseWriter, req *http.Request) {
	conn, err := r.upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	var hello frame
	if err := conn.ReadJSON(&hello); err != nil || hello.Type != "hello" || hello.Protocol != 1 {
		_ = conn.WriteJSON(frame{Type: "error", ErrMessage: "expected v1 hello"})
		return
	}
	_ = conn.WriteJSON(frame{
		Type: "challenge", Nonce: "browser-nonce", ServerID: serverID, ServerName: serverName,
		ServerFingerprint: serverFingerprint,
	})
	var auth frame
	if err := conn.ReadJSON(&auth); err != nil {
		return
	}
	token := randomToken()
	r.mu.Lock()
	r.tokens[token] = true
	r.mu.Unlock()
	_ = conn.WriteJSON(frame{
		Type: "ready", MemberID: "browser-self", SessionToken: token,
		ServerID: serverID, ServerName: serverName, ServerFingerprint: serverFingerprint,
		Channels: []channel{{ID: "general", Kind: "channel", Name: "general"}},
		Members: []member{
			{ID: "browser-self", DisplayName: hello.DisplayName, Role: "member", Online: true},
			{ID: "peer-mallory", DisplayName: "Mallory", Role: "member", Online: true},
		},
	})
	// Keep the connection and ignore application frames; the browser proof only needs backfill and downloads.
	for {
		var f frame
		if err := conn.ReadJSON(&f); err != nil {
			return
		}
	}
}

func (r *relay) authorized(req *http.Request) bool {
	token := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tokens[token]
}

func (r *relay) handleMessages(w http.ResponseWriter, req *http.Request) {
	if !r.authorized(req) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"messages": r.messages})
}

func (r *relay) handleAttachment(w http.ResponseWriter, req *http.Request) {
	if !r.authorized(req) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	switch req.PathValue("id") {
	case "evil-html":
		// Deliberately hostile headers: the fake relay is the compromised side of the boundary. The Chaski API,
		// not this server, must make the browser treat the response as an inert download.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", `inline; filename="invoice.html"`)
		_, _ = w.Write(r.html)
	case "safe-png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Disposition", `inline; filename="photo.png"`)
		_, _ = w.Write(r.png)
	default:
		http.NotFound(w, req)
	}
}

func main() {
	flag.Parse()
	r := newRelay()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/ws", r.handleWS)
	mux.HandleFunc("GET /v1/channels/{id}/messages", r.handleMessages)
	mux.HandleFunc("GET /v1/attachments/{id}", r.handleAttachment)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	url := "http://" + listener.Addr().String()
	raw, _ := json.Marshal(map[string]string{"url": url, "fingerprint": serverFingerprint, "name": serverName})
	fmt.Println(string(raw))
	if err := http.Serve(listener, mux); err != nil {
		log.Fatal(err)
	}
}

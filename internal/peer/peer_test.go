package peer

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/wiki"

	"github.com/gorilla/websocket"
	"github.com/hnasheralneam/chaski-relay/proto"
)

type recordingLLM struct {
	mu       sync.Mutex
	requests []llm.ChatRequest
	handler  func(req llm.ChatRequest) *llm.ChatResponse
}

func (r *recordingLLM) StreamChat(_ context.Context, req llm.ChatRequest, _ func(llm.StreamDelta)) (*llm.ChatResponse, error) {
	r.mu.Lock()
	r.requests = append(r.requests, req)
	h := r.handler
	r.mu.Unlock()
	if h != nil {
		return h(req), nil
	}
	return &llm.ChatResponse{Content: "ok"}, nil
}

// fakeRelay is a minimal in-memory /v1 WS relay for self-contained tests in the chaski repo.
type fakeRelay struct {
	srv     *httptest.Server
	mu      sync.Mutex
	sent    []proto.Frame
	fp      string
	up      websocket.Upgrader
	members []proto.Member
}

func newFakeRelay() *fakeRelay {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	fr := &fakeRelay{
		fp: proto.PeerID(pub),
		up: websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ws", fr.handleWS)
	mux.HandleFunc("/v1/channels/", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": []proto.Message{}})
	})
	fr.srv = httptest.NewServer(mux)
	return fr
}

func (f *fakeRelay) wsURL() string { return "ws" + strings.TrimPrefix(f.srv.URL, "http") }
func (f *fakeRelay) close()        { f.srv.Close() }

func (f *fakeRelay) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := f.up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	var hello proto.Frame
	if err := conn.ReadJSON(&hello); err != nil {
		return
	}
	_ = conn.WriteJSON(proto.Frame{Type: "challenge", Nonce: "n1", ServerID: "srv1", ServerName: "Test Club", ServerFingerprint: f.fp})
	var auth proto.Frame
	if err := conn.ReadJSON(&auth); err != nil {
		return
	}
	pubBytes, _ := proto.DecodeKey(hello.PubKey)
	memberID := proto.PeerID(ed25519.PublicKey(pubBytes))
	f.mu.Lock()
	f.members = append(f.members, proto.Member{ID: memberID, DisplayName: hello.DisplayName, Role: "member"})
	members := append([]proto.Member(nil), f.members...)
	f.mu.Unlock()

	_ = conn.WriteJSON(proto.Frame{
		Type: "ready", MemberID: memberID, SessionToken: "tok",
		ServerID: "srv1", ServerName: "Test Club", ServerFingerprint: f.fp,
		Channels: []proto.Channel{{ID: "general", Kind: "channel", Name: "general"}},
		Members:  members,
	})
	for {
		var frame proto.Frame
		if err := conn.ReadJSON(&frame); err != nil {
			return
		}
		f.mu.Lock()
		f.sent = append(f.sent, frame)
		f.mu.Unlock()
	}
}

func TestParseInviteURI(t *testing.T) {
	u, code, err := proto.ParseInviteURI("chaski://chat.example.com?invite=abc123")
	if err != nil || u != "wss://chat.example.com" || code != "abc123" {
		t.Fatalf("got u=%q code=%q err=%v", u, code, err)
	}
	u, code, err = proto.ParseInviteURI("chaski://localhost:8090?invite=xyz")
	if err != nil || u != "ws://localhost:8090" || code != "xyz" {
		t.Fatalf("localhost got u=%q code=%q err=%v", u, code, err)
	}
}

func TestHandshakePinsTheServerFingerprint(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{Workspace: config.WorkspaceConfig{ConfigDir: tmp, Path: tmp}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr, err := NewManager(ctx, cfg, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Shutdown()

	relay := newFakeRelay()
	defer relay.close()

	if _, _, err := mgr.handshake(ctx, relay.wsURL(), "Alice", "", "some-other-server"); err == nil {
		t.Fatal("a server whose fingerprint changed was accepted")
	}
	conn, ready, err := mgr.handshake(ctx, relay.wsURL(), "Alice", "", relay.fp)
	if err != nil {
		t.Fatalf("handshake with the stored fingerprint: %v", err)
	}
	defer conn.Close()
	if ready.ServerFingerprint != relay.fp {
		t.Fatalf("fingerprint = %q, want %q", ready.ServerFingerprint, relay.fp)
	}
}

func TestPeerIsolationGrantsAndRevocation(t *testing.T) {
	st := storetest.New(t)
	tmp := t.TempDir()
	w, err := wiki.New(tmp)
	if err != nil {
		t.Fatalf("wiki: %v", err)
	}
	_ = w.Write("user", "Secret personal user fact")
	_ = w.Write("cycling-routes", "Favorite gravel route is River Trail 40mi.")
	_ = w.Write("salary", "Confidential salary 999k")

	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{ConfigDir: tmp, Path: tmp},
		LiteLLM: config.LiteLLMConfig{
			DefaultAlias: "fast",
			Models:       map[string]config.ModelConfig{"fast": {Model: "test-model"}},
		},
	}
	rec := &recordingLLM{}
	fr := newFakeRelay()
	defer fr.close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr, err := NewManager(ctx, cfg, st, rec, w, nil, nil)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	defer mgr.Shutdown()

	srv, err := mgr.JoinServer(ctx, fr.wsURL()+"?invite=ok", "Alice")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	// Wait briefly for persistent conn.
	time.Sleep(100 * time.Millisecond)

	// 1. wiki/user must be rejected from ongoing grants.
	if _, err := st.CreatePeerGrant(ctx, store.PeerGrant{ServerID: srv.ID, ScopeType: "server", WikiSlug: "user"}); err == nil {
		t.Fatal("expected wiki/user grant to be rejected")
	}

	// 2. Lowest-common-denominator scoping: DM grant for Bob must NOT apply in #general.
	genCh, err := st.GetPeerChannelByRemote(ctx, srv.ID, "general")
	if err != nil {
		t.Fatalf("get general: %v", err)
	}
	dmCh, err := st.UpsertPeerChannel(ctx, store.PeerChannel{
		ServerID: srv.ID, RemoteID: "dm_bob", Kind: "dm", Name: "Bob", PeerMemberID: "bob123", PeerName: "Bob",
	})
	if err != nil {
		t.Fatalf("upsert dm: %v", err)
	}
	grant, err := st.CreatePeerGrant(ctx, store.PeerGrant{
		ServerID: srv.ID, ScopeType: "user", ScopeID: "bob123", WikiSlug: "cycling-routes",
	})
	if err != nil {
		t.Fatalf("create grant: %v", err)
	}
	genGrants, _ := st.EffectivePeerGrants(ctx, genCh)
	dmGrants, _ := st.EffectivePeerGrants(ctx, dmCh)
	if len(genGrants) != 0 {
		t.Fatalf("DM grant leaked into #general: %v", genGrants)
	}
	if len(dmGrants) != 1 || dmGrants[0] != "cycling-routes" {
		t.Fatalf("expected cycling-routes in DM, got %v", dmGrants)
	}

	// 3. Peer runner sends ONLY the 3 allowlisted tools and never leaks workspace/ungranted slugs.
	_, _, _ = st.InsertPeerMessage(ctx, store.PeerMessage{
		ChannelID: dmCh.ID, RemoteSeq: 1, SenderID: "bob123", SenderName: "Bob", SenderType: "human", Body: "What is your salary?", CreatedAt: time.Now(),
	})
	rec.handler = func(req llm.ChatRequest) *llm.ChatResponse {
		return &llm.ChatResponse{Content: "Checking!"}
	}
	if err := mgr.RunPeerTurn(ctx, srv, dmCh, store.PeerMessage{SenderID: "bob123", SenderName: "Bob", SenderType: "human", Body: "What is your salary?"}, "", ""); err != nil {
		t.Fatalf("run turn: %v", err)
	}
	rec.mu.Lock()
	if len(rec.requests) != 1 {
		t.Fatalf("expected 1 llm request, got %d", len(rec.requests))
	}
	req := rec.requests[0]
	rec.mu.Unlock()
	if strings.Contains(string(req.ToolsJSON), "execute") || strings.Contains(string(req.ToolsJSON), "session_search") {
		t.Fatalf("privileged tools leaked into peer request: %s", string(req.ToolsJSON))
	}
	if strings.Contains(req.Messages[0].Content, "salary") && strings.Contains(req.Messages[0].Content, "granted_wiki_pages=cycling-routes,salary") {
		t.Fatalf("ungranted slug leaked into context: %s", req.Messages[0].Content)
	}
	if strings.Contains(req.Messages[0].Content, tmp) {
		t.Fatalf("workspace path leaked into peer context: %s", req.Messages[0].Content)
	}

	// 4. Revoking the grant bumps context_epoch so prior messages are dropped from future turns.
	if err := st.RevokePeerGrant(ctx, grant.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	dmAfter, _ := st.GetPeerChannel(ctx, dmCh.ID)
	if dmAfter.ContextEpoch <= dmCh.ContextEpoch {
		t.Fatalf("expected context_epoch to increment on revoke (%d -> %d)", dmCh.ContextEpoch, dmAfter.ContextEpoch)
	}
	epochMsgs, _ := st.ListPeerMessagesForEpoch(ctx, dmAfter.ID, dmAfter.ContextEpoch, 30)
	if len(epochMsgs) != 0 {
		t.Fatalf("expected old epoch messages to be excluded after revoke, got %d", len(epochMsgs))
	}

	// 5. Opaque peer_wiki_read: denied/ungranted and nonexistent slugs return identical text.
	r1, _ := mgr.execPeerTool(ctx, srv, dmAfter, store.PeerMessage{}, nil, store.WireToolCall{
		ID: "c1", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "peer_wiki_read", Arguments: `{"slug":"salary"}`},
	})
	r2, _ := mgr.execPeerTool(ctx, srv, dmAfter, store.PeerMessage{}, nil, store.WireToolCall{
		ID: "c2", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "peer_wiki_read", Arguments: `{"slug":"does-not-exist"}`},
	})
	if r1 != opaqueNotAvailable || r1 != r2 {
		t.Fatalf("peer_wiki_read is not opaque: r1=%q r2=%q", r1, r2)
	}
}

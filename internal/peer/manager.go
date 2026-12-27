package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/wiki"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/hnasheralneam/chaski-relay/proto"
)

const (
	maxAgentHops       = 6
	requestNotifyEvery = 5 * time.Minute
)

// ChatCompleter is the minimal LLM interface needed by the isolated peer runner.
type ChatCompleter interface {
	StreamChat(ctx context.Context, req llm.ChatRequest, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error)
}

type Manager struct {
	ctx       context.Context
	cancel    context.CancelFunc
	cfg       *config.Config
	store     *store.Store
	llm       ChatCompleter
	wiki      *wiki.Manager
	identity  Identity
	broadcast func(agent.StreamEvent)
	notify    func(agent.Notice)

	mu    sync.Mutex
	conns map[uuid.UUID]*serverConn
	// turns holds one token per peer turn in progress, so inbound messages cannot start model calls without end.
	turns chan struct{}
}

// maxPeerTurns is how many peer turns may run at once. Further triggers wait for a free slot, which a turn takes
// only when one is free, and are dropped with a log line otherwise.
const maxPeerTurns = 4

type channelResult struct {
	ch  *store.PeerChannel
	err error
}

type serverConn struct {
	cancel  context.CancelFunc
	sendCh  chan proto.Frame
	mu      sync.RWMutex
	members []proto.Member
	token   string
	waiters map[chan channelResult]struct{}
}

func (sc *serverConn) addWaiter() chan channelResult {
	w := make(chan channelResult, 4)
	sc.mu.Lock()
	if sc.waiters == nil {
		sc.waiters = make(map[chan channelResult]struct{})
	}
	sc.waiters[w] = struct{}{}
	sc.mu.Unlock()
	return w
}

func (sc *serverConn) removeWaiter(w chan channelResult) {
	sc.mu.Lock()
	delete(sc.waiters, w)
	sc.mu.Unlock()
}

func (sc *serverConn) notifyWaiters(res channelResult) {
	sc.mu.RLock()
	for w := range sc.waiters {
		select {
		case w <- res:
		default:
		}
	}
	sc.mu.RUnlock()
}

func NewManager(parent context.Context, cfg *config.Config, st *store.Store, client ChatCompleter, w *wiki.Manager, broadcast func(agent.StreamEvent), notify func(agent.Notice)) (*Manager, error) {
	id, err := LoadOrCreateIdentity(cfg.Workspace.ConfigDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	return &Manager{
		ctx: ctx, cancel: cancel, cfg: cfg, store: st, llm: client, wiki: w,
		identity: id, broadcast: broadcast, notify: notify,
		conns: make(map[uuid.UUID]*serverConn),
		turns: make(chan struct{}, maxPeerTurns),
	}, nil
}

// startTurn runs a peer turn in the background, at most maxPeerTurns at a time.
func (m *Manager) startTurn(srv store.PeerServer, ch store.PeerChannel, msg store.PeerMessage, oneShot, note string) {
	select {
	case m.turns <- struct{}{}:
	default:
		log.Printf("peer runner (%s/%s): %d turns are already running", srv.Name, ch.Name, maxPeerTurns)
		return
	}
	go func() {
		defer func() { <-m.turns }()
		if err := m.RunPeerTurn(m.ctx, srv, ch, msg, oneShot, note); err != nil {
			log.Printf("peer runner (%s/%s): %v", srv.Name, ch.Name, err)
		}
	}()
}

func (m *Manager) IdentityID() string { return m.identity.PeerID() }

func (m *Manager) Start() error {
	servers, err := m.store.ListPeerServers(m.ctx)
	if err != nil {
		return err
	}
	for _, srv := range servers {
		if srv.Enabled {
			m.startConn(srv, "")
		}
	}
	return nil
}

func (m *Manager) Shutdown() {
	m.cancel()
	m.mu.Lock()
	for _, sc := range m.conns {
		sc.cancel()
	}
	m.conns = make(map[uuid.UUID]*serverConn)
	m.mu.Unlock()
}

func (m *Manager) emit(eventType string, data any) {
	if m.broadcast != nil {
		m.broadcast(agent.StreamEvent{Type: eventType, Data: data})
	}
}

func (m *Manager) JoinServer(ctx context.Context, inviteURI, displayName string) (store.PeerServer, error) {
	baseURL, inviteCode, err := proto.ParseInviteURI(inviteURI)
	if err != nil {
		return store.PeerServer{}, err
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = "Chaski"
	}
	conn, ready, err := m.handshake(ctx, baseURL, displayName, inviteCode, "")
	if err != nil {
		return store.PeerServer{}, err
	}
	_ = conn.Close()

	// Resolve server-authoritative display name if the member is org-verified.
	effectiveDisplay := displayName
	for _, mem := range ready.Members {
		if mem.ID == ready.MemberID && strings.TrimSpace(mem.DisplayName) != "" {
			effectiveDisplay = mem.DisplayName
			break
		}
	}

	var srv store.PeerServer
	existing, found, err := m.store.FindPeerServerByURLOrFingerprint(ctx, baseURL, ready.ServerFingerprint)
	if err != nil {
		return store.PeerServer{}, err
	}
	if found {
		enabled := true
		name := ready.ServerName
		srv, err = m.store.UpdatePeerServer(ctx, existing.ID, store.PeerServerPatch{
			Name:    &name,
			Enabled: &enabled,
		})
		if err != nil {
			return store.PeerServer{}, err
		}
		_ = m.store.UpdatePeerServerIdentity(ctx, srv.ID, ready.ServerName, ready.MemberID, effectiveDisplay)
		srv.MemberID = ready.MemberID
		srv.DisplayName = effectiveDisplay
	} else {
		srv, err = m.store.CreatePeerServer(ctx, store.PeerServer{
			Name:              ready.ServerName,
			URL:               baseURL,
			Fingerprint:       ready.ServerFingerprint,
			MemberID:          ready.MemberID,
			DisplayName:       effectiveDisplay,
			Mode:              "auto_reply",
			DefaultActivation: "mention_only",
			ModelAlias:        "fast",
			Enabled:           true,
			DailyTurnLimit:    100,
			Status:            "connecting",
		})
		if err != nil {
			return store.PeerServer{}, err
		}
	}
	for _, ch := range ready.Channels {
		_, _ = m.store.UpsertPeerChannel(ctx, store.PeerChannel{
			ServerID: srv.ID, RemoteID: ch.ID, Kind: ch.Kind, Name: ch.Name,
			RoleScope: ch.RoleScope, PeerMemberID: ch.PeerID, PeerName: ch.PeerName,
		})
	}
	m.startConn(srv, "")
	m.emit("peer_status", map[string]any{"server_id": srv.ID})
	return srv, nil
}

// JoinManaged joins the organization's chat server, once: a user who leaves it is not brought back automatically.
func (m *Manager) JoinManaged(ctx context.Context, address, displayName string, invite func(context.Context) (string, error)) error {
	normalized, _, err := proto.ParseInviteURI(address)
	if err != nil {
		return err
	}
	_, err = store.InitState(ctx, m.store, "managed_chat:"+normalized, func() (bool, error) {
		servers, err := m.store.ListPeerServers(ctx)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(servers, func(s store.PeerServer) bool { return s.URL == normalized }) {
			return true, nil
		}
		link, err := invite(ctx)
		if err != nil {
			return false, err
		}
		_, err = m.JoinServer(ctx, link, displayName)
		return err == nil, err
	})
	return err
}

// RejoinManaged explicitly connects (or reconnects) the organization's chat server even if the user left it earlier.
func (m *Manager) RejoinManaged(ctx context.Context, address, displayName string, invite func(context.Context) (string, error)) (store.PeerServer, error) {
	link, err := invite(ctx)
	if err != nil {
		return store.PeerServer{}, err
	}
	return m.JoinServer(ctx, link, displayName)
}

func (m *Manager) UpdateServer(ctx context.Context, id uuid.UUID, patch store.PeerServerPatch) (store.PeerServer, error) {
	srv, err := m.store.UpdatePeerServer(ctx, id, patch)
	if err != nil {
		return store.PeerServer{}, err
	}
	if patch.Enabled != nil {
		if *patch.Enabled {
			m.startConn(srv, "")
		} else {
			m.stopConn(id)
			_ = m.store.SetPeerServerStatus(ctx, id, "paused", "")
		}
	}
	m.emit("peer_status", map[string]any{"server_id": id})
	return srv, nil
}

func (m *Manager) LeaveServer(ctx context.Context, id uuid.UUID) error {
	m.stopConn(id)
	if err := m.store.DeletePeerServer(ctx, id); err != nil {
		return err
	}
	m.emit("peer_status", map[string]any{"server_id": id, "deleted": true})
	return nil
}

func (m *Manager) Members(serverID uuid.UUID) []proto.Member {
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return nil
	}
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	out := make([]proto.Member, len(sc.members))
	copy(out, sc.members)
	return out
}

func (m *Manager) SendFrame(serverID uuid.UUID, f proto.Frame) error {
	if f.Type == proto.FrameMessageSend {
		body, err := proto.ValidateMessageBody(f.Body, len(f.Attachments))
		if err != nil {
			return err
		}
		f.Body = body
	}
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return errors.New("server is not connected")
	}
	select {
	case sc.sendCh <- f:
		return nil
	default:
		return errors.New("server send queue is full")
	}
}

func (m *Manager) SendHumanMessage(ctx context.Context, channelID uuid.UUID, body string, attachments ...store.PeerAttachment) error {
	ch, err := m.store.GetPeerChannel(ctx, channelID)
	if err != nil {
		return err
	}
	var wireAtts []proto.Attachment
	for _, a := range attachments {
		wireAtts = append(wireAtts, proto.Attachment{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size})
	}
	return m.SendFrame(ch.ServerID, proto.Frame{
		Type: proto.FrameMessageSend, ChannelID: ch.RemoteID, SenderType: "human", Body: body, Attachments: wireAtts, HopCount: 0,
	})
}

func (m *Manager) SendTyping(ctx context.Context, channelID uuid.UUID, senderType string, active bool) error {
	ch, err := m.store.GetPeerChannel(ctx, channelID)
	if err != nil {
		return err
	}
	if senderType != "agent" {
		senderType = "human"
	}
	return m.SendFrame(ch.ServerID, proto.Frame{
		Type: proto.FrameTyping, ChannelID: ch.RemoteID, SenderType: senderType, Active: active,
	})
}

func (m *Manager) MarkChannelRead(ctx context.Context, channelID uuid.UUID, seq int64) error {
	ch, err := m.store.GetPeerChannel(ctx, channelID)
	if err != nil {
		return err
	}
	if seq <= 0 {
		seq = ch.LastSeq
	}
	changed, err := m.store.MarkPeerChannelSeen(ctx, channelID, seq)
	if err != nil {
		return err
	}
	if seq > 0 {
		_ = m.SendFrame(ch.ServerID, proto.Frame{Type: proto.FrameChannelRead, ChannelID: ch.RemoteID, Seq: seq})
	}
	if changed {
		m.emit("peer_status", map[string]any{"server_id": ch.ServerID})
	}
	return nil
}

func (m *Manager) serverSession(ctx context.Context, serverID uuid.UUID) (httpBase, token string, err error) {
	srv, err := m.store.GetPeerServer(ctx, serverID)
	if err != nil {
		return "", "", err
	}
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return "", "", errors.New("server is not connected")
	}
	sc.mu.RLock()
	tok := sc.token
	sc.mu.RUnlock()
	if tok == "" {
		return "", "", errors.New("server session not ready")
	}
	return wsToHTTP(srv.URL), tok, nil
}

func (m *Manager) UploadAttachment(ctx context.Context, serverID uuid.UUID, filename, contentType string, data []byte) (store.PeerAttachment, error) {
	httpBase, tok, err := m.serverSession(ctx, serverID)
	if err != nil {
		return store.PeerAttachment{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpBase+"/v1/attachments", bytes.NewReader(data))
	if err != nil {
		return store.PeerAttachment{}, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Filename", filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return store.PeerAttachment{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return store.PeerAttachment{}, fmt.Errorf("upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var att store.PeerAttachment
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&att); err != nil {
		return store.PeerAttachment{}, err
	}
	return att, nil
}

func (m *Manager) DownloadAttachment(ctx context.Context, serverID uuid.UUID, attID string) (data []byte, contentType, disposition string, err error) {
	httpBase, tok, err := m.serverSession(ctx, serverID)
	if err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpBase+"/v1/attachments/"+attID, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("attachment not found (%d)", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 11<<20))
	return data, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"), err
}

func (m *Manager) sendAndAwaitChannel(ctx context.Context, serverID uuid.UUID, frame proto.Frame, match func(store.PeerChannel) bool) (store.PeerChannel, error) {
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return store.PeerChannel{}, errors.New("server is not connected")
	}
	w := sc.addWaiter()
	defer sc.removeWaiter(w)
	if err := m.SendFrame(serverID, frame); err != nil {
		return store.PeerChannel{}, err
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case res := <-w:
			if res.err != nil {
				return store.PeerChannel{}, res.err
			}
			if res.ch != nil && match(*res.ch) {
				return *res.ch, nil
			}
		case <-timer.C:
			return store.PeerChannel{}, errors.New("timed out waiting for server response")
		case <-ctx.Done():
			return store.PeerChannel{}, ctx.Err()
		}
	}
}

func (m *Manager) CreateChannel(ctx context.Context, serverID uuid.UUID, name string) (store.PeerChannel, error) {
	return m.sendAndAwaitChannel(ctx, serverID, proto.Frame{Type: proto.FrameChannelCreate, Name: name}, func(ch store.PeerChannel) bool {
		return ch.Kind == "channel"
	})
}

func (m *Manager) OpenDM(ctx context.Context, serverID uuid.UUID, peerMemberID string) (store.PeerChannel, error) {
	return m.sendAndAwaitChannel(ctx, serverID, proto.Frame{Type: proto.FrameDMOpen, PeerID: peerMemberID}, func(ch store.PeerChannel) bool {
		return ch.Kind == "dm" && ch.PeerMemberID == peerMemberID
	})
}

func (m *Manager) startConn(srv store.PeerServer, invite string) {
	m.stopConn(srv.ID)
	cctx, cancel := context.WithCancel(m.ctx)
	sc := &serverConn{cancel: cancel, sendCh: make(chan proto.Frame, 64)}
	m.mu.Lock()
	m.conns[srv.ID] = sc
	m.mu.Unlock()
	go m.connLoop(cctx, srv.ID, sc, invite)
}

func (m *Manager) stopConn(id uuid.UUID) {
	m.mu.Lock()
	if sc, ok := m.conns[id]; ok {
		sc.cancel()
		delete(m.conns, id)
	}
	m.mu.Unlock()
}

func (m *Manager) handshake(ctx context.Context, baseURL, displayName, inviteCode, expectedFingerprint string) (*websocket.Conn, proto.Frame, error) {
	displayName, err := proto.ValidateDisplayName(displayName)
	if err != nil {
		return nil, proto.Frame{}, err
	}
	wsURL := strings.TrimRight(baseURL, "/") + "/v1/ws"
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, proto.Frame{}, fmt.Errorf("connect %s: %w", wsURL, err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	if err := conn.WriteJSON(proto.Frame{
		Type: proto.FrameHello, Protocol: proto.ProtocolVersion, PubKey: proto.EncodeKey(m.identity.Pub),
		DisplayName: displayName, InviteCode: inviteCode,
	}); err != nil {
		conn.Close()
		return nil, proto.Frame{}, err
	}
	var ch proto.Frame
	if err := conn.ReadJSON(&ch); err != nil {
		conn.Close()
		return nil, proto.Frame{}, err
	}
	if ch.Type == proto.FrameError {
		conn.Close()
		return nil, proto.Frame{}, errors.New(ch.ErrMessage)
	}
	if ch.Type != proto.FrameChallenge {
		conn.Close()
		return nil, proto.Frame{}, fmt.Errorf("unexpected handshake frame: %s", ch.Type)
	}
	if ch.ServerFingerprint == "" {
		conn.Close()
		return nil, proto.Frame{}, errors.New("server did not identify itself")
	}
	if expectedFingerprint != "" && ch.ServerFingerprint != expectedFingerprint {
		conn.Close()
		return nil, proto.Frame{}, fmt.Errorf("server fingerprint changed: expected %s, got %s", expectedFingerprint, ch.ServerFingerprint)
	}
	sig := m.identity.SignChallenge(ch.Nonce, ch.ServerFingerprint)
	if err := conn.WriteJSON(proto.Frame{Type: proto.FrameAuth, Signature: sig}); err != nil {
		conn.Close()
		return nil, proto.Frame{}, err
	}
	var ready proto.Frame
	if err := conn.ReadJSON(&ready); err != nil {
		conn.Close()
		return nil, proto.Frame{}, err
	}
	if ready.Type == proto.FrameError {
		conn.Close()
		return nil, proto.Frame{}, errors.New(ready.ErrMessage)
	}
	if ready.Type != proto.FrameReady {
		conn.Close()
		return nil, proto.Frame{}, fmt.Errorf("expected ready, got %s", ready.Type)
	}
	if ready.ServerFingerprint != ch.ServerFingerprint || ready.ServerID != ch.ServerID {
		conn.Close()
		return nil, proto.Frame{}, errors.New("server identity changed during the handshake")
	}
	_ = conn.SetReadDeadline(time.Time{})
	return conn, ready, nil
}

func (m *Manager) connLoop(ctx context.Context, serverID uuid.UUID, sc *serverConn, invite string) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		srv, err := m.store.GetPeerServer(ctx, serverID)
		if err != nil || !srv.Enabled {
			return
		}
		_ = m.store.SetPeerServerStatus(ctx, serverID, "connecting", "")
		m.emit("peer_status", map[string]any{"server_id": serverID})

		conn, ready, err := m.handshake(ctx, srv.URL, srv.DisplayName, invite, srv.Fingerprint)
		if err != nil {
			_ = m.store.SetPeerServerStatus(ctx, serverID, "error", err.Error())
			m.emit("peer_status", map[string]any{"server_id": serverID})
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				backoff = min(backoff*2, 30*time.Second)
			}
			continue
		}
		backoff = time.Second
		sc.mu.Lock()
		sc.members = ready.Members
		sc.token = ready.SessionToken
		sc.mu.Unlock()
		// Sync server name and verified member display name from handshake.
		syncDisplay := ""
		for _, mem := range ready.Members {
			if mem.ID == ready.MemberID && strings.TrimSpace(mem.DisplayName) != "" {
				syncDisplay = mem.DisplayName
				break
			}
		}
		if (ready.ServerName != "" && ready.ServerName != srv.Name) || (syncDisplay != "" && syncDisplay != srv.DisplayName) || (ready.MemberID != "" && ready.MemberID != srv.MemberID) {
			_ = m.store.UpdatePeerServerIdentity(ctx, serverID, ready.ServerName, ready.MemberID, syncDisplay)
			if ready.ServerName != "" {
				srv.Name = ready.ServerName
			}
			if syncDisplay != "" {
				srv.DisplayName = syncDisplay
			}
			if ready.MemberID != "" {
				srv.MemberID = ready.MemberID
			}
		}
		_ = m.store.SetPeerServerStatus(ctx, serverID, "connected", "")
		m.syncChannelsAndBackfill(ctx, srv, ready)
		m.emit("peer_status", map[string]any{"server_id": serverID})

		m.pumpConn(ctx, srv, sc, conn)
		_ = conn.Close()
	}
}

func (m *Manager) syncChannelsAndBackfill(ctx context.Context, srv store.PeerServer, ready proto.Frame) {
	httpBase := wsToHTTP(srv.URL)
	client := &http.Client{Timeout: 10 * time.Second}
	keepIDs := make([]string, 0, len(ready.Channels))
	for _, rc := range ready.Channels {
		keepIDs = append(keepIDs, rc.ID)
		ch, err := m.store.UpsertPeerChannel(ctx, store.PeerChannel{
			ServerID: srv.ID, RemoteID: rc.ID, Kind: rc.Kind, Name: rc.Name,
			RoleScope: rc.RoleScope, PeerMemberID: rc.PeerID, PeerName: rc.PeerName,
		})
		if err != nil {
			continue
		}
		after := ch.LastSeq
		for page := 0; page < 5; page++ {
			req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/channels/%s/messages?after=%d&limit=100", httpBase, rc.ID, after), nil)
			req.Header.Set("Authorization", "Bearer "+ready.SessionToken)
			resp, err := client.Do(req)
			if err != nil {
				break
			}
			var out struct {
				Messages []proto.Message `json:"messages"`
			}
			if resp.StatusCode == 200 {
				_ = json.NewDecoder(io.LimitReader(resp.Body, 11<<20)).Decode(&out)
			}
			resp.Body.Close()
			for _, wm := range out.Messages {
				_, _, _ = m.store.InsertPeerMessage(ctx, store.PeerMessage{
					ChannelID: ch.ID, RemoteSeq: wm.Seq, SenderID: wm.SenderID, SenderName: wm.SenderName,
					SenderType: wm.SenderType, IsSelf: wm.SenderID == srv.MemberID, Body: wm.Body,
					Attachments: wireToStoreAttachments(wm.Attachments), HopCount: wm.HopCount, CreatedAt: wm.CreatedAt,
				})
				if wm.Seq > after {
					after = wm.Seq
				}
			}
			if len(out.Messages) < 100 {
				break
			}
		}
	}
	_ = m.store.PrunePeerChannels(ctx, srv.ID, keepIDs)
}

func (m *Manager) pumpConn(ctx context.Context, srv store.PeerServer, sc *serverConn, conn *websocket.Conn) {
	const readTimeout = 75 * time.Second
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
	defaultPing := conn.PingHandler()
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		return defaultPing(appData)
	})
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(readTimeout))
	})

	stop := make(chan struct{})
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-stop:
				return
			case f := <-sc.sendCh:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteJSON(f); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	for {
		var f proto.Frame
		if err := conn.ReadJSON(&f); err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		switch f.Type {
		case proto.FrameError:
			msg := strings.TrimSpace(f.ErrMessage)
			if msg == "" {
				msg = f.Code
			}
			sc.notifyWaiters(channelResult{err: errors.New(msg)})
			m.emit("peer_error", map[string]any{"server_id": srv.ID, "code": f.Code, "error": msg})
			if f.Code == proto.CodeRevoked {
				disabled := false
				_, _ = m.store.UpdatePeerServer(ctx, srv.ID, store.PeerServerPatch{Enabled: &disabled})
				_ = m.store.SetPeerServerStatus(ctx, srv.ID, "error", msg)
				m.emit("peer_status", map[string]any{"server_id": srv.ID})
				_ = conn.Close()
			}
		case proto.FrameServerUpdate:
			if f.ServerName != "" {
				_ = m.store.UpdatePeerServerIdentity(ctx, srv.ID, f.ServerName, "", "")
				m.emit("peer_status", map[string]any{"server_id": srv.ID})
			}
		case proto.FrameChannelNew:
			if f.Channel != nil {
				ch, err := m.store.UpsertPeerChannel(ctx, store.PeerChannel{
					ServerID: srv.ID, RemoteID: f.Channel.ID, Kind: f.Channel.Kind, Name: f.Channel.Name,
					RoleScope: f.Channel.RoleScope, PeerMemberID: f.Channel.PeerID, PeerName: f.Channel.PeerName,
				})
				if err == nil {
					sc.notifyWaiters(channelResult{ch: &ch})
				}
				m.emit("peer_status", map[string]any{"server_id": srv.ID})
			}
		case proto.FrameChannelsSync:
			keepIDs := make([]string, 0, len(f.Channels))
			for _, rc := range f.Channels {
				keepIDs = append(keepIDs, rc.ID)
				_, _ = m.store.UpsertPeerChannel(ctx, store.PeerChannel{
					ServerID: srv.ID, RemoteID: rc.ID, Kind: rc.Kind, Name: rc.Name,
					RoleScope: rc.RoleScope, PeerMemberID: rc.PeerID, PeerName: rc.PeerName,
				})
			}
			_ = m.store.PrunePeerChannels(ctx, srv.ID, keepIDs)
			m.emit("peer_status", map[string]any{"server_id": srv.ID})
		case proto.FrameMemberNew:
			if f.Member != nil {
				sc.mu.Lock()
				replaced := false
				for i := range sc.members {
					if sc.members[i].ID == f.Member.ID {
						sc.members[i] = *f.Member
						replaced = true
						break
					}
				}
				if !replaced {
					sc.members = append(sc.members, *f.Member)
				}
				sc.mu.Unlock()
				m.emit("peer_status", map[string]any{"server_id": srv.ID})
			}
		case proto.FrameMemberRemoved:
			if f.MemberID != "" {
				sc.mu.Lock()
				kept := sc.members[:0]
				for _, mem := range sc.members {
					if mem.ID != f.MemberID {
						kept = append(kept, mem)
					}
				}
				sc.members = kept
				sc.mu.Unlock()
				m.emit("peer_status", map[string]any{"server_id": srv.ID})
			}
		case proto.FramePresenceUpdate:
			if f.MemberID != "" {
				sc.mu.Lock()
				for i := range sc.members {
					if sc.members[i].ID == f.MemberID {
						sc.members[i].Online = f.Online != nil && *f.Online
						break
					}
				}
				sc.mu.Unlock()
				m.emit("peer_status", map[string]any{"server_id": srv.ID})
			}
		case proto.FrameTyping:
			if ch, err := m.store.GetPeerChannelByRemote(ctx, srv.ID, f.ChannelID); err == nil {
				m.emit("peer_typing", map[string]any{
					"server_id":   srv.ID,
					"channel_id":  ch.ID,
					"member_id":   f.MemberID,
					"sender_name": f.SenderName,
					"sender_type": f.SenderType,
					"active":      f.Active,
				})
			}
		case proto.FrameMessageNew:
			if f.Message != nil {
				m.handleIncomingMessage(ctx, srv.ID, *f.Message)
			}
		}
	}
	close(stop)
	_ = conn.Close()
	<-writerDone
}

func (m *Manager) handleIncomingMessage(ctx context.Context, serverID uuid.UUID, wm proto.Message) {
	srv, err := m.store.GetPeerServer(ctx, serverID)
	if err != nil {
		return
	}
	ch, err := m.store.GetPeerChannelByRemote(ctx, serverID, wm.ChannelID)
	if err != nil {
		return
	}
	isSelf := wm.SenderID == srv.MemberID
	msg, inserted, err := m.store.InsertPeerMessage(ctx, store.PeerMessage{
		ChannelID: ch.ID, RemoteSeq: wm.Seq, SenderID: wm.SenderID, SenderName: wm.SenderName,
		SenderType: wm.SenderType, IsSelf: isSelf, Body: wm.Body,
		Attachments: wireToStoreAttachments(wm.Attachments), HopCount: wm.HopCount, CreatedAt: wm.CreatedAt,
	})
	if err != nil || !inserted {
		return
	}
	m.emit("peer_message", map[string]any{"server_id": serverID, "channel_id": ch.ID, "message": msg})
	if !isSelf && m.notify != nil && (ch.Kind == "dm" || strings.Contains(strings.ToLower(msg.Body), "@"+strings.ToLower(srv.DisplayName))) {
		title := fmt.Sprintf("%s in %s", msg.SenderName, ch.Name)
		if ch.Kind == "dm" {
			title = fmt.Sprintf("DM from %s", msg.SenderName)
		}
		preview := msg.Body
		if preview == "" && len(msg.Attachments) > 0 {
			preview = fmt.Sprintf("Sent %d attachment(s)", len(msg.Attachments))
		}
		if len(preview) > 120 {
			preview = preview[:117] + "…"
		}
		m.notify(agent.Notice{Title: title, Body: preview, Urgent: ch.Kind == "dm"})
	}
	if isSelf || !srv.Enabled || srv.Mode != "auto_reply" {
		return
	}
	if !shouldActivate(srv, ch, msg.Body) {
		return
	}
	// Enforce local hop cap regardless of claimed sender_type.
	if msg.HopCount >= maxAgentHops {
		return
	}
	m.startTurn(srv, ch, msg, "", "")
}

func wireToStoreAttachments(atts []proto.Attachment) []store.PeerAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]store.PeerAttachment, len(atts))
	for i, a := range atts {
		out[i] = store.PeerAttachment{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size}
	}
	return out
}

func shouldActivate(srv store.PeerServer, ch store.PeerChannel, body string) bool {
	act := ch.Activation
	if act == "" || act == "inherit" {
		if ch.Kind == "dm" {
			act = "always"
		} else {
			act = srv.DefaultActivation
		}
	}
	switch act {
	case "muted":
		return false
	case "always":
		return true
	default: // "mention_only"
		lower := strings.ToLower(body)
		mention := "@" + strings.ToLower(srv.DisplayName)
		return strings.Contains(lower, mention) || strings.Contains(lower, "@chaski")
	}
}

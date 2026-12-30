package peer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/hnasheralneam/chaski-relay/proto"
	"github.com/jackc/pgx/v5"
)

const maxPeerWSMessage = 12 << 20 // matches relay attachment/message limits

type channelResult struct {
	ch     *store.PeerChannel
	synced bool
	code   string
	err    error
}

type sendLimiter struct {
	mu         sync.Mutex
	tokens     float64
	lastRefill time.Time
}

const (
	sendBurstTokens  = 12.0
	sendRefillPerSec = 4.0
)

func (l *sendLimiter) allow() bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lastRefill.IsZero() {
		l.tokens = sendBurstTokens
		l.lastRefill = now
	} else {
		elapsed := now.Sub(l.lastRefill).Seconds()
		l.tokens = min(sendBurstTokens, l.tokens+elapsed*sendRefillPerSec)
		l.lastRefill = now
	}
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

type serverConn struct {
	cancel  context.CancelFunc
	sendCh  chan proto.Frame
	limiter sendLimiter
	mu      sync.RWMutex
	members []proto.Member
	token   string
	live    bool // whether the connection is up and being read
	waiters map[chan channelResult]struct{}
}

func (sc *serverConn) setLive(on bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.live = on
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

func (m *Manager) startConn(srv store.PeerServer, invite string) {
	m.mu.Lock()
	m.startConnLocked(srv, invite)
	m.mu.Unlock()
}

func (m *Manager) startConnLocked(srv store.PeerServer, invite string) {
	if prev, ok := m.conns[srv.ID]; ok {
		prev.cancel()
	}
	cctx, cancel := context.WithCancel(m.ctx)
	sc := &serverConn{cancel: cancel, sendCh: make(chan proto.Frame, 64)}
	m.conns[srv.ID] = sc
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

func (m *Manager) handshake(ctx context.Context, id Identity, baseURL, displayName, inviteCode, expectedFingerprint string) (*websocket.Conn, proto.Frame, error) {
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
		Type: proto.FrameHello, Protocol: proto.ProtocolVersion, PubKey: proto.EncodeKey(id.Pub),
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
	sig := id.SignChallenge(ch.Nonce, ch.ServerFingerprint)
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
	conn.SetReadLimit(maxPeerWSMessage)
	return conn, ready, nil
}

func (m *Manager) connLoop(ctx context.Context, serverID uuid.UUID, sc *serverConn, invite string) {
	defer func() {
		m.mu.Lock()
		if m.conns[serverID] == sc {
			delete(m.conns, serverID)
		}
		m.mu.Unlock()
	}()
	const healthyAfter = 30 * time.Second
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		srv, err := m.store.GetPeerServer(ctx, serverID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return
			}
			log.Printf("peer conn (%s): load server: %v", serverID, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				backoff = min(backoff*2, 30*time.Second)
			}
			continue
		}
		if !srv.Enabled {
			return
		}
		_ = m.store.SetPeerServerStatus(ctx, serverID, "connecting", "")
		m.emit("peer_status", map[string]any{"server_id": serverID})

		conn, ready, err := m.handshake(ctx, m.identity.of(srv), srv.URL, srv.DisplayName, invite, srv.Fingerprint)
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
		m.emit("peer_status", map[string]any{"server_id": serverID})

		// Channels that are created from now on arrive over the connection, so the old ones go before it is read.
		keepIDs := make([]string, 0, len(ready.Channels))
		for _, rc := range ready.Channels {
			keepIDs = append(keepIDs, rc.ID)
		}
		_ = m.store.PrunePeerChannels(ctx, serverID, keepIDs)

		pumpCtx, cancelPump := context.WithCancel(ctx)
		go m.syncChannelsAndBackfill(pumpCtx, srv, ready)
		connectedAt := time.Now()
		sc.setLive(true)
		m.pumpConn(ctx, srv, sc, conn)
		sc.setLive(false)
		cancelPump()
		_ = conn.Close()

		if time.Since(connectedAt) >= healthyAfter {
			backoff = time.Second
		} else {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				backoff = min(backoff*2, 30*time.Second)
			}
		}
	}
}

func (m *Manager) syncChannelsAndBackfill(ctx context.Context, srv store.PeerServer, ready proto.Frame) {
	httpBase := wsToHTTP(srv.URL)
	for _, rc := range ready.Channels {
		ch, err := m.store.UpsertPeerChannel(ctx, store.PeerChannel{
			ServerID: srv.ID, RemoteID: rc.ID, Kind: rc.Kind, Name: rc.Name,
			RoleScope: rc.RoleScope, PeerMemberID: rc.PeerID, PeerName: rc.PeerName,
		})
		if err != nil {
			continue
		}
		after, news := ch.LastSeq, false
		for ctx.Err() == nil {
			u := fmt.Sprintf("%s/v1/channels/%s/messages?after=%d&limit=100", httpBase, url.PathEscape(rc.ID), after)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				log.Printf("peer backfill (%s/%s): build request: %v", srv.Name, rc.Name, err)
				break
			}
			req.Header.Set("Authorization", "Bearer "+ready.SessionToken)
			resp, err := m.httpClient.Do(req)
			if err != nil {
				break
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				log.Printf("peer backfill (%s/%s): unexpected status %d", srv.Name, rc.Name, resp.StatusCode)
				break
			}
			var out struct {
				Messages []proto.Message `json:"messages"`
			}
			decErr := json.NewDecoder(io.LimitReader(resp.Body, 11<<20)).Decode(&out)
			resp.Body.Close()
			if decErr != nil {
				log.Printf("peer backfill (%s/%s): decode messages: %v", srv.Name, rc.Name, decErr)
				break
			}
			prevAfter := after
			pageOK := true
			for _, wm := range out.Messages {
				if _, added, err := m.store.InsertPeerMessage(ctx, store.PeerMessage{
					ChannelID: ch.ID, RemoteSeq: wm.Seq, SenderID: wm.SenderID, SenderName: wm.SenderName,
					SenderType: wm.SenderType, IsSelf: wm.SenderID == srv.MemberID, Body: wm.Body,
					Attachments: wireToStoreAttachments(wm.Attachments), HopCount: wm.HopCount, CreatedAt: wm.CreatedAt,
				}); err != nil {
					log.Printf("peer backfill (%s/%s): insert message seq %d: %v", srv.Name, rc.Name, wm.Seq, err)
					pageOK = false
					break
				} else if added {
					news = true
				}
				if wm.Seq > after {
					after = wm.Seq
				}
			}
			if after > prevAfter {
				_ = m.store.AdvancePeerChannelLastSeq(ctx, ch.ID, after)
			}
			if !pageOK || len(out.Messages) < 100 || after <= prevAfter {
				break
			}
		}
		if news {
			m.emit("peer_status", map[string]any{"server_id": srv.ID}) // clients load the messages again
		}
	}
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
			log.Printf("peer (%s): relay error (%s): %s", srv.Name, f.Code, msg)
			sc.notifyWaiters(channelResult{code: f.Code, err: errors.New(msg)})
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
			sc.notifyWaiters(channelResult{synced: true})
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

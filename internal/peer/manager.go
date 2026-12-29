package peer

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/sites"
	"chaski/internal/store"
	"chaski/internal/wiki"

	"github.com/google/uuid"
	"github.com/hnasheralneam/chaski-relay/proto"
)

const (
	maxAgentHops       = 6
	requestNotifyEvery = 5 * time.Minute
	// maxPeerTurns is how many peer turns may run at once. Further triggers wait for a free slot, which a turn takes
	// only when one is free, and are dropped with a log line otherwise.
	maxPeerTurns = 4
)

// ChatCompleter is the minimal LLM interface needed by the isolated peer runner.
type ChatCompleter interface {
	StreamChat(ctx context.Context, req llm.ChatRequest, onDelta func(llm.StreamDelta)) (*llm.ChatResponse, error)
}

type Manager struct {
	ctx        context.Context
	cancel     context.CancelFunc
	cfg        *config.Config
	store      *store.Store
	llm        ChatCompleter
	wiki       *wiki.Manager
	identity   Identity
	httpClient *http.Client
	broadcast  func(agent.StreamEvent)
	notify     func(agent.Notice)

	// Sites saves a site before a group changes it. Set it before Start.
	Sites *sites.Versions

	mu    sync.Mutex
	conns map[uuid.UUID]*serverConn
	// turns holds one token per peer turn in progress, so inbound messages cannot start model calls without end.
	turns chan struct{}
}

func NewManager(parent context.Context, cfg *config.Config, st *store.Store, client ChatCompleter, w *wiki.Manager, broadcast func(agent.StreamEvent), notify func(agent.Notice)) (*Manager, error) {
	id, err := LoadOrCreateIdentity(cfg.Workspace.ConfigDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	return &Manager{
		ctx: ctx, cancel: cancel, cfg: cfg, store: st, llm: client, wiki: w,
		identity:   id,
		httpClient: &http.Client{Timeout: 30 * time.Second},
		broadcast:  broadcast, notify: notify,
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

// defaultModelAlias returns the configured default alias, or "fast" when a "fast" alias is explicitly configured.
func (m *Manager) defaultModelAlias() string {
	s := m.cfg.Settings()
	if _, ok := s.Models["fast"]; ok {
		return "fast"
	}
	return s.DefaultAlias
}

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
	identity := m.identity.at(baseURL)
	servers, err := m.store.ListPeerServers(ctx)
	if err != nil {
		return store.PeerServer{}, err
	}
	if i := slices.IndexFunc(servers, func(s store.PeerServer) bool { return s.URL == baseURL }); i >= 0 {
		identity = m.identity.of(servers[i])
	}
	conn, ready, err := m.handshake(ctx, identity, baseURL, displayName, inviteCode, "")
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
		memberID := ready.MemberID
		if existing.URL != baseURL {
			memberID = existing.MemberID // it is still reached at the address it was joined at, with that identity
		}
		_ = m.store.UpdatePeerServerIdentity(ctx, srv.ID, ready.ServerName, memberID, effectiveDisplay)
		srv.MemberID = memberID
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
			ModelAlias:        m.defaultModelAlias(),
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
			m.mu.Lock()
			if m.conns[id] == nil {
				m.startConnLocked(srv, "")
			}
			m.mu.Unlock()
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

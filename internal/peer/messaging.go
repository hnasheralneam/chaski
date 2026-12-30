package peer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"chaski/internal/agent"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/hnasheralneam/chaski-relay/proto"
)

var errNotConnected = errors.New("server is not connected")

// connected tells whether a server can be sent anything now.
func (m *Manager) connected(serverID uuid.UUID) bool {
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return false
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.live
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
		return errNotConnected
	}
	if f.Type == proto.FrameMessageSend && !sc.limiter.allow() {
		return errors.New("message rate limit exceeded; please slow down")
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

func normalizeChannelName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.TrimPrefix(s, "#")
	s = strings.ReplaceAll(s, " ", "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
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
	select {
	case sc.sendCh <- frame:
	default:
		return store.PeerChannel{}, errors.New("server send queue is full")
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case res := <-w:
			if res.err != nil {
				// Ignore unrelated frame errors so concurrent traffic cannot abort this waiter.
				if res.code == proto.CodeRevoked {
					return store.PeerChannel{}, res.err
				}
				continue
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
	want := normalizeChannelName(name)
	return m.sendAndAwaitChannel(ctx, serverID, proto.Frame{Type: proto.FrameChannelCreate, Name: name}, func(ch store.PeerChannel) bool {
		return ch.Kind == "channel" && normalizeChannelName(ch.Name) == want
	})
}

func (m *Manager) sendAndAwaitChannelSync(ctx context.Context, serverID uuid.UUID, frame proto.Frame) error {
	m.mu.Lock()
	sc := m.conns[serverID]
	m.mu.Unlock()
	if sc == nil {
		return errors.New("server is not connected")
	}
	w := sc.addWaiter()
	defer sc.removeWaiter(w)
	select {
	case sc.sendCh <- frame:
	default:
		return errors.New("server send queue is full")
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case res := <-w:
			if res.err != nil {
				switch res.code {
				case proto.CodeForbidden, proto.CodeBadChannel, "conflict", "rate_limited", proto.CodeRevoked:
					return res.err
				default:
					continue
				}
			}
			if res.synced {
				return nil
			}
		case <-timer.C:
			return errors.New("timed out waiting for server response")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (m *Manager) RenameChannel(ctx context.Context, channelID uuid.UUID, name string) error {
	ch, err := m.store.GetPeerChannel(ctx, channelID)
	if err != nil {
		return err
	}
	return m.sendAndAwaitChannelSync(ctx, ch.ServerID, proto.Frame{Type: "channel.rename", ChannelID: ch.RemoteID, Name: name})
}

func (m *Manager) DeleteChannel(ctx context.Context, channelID uuid.UUID) error {
	ch, err := m.store.GetPeerChannel(ctx, channelID)
	if err != nil {
		return err
	}
	return m.sendAndAwaitChannelSync(ctx, ch.ServerID, proto.Frame{Type: "channel.delete", ChannelID: ch.RemoteID})
}

func (m *Manager) OpenDM(ctx context.Context, serverID uuid.UUID, peerMemberID string) (store.PeerChannel, error) {
	return m.sendAndAwaitChannel(ctx, serverID, proto.Frame{Type: proto.FrameDMOpen, PeerID: peerMemberID}, func(ch store.PeerChannel) bool {
		return ch.Kind == "dm" && ch.PeerMemberID == peerMemberID
	})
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
	isCred := IsCredentialBody(msg.Body)
	emitMsg := msg
	if isCred {
		emitMsg.Body = ""
	}
	m.emit("peer_message", map[string]any{"server_id": serverID, "channel_id": ch.ID, "message": emitMsg})
	if !isSelf && m.notify != nil && (isCred || ch.Kind == "dm" || strings.Contains(strings.ToLower(msg.Body), "@"+strings.ToLower(srv.DisplayName))) {
		title := fmt.Sprintf("%s in %s", msg.SenderName, ch.Name)
		if ch.Kind == "dm" {
			title = fmt.Sprintf("DM from %s", msg.SenderName)
		}
		preview := msg.Body
		if isCred {
			preview = "Sent an encrypted credential"
		} else if preview == "" && len(msg.Attachments) > 0 {
			preview = fmt.Sprintf("Sent %d attachment(s)", len(msg.Attachments))
		}
		preview = store.Truncate(preview, 120)
		m.notify(agent.Notice{Title: title, Body: preview, Urgent: ch.Kind == "dm" || isCred})
	}
	if isCred || isSelf || !srv.Enabled || srv.Mode != "auto_reply" {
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

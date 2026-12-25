package peer

import (
	"context"
	"errors"
	"strings"

	"chaski/internal/store"

	"github.com/google/uuid"
)

type ResolveInput struct {
	Action     string   `json:"action"` // "allow_once" | "allow_user" | "allow_channel" | "allow_server" | "reply_custom" | "deny"
	Slugs      []string `json:"slugs"`
	CustomText string   `json:"custom_text"`
}

func (m *Manager) ResolveRequest(ctx context.Context, reqID uuid.UUID, in ResolveInput) error {
	req, err := m.store.GetPeerRequest(ctx, reqID)
	if err != nil {
		return err
	}
	if req.Status != "pending" {
		return errors.New("request is already resolved")
	}
	ch, err := m.store.GetPeerChannel(ctx, req.ChannelID)
	if err != nil {
		return err
	}
	srv, err := m.store.GetPeerServer(ctx, req.ServerID)
	if err != nil {
		return err
	}

	slugs := in.Slugs
	if len(slugs) == 0 {
		slugs = req.CandidateSlugs
	}

	switch in.Action {
	case "deny":
		if err := m.store.ResolvePeerRequest(ctx, reqID, "denied", ""); err != nil {
			return err
		}
		m.emit("peer_request", map[string]any{"id": reqID, "status": "denied", "channel_id": ch.ID})
		return nil

	case "reply_custom":
		text := strings.TrimSpace(in.CustomText)
		if text == "" {
			return errors.New("custom_text is required")
		}
		if err := m.store.ResolvePeerRequest(ctx, reqID, "replied_custom", text); err != nil {
			return err
		}
		m.emit("peer_request", map[string]any{"id": reqID, "status": "replied_custom", "channel_id": ch.ID})
		return m.SendFrame(srv.ID, wireFrame{
			Type: "message.send", ChannelID: ch.RemoteID, SenderType: "agent", Body: text, HopCount: 0,
		})

	case "allow_once":
		if text := strings.TrimSpace(in.CustomText); text != "" {
			if err := m.store.ResolvePeerRequest(ctx, reqID, "approved_once", text); err != nil {
				return err
			}
			m.emit("peer_request", map[string]any{"id": reqID, "status": "approved_once", "channel_id": ch.ID})
			return m.SendFrame(srv.ID, wireFrame{
				Type: "message.send", ChannelID: ch.RemoteID, SenderType: "agent", Body: text, HopCount: 0,
			})
		}
		if err := m.store.ResolvePeerRequest(ctx, reqID, "approved_once", strings.Join(slugs, ",")); err != nil {
			return err
		}
		m.emit("peer_request", map[string]any{"id": reqID, "status": "approved_once", "channel_id": ch.ID})
		oneShot := ""
		if len(slugs) > 0 {
			oneShot = slugs[0]
		}
		go func() {
			_ = m.RunPeerTurn(m.ctx, srv, ch, store.PeerMessage{}, oneShot, "Your owner approved sharing "+oneShot+" once to answer: "+req.Question)
		}()
		return nil

	case "allow_user", "allow_channel", "allow_server":
		scopeType, scopeID := "server", ""
		status := "approved_server"
		switch in.Action {
		case "allow_user":
			if ch.Kind != "dm" || ch.PeerMemberID == "" {
				return errors.New("allow_user is only valid for direct chats")
			}
			scopeType, scopeID, status = "user", ch.PeerMemberID, "approved_user"
		case "allow_channel":
			scopeType, scopeID, status = "channel", ch.RemoteID, "approved_channel"
		}
		if len(slugs) == 0 {
			return errors.New("at least one wiki page must be selected")
		}
		for _, sl := range slugs {
			if _, err := m.store.CreatePeerGrant(ctx, store.PeerGrant{
				ServerID: srv.ID, ScopeType: scopeType, ScopeID: scopeID, WikiSlug: sl,
			}); err != nil {
				return err
			}
		}
		if err := m.store.ResolvePeerRequest(ctx, reqID, status, strings.Join(slugs, ",")); err != nil {
			return err
		}
		m.emit("peer_request", map[string]any{"id": reqID, "status": status, "channel_id": ch.ID})
		m.emit("peer_grants", map[string]any{"server_id": srv.ID})
		go func() {
			_ = m.RunPeerTurn(m.ctx, srv, ch, store.PeerMessage{}, "", "Your owner granted access to "+strings.Join(slugs, ", ")+". Please now answer: "+req.Question)
		}()
		return nil

	default:
		return errors.New("unknown action: " + in.Action)
	}
}

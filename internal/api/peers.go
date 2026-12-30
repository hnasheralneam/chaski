package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"chaski/internal/config"
	"chaski/internal/peer"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/hnasheralneam/chaski-relay/proto"
)

func (s *Server) registerPeerRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/peers/servers", s.handlePeerListServers)
	mux.HandleFunc("POST /api/peers/servers/join", s.handlePeerJoinServer)
	mux.HandleFunc("POST /api/peers/servers/rejoin-managed", s.handlePeerRejoinManaged)
	mux.HandleFunc("PATCH /api/peers/servers/{id}", s.handlePeerUpdateServer)
	mux.HandleFunc("DELETE /api/peers/servers/{id}", s.handlePeerLeaveServer)
	mux.HandleFunc("GET /api/peers/servers/{id}/channels", s.handlePeerListChannels)
	mux.HandleFunc("POST /api/peers/servers/{id}/channels", s.handlePeerCreateChannel)
	mux.HandleFunc("GET /api/peers/channels/{id}/messages", s.handlePeerListMessages)
	mux.HandleFunc("POST /api/peers/channels/{id}/messages", s.handlePeerSendMessage)
	mux.HandleFunc("POST /api/peers/channels/{id}/credential", s.handlePeerSendCredential)
	mux.HandleFunc("POST /api/peers/channels/{id}/messages/{msgID}/credential/save", s.handlePeerSaveCredential)
	mux.HandleFunc("POST /api/peers/channels/{id}/read", s.handlePeerMarkRead)
	mux.HandleFunc("POST /api/peers/channels/{id}/typing", s.handlePeerTyping)
	mux.HandleFunc("PATCH /api/peers/channels/{id}", s.handlePeerUpdateChannel)
	mux.HandleFunc("DELETE /api/peers/channels/{id}", s.handlePeerDeleteChannel)
	mux.HandleFunc("POST /api/peers/servers/{id}/attachments", s.handlePeerUploadAttachment)
	mux.HandleFunc("GET /api/peers/servers/{id}/attachments/{attID}", s.handlePeerDownloadAttachment)
	mux.HandleFunc("GET /api/peers/grants", s.handlePeerListGrants)
	mux.HandleFunc("POST /api/peers/grants", s.handlePeerCreateGrant)
	mux.HandleFunc("DELETE /api/peers/grants/{id}", s.handlePeerRevokeGrant)
	mux.HandleFunc("GET /api/peers/requests", s.handlePeerListRequests)
	mux.HandleFunc("POST /api/peers/requests/{id}/resolve", s.handlePeerResolveRequest)
}

func (s *Server) handlePeerListServers(w http.ResponseWriter, r *http.Request) {
	servers, err := s.store.ListPeerServers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	id := ""
	if s.peers != nil {
		id = s.peers.IdentityID()
	}
	totalUnread, _ := s.store.TotalPeerUnread(r.Context())
	managedChatURL := ""
	if s.team != nil {
		if raw := s.team.Info().ChatURL; raw != "" {
			if norm, _, err := proto.ParseInviteURI(raw); err == nil {
				managedChatURL = norm
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"identity_id":      id,
		"servers":          servers,
		"total_unread":     totalUnread,
		"managed_chat_url": managedChatURL,
	})
}

func (s *Server) handlePeerRejoinManaged(w http.ResponseWriter, r *http.Request) {
	if s.peers == nil || s.team == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("team chat is unavailable"))
		return
	}
	info := s.team.Info()
	if info.ChatURL == "" {
		writeErr(w, http.StatusNotFound, errors.New("no team chat server is configured"))
		return
	}
	srv, err := s.peers.RejoinManaged(r.Context(), info.ChatURL, cmp.Or(info.DisplayName, info.Username), s.team.ChatInvite)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, srv)
}

func (s *Server) handlePeerJoinServer(w http.ResponseWriter, r *http.Request) {
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	var req struct {
		InviteURL   string `json:"invite_url"`
		DisplayName string `json:"display_name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	srv, err := s.peers.JoinServer(r.Context(), req.InviteURL, req.DisplayName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, srv)
}

func (s *Server) handlePeerUpdateServer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Name              *string `json:"name"`
		Mode              *string `json:"mode"`
		DefaultActivation *string `json:"default_activation"`
		ModelAlias        *string `json:"model_alias"`
		Enabled           *bool   `json:"enabled"`
		DailyTurnLimit    *int    `json:"daily_turn_limit"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Mode != nil && *req.Mode != "inbox_only" && *req.Mode != "auto_reply" {
		writeErr(w, http.StatusBadRequest, errors.New("mode must be inbox_only or auto_reply"))
		return
	}
	if req.DefaultActivation != nil && *req.DefaultActivation != "mention_only" && *req.DefaultActivation != "always" {
		writeErr(w, http.StatusBadRequest, errors.New("default_activation must be mention_only or always"))
		return
	}
	if req.DailyTurnLimit != nil && *req.DailyTurnLimit < 0 {
		writeErr(w, http.StatusBadRequest, errors.New("daily_turn_limit must be non-negative"))
		return
	}
	patch := store.PeerServerPatch{
		Name: req.Name, Mode: req.Mode, DefaultActivation: req.DefaultActivation,
		ModelAlias: req.ModelAlias, Enabled: req.Enabled, DailyTurnLimit: req.DailyTurnLimit,
	}
	var (
		srv store.PeerServer
		err error
	)
	if s.peers != nil {
		srv, err = s.peers.UpdateServer(r.Context(), id, patch)
	} else {
		srv, err = s.store.UpdatePeerServer(r.Context(), id, patch)
	}
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, srv)
}

func (s *Server) handlePeerLeaveServer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var err error
	if s.peers != nil {
		err = s.peers.LeaveServer(r.Context(), id)
	} else {
		err = s.store.DeletePeerServer(r.Context(), id)
	}
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePeerListChannels(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	channels, err := s.store.ListPeerChannels(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var members any = []any{}
	if s.peers != nil {
		if m := s.peers.Members(id); m != nil {
			members = m
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels, "members": members})
}

func (s *Server) handlePeerCreateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	var req struct {
		Kind         string `json:"kind"` // "channel" | "dm"
		Name         string `json:"name"`
		PeerMemberID string `json:"peer_member_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var (
		ch  store.PeerChannel
		err error
	)
	if req.Kind == "dm" {
		ch, err = s.peers.OpenDM(r.Context(), id, req.PeerMemberID)
	} else {
		ch, err = s.peers.CreateChannel(r.Context(), id, req.Name)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

type peerMessageView struct {
	store.PeerMessage
	Credential *peer.CredentialSummary `json:"credential,omitempty"`
}

func (s *Server) savedCredentialNames() map[string]bool {
	names := map[string]bool{}
	for _, c := range s.cfg.Credentials() {
		names[c.Name] = true
	}
	return names
}

func (s *Server) handlePeerListMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ch, err := s.store.GetPeerChannel(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	source, _ := strconv.ParseInt(r.URL.Query().Get("source"), 10, 64)
	msgs, err := s.store.ListPeerMessagesWithSource(r.Context(), id, 150, source)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	srv, srvErr := s.store.GetPeerServer(r.Context(), ch.ServerID)
	savedNames := s.savedCredentialNames()
	views := make([]peerMessageView, len(msgs))
	for i, msg := range msgs {
		v := peerMessageView{PeerMessage: msg}
		if peer.IsCredentialBody(msg.Body) {
			v.Body = ""
			if s.peers != nil && srvErr == nil {
				v.Credential = s.peers.SummarizeCredentialMessage(srv, msg.Body, savedNames)
			} else {
				v.Credential = &peer.CredentialSummary{CanDecrypt: false}
			}
		}
		views[i] = v
	}
	grants, err := s.store.EffectivePeerGrants(r.Context(), ch)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if grants == nil {
		grants = []string{}
	}
	reqs, err := s.store.ListPeerRequests(r.Context(), &id, true)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"channel":          ch,
		"messages":         views,
		"effective_grants": grants,
		"pending_requests": reqs,
	})
}

func (s *Server) handlePeerSendCredential(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	var req struct {
		Name   string                   `json:"name"`
		Note   string                   `json:"note"`
		Fields []config.CredentialField `json:"fields"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid credential request body"))
		return
	}
	if err := s.peers.SendCredentialCard(r.Context(), id, peer.CredentialPayload{
		Name:   req.Name,
		Note:   req.Note,
		Fields: req.Fields,
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePeerSaveCredential(w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathID(w, r)
	if !ok {
		return
	}
	msgID, err := uuid.Parse(r.PathValue("msgID"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid message id"))
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	ch, err := s.store.GetPeerChannel(r.Context(), channelID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	srv, err := s.store.GetPeerServer(r.Context(), ch.ServerID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	msg, err := s.store.GetPeerMessage(r.Context(), channelID, msgID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	payload, err := s.peers.DecryptCredentialMessage(srv, msg.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	saveName := strings.TrimSpace(req.Name)
	if saveName == "" {
		saveName = payload.Name
	}
	if err := s.cfg.SaveCredential(saveName, payload.Fields); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": saveName})
}

func (s *Server) handlePeerSendMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	var req struct {
		Body        string                 `json:"body"`
		Mode        string                 `json:"mode"` // "human" (default) | "agent"
		Attachments []store.PeerAttachment `json:"attachments,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" && len(req.Attachments) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("message body or attachment is required"))
		return
	}
	if req.Mode == "agent" {
		if err := s.peers.InstructAgent(r.Context(), id, body); err != nil {
			if strings.Contains(err.Error(), "no rows in result set") {
				writeErr(w, http.StatusNotFound, errors.New("channel not found"))
				return
			}
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeOK(w)
		return
	}
	if err := s.peers.SendHumanMessage(r.Context(), id, body, req.Attachments...); err != nil {
		if strings.Contains(err.Error(), "no rows in result set") {
			writeErr(w, http.StatusNotFound, errors.New("channel not found"))
			return
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if ch, err := s.store.GetPeerChannel(r.Context(), id); err == nil {
		if srv, err := s.store.GetPeerServer(r.Context(), ch.ServerID); err == nil && srv.Status != "connected" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": true})
			return
		}
	}
	writeOK(w)
}

func (s *Server) handlePeerMarkRead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Seq int64 `json:"seq"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid JSON body"))
		return
	}
	if s.peers != nil {
		if err := s.peers.MarkChannelRead(r.Context(), id, req.Seq); err != nil {
			writeStoreErr(w, err)
			return
		}
	} else if err := s.store.UpdatePeerChannel(r.Context(), id, nil, true); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePeerTyping(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeOK(w)
		return
	}
	var req struct {
		Active bool `json:"active"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid JSON body"))
		return
	}
	_ = s.peers.SendTyping(r.Context(), id, "human", req.Active)
	writeOK(w)
}

func (s *Server) handlePeerUploadAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, (10<<20)+64*1024)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid multipart upload"))
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("file field required"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (10<<20)+1))
	if err != nil || len(data) > 10<<20 {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("file exceeds 10 MiB limit"))
		return
	}
	if len(data) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("file is empty"))
		return
	}
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	att, err := s.peers.UploadAttachment(r.Context(), id, hdr.Filename, ct, data)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func (s *Server) handlePeerDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	data, ct, disp, err := s.peers.DownloadAttachment(r.Context(), id, r.PathValue("attID"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writePeerAttachment(w, ct, disp, data)
}

// peerAttachmentTypes are the only content types safe to display inline in the browser. A peer chooses the file and
// its type: an HTML or SVG document opened under Chaski's origin would run with the user's session.
var peerAttachmentTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/avif": true,
}

// writePeerAttachment sends an attachment with headers that keep a peer-supplied file from becoming a document on
// Chaski's origin. Safe raster images remain inline; everything else is a download with an inert content type.
func writePeerAttachment(w http.ResponseWriter, contentType, disposition string, data []byte) {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	safe := peerAttachmentTypes[ct]
	name := "download"
	if _, params, err := mime.ParseMediaType(disposition); err == nil {
		if f := params["filename"]; f != "" {
			name = f
		}
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "download"
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if safe {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", cmp.Or(mime.FormatMediaType("inline", map[string]string{"filename": name}), "inline"))
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", cmp.Or(mime.FormatMediaType("attachment", map[string]string{"filename": name}), "attachment"))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handlePeerUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Activation *string `json:"activation"`
		MarkSeen   bool    `json:"mark_seen"`
		Name       *string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Activation != nil {
		switch *req.Activation {
		case "inherit", "mention_only", "always", "muted":
		default:
			writeErr(w, http.StatusBadRequest, errors.New("activation must be inherit, mention_only, always, or muted"))
			return
		}
	}
	if req.Name != nil {
		if s.peers == nil {
			writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
			return
		}
		if err := s.peers.RenameChannel(r.Context(), id, *req.Name); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if req.Activation != nil || req.MarkSeen {
		if err := s.store.UpdatePeerChannel(r.Context(), id, req.Activation, req.MarkSeen); err != nil {
			writeStoreErr(w, err)
			return
		}
	}
	writeOK(w)
}

func (s *Server) handlePeerDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	if err := s.peers.DeleteChannel(r.Context(), id); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePeerListGrants(w http.ResponseWriter, r *http.Request) {
	var serverID *uuid.UUID
	if raw := r.URL.Query().Get("server_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		serverID = &id
	}
	slug := strings.TrimSpace(r.URL.Query().Get("slug"))
	grants, err := s.store.ListPeerGrants(r.Context(), serverID, slug)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (s *Server) handlePeerCreateGrant(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServerID  uuid.UUID `json:"server_id"`
		ScopeType string    `json:"scope_type"`
		ScopeID   string    `json:"scope_id"`
		WikiSlug  string    `json:"wiki_slug"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	g, err := s.store.CreatePeerGrant(r.Context(), store.PeerGrant{
		ServerID: req.ServerID, ScopeType: req.ScopeType, ScopeID: req.ScopeID, WikiSlug: req.WikiSlug,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handlePeerRevokeGrant(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.RevokePeerGrant(r.Context(), id); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeOK(w)
}

func (s *Server) handlePeerListRequests(w http.ResponseWriter, r *http.Request) {
	var chID *uuid.UUID
	if raw := r.URL.Query().Get("channel_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		chID = &id
	}
	pendingOnly := r.URL.Query().Get("all") != "1"
	reqs, err := s.store.ListPeerRequests(r.Context(), chID, pendingOnly)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": reqs})
}

func (s *Server) handlePeerResolveRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.peers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("peer service is unavailable"))
		return
	}
	var in peer.ResolveInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.peers.ResolveRequest(r.Context(), id, in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeOK(w)
}

package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type PeerServer struct {
	ID                uuid.UUID `json:"id"`
	Name              string    `json:"name"`
	URL               string    `json:"url"`
	Fingerprint       string    `json:"fingerprint"`
	MemberID          string    `json:"member_id"`
	DisplayName       string    `json:"display_name"`
	Mode              string    `json:"mode"`               // "inbox_only" | "auto_reply"
	DefaultActivation string    `json:"default_activation"` // "mention_only" | "always"
	ModelAlias        string    `json:"model_alias"`
	Enabled           bool      `json:"enabled"`
	DailyTurnLimit    int       `json:"daily_turn_limit"`
	Status            string    `json:"status"`
	LastError         string    `json:"last_error,omitempty"`
	UnreadCount       int       `json:"unread_count"`
	PendingRequests   int       `json:"pending_requests"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type PeerChannel struct {
	ID              uuid.UUID `json:"id"`
	ServerID        uuid.UUID `json:"server_id"`
	RemoteID        string    `json:"remote_id"`
	Kind            string    `json:"kind"` // "channel" | "dm"
	Name            string    `json:"name"`
	RoleScope       string    `json:"role_scope,omitempty"`
	PeerMemberID    string    `json:"peer_member_id,omitempty"`
	PeerName        string    `json:"peer_name,omitempty"`
	Activation      string    `json:"activation"` // "inherit" | "mention_only" | "always" | "muted"
	LastSeq         int64     `json:"last_seq"`
	SeenSeq         int64     `json:"seen_seq"`
	UnreadCount     int       `json:"unread_count"`
	ContextEpoch    int       `json:"context_epoch"`
	PendingRequests int       `json:"pending_requests"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type PeerAttachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

type PeerMessage struct {
	ID           uuid.UUID        `json:"id"`
	ChannelID    uuid.UUID        `json:"channel_id"`
	RemoteSeq    int64            `json:"remote_seq"`
	SenderID     string           `json:"sender_id"`
	SenderName   string           `json:"sender_name"`
	SenderType   string           `json:"sender_type"` // "human" | "agent"
	IsSelf       bool             `json:"is_self"`
	Body         string           `json:"body"`
	Attachments  []PeerAttachment `json:"attachments,omitempty"`
	HopCount     int              `json:"hop_count"`
	ContextEpoch int              `json:"context_epoch"`
	CreatedAt    time.Time        `json:"created_at"`
}

func (s *Store) CreatePeerServer(ctx context.Context, srv PeerServer) (PeerServer, error) {
	if srv.Mode == "" {
		srv.Mode = "auto_reply"
	}
	if srv.DefaultActivation == "" {
		srv.DefaultActivation = "mention_only"
	}
	if srv.ModelAlias == "" {
		srv.ModelAlias = "fast"
	}
	if srv.DailyTurnLimit < 0 {
		srv.DailyTurnLimit = 0
	}
	if srv.Status == "" {
		srv.Status = "connecting"
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO peer_servers(name, url, fingerprint, member_id, display_name, mode, default_activation, model_alias, enabled, daily_turn_limit, status)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, created_at, updated_at`,
		srv.Name, srv.URL, srv.Fingerprint, srv.MemberID, srv.DisplayName, srv.Mode,
		srv.DefaultActivation, srv.ModelAlias, srv.Enabled, srv.DailyTurnLimit, srv.Status,
	).Scan(&srv.ID, &srv.CreatedAt, &srv.UpdatedAt)
	return srv, err
}

func (s *Store) ListPeerServers(ctx context.Context) ([]PeerServer, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT ps.id, ps.name, ps.url, ps.fingerprint, ps.member_id, ps.display_name,
		       ps.mode, ps.default_activation, ps.model_alias, ps.enabled, ps.daily_turn_limit,
		       ps.status, ps.last_error, ps.created_at, ps.updated_at,
		       COALESCE((SELECT COUNT(*) FROM peer_messages m JOIN peer_channels c ON c.id = m.channel_id WHERE c.server_id = ps.id AND m.remote_seq > c.seen_seq AND NOT m.is_self), 0),
		       COALESCE((SELECT COUNT(*) FROM peer_requests r WHERE r.server_id = ps.id AND r.status = 'pending'), 0)
		FROM peer_servers ps
		ORDER BY ps.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeerServer{}
	for rows.Next() {
		var p PeerServer
		if err := rows.Scan(&p.ID, &p.Name, &p.URL, &p.Fingerprint, &p.MemberID, &p.DisplayName,
			&p.Mode, &p.DefaultActivation, &p.ModelAlias, &p.Enabled, &p.DailyTurnLimit,
			&p.Status, &p.LastError, &p.CreatedAt, &p.UpdatedAt, &p.UnreadCount, &p.PendingRequests); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPeerServer(ctx context.Context, id uuid.UUID) (PeerServer, error) {
	var p PeerServer
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, url, fingerprint, member_id, display_name,
		       mode, default_activation, model_alias, enabled, daily_turn_limit,
		       status, last_error, created_at, updated_at
		FROM peer_servers WHERE id = $1`, id).
		Scan(&p.ID, &p.Name, &p.URL, &p.Fingerprint, &p.MemberID, &p.DisplayName,
			&p.Mode, &p.DefaultActivation, &p.ModelAlias, &p.Enabled, &p.DailyTurnLimit,
			&p.Status, &p.LastError, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

type PeerServerPatch struct {
	Name              *string
	Mode              *string
	DefaultActivation *string
	ModelAlias        *string
	Enabled           *bool
	DailyTurnLimit    *int
}

func (s *Store) UpdatePeerServer(ctx context.Context, id uuid.UUID, patch PeerServerPatch) (PeerServer, error) {
	var dailyTurnLimit *int
	if patch.DailyTurnLimit != nil && *patch.DailyTurnLimit >= 0 {
		dailyTurnLimit = patch.DailyTurnLimit
	}
	var p PeerServer
	err := s.pool.QueryRow(ctx, `
		UPDATE peer_servers
		SET name               = COALESCE($2, name),
		    mode               = COALESCE($3, mode),
		    default_activation = COALESCE($4, default_activation),
		    model_alias        = COALESCE($5, model_alias),
		    enabled            = COALESCE($6, enabled),
		    daily_turn_limit   = COALESCE($7, daily_turn_limit),
		    updated_at         = NOW()
		WHERE id = $1
		RETURNING id, name, url, fingerprint, member_id, display_name,
		          mode, default_activation, model_alias, enabled, daily_turn_limit,
		          status, last_error, created_at, updated_at`,
		id, patch.Name, patch.Mode, patch.DefaultActivation, patch.ModelAlias, patch.Enabled, dailyTurnLimit).
		Scan(&p.ID, &p.Name, &p.URL, &p.Fingerprint, &p.MemberID, &p.DisplayName,
			&p.Mode, &p.DefaultActivation, &p.ModelAlias, &p.Enabled, &p.DailyTurnLimit,
			&p.Status, &p.LastError, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (s *Store) FindPeerServerByURLOrFingerprint(ctx context.Context, url, fingerprint string) (PeerServer, bool, error) {
	var p PeerServer
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, url, fingerprint, member_id, display_name,
		       mode, default_activation, model_alias, enabled, daily_turn_limit,
		       status, last_error, created_at, updated_at
		FROM peer_servers
		WHERE url = $1 OR ($2 != '' AND fingerprint = $2)
		ORDER BY created_at ASC LIMIT 1`, url, fingerprint).
		Scan(&p.ID, &p.Name, &p.URL, &p.Fingerprint, &p.MemberID, &p.DisplayName,
			&p.Mode, &p.DefaultActivation, &p.ModelAlias, &p.Enabled, &p.DailyTurnLimit,
			&p.Status, &p.LastError, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PeerServer{}, false, nil
		}
		return PeerServer{}, false, err
	}
	return p, true, nil
}

func (s *Store) UpdatePeerServerIdentity(ctx context.Context, id uuid.UUID, name, memberID, displayName string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE peer_servers
		SET name = CASE WHEN $2 != '' THEN $2 ELSE name END,
		    member_id = CASE WHEN $3 != '' THEN $3 ELSE member_id END,
		    display_name = CASE WHEN $4 != '' THEN $4 ELSE display_name END,
		    updated_at = NOW()
		WHERE id = $1`, id, name, memberID, displayName)
	return err
}

func (s *Store) SetPeerServerStatus(ctx context.Context, id uuid.UUID, status, lastErr string) error {
	_, err := s.pool.Exec(ctx, `UPDATE peer_servers SET status=$2, last_error=$3, updated_at=NOW() WHERE id=$1`, id, status, lastErr)
	return err
}

func (s *Store) DeletePeerServer(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM peer_servers WHERE id = $1`, id)
	return err
}

func (s *Store) UpsertPeerChannel(ctx context.Context, ch PeerChannel) (PeerChannel, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO peer_channels(server_id, remote_id, kind, name, role_scope, peer_member_id, peer_name)
		VALUES($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (server_id, remote_id) DO UPDATE
		SET name = EXCLUDED.name, role_scope = EXCLUDED.role_scope, peer_member_id = EXCLUDED.peer_member_id, peer_name = EXCLUDED.peer_name, updated_at = NOW()
		RETURNING id, activation, last_seq, seen_seq, context_epoch, updated_at`,
		ch.ServerID, ch.RemoteID, ch.Kind, ch.Name, ch.RoleScope, ch.PeerMemberID, ch.PeerName,
	).Scan(&ch.ID, &ch.Activation, &ch.LastSeq, &ch.SeenSeq, &ch.ContextEpoch, &ch.UpdatedAt)
	return ch, err
}

// PrunePeerChannels removes channels for a server whose remote_id is no longer in keepRemoteIDs.
func (s *Store) PrunePeerChannels(ctx context.Context, serverID uuid.UUID, keepRemoteIDs []string) error {
	keep := append([]string{}, keepRemoteIDs...) // NULL would match nothing
	_, err := s.pool.Exec(ctx, `DELETE FROM peer_channels WHERE server_id = $1 AND NOT (remote_id = ANY($2))`, serverID, keep)
	return err
}

func (s *Store) ListPeerChannels(ctx context.Context, serverID uuid.UUID) ([]PeerChannel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.server_id, c.remote_id, c.kind, c.name, c.role_scope, c.peer_member_id, c.peer_name,
		       c.activation, c.last_seq, c.seen_seq, c.context_epoch, c.updated_at,
		       COALESCE((SELECT COUNT(*) FROM peer_requests r WHERE r.channel_id = c.id AND r.status = 'pending'), 0),
		       COALESCE((SELECT COUNT(*) FROM peer_messages m WHERE m.channel_id = c.id AND m.remote_seq > c.seen_seq AND NOT m.is_self), 0)
		FROM peer_channels c
		WHERE c.server_id = $1
		ORDER BY c.kind ASC, c.name ASC`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeerChannel{}
	for rows.Next() {
		var c PeerChannel
		if err := rows.Scan(&c.ID, &c.ServerID, &c.RemoteID, &c.Kind, &c.Name, &c.RoleScope, &c.PeerMemberID, &c.PeerName,
			&c.Activation, &c.LastSeq, &c.SeenSeq, &c.ContextEpoch, &c.UpdatedAt, &c.PendingRequests, &c.UnreadCount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) TotalPeerUnread(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(COUNT(*), 0)
		FROM peer_messages m
		JOIN peer_channels c ON c.id = m.channel_id
		WHERE m.remote_seq > c.seen_seq AND NOT m.is_self`).Scan(&n)
	return n, err
}

func (s *Store) GetPeerChannel(ctx context.Context, id uuid.UUID) (PeerChannel, error) {
	var c PeerChannel
	err := s.pool.QueryRow(ctx, `
		SELECT id, server_id, remote_id, kind, name, role_scope, peer_member_id, peer_name,
		       activation, last_seq, seen_seq, context_epoch, updated_at
		FROM peer_channels WHERE id = $1`, id).
		Scan(&c.ID, &c.ServerID, &c.RemoteID, &c.Kind, &c.Name, &c.RoleScope, &c.PeerMemberID, &c.PeerName,
			&c.Activation, &c.LastSeq, &c.SeenSeq, &c.ContextEpoch, &c.UpdatedAt)
	return c, err
}

func (s *Store) GetPeerChannelByRemote(ctx context.Context, serverID uuid.UUID, remoteID string) (PeerChannel, error) {
	var c PeerChannel
	err := s.pool.QueryRow(ctx, `
		SELECT id, server_id, remote_id, kind, name, role_scope, peer_member_id, peer_name,
		       activation, last_seq, seen_seq, context_epoch, updated_at
		FROM peer_channels WHERE server_id = $1 AND remote_id = $2`, serverID, remoteID).
		Scan(&c.ID, &c.ServerID, &c.RemoteID, &c.Kind, &c.Name, &c.RoleScope, &c.PeerMemberID, &c.PeerName,
			&c.Activation, &c.LastSeq, &c.SeenSeq, &c.ContextEpoch, &c.UpdatedAt)
	return c, err
}

// MarkPeerChannelSeen advances seen_seq up to seq (or last_seq when seq <= 0) and reports whether seen_seq changed.
func (s *Store) MarkPeerChannelSeen(ctx context.Context, id uuid.UUID, seq int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE peer_channels
		SET seen_seq = GREATEST(seen_seq, CASE WHEN $2 > 0 THEN $2 ELSE last_seq END)
		WHERE id = $1 AND seen_seq < CASE WHEN $2 > 0 THEN $2 ELSE last_seq END`, id, seq)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) UpdatePeerChannel(ctx context.Context, id uuid.UUID, activation *string, markSeen bool) error {
	if activation != nil {
		if _, err := s.pool.Exec(ctx, `UPDATE peer_channels SET activation=$2, updated_at=NOW() WHERE id=$1`, id, *activation); err != nil {
			return err
		}
	}
	if markSeen {
		if _, err := s.pool.Exec(ctx, `UPDATE peer_channels SET seen_seq = GREATEST(seen_seq, last_seq) WHERE id=$1`, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) InsertPeerMessage(ctx context.Context, m PeerMessage) (PeerMessage, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PeerMessage{}, false, err
	}
	defer tx.Rollback(ctx)

	var epoch int
	if err := tx.QueryRow(ctx, `SELECT context_epoch FROM peer_channels WHERE id = $1 FOR UPDATE`, m.ChannelID).Scan(&epoch); err != nil {
		return PeerMessage{}, false, err
	}
	attJSON := []byte("[]")
	if len(m.Attachments) > 0 {
		if b, err := json.Marshal(m.Attachments); err == nil {
			attJSON = b
		}
	}
	m.ContextEpoch = epoch
	err = tx.QueryRow(ctx, `
		INSERT INTO peer_messages(channel_id, remote_seq, sender_id, sender_name, sender_type, is_self, body, attachments_json, hop_count, context_epoch, created_at)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (channel_id, remote_seq) DO NOTHING
		RETURNING id`,
		m.ChannelID, m.RemoteSeq, m.SenderID, m.SenderName, m.SenderType, m.IsSelf,
		cleanText(m.Body), attJSON, m.HopCount, m.ContextEpoch, m.CreatedAt,
	).Scan(&m.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return m, false, nil
		}
		return PeerMessage{}, false, err
	}
	seenBump := int64(0)
	if m.IsSelf {
		seenBump = m.RemoteSeq
	}
	if _, err := tx.Exec(ctx, `
		UPDATE peer_channels
		SET last_seq = CASE WHEN $2 = last_seq + 1 THEN $2 ELSE last_seq END,
		    seen_seq = GREATEST(seen_seq, $3),
		    updated_at = NOW()
		WHERE id = $1`, m.ChannelID, m.RemoteSeq, seenBump); err != nil {
		return PeerMessage{}, false, err
	}
	return m, true, tx.Commit(ctx)
}

// AdvancePeerChannelLastSeq moves last_seq forward to seq once backfill has completed up to seq.
func (s *Store) AdvancePeerChannelLastSeq(ctx context.Context, channelID uuid.UUID, seq int64) error {
	if seq <= 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE peer_channels
		SET last_seq = GREATEST(last_seq, $2), updated_at = NOW()
		WHERE id = $1 AND last_seq < $2`, channelID, seq)
	return err
}

func (s *Store) GetPeerMessage(ctx context.Context, channelID, msgID uuid.UUID) (PeerMessage, error) {
	var m PeerMessage
	var attRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, channel_id, remote_seq, sender_id, sender_name, sender_type, is_self, body, attachments_json, hop_count, context_epoch, created_at
		FROM peer_messages WHERE channel_id = $1 AND id = $2`, channelID, msgID).
		Scan(&m.ID, &m.ChannelID, &m.RemoteSeq, &m.SenderID, &m.SenderName, &m.SenderType, &m.IsSelf, &m.Body, &attRaw, &m.HopCount, &m.ContextEpoch, &m.CreatedAt)
	if err != nil {
		return PeerMessage{}, err
	}
	if len(attRaw) > 2 {
		_ = json.Unmarshal(attRaw, &m.Attachments)
	}
	return m, nil
}

func (s *Store) ListPeerMessages(ctx context.Context, channelID uuid.UUID, limit int) ([]PeerMessage, error) {
	return s.ListPeerMessagesWithSource(ctx, channelID, limit, 0)
}

// ListPeerMessagesWithSource includes an older linked message from the same channel.
func (s *Store) ListPeerMessagesWithSource(ctx context.Context, channelID uuid.UUID, limit int, source int64) ([]PeerMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		WITH recent AS (
			SELECT * FROM peer_messages WHERE channel_id = $1 ORDER BY remote_seq DESC LIMIT $2
		)
		SELECT id, channel_id, remote_seq, sender_id, sender_name, sender_type, is_self, body, attachments_json, hop_count, context_epoch, created_at
		FROM (
			SELECT * FROM recent
			UNION ALL
			SELECT * FROM peer_messages WHERE channel_id = $1 AND remote_seq = $3 AND $3 > 0
				AND NOT EXISTS (SELECT 1 FROM recent WHERE remote_seq = $3)
		) sub
		ORDER BY remote_seq ASC`, channelID, limit, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeerMessage{}
	for rows.Next() {
		var m PeerMessage
		var attRaw []byte
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.RemoteSeq, &m.SenderID, &m.SenderName, &m.SenderType, &m.IsSelf, &m.Body, &attRaw, &m.HopCount, &m.ContextEpoch, &m.CreatedAt); err != nil {
			return nil, err
		}
		if len(attRaw) > 2 {
			_ = json.Unmarshal(attRaw, &m.Attachments)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListPeerMessagesForEpoch returns only messages since the channel's current context_epoch.
func (s *Store) ListPeerMessagesForEpoch(ctx context.Context, channelID uuid.UUID, epoch, limit int) ([]PeerMessage, error) {
	if limit <= 0 || limit > 60 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, channel_id, remote_seq, sender_id, sender_name, sender_type, is_self, body, hop_count, context_epoch, created_at
		FROM (
			SELECT * FROM peer_messages WHERE channel_id = $1 AND context_epoch >= $2 ORDER BY remote_seq DESC LIMIT $3
		) sub
		ORDER BY remote_seq ASC`, channelID, epoch, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeerMessage{}
	for rows.Next() {
		var m PeerMessage
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.RemoteSeq, &m.SenderID, &m.SenderName, &m.SenderType, &m.IsSelf, &m.Body, &m.HopCount, &m.ContextEpoch, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CountServerAgentTurnsToday(ctx context.Context, serverID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM peer_messages m
		JOIN peer_channels c ON c.id = m.channel_id
		WHERE c.server_id = $1 AND m.is_self = TRUE AND m.sender_type = 'agent'
		  AND m.created_at >= NOW() - INTERVAL '24 hours'`, serverID).Scan(&n)
	return n, err
}

package store

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type PeerGrant struct {
	ID         uuid.UUID `json:"id"`
	ServerID   uuid.UUID `json:"server_id"`
	ServerName string    `json:"server_name,omitempty"`
	ScopeType  string    `json:"scope_type"` // "server" | "channel" | "user"
	ScopeID    string    `json:"scope_id"`
	ScopeLabel string    `json:"scope_label,omitempty"`
	WikiSlug   string    `json:"wiki_slug"`
	CreatedAt  time.Time `json:"created_at"`
}

type PeerRequest struct {
	ID             uuid.UUID  `json:"id"`
	ServerID       uuid.UUID  `json:"server_id"`
	ServerName     string     `json:"server_name,omitempty"`
	ChannelID      uuid.UUID  `json:"channel_id"`
	ChannelName    string     `json:"channel_name,omitempty"`
	ChannelKind    string     `json:"channel_kind,omitempty"`
	RequesterID    string     `json:"requester_id"`
	RequesterName  string     `json:"requester_name"`
	RequesterType  string     `json:"requester_type"`
	Question       string     `json:"question"`
	Reason         string     `json:"reason,omitempty"`
	CandidateSlugs []string   `json:"candidate_slugs"`
	DraftAnswer    string     `json:"draft_answer,omitempty"`
	Status         string     `json:"status"`
	ResolutionNote string     `json:"resolution_note,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
}

// CreatePeerGrant records an ongoing wiki sharing grant. wiki/user (auto-memory) is hard-blocked.
func (s *Store) CreatePeerGrant(ctx context.Context, g PeerGrant) (PeerGrant, error) {
	slug := strings.TrimSpace(g.WikiSlug)
	if slug == "" {
		return PeerGrant{}, errors.New("wiki slug is required")
	}
	if slug == "user" {
		return PeerGrant{}, errors.New("wiki/user (auto-memory) cannot receive ongoing external grants")
	}
	switch g.ScopeType {
	case "server":
		g.ScopeID = ""
	case "channel", "user":
		if strings.TrimSpace(g.ScopeID) == "" {
			return PeerGrant{}, errors.New("scope_id is required for channel and user grants")
		}
	default:
		return PeerGrant{}, errors.New("scope_type must be server, channel, or user")
	}
	g.WikiSlug = slug
	err := s.pool.QueryRow(ctx, `
		INSERT INTO peer_grants(server_id, scope_type, scope_id, wiki_slug)
		VALUES($1, $2, $3, $4)
		ON CONFLICT (server_id, scope_type, scope_id, wiki_slug) DO UPDATE SET wiki_slug = EXCLUDED.wiki_slug
		RETURNING id, created_at`,
		g.ServerID, g.ScopeType, g.ScopeID, g.WikiSlug,
	).Scan(&g.ID, &g.CreatedAt)
	return g, err
}

// EffectivePeerGrants returns the sorted list of wiki slugs allowed in a given channel.
// Lowest-common-denominator rule: DMs get (server U user); multi-person channels get (server U channel) ONLY.
func (s *Store) EffectivePeerGrants(ctx context.Context, ch PeerChannel) ([]string, error) {
	var rows interface {
		Next() bool
		Scan(...any) error
		Close()
		Err() error
	}
	var err error
	if ch.Kind == "dm" {
		rows, err = s.pool.Query(ctx, `
			SELECT DISTINCT wiki_slug FROM peer_grants
			WHERE server_id = $1 AND wiki_slug != 'user'
			  AND (scope_type = 'server' OR (scope_type = 'user' AND scope_id = $2))`,
			ch.ServerID, ch.PeerMemberID)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT DISTINCT wiki_slug FROM peer_grants
			WHERE server_id = $1 AND wiki_slug != 'user'
			  AND (scope_type = 'server' OR (scope_type = 'channel' AND scope_id = $2))`,
			ch.ServerID, ch.RemoteID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var slugs []string
	for rows.Next() {
		var sl string
		if err := rows.Scan(&sl); err != nil {
			return nil, err
		}
		slugs = append(slugs, sl)
	}
	sort.Strings(slugs)
	return slugs, rows.Err()
}

func (s *Store) HasPeerGrantsForSlug(ctx context.Context, slug string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM peer_grants WHERE wiki_slug = $1)`, slug).Scan(&exists)
	return exists, err
}

func (s *Store) ListPeerGrants(ctx context.Context, serverID *uuid.UUID, slug string) ([]PeerGrant, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.server_id, ps.name, g.scope_type, g.scope_id, g.wiki_slug, g.created_at,
		       COALESCE(
		         CASE
		           WHEN g.scope_type = 'server' THEN ps.name
		           WHEN g.scope_type = 'channel' THEN (SELECT c.name FROM peer_channels c WHERE c.server_id = g.server_id AND c.remote_id = g.scope_id LIMIT 1)
		           WHEN g.scope_type = 'user' THEN (SELECT c.peer_name FROM peer_channels c WHERE c.server_id = g.server_id AND c.peer_member_id = g.scope_id LIMIT 1)
		         END, g.scope_id)
		FROM peer_grants g
		JOIN peer_servers ps ON ps.id = g.server_id
		WHERE ($1::uuid IS NULL OR g.server_id = $1)
		  AND ($2 = '' OR g.wiki_slug = $2)
		ORDER BY g.created_at DESC`, serverID, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeerGrant{}
	for rows.Next() {
		var g PeerGrant
		if err := rows.Scan(&g.ID, &g.ServerID, &g.ServerName, &g.ScopeType, &g.ScopeID, &g.WikiSlug, &g.CreatedAt, &g.ScopeLabel); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// RevokePeerGrant deletes the grant and bumps context_epoch on affected channels so revoked content
// is immediately dropped from future peer agent prompts.
func (s *Store) RevokePeerGrant(ctx context.Context, grantID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var serverID uuid.UUID
	var scopeType, scopeID string
	if err := tx.QueryRow(ctx, `DELETE FROM peer_grants WHERE id = $1 RETURNING server_id, scope_type, scope_id`, grantID).
		Scan(&serverID, &scopeType, &scopeID); err != nil {
		return err
	}
	switch scopeType {
	case "server":
		_, err = tx.Exec(ctx, `UPDATE peer_channels SET context_epoch = context_epoch + 1 WHERE server_id = $1`, serverID)
	case "channel":
		_, err = tx.Exec(ctx, `UPDATE peer_channels SET context_epoch = context_epoch + 1 WHERE server_id = $1 AND remote_id = $2`, serverID, scopeID)
	case "user":
		_, err = tx.Exec(ctx, `UPDATE peer_channels SET context_epoch = context_epoch + 1 WHERE server_id = $1 AND kind = 'dm' AND peer_member_id = $2`, serverID, scopeID)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) CreatePeerRequest(ctx context.Context, r PeerRequest) (PeerRequest, error) {
	if r.CandidateSlugs == nil {
		r.CandidateSlugs = []string{}
	}
	rawSlugs, _ := json.Marshal(r.CandidateSlugs)
	r.Status = "pending"
	err := s.pool.QueryRow(ctx, `
		INSERT INTO peer_requests(server_id, channel_id, requester_id, requester_name, requester_type, question, reason, candidate_slugs, draft_answer, status)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending')
		RETURNING id, created_at`,
		r.ServerID, r.ChannelID, r.RequesterID, r.RequesterName, r.RequesterType,
		cleanText(r.Question), cleanText(r.Reason), rawSlugs, cleanText(r.DraftAnswer),
	).Scan(&r.ID, &r.CreatedAt)
	return r, err
}

func (s *Store) RecentPendingPeerRequest(ctx context.Context, channelID uuid.UUID, within time.Duration) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM peer_requests WHERE channel_id = $1 AND status = 'pending' AND created_at >= $2)`,
		channelID, time.Now().UTC().Add(-within)).Scan(&exists)
	return exists, err
}

func (s *Store) GetPeerRequest(ctx context.Context, id uuid.UUID) (PeerRequest, error) {
	var r PeerRequest
	var rawSlugs []byte
	err := s.pool.QueryRow(ctx, `
		SELECT r.id, r.server_id, ps.name, r.channel_id, c.name, c.kind,
		       r.requester_id, r.requester_name, r.requester_type, r.question, r.reason,
		       r.candidate_slugs, r.draft_answer, r.status, r.resolution_note, r.created_at, r.resolved_at
		FROM peer_requests r
		JOIN peer_servers ps ON ps.id = r.server_id
		JOIN peer_channels c ON c.id = r.channel_id
		WHERE r.id = $1`, id).
		Scan(&r.ID, &r.ServerID, &r.ServerName, &r.ChannelID, &r.ChannelName, &r.ChannelKind,
			&r.RequesterID, &r.RequesterName, &r.RequesterType, &r.Question, &r.Reason,
			&rawSlugs, &r.DraftAnswer, &r.Status, &r.ResolutionNote, &r.CreatedAt, &r.ResolvedAt)
	if err == nil {
		_ = json.Unmarshal(rawSlugs, &r.CandidateSlugs)
	}
	return r, err
}

func (s *Store) ListPeerRequests(ctx context.Context, channelID *uuid.UUID, pendingOnly bool) ([]PeerRequest, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.server_id, ps.name, r.channel_id, c.name, c.kind,
		       r.requester_id, r.requester_name, r.requester_type, r.question, r.reason,
		       r.candidate_slugs, r.draft_answer, r.status, r.resolution_note, r.created_at, r.resolved_at
		FROM peer_requests r
		JOIN peer_servers ps ON ps.id = r.server_id
		JOIN peer_channels c ON c.id = r.channel_id
		WHERE ($1::uuid IS NULL OR r.channel_id = $1)
		  AND ($2 = FALSE OR r.status = 'pending')
		ORDER BY r.created_at DESC LIMIT 50`, channelID, pendingOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeerRequest{}
	for rows.Next() {
		var r PeerRequest
		var rawSlugs []byte
		if err := rows.Scan(&r.ID, &r.ServerID, &r.ServerName, &r.ChannelID, &r.ChannelName, &r.ChannelKind,
			&r.RequesterID, &r.RequesterName, &r.RequesterType, &r.Question, &r.Reason,
			&rawSlugs, &r.DraftAnswer, &r.Status, &r.ResolutionNote, &r.CreatedAt, &r.ResolvedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawSlugs, &r.CandidateSlugs)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReopenPeerRequest makes a request pending again when what its resolution stands for could not be done.
func (s *Store) ReopenPeerRequest(ctx context.Context, id uuid.UUID, status string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE peer_requests SET status = 'pending', resolution_note = '', resolved_at = NULL
		WHERE id = $1 AND status = $2`, id, status)
	return err
}

func (s *Store) ResolvePeerRequest(ctx context.Context, id uuid.UUID, status, note string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE peer_requests SET status = $2, resolution_note = $3, resolved_at = NOW()
		WHERE id = $1 AND status = 'pending'`, id, status, cleanText(note))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

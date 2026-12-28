package store

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	// ErrSiteNotFound is returned when a site ID does not exist.
	ErrSiteNotFound = errors.New("site not found")
	// siteSlugRe validates URL-safe site identifiers (2-50 chars, lowercase alnum and hyphens).
	siteSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,48}[a-z0-9]$`)
)

// Site describes a static web app or live loopback HTTP server registered in Chaski.
type Site struct {
	ID          string     `json:"id"`
	SessionID   *uuid.UUID `json:"session_id,omitempty"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Kind        string     `json:"kind"` // "static" | "server"
	RootDir     string     `json:"root_dir"`
	Port        int        `json:"port"`
	SPAFallback bool       `json:"spa_fallback"`
	Visibility  string     `json:"visibility"` // "private" | "public"
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// SitePeerGrant grants a Relay server, channel, or DM user view or edit access to a site.
type SitePeerGrant struct {
	ID         uuid.UUID `json:"id"`
	SiteID     string    `json:"site_id"`
	ServerID   uuid.UUID `json:"server_id"`
	ServerName string    `json:"server_name,omitempty"`
	ScopeType  string    `json:"scope_type"` // "server" | "channel" | "user"
	ScopeID    string    `json:"scope_id"`
	Mode       string    `json:"mode"` // "view" | "edit"
	CreatedAt  time.Time `json:"created_at"`
}

// ValidateSiteID checks that id is a valid URL-safe site slug.
func ValidateSiteID(id string) bool {
	return siteSlugRe.MatchString(id)
}

func (s *Store) UpsertSite(ctx context.Context, site Site) (Site, error) {
	site.ID = strings.TrimSpace(strings.ToLower(site.ID))
	if !ValidateSiteID(site.ID) {
		return Site{}, errors.New("site id must be 2-50 lowercase letters, digits, or hyphens")
	}
	site.Title = strings.TrimSpace(site.Title)
	if site.Title == "" {
		site.Title = site.ID
	}
	site.Kind = strings.TrimSpace(strings.ToLower(site.Kind))
	if site.Kind != "static" && site.Kind != "server" {
		return Site{}, errors.New("site kind must be static or server")
	}
	site.Visibility = strings.TrimSpace(strings.ToLower(site.Visibility))
	// Publishing again without a visibility keeps the stored one, so an update cannot take a public site offline.
	keepVisibility := site.Visibility == ""
	if keepVisibility {
		site.Visibility = "private"
	}
	if site.Visibility != "private" && site.Visibility != "public" {
		return Site{}, errors.New("site visibility must be private or public")
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sites (id, session_id, title, description, kind, root_dir, port, spa_fallback, visibility, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW(), NOW())
		ON CONFLICT (id) DO UPDATE SET
			session_id   = COALESCE(EXCLUDED.session_id, sites.session_id),
			title        = EXCLUDED.title,
			description  = EXCLUDED.description,
			kind         = EXCLUDED.kind,
			root_dir     = EXCLUDED.root_dir,
			port         = EXCLUDED.port,
			spa_fallback = EXCLUDED.spa_fallback,
			visibility   = CASE WHEN $10 THEN sites.visibility ELSE EXCLUDED.visibility END,
			updated_at   = NOW()
		RETURNING id, session_id, title, description, kind, root_dir, port, spa_fallback, visibility, created_at, updated_at`,
		site.ID, site.SessionID, site.Title, site.Description, site.Kind, site.RootDir, site.Port, site.SPAFallback, site.Visibility, keepVisibility,
	).Scan(
		&site.ID, &site.SessionID, &site.Title, &site.Description, &site.Kind,
		&site.RootDir, &site.Port, &site.SPAFallback, &site.Visibility,
		&site.CreatedAt, &site.UpdatedAt,
	)
	return site, err
}

func (s *Store) GetSite(ctx context.Context, id string) (Site, error) {
	var site Site
	err := s.pool.QueryRow(ctx, `
		SELECT id, session_id, title, description, kind, root_dir, port, spa_fallback, visibility, created_at, updated_at
		FROM sites WHERE id = $1`, id,
	).Scan(
		&site.ID, &site.SessionID, &site.Title, &site.Description, &site.Kind,
		&site.RootDir, &site.Port, &site.SPAFallback, &site.Visibility,
		&site.CreatedAt, &site.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Site{}, ErrSiteNotFound
	}
	return site, err
}

func (s *Store) ListSites(ctx context.Context) ([]Site, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id, title, description, kind, root_dir, port, spa_fallback, visibility, created_at, updated_at
		FROM sites ORDER BY updated_at DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Site, 0)
	for rows.Next() {
		var site Site
		if err := rows.Scan(
			&site.ID, &site.SessionID, &site.Title, &site.Description, &site.Kind,
			&site.RootDir, &site.Port, &site.SPAFallback, &site.Visibility,
			&site.CreatedAt, &site.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, site)
	}
	return out, rows.Err()
}

// UpdateSiteMeta changes how a site is presented. It leaves updated_at alone, which tells when it was last published.
func (s *Store) UpdateSiteMeta(ctx context.Context, id string, title, description, visibility *string, spaFallback *bool) (Site, error) {
	site, err := s.GetSite(ctx, id)
	if err != nil {
		return Site{}, err
	}
	if title != nil && strings.TrimSpace(*title) != "" {
		site.Title = strings.TrimSpace(*title)
	}
	if description != nil {
		site.Description = *description
	}
	if visibility != nil {
		v := strings.TrimSpace(strings.ToLower(*visibility))
		if v != "private" && v != "public" {
			return Site{}, errors.New("site visibility must be private or public")
		}
		site.Visibility = v
	}
	if spaFallback != nil {
		site.SPAFallback = *spaFallback
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE sites SET title = $2, description = $3, visibility = $4, spa_fallback = $5 WHERE id = $1`,
		id, site.Title, site.Description, site.Visibility, site.SPAFallback)
	if err != nil {
		return Site{}, err
	}
	if tag.RowsAffected() == 0 {
		return Site{}, ErrSiteNotFound
	}
	return site, nil
}

func (s *Store) DeleteSite(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sites WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrSiteNotFound
	}
	return nil
}

func (s *Store) UpsertSitePeerGrant(ctx context.Context, g SitePeerGrant) (SitePeerGrant, error) {
	switch g.ScopeType {
	case "server":
		g.ScopeID = ""
	case "channel", "user":
		g.ScopeID = strings.TrimSpace(g.ScopeID)
		if g.ScopeID == "" {
			return SitePeerGrant{}, errors.New("scope_id is required for channel and user grants")
		}
	default:
		return SitePeerGrant{}, errors.New("scope_type must be server, channel, or user")
	}
	g.Mode = strings.TrimSpace(strings.ToLower(g.Mode))
	if g.Mode != "view" && g.Mode != "edit" {
		return SitePeerGrant{}, errors.New("mode must be view or edit")
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO site_peer_grants (site_id, server_id, scope_type, scope_id, mode, created_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (site_id, server_id, scope_type, scope_id)
		DO UPDATE SET mode = EXCLUDED.mode
		RETURNING id, site_id, server_id, scope_type, scope_id, mode, created_at`,
		g.SiteID, g.ServerID, g.ScopeType, g.ScopeID, g.Mode,
	).Scan(&g.ID, &g.SiteID, &g.ServerID, &g.ScopeType, &g.ScopeID, &g.Mode, &g.CreatedAt)
	return g, err
}

func (s *Store) ListSitePeerGrants(ctx context.Context, siteID string) ([]SitePeerGrant, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.site_id, g.server_id, COALESCE(ps.name, ''), g.scope_type, g.scope_id, g.mode, g.created_at
		FROM site_peer_grants g
		LEFT JOIN peer_servers ps ON ps.id = g.server_id
		WHERE g.site_id = $1
		ORDER BY g.created_at DESC`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SitePeerGrant, 0)
	for rows.Next() {
		var g SitePeerGrant
		if err := rows.Scan(&g.ID, &g.SiteID, &g.ServerID, &g.ServerName, &g.ScopeType, &g.ScopeID, &g.Mode, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSitePeerGrant(ctx context.Context, siteID string, grantID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM site_peer_grants WHERE site_id = $1 AND id = $2`, siteID, grantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("site grant not found")
	}
	return nil
}

// EffectivePeerSiteGrants returns all sites granted with edit mode for the given peer channel.
// Follows the same lowest-common-denominator rule as wiki grants:
// DMs receive (server U user); multi-person channels receive (server U channel).
func (s *Store) EffectivePeerSiteGrants(ctx context.Context, ch PeerChannel, mode string) ([]Site, error) {
	var rows pgx.Rows
	var err error
	if ch.Kind == "dm" {
		rows, err = s.pool.Query(ctx, `
			SELECT DISTINCT s.id, s.session_id, s.title, s.description, s.kind, s.root_dir, s.port, s.spa_fallback, s.visibility, s.created_at, s.updated_at
			FROM site_peer_grants g
			JOIN sites s ON s.id = g.site_id
			WHERE g.server_id = $1 AND g.mode = $3
			  AND (g.scope_type = 'server' OR (g.scope_type = 'user' AND g.scope_id = $2))
			ORDER BY s.id ASC`,
			ch.ServerID, ch.PeerMemberID, mode)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT DISTINCT s.id, s.session_id, s.title, s.description, s.kind, s.root_dir, s.port, s.spa_fallback, s.visibility, s.created_at, s.updated_at
			FROM site_peer_grants g
			JOIN sites s ON s.id = g.site_id
			WHERE g.server_id = $1 AND g.mode = $3
			  AND (g.scope_type = 'server' OR (g.scope_type = 'channel' AND g.scope_id = $2))
			ORDER BY s.id ASC`,
			ch.ServerID, ch.RemoteID, mode)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Site, 0)
	for rows.Next() {
		var site Site
		if err := rows.Scan(
			&site.ID, &site.SessionID, &site.Title, &site.Description, &site.Kind,
			&site.RootDir, &site.Port, &site.SPAFallback, &site.Visibility,
			&site.CreatedAt, &site.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, site)
	}
	return out, rows.Err()
}

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrSiteVersionNotFound is returned when a site has no version with the given number.
var ErrSiteVersionNotFound = errors.New("site version not found")

// SiteVersion describes the files of a site as they were at one time.
type SiteVersion struct {
	Number    int       `json:"number"`
	Note      string    `json:"note"`
	FileCount int       `json:"file_count"`
	ByteSize  int64     `json:"byte_size"`
	CreatedAt time.Time `json:"created_at"`
	// Digest is the same for versions with the same files.
	Digest string `json:"-"`
	// Files maps each path to the hash of its content. Only SiteVersion loads it.
	Files map[string]string `json:"-"`
}

// AddSiteVersion saves a version under the next number of its site.
func (s *Store) AddSiteVersion(ctx context.Context, siteID string, v SiteVersion) (SiteVersion, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO site_versions (site_id, number, note, digest, files, file_count, byte_size)
		SELECT $1, COALESCE(max(number), 0) + 1, $2, $3, $4, $5, $6 FROM site_versions WHERE site_id = $1
		RETURNING number, created_at`,
		siteID, cleanText(v.Note), v.Digest, v.Files, v.FileCount, v.ByteSize).Scan(&v.Number, &v.CreatedAt)
	return v, err
}

// ListSiteVersions returns the versions of a site without their files, newest first.
func (s *Store) ListSiteVersions(ctx context.Context, siteID string) ([]SiteVersion, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT number, note, digest, file_count, byte_size, created_at
		FROM site_versions WHERE site_id = $1 ORDER BY number DESC`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SiteVersion, 0)
	for rows.Next() {
		var v SiteVersion
		if err := rows.Scan(&v.Number, &v.Note, &v.Digest, &v.FileCount, &v.ByteSize, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SiteVersion returns one version with its files.
func (s *Store) SiteVersion(ctx context.Context, siteID string, number int) (SiteVersion, error) {
	var v SiteVersion
	err := s.pool.QueryRow(ctx, `
		SELECT number, note, digest, files, file_count, byte_size, created_at
		FROM site_versions WHERE site_id = $1 AND number = $2`, siteID, number,
	).Scan(&v.Number, &v.Note, &v.Digest, &v.Files, &v.FileCount, &v.ByteSize, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return SiteVersion{}, ErrSiteVersionNotFound
	}
	return v, err
}

// PruneSiteVersions deletes all but the newest versions of a site and says whether there were any to delete.
func (s *Store) PruneSiteVersions(ctx context.Context, siteID string, keep int) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM site_versions WHERE site_id = $1 AND number <= (SELECT max(number) FROM site_versions WHERE site_id = $1) - $2`,
		siteID, keep)
	return tag.RowsAffected() > 0, err
}

// SiteVersionFiles returns the hashes of all files that any version of any site has.
func (s *Store) SiteVersionFiles(ctx context.Context) ([]string, error) {
	return queryStrings(ctx, s.pool, `SELECT DISTINCT f.value FROM site_versions v, jsonb_each_text(v.files) f`)
}

// SitesWithoutVersions lists the static sites that were published before versions were kept.
func (s *Store) SitesWithoutVersions(ctx context.Context) ([]string, error) {
	return queryStrings(ctx, s.pool, `
		SELECT id FROM sites WHERE kind = 'static' AND NOT EXISTS (SELECT FROM site_versions v WHERE v.site_id = sites.id)`)
}

// TouchSite marks a site as published now, which makes open previews load it again.
func (s *Store) TouchSite(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sites SET updated_at = NOW() WHERE id = $1`, id)
	return err
}

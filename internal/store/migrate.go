package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrationLock serializes concurrent starts against one database.
const migrationLock = 0x636861736b69

// migrationNames lists the embedded migrations in the order they apply.
func migrationNames() ([]string, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// Migrate applies each unapplied migration file once, in name order, inside a single transaction.
func (s *Store) Migrate(ctx context.Context) error {
	names, err := migrationNames()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return migrate(ctx, tx, names) })
}

func migrate(ctx context.Context, tx pgx.Tx, names []string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(migrationLock)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now(), checksum TEXT)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum TEXT`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT name, COALESCE(checksum, '') FROM schema_migrations`)
	if err != nil {
		return err
	}
	applied := make(map[string]string, len(names))
	for rows.Next() {
		var n, sum string
		if err := rows.Scan(&n, &sum); err != nil {
			rows.Close()
			return err
		}
		applied[n] = sum
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, name := range names {
		sqlBytes, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(sqlBytes)
		checksum := hex.EncodeToString(digest[:])
		if prevSum, ok := applied[name]; ok {
			if prevSum == "" {
				if _, err := tx.Exec(ctx, `UPDATE schema_migrations SET checksum = $1 WHERE name = $2`, checksum, name); err != nil {
					return fmt.Errorf("backfill migration checksum %s: %w", name, err)
				}
			} else if prevSum != checksum {
				return fmt.Errorf("migration %s checksum mismatch: recorded %s, got %s", name, prevSum, checksum)
			}
			continue
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name, checksum) VALUES ($1, $2)`, name, checksum); err != nil {
			return err
		}
	}
	return nil
}

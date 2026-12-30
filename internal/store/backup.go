package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// backupTables lists every table with data, parents before the tables that refer to them.
var backupTables = []string{
	"sessions", "session_events", "session_blobs", "session_tokens", "schedules", "schedule_runs", "push_subscriptions", "app_state",
	"notices", "peer_servers", "peer_channels", "peer_messages", "peer_grants", "peer_requests",
	"sites", "site_peer_grants", "site_versions",
}

// ErrNewerBackup means that a backup has a database layout this version does not know.
var ErrNewerBackup = errors.New("this backup is from a newer version of Chaski; upgrade this one first")

// Dump describes the database part of a backup.
type Dump struct {
	Migrations []string `json:"migrations"`
	// Columns holds the columns of each table, in the order they were written.
	Columns map[string][]string `json:"columns"`
}

// CheckDump says whether this version can restore a dump.
func CheckDump(d Dump) error {
	names, err := migrationNames()
	if err != nil {
		return err
	}
	if len(d.Migrations) == 0 {
		return errors.New("the backup does not describe its database")
	}
	if len(d.Migrations) > len(names) || !slices.Equal(d.Migrations, names[:len(d.Migrations)]) {
		return ErrNewerBackup
	}
	for table := range d.Columns {
		if !slices.Contains(backupTables, table) {
			return fmt.Errorf("the backup has an unknown table %q", table)
		}
	}
	return nil
}

// Dump writes all tables as of one moment, each to the writer that create returns for it.
func (s *Store) Dump(ctx context.Context, create func(table string) (io.Writer, error)) (Dump, error) {
	d := Dump{Columns: map[string][]string{}}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL datestyle = 'ISO, YMD'`); err != nil {
			return err
		}
		var err error
		if d.Migrations, err = queryStrings(ctx, tx, `SELECT name FROM schema_migrations ORDER BY name COLLATE "C"`); err != nil {
			return err
		}
		for _, table := range backupTables {
			cols, err := queryStrings(ctx, tx, `SELECT attname::text FROM pg_attribute
				WHERE attrelid = $1::text::regclass AND attnum > 0 AND NOT attisdropped AND attgenerated = '' ORDER BY attnum`, table)
			if err != nil {
				return err
			}
			w, err := create(table)
			if err != nil {
				return err
			}
			if _, err := tx.Conn().PgConn().CopyTo(ctx, w, "COPY "+copyTarget(table, cols)+" TO STDOUT"); err != nil {
				return fmt.Errorf("export table %s: %w", table, err)
			}
			d.Columns[table] = cols
		}
		return nil
	})
	return d, err
}

// folderColumns are the columns that name a folder on this machine.
var folderColumns = [][2]string{{"sessions", "workspace_path"}, {"schedules", "workspace_path"}, {"sites", "root_dir"}}

// UsedFolders returns every folder that a session, schedule, or site works in.
func (s *Store) UsedFolders(ctx context.Context) ([]string, error) {
	var parts []string
	for _, c := range folderColumns {
		parts = append(parts, "SELECT "+c[1]+" AS dir FROM "+c[0]+" WHERE "+c[1]+" <> ''")
	}
	return queryStrings(ctx, s.pool, strings.Join(parts, " UNION ")+" ORDER BY dir")
}

// Move says that a folder of a backup is at another path now.
type Move struct{ From, To string }

// Restore replaces the whole database with a dump. The tables are built as they were when it was made, and migrated
// after they are filled, so that the migrations also reach the old rows. The folders that
// sessions, schedules, and sites use follow moves; the longest match counts.
// beforeCommit runs last; if it fails, the database stays as it was.
func (s *Store) Restore(ctx context.Context, d Dump, open func(table string) (io.ReadCloser, error), moves []Move, beforeCommit func() error) error {
	if err := CheckDump(d); err != nil {
		return err
	}
	names, err := migrationNames()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL datestyle = 'ISO, YMD'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DROP TABLE IF EXISTS schema_migrations, "+strings.Join(backupTables, ", ")+" CASCADE"); err != nil {
			return err
		}
		if err := migrate(ctx, tx, d.Migrations); err != nil {
			return err
		}
		for _, table := range backupTables {
			if cols, ok := d.Columns[table]; ok {
				if err := restoreTable(ctx, tx, table, cols, open); err != nil {
					return fmt.Errorf("import table %s: %w", table, err)
				}
			}
		}
		if err := migrate(ctx, tx, names); err != nil {
			return err
		}
		from, to := make([]string, len(moves)), make([]string, len(moves))
		for i, m := range moves {
			from[i], to[i] = m.From, m.To
		}
		for _, c := range folderColumns {
			if _, err := tx.Exec(ctx, `UPDATE `+c[0]+` t SET `+c[1]+` = (
					SELECT m.new || substr(t.`+c[1]+`, length(m.old) + 1) FROM unnest($1::text[], $2::text[]) AS m(old, new)
					WHERE t.`+c[1]+` = m.old OR starts_with(t.`+c[1]+`, m.old || '/') ORDER BY length(m.old) DESC LIMIT 1)
				WHERE EXISTS (SELECT 1 FROM unnest($1::text[]) AS old WHERE t.`+c[1]+` = old OR starts_with(t.`+c[1]+`, old || '/'))`, from, to); err != nil {
				return err
			}
		}
		return beforeCommit()
	})
}

func restoreTable(ctx context.Context, tx pgx.Tx, table string, cols []string, open func(string) (io.ReadCloser, error)) error {
	r, err := open(table)
	if err != nil {
		return err
	}
	defer r.Close()
	if _, err := tx.Conn().PgConn().CopyFrom(ctx, r, "COPY "+copyTarget(table, cols)+" FROM STDIN"); err != nil {
		return err
	}
	// New rows must not get the numbers of the imported ones.
	for _, col := range cols {
		var seq *string
		if err := tx.QueryRow(ctx, `SELECT pg_get_serial_sequence($1, $2)`, table, col).Scan(&seq); err != nil {
			return err
		}
		if seq == nil {
			continue
		}
		name := pgx.Identifier{col}.Sanitize()
		if _, err := tx.Exec(ctx, `SELECT setval($1::text::regclass, COALESCE(max(`+name+`), 0) + 1, false) FROM `+table, *seq); err != nil {
			return err
		}
	}
	return nil
}

func copyTarget(table string, cols []string) string {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = pgx.Identifier{c}.Sanitize()
	}
	return table + " (" + strings.Join(quoted, ", ") + ")"
}

func queryStrings(ctx context.Context, tx interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

package store

import (
	"context"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FileKeyLen is how much of a file's hash names it: as much as the folder of an upload shows.
const FileKeyLen = 12

// FileRefs holds the keys of the stored files that a removed text mentioned, each with the time of its last mention.
type FileRefs map[string]time.Time

var fileKeyPattern = regexp.MustCompile(`[0-9a-f]{64}|[0-9a-f]{12}/`)

// FileKeys lists the stored files a text mentions, as chaski_file_keys does in the database.
func FileKeys(text string) []string {
	found := fileKeyPattern.FindAllString(text, -1)
	for i := range found {
		found[i] = found[i][:FileKeyLen]
	}
	return found
}

// OnUnlinked sets what runs after a session or group messages that mentioned stored files are gone. Set it before
// the store is shared.
func (s *Store) OnUnlinked(fn func(context.Context, FileRefs)) { s.unlinked = fn }

func (s *Store) reportUnlinked(ctx context.Context, refs FileRefs) {
	if s.unlinked != nil && len(refs) > 0 {
		s.unlinked(context.WithoutCancel(ctx), refs) // the messages are gone, so nobody could ask again
	}
}

func fileRefs(ctx context.Context, tx pgx.Tx, sql string, args ...any) (FileRefs, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := FileRefs{}
	for rows.Next() {
		var key string
		var last time.Time
		if err := rows.Scan(&key, &last); err != nil {
			return nil, err
		}
		refs[key] = last
	}
	return refs, rows.Err()
}

func sessionFileRefs(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FileRefs, error) {
	return fileRefs(ctx, tx, `
		WITH RECURSIVE gone AS (
			SELECT id FROM sessions WHERE id = $1
			UNION SELECT s.id FROM sessions s JOIN gone ON s.parent_id = gone.id
		)
		SELECT key, max(e.created_at) FROM session_events e, unnest(chaski_file_keys(e.payload::text)) AS key
		WHERE e.session_id IN (SELECT id FROM gone) GROUP BY key`, id)
}

// deletePeerChannels removes the channels of a server that are not in keep, or the server itself if whole is set.
func (s *Store) deletePeerChannels(ctx context.Context, serverID uuid.UUID, keep []string, whole bool) error {
	keep = append([]string{}, keep...) // NULL would match nothing
	var refs FileRefs
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		refs, err = fileRefs(ctx, tx, `
			SELECT key, max(m.created_at) FROM peer_messages m JOIN peer_channels c ON c.id = m.channel_id,
				unnest(chaski_file_keys(m.body || ' ' || m.attachments_json::text)) AS key
			WHERE c.server_id = $1 AND NOT (c.remote_id = ANY($2)) GROUP BY key`, serverID, keep)
		if err != nil {
			return err
		}
		if whole {
			_, err = tx.Exec(ctx, `DELETE FROM peer_servers WHERE id = $1`, serverID)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM peer_channels WHERE server_id = $1 AND NOT (remote_id = ANY($2))`, serverID, keep)
		}
		return err
	})
	if err == nil {
		s.reportUnlinked(ctx, refs)
	}
	return err
}

// UnusedFiles returns the keys in refs that no session, group message, or schedule mentions, leaving out files that
// were stored again after their last mention: those wait in a draft or for the end of a tool call.
func (s *Store) UnusedFiles(ctx context.Context, refs FileRefs) ([]string, error) {
	keys, times := make([]string, 0, len(refs)), make([]time.Time, 0, len(refs))
	for k, t := range refs {
		keys, times = append(keys, k), append(times, t)
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE session_blobs b SET pending_since = NULL FROM unnest($1::text[], $2::timestamptz[]) AS r(key, last)
		WHERE left(b.sha256, 12) = r.key AND b.pending_since <= r.last`, keys, times); err != nil {
		return nil, err
	}
	return queryStrings(ctx, s.pool, `
		SELECT key FROM unnest($1::text[]) AS key EXCEPT (
			SELECT left(sha256, 12) FROM session_blobs WHERE pending_since IS NOT NULL AND left(sha256, 12) = ANY($1)
			UNION ALL SELECT unnest(chaski_file_keys(payload::text)) FROM session_events
				WHERE chaski_file_keys(payload::text) && $1::text[]
			UNION ALL SELECT unnest(chaski_file_keys(body || ' ' || attachments_json::text)) FROM peer_messages
				WHERE chaski_file_keys(body || ' ' || attachments_json::text) && $1::text[]
			UNION ALL SELECT unnest(chaski_file_keys(prompt)) FROM schedules
		)`, keys)
}

// ForgetFiles drops the records of files that were deleted.
func (s *Store) ForgetFiles(ctx context.Context, keys []string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM session_blobs WHERE left(sha256, 12) = ANY($1)`, keys)
	return err
}

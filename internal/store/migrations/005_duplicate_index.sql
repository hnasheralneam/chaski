-- The unique constraint on (session_id, seq) already has an index.
DROP INDEX IF EXISTS idx_events_session_seq;

-- Drop redundant index covered by UNIQUE (channel_id, remote_seq).
DROP INDEX IF EXISTS idx_peer_messages_channel_seq;

-- Partial index for recent agent replies in peer channels.
CREATE INDEX IF NOT EXISTS idx_peer_messages_self_agent
    ON peer_messages (channel_id, created_at DESC)
    WHERE is_self AND sender_type = 'agent';

-- Partial index for visible session listings sorted by recency.
CREATE INDEX IF NOT EXISTS idx_sessions_visible_updated
    ON sessions (updated_at DESC)
    WHERE NOT hidden;

-- Partial index for active session lookups.
CREATE INDEX IF NOT EXISTS idx_sessions_active_status
    ON sessions (status)
    WHERE status IN ('running', 'waiting', 'compacting');

-- Partial index for usage telemetry scans.
CREATE INDEX IF NOT EXISTS idx_events_telemetry_created
    ON session_events (created_at)
    WHERE telemetry IS NOT NULL AND kind IN ('assistant/message', 'compaction/summary');

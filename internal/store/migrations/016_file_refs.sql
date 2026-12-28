-- Names the stored files a text mentions, by the first 12 digits of their hash: the full hash of an image or an earlier
-- file version, or the folder of an upload. FileKeys in files.go does the same for text outside the database.
CREATE OR REPLACE FUNCTION chaski_file_keys(body TEXT) RETURNS TEXT[]
    LANGUAGE sql IMMUTABLE PARALLEL SAFE COST 1000
    AS $$ SELECT array_agg(DISTINCT left(m[1], 12)) FROM regexp_matches(body, '([0-9a-f]{64}|[0-9a-f]{12}/)', 'g') AS m $$;

-- They answer whether anything still mentions a file without reading every message.
CREATE INDEX idx_events_file_keys ON session_events USING GIN (chaski_file_keys(payload::text));
CREATE INDEX idx_peer_messages_file_keys ON peer_messages USING GIN (chaski_file_keys(body || ' ' || attachments_json::text));

-- When a file was last stored, until a message is known to mention it. It protects one whose message is yet to come.
ALTER TABLE session_blobs ADD COLUMN pending_since TIMESTAMPTZ;

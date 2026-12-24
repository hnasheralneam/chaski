CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS sessions (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title             TEXT NOT NULL DEFAULT 'New Session',
    model_alias       TEXT NOT NULL DEFAULT 'main',
    workspace_path    TEXT NOT NULL,
    discord_msg_id    TEXT UNIQUE,
    discord_thread_id TEXT UNIQUE,
    request_header    JSONB NOT NULL,
    last_seq          BIGINT NOT NULL DEFAULT 0,
    status            TEXT NOT NULL DEFAULT 'idle',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS session_events (
    id           BIGSERIAL PRIMARY KEY,
    session_id   UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    seq          BIGINT NOT NULL,
    kind         TEXT NOT NULL,
    source       TEXT NOT NULL DEFAULT 'web',
    payload      JSONB NOT NULL,
    telemetry    JSONB,
    search_text  TEXT NOT NULL DEFAULT '',
    search_tsv   TSVECTOR GENERATED ALWAYS AS (to_tsvector('english', search_text)) STORED,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (session_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_events_session_seq ON session_events (session_id, seq);
CREATE INDEX IF NOT EXISTS idx_events_fts ON session_events USING GIN (search_tsv);
CREATE INDEX IF NOT EXISTS idx_events_created ON session_events (created_at DESC);

CREATE TABLE IF NOT EXISTS session_blobs (
    sha256       TEXT PRIMARY KEY,
    mime_type    TEXT NOT NULL,
    byte_size    BIGINT NOT NULL,
    disk_path    TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

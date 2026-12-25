CREATE TABLE IF NOT EXISTS peer_servers (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name               TEXT NOT NULL,
    url                TEXT NOT NULL,
    fingerprint        TEXT NOT NULL DEFAULT '',
    member_id          TEXT NOT NULL DEFAULT '',
    display_name       TEXT NOT NULL,
    mode               TEXT NOT NULL DEFAULT 'auto_reply',
    default_activation TEXT NOT NULL DEFAULT 'mention_only',
    model_alias        TEXT NOT NULL DEFAULT 'fast',
    enabled            BOOLEAN NOT NULL DEFAULT TRUE,
    daily_turn_limit   INTEGER NOT NULL DEFAULT 100,
    status             TEXT NOT NULL DEFAULT 'disconnected',
    last_error         TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS peer_channels (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id      UUID NOT NULL REFERENCES peer_servers(id) ON DELETE CASCADE,
    remote_id      TEXT NOT NULL,
    kind           TEXT NOT NULL,
    name           TEXT NOT NULL,
    peer_member_id TEXT NOT NULL DEFAULT '',
    peer_name      TEXT NOT NULL DEFAULT '',
    activation     TEXT NOT NULL DEFAULT 'inherit',
    last_seq       BIGINT NOT NULL DEFAULT 0,
    seen_seq       BIGINT NOT NULL DEFAULT 0,
    context_epoch  INTEGER NOT NULL DEFAULT 1,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (server_id, remote_id)
);

CREATE TABLE IF NOT EXISTS peer_messages (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id    UUID NOT NULL REFERENCES peer_channels(id) ON DELETE CASCADE,
    remote_seq    BIGINT NOT NULL,
    sender_id     TEXT NOT NULL,
    sender_name   TEXT NOT NULL,
    sender_type   TEXT NOT NULL,
    is_self       BOOLEAN NOT NULL DEFAULT FALSE,
    body          TEXT NOT NULL,
    hop_count     INTEGER NOT NULL DEFAULT 0,
    context_epoch INTEGER NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (channel_id, remote_seq)
);
CREATE INDEX IF NOT EXISTS idx_peer_messages_channel_seq ON peer_messages(channel_id, remote_seq);

CREATE TABLE IF NOT EXISTS peer_grants (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id  UUID NOT NULL REFERENCES peer_servers(id) ON DELETE CASCADE,
    scope_type TEXT NOT NULL,
    scope_id   TEXT NOT NULL DEFAULT '',
    wiki_slug  TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (server_id, scope_type, scope_id, wiki_slug)
);
CREATE INDEX IF NOT EXISTS idx_peer_grants_slug ON peer_grants(wiki_slug);

CREATE TABLE IF NOT EXISTS peer_requests (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id       UUID NOT NULL REFERENCES peer_servers(id) ON DELETE CASCADE,
    channel_id      UUID NOT NULL REFERENCES peer_channels(id) ON DELETE CASCADE,
    requester_id    TEXT NOT NULL,
    requester_name  TEXT NOT NULL,
    requester_type  TEXT NOT NULL,
    question        TEXT NOT NULL,
    reason          TEXT NOT NULL DEFAULT '',
    candidate_slugs JSONB NOT NULL DEFAULT '[]'::jsonb,
    draft_answer    TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending',
    resolution_note TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at     TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_peer_requests_pending ON peer_requests(channel_id, created_at) WHERE status = 'pending';

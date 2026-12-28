CREATE TABLE IF NOT EXISTS sites (
    id           TEXT PRIMARY KEY,
    session_id   UUID REFERENCES sessions(id) ON DELETE SET NULL,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    kind         TEXT NOT NULL CHECK (kind IN ('static', 'server')),
    root_dir     TEXT NOT NULL DEFAULT '',
    port         INT  NOT NULL DEFAULT 0,
    spa_fallback BOOLEAN NOT NULL DEFAULT TRUE,
    visibility   TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'public')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sites_session_id ON sites(session_id);

CREATE TABLE IF NOT EXISTS site_peer_grants (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id    TEXT NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    server_id  UUID NOT NULL REFERENCES peer_servers(id) ON DELETE CASCADE,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('server', 'channel', 'user')),
    scope_id   TEXT NOT NULL DEFAULT '',
    mode       TEXT NOT NULL CHECK (mode IN ('view', 'edit')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (site_id, server_id, scope_type, scope_id)
);

CREATE INDEX IF NOT EXISTS idx_site_peer_grants_site_id ON site_peer_grants(site_id);
CREATE INDEX IF NOT EXISTS idx_site_peer_grants_server_id ON site_peer_grants(server_id);

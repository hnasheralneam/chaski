ALTER TABLE sessions
    ADD COLUMN effort         TEXT NOT NULL DEFAULT '',
    ADD COLUMN approval       TEXT NOT NULL DEFAULT 'ask',
    ADD COLUMN hidden         BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN parent_id      UUID REFERENCES sessions(id) ON DELETE CASCADE,
    ADD COLUMN parent_call_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN branch_seq     BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN memory_seq     BIGINT NOT NULL DEFAULT 0;

CREATE INDEX idx_sessions_parent ON sessions (parent_id) WHERE parent_id IS NOT NULL;

CREATE TABLE schedules (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title          TEXT NOT NULL,
    prompt         TEXT NOT NULL,
    cron           TEXT NOT NULL DEFAULT '',
    session_id     UUID REFERENCES sessions(id) ON DELETE CASCADE,
    model_alias    TEXT NOT NULL DEFAULT '',
    workspace_path TEXT NOT NULL,
    enabled        BOOLEAN NOT NULL DEFAULT true,
    next_run       TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE schedule_runs (
    id          BIGSERIAL PRIMARY KEY,
    schedule_id UUID NOT NULL REFERENCES schedules(id) ON DELETE CASCADE,
    session_id  UUID REFERENCES sessions(id) ON DELETE SET NULL,
    trigger     TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'running',
    summary     TEXT NOT NULL DEFAULT '',
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX idx_schedule_runs ON schedule_runs (schedule_id, id DESC);

CREATE TABLE push_subscriptions (
    endpoint   TEXT PRIMARY KEY,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE app_state (
    key   TEXT PRIMARY KEY,
    value JSONB NOT NULL
);

-- Sessions from before automatic memory are not reviewed.
UPDATE sessions SET memory_seq = last_seq;

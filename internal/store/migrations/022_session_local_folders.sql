ALTER TABLE sessions
    ADD COLUMN IF NOT EXISTS local_folders JSONB;

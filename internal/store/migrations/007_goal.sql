-- What the session works toward on its own, round after round. NULL when no goal is set.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS goal JSONB;

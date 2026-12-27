-- Track server-side dismissal so dismissed notices stay hidden across devices and reloads.
ALTER TABLE notices ADD COLUMN dismissed_at TIMESTAMPTZ;

-- Remove any duplicate peer_servers rows with the same URL before adding the unique index.
DELETE FROM peer_servers a
USING peer_servers b
WHERE a.url = b.url AND a.ctid < b.ctid;

CREATE UNIQUE INDEX IF NOT EXISTS idx_peer_servers_url ON peer_servers (url);

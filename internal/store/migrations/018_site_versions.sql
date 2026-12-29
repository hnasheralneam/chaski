-- The files of a site as they were at one time. files maps each path to the hash that names its content on disk.
CREATE TABLE IF NOT EXISTS site_versions (
    site_id    TEXT NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    number     INT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    digest     TEXT NOT NULL,
    files      JSONB NOT NULL,
    file_count INT NOT NULL,
    byte_size  BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (site_id, number)
);

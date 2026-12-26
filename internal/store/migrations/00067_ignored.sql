-- What the user said to leave alone (decision 0135). service_removed: services removed by hand, so discovery doesn't
-- bring them back. ignored: a guest or dataset that needs no backup, an update not wanted ("known" is what was known
-- about it then: {} = always). Image lookups made before "latest" was asked for are dropped, so they're made again.

-- +goose Up
CREATE TABLE service_removed (
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port       INTEGER NOT NULL,
    name       TEXT NOT NULL DEFAULT '',
    removed_at TEXT NOT NULL,
    PRIMARY KEY (device_id, port)
) WITHOUT ROWID;
CREATE TABLE ignored (
    kind       TEXT NOT NULL CHECK (kind IN ('backup', 'update')),
    key        TEXT NOT NULL, -- backup.Item.Key | updates.Item.Key
    known      TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    PRIMARY KEY (kind, key)
) WITHOUT ROWID;
DELETE FROM release_cache WHERE key LIKE 'image:%';

-- +goose Down
DROP TABLE ignored;
DROP TABLE service_removed;

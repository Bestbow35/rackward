-- Checks for a cluster's names (decision 0143). A name like cloud.example.com is a service of the app behind it (source
-- 'name'), and an app can have several on one port. service_hint.addr: where a port is asked when it isn't on the device's
-- or its host's own address. service_removed.host: the name, when a name was removed and not a port.

-- +goose Up
ALTER TABLE service_hint ADD COLUMN addr TEXT NOT NULL DEFAULT '';
DROP INDEX service_discovered;
CREATE UNIQUE INDEX service_discovered ON service (device_id, port) WHERE source NOT IN ('manual', 'name');
CREATE UNIQUE INDEX service_name ON service (device_id, name) WHERE source = 'name';
CREATE TABLE service_removed_new (
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port       INTEGER NOT NULL,
    host       TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL DEFAULT '',
    removed_at TEXT NOT NULL,
    PRIMARY KEY (device_id, port, host)
) WITHOUT ROWID;
INSERT INTO service_removed_new (device_id, port, name, removed_at) SELECT device_id, port, name, removed_at FROM service_removed;
DROP TABLE service_removed;
ALTER TABLE service_removed_new RENAME TO service_removed;

-- +goose Down
CREATE TABLE service_removed_old (
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port       INTEGER NOT NULL,
    name       TEXT NOT NULL DEFAULT '',
    removed_at TEXT NOT NULL,
    PRIMARY KEY (device_id, port)
) WITHOUT ROWID;
INSERT INTO service_removed_old (device_id, port, name, removed_at) SELECT device_id, port, name, removed_at FROM service_removed WHERE host = '';
DROP TABLE service_removed;
ALTER TABLE service_removed_old RENAME TO service_removed;
CREATE TEMP TABLE name_check AS SELECT check_id AS id FROM service WHERE source = 'name';
DELETE FROM service WHERE source = 'name';
DELETE FROM "check" WHERE id IN (SELECT id FROM name_check);
DROP TABLE name_check;
DROP INDEX service_name;
DROP INDEX service_discovered;
CREATE UNIQUE INDEX service_discovered ON service (device_id, port) WHERE source <> 'manual';
ALTER TABLE service_hint DROP COLUMN addr;

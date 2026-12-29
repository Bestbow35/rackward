-- Confirmed NAS network cards. The switch and its port still come from discovery.

-- +goose Up
CREATE TABLE nas_port (
    device_id TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    serial    TEXT NOT NULL CHECK (serial <> ''),
    mac       TEXT PRIMARY KEY,
    port      INTEGER NOT NULL CHECK (port BETWEEN 0 AND 256)
) WITHOUT ROWID;
CREATE UNIQUE INDEX nas_port_by_jack ON nas_port (device_id, port) WHERE port > 0;

-- +goose Down
DROP TABLE nas_port;

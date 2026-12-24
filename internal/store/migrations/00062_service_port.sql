-- Ports a user told Rackward to look at (decision 0125): one more hint for discovery, beside service_hint, which the
-- collectors rewrite. Written only by the API (POST /api/services); the service itself comes from the probe.

-- +goose Up
CREATE TABLE service_port (
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port       INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    created_at TEXT NOT NULL,
    PRIMARY KEY (device_id, port)
);

-- +goose Down
DROP TABLE service_port;

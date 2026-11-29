-- M3: map node positions, one per device, shared by every browser (decision 0001 D7).
-- Written only by the UI (PUT /api/layout), never by discovery.

-- +goose Up
CREATE TABLE layout (
    device_id  TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    x          REAL NOT NULL,
    y          REAL NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE layout;

-- M4: faceplates (decision 0003, 0010). The port catalog itself is embedded in the
-- binary, not stored. Only per-device choices and online-fetch results live here.

-- +goose Up
-- A user's per-device faceplate choice: a catalog model ("choose model", by library
-- slug) and/or a whole layout (hint-file form, JSON). Written only from the UI
-- (PUT /api/devices/{id}), never by discovery.
CREATE TABLE faceplate_override (
    device_id  TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    model      TEXT NOT NULL DEFAULT '',
    layout     TEXT CHECK (layout IS NULL OR json_valid(layout)),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- faceplates.online: device types / vendor tables fetched on demand, so nothing
-- is fetched twice in a day. data = JSON ('null' = looked up, not found).
CREATE TABLE devicetype_cache (
    key        TEXT PRIMARY KEY,
    data       TEXT NOT NULL CHECK (json_valid(data)),
    fetched_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE devicetype_cache;
DROP TABLE faceplate_override;

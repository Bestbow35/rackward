-- Media apps added in the UI (decision 0014). Apps in config.yaml aren't stored
-- here. api_key holds only the encrypted key (internal/secret: "v1:…"), never
-- the plain value.

-- +goose Up
CREATE TABLE media_source (
    name       TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    url        TEXT NOT NULL,
    api_key    TEXT NOT NULL DEFAULT '',          -- sealed, or '' for kinds without a key
    insecure   INTEGER NOT NULL DEFAULT 0 CHECK (insecure IN (0, 1)),
    enabled    INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE media_source;

-- Sources (collectors) and alert targets added in the UI (decision 0015).
-- Ones in config.yaml aren't stored here. Secrets are stored sealed only
-- (internal/secret): a source's password / token / key per field, a
-- target's whole shoutrrr URL (it carries the token).

-- +goose Up
CREATE TABLE source (
    name       TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    fields     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(fields)),   -- non-secret settings
    secrets    TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(secrets)),  -- field → sealed value
    enabled    INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE alert_target (
    name       TEXT PRIMARY KEY,
    url        TEXT NOT NULL,                                          -- sealed shoutrrr URL
    service    TEXT NOT NULL DEFAULT '',                               -- ntfy, telegram… (safe to show)
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE alert_target;
DROP TABLE source;

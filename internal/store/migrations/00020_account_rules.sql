-- First-run account and alert rules made in the app (decision 0027).

-- +goose Up

-- The admin account, created on the first visit to the UI when config.yaml
-- has no admin_password_hash (like Nginx Proxy Manager's first-run setup).
-- One row at most. password_hash is bcrypt.
CREATE TABLE admin_account (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    username      TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Alert rules added in the app. Ones in config.yaml aren't stored here.
-- kinds / device / service / notify are JSON string arrays.
CREATE TABLE alert_rule (
    name       TEXT PRIMARY KEY,
    kinds      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(kinds)),
    device     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(device)),
    service    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(service)),
    notify     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(notify)),
    cooldown_s INTEGER NOT NULL DEFAULT 0 CHECK (cooldown_s >= 0),
    immediate  INTEGER NOT NULL DEFAULT 0 CHECK (immediate IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE alert_rule;
DROP TABLE admin_account;

-- M20: config backups and diffs (decision 0035).

-- +goose Up

-- Every distinct config text, once (gzip), by its SHA-256. Masked before it
-- gets here: no secret is ever stored.
CREATE TABLE config_blob (
    hash    TEXT PRIMARY KEY,
    content BLOB NOT NULL,
    size    INTEGER NOT NULL
);

-- Each device config's latest version (diff's State.Configs), rewritten
-- whole by SaveCycle.
CREATE TABLE config (
    key       TEXT PRIMARY KEY,
    device_id TEXT NOT NULL DEFAULT '',
    source    TEXT NOT NULL,
    name      TEXT NOT NULL,
    format    TEXT NOT NULL,
    ext       TEXT NOT NULL,
    hash      TEXT NOT NULL,
    masked    INTEGER NOT NULL DEFAULT 0,
    since     TEXT NOT NULL,
    checked   TEXT NOT NULL
);

-- Every version kept, oldest first: a row each time a config read differs
-- from the one before (the same text coming back is a new row, one blob).
CREATE TABLE config_version (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    key     TEXT NOT NULL,
    hash    TEXT NOT NULL,
    at      TEXT NOT NULL,
    added   INTEGER NOT NULL DEFAULT 0,
    removed INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX config_version_key ON config_version (key, id);

-- +goose Down
DROP TABLE config_version;
DROP TABLE config;
DROP TABLE config_blob;

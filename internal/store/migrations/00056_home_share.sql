-- Shareable layouts (decision 0110): importing someone's layout saves a version of Home first, a new cause, so the
-- table is made again with it.

-- +goose Up

CREATE TABLE home_version_new (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    cause      TEXT NOT NULL CHECK (cause IN ('yaml', 'import', 'preset', 'arrange', 'restore', 'layout', 'share')),
    data       TEXT NOT NULL
);
INSERT INTO home_version_new (id, created_at, cause, data) SELECT id, created_at, cause, data FROM home_version;
DROP TABLE home_version;
ALTER TABLE home_version_new RENAME TO home_version;

-- +goose Down

DELETE FROM home_version WHERE cause = 'share';
CREATE TABLE home_version_old (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    cause      TEXT NOT NULL CHECK (cause IN ('yaml', 'import', 'preset', 'arrange', 'restore', 'layout')),
    data       TEXT NOT NULL
);
INSERT INTO home_version_old (id, created_at, cause, data) SELECT id, created_at, cause, data FROM home_version;
DROP TABLE home_version;
ALTER TABLE home_version_old RENAME TO home_version;

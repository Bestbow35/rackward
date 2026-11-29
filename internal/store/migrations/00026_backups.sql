-- M18: backups (decision 0033).

-- +goose Up

-- What each backup system reported last (model.BackupInfo as JSON): jobs,
-- newest copies, what it should protect, datastores. One row per source +
-- system kind + device; written only by SaveCycle from diff's State.Backups
-- (rewritten whole).
CREATE TABLE backup_info (
    key    TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    data   TEXT NOT NULL
);

-- Each protected thing's status (ok | pending | local | stale | failed |
-- missing), so a change raises backup_missing once.
CREATE TABLE backup_state (
    key        TEXT PRIMARY KEY,
    status     TEXT NOT NULL,
    since      TEXT NOT NULL,
    first_seen TEXT NOT NULL
);

-- +goose Down
DROP TABLE backup_state;
DROP TABLE backup_info;

-- Check-in links for scripts, and restore tests (decision 0157). Written only
-- by the API and the check-in watch; discovery never touches them.

-- +goose Up

-- A link a script calls when it finishes. hash is the SHA-256 of its secret.
-- device_id is what the script backs up; no foreign key, like asset's.
CREATE TABLE backup_checkin (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    device_id   TEXT,
    every_min   INTEGER NOT NULL CHECK (every_min > 0),
    late_min    INTEGER NOT NULL CHECK (late_min > 0),
    hash        TEXT NOT NULL UNIQUE,
    created_at  TEXT NOT NULL,
    created_by  TEXT NOT NULL DEFAULT '',
    last_at     TEXT,
    last_ok     TEXT,
    last_status TEXT NOT NULL DEFAULT '',
    last_code   INTEGER NOT NULL DEFAULT 0,
    told_due    TEXT NOT NULL DEFAULT '', -- the due time a missing call was told for
    told_failed TEXT                      -- when a failed run was last told
);

-- When a restore from a backup system was last tried. since is when the
-- system was first listed: the first reminder counts from there.
CREATE TABLE restore_test (
    key       TEXT PRIMARY KEY,
    since     TEXT NOT NULL,
    tested    TEXT NOT NULL DEFAULT '', -- YYYY-MM-DD
    note      TEXT NOT NULL DEFAULT '',
    tested_by TEXT NOT NULL DEFAULT '',
    told_for  TEXT NOT NULL DEFAULT ''  -- the day a reminder counted from
);

-- +goose Down
DROP TABLE restore_test;
DROP TABLE backup_checkin;

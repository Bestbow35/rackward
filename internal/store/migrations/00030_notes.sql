-- M22: notes, runbooks, attachments, credentials locations (decision 0037).
-- Written only by the API; discovery never touches these tables.

-- +goose Up

-- A Markdown note or runbook about a device ("device:<id>"), a service
-- ("service:<id>") or the whole lab (""). No foreign key: a note outlives the
-- device it's about (it's what you rebuild it from).
CREATE TABLE note (
    id         INTEGER PRIMARY KEY,
    subject    TEXT NOT NULL DEFAULT '',
    kind       TEXT NOT NULL DEFAULT 'note' CHECK (kind IN ('note', 'runbook')),
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    version    INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX note_subject ON note (subject);

-- Every saved version of a note (the latest too), all kept.
CREATE TABLE note_version (
    note_id INTEGER NOT NULL REFERENCES note (id) ON DELETE CASCADE,
    version INTEGER NOT NULL,
    kind    TEXT NOT NULL,
    title   TEXT NOT NULL,
    body    TEXT NOT NULL,
    at      TEXT NOT NULL,
    author  TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (note_id, version)
);

-- Files kept with a note (manuals, invoices), once per note by content.
CREATE TABLE attachment (
    id         INTEGER PRIMARY KEY,
    note_id    INTEGER NOT NULL REFERENCES note (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    type       TEXT NOT NULL,
    size       INTEGER NOT NULL,
    sha256     TEXT NOT NULL,
    data       BLOB NOT NULL,
    created_at TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    UNIQUE (note_id, sha256)
);

-- Where a device's login is kept (never the secret itself).
CREATE TABLE credential_ref (
    subject    TEXT PRIMARY KEY,
    location   TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE credential_ref;
DROP TABLE attachment;
DROP TABLE note_version;
DROP TABLE note;

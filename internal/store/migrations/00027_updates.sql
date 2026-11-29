-- M19: updates, version history, Rackward releases (decision 0034).

-- +goose Up

-- What each system said about its own updates last (model.UpdateInfo as
-- JSON). Written only by SaveCycle from diff's State.Updates (rewritten whole).
CREATE TABLE update_info (
    key    TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    data   TEXT NOT NULL
);

-- The version each device / container / app runs and since when. The
-- history is the version_changed events.
CREATE TABLE version_state (
    key       TEXT PRIMARY KEY,
    device_id TEXT NOT NULL,
    kind      TEXT NOT NULL,
    name      TEXT NOT NULL,
    version   TEXT NOT NULL,
    digest    TEXT NOT NULL DEFAULT '',
    since     TEXT NOT NULL
);

-- Online lookups (opt-in): the newest release per product / image and known
-- CVEs per product, as fetched, so a restart doesn't fetch again.
CREATE TABLE release_cache (
    key        TEXT PRIMARY KEY,
    data       TEXT NOT NULL,
    error      TEXT NOT NULL DEFAULT '',
    fetched_at TEXT NOT NULL
);

-- Settings changed in the app (online checks on/off, what's new seen).
CREATE TABLE setting (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE INDEX event_subject ON event (subject);

-- +goose Down
DROP INDEX event_subject;
DROP TABLE setting;
DROP TABLE release_cache;
DROP TABLE version_state;
DROP TABLE update_info;

-- M0: bookkeeping only. The full model (plan §4) lands in M2.
-- Timestamps are UTC RFC 3339 text with milliseconds.

-- +goose Up
CREATE TABLE collector_run (
    id          INTEGER PRIMARY KEY,
    collector   TEXT    NOT NULL,                -- configured collector name
    started_at  TEXT    NOT NULL,
    finished_at TEXT,
    ok          INTEGER NOT NULL DEFAULT 0 CHECK (ok IN (0, 1)),
    error       TEXT,
    counts      TEXT    CHECK (counts IS NULL OR json_valid(counts)),  -- JSON: {"devices":n,...}
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX collector_run_by_collector ON collector_run (collector, started_at);

-- +goose Down
DROP TABLE collector_run;

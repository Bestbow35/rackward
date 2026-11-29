-- Logs (decision 0021): one catalog of everything that happened — Rackward's
-- own sign-ins and changes, every event, what sources log about themselves
-- (tasks, audit trails, admin activity) and syslog sent to Rackward.
-- Written only by internal/logs (through SaveLogs) and pruned by retention.

-- +goose Up
CREATE TABLE log_entry (
    id          INTEGER PRIMARY KEY,
    ts          TEXT    NOT NULL,           -- when it happened
    received_at TEXT    NOT NULL,           -- when Rackward stored it
    origin      TEXT    NOT NULL,           -- rackward | syslog | <collector kind>
    source      TEXT    NOT NULL DEFAULT '', -- collector instance, or syslog sender address
    category    TEXT    NOT NULL,
    action      TEXT    NOT NULL DEFAULT '',
    severity    TEXT    NOT NULL,
    sev         INTEGER NOT NULL,           -- severity rank, for "at least" filters
    outcome     TEXT    NOT NULL DEFAULT '',
    device_id   TEXT,                       -- no FK: an entry outlives a removed device
    host        TEXT    NOT NULL DEFAULT '',
    host_ip     TEXT    NOT NULL DEFAULT '',
    app         TEXT    NOT NULL DEFAULT '',
    actor       TEXT    NOT NULL DEFAULT '',
    remote      TEXT    NOT NULL DEFAULT '',
    subject     TEXT    NOT NULL DEFAULT '',
    message     TEXT    NOT NULL,
    attrs       TEXT,                       -- JSON
    event_id    INTEGER,                    -- the event this entry mirrors
    dedup       TEXT                        -- a pulled entry's key (unique per origin + source)
);
CREATE INDEX log_entry_ts ON log_entry (ts, id);
CREATE INDEX log_entry_category ON log_entry (category, ts);
CREATE INDEX log_entry_device ON log_entry (device_id, ts) WHERE device_id IS NOT NULL;
CREATE INDEX log_entry_origin ON log_entry (origin, source, ts);
CREATE UNIQUE INDEX log_entry_dedup ON log_entry (origin, source, dedup) WHERE dedup IS NOT NULL;
CREATE UNIQUE INDEX log_entry_event ON log_entry (event_id) WHERE event_id IS NOT NULL;

-- +goose Down
DROP TABLE log_entry;

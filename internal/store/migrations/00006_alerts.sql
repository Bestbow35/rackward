-- M6: alerts (decision 0013). 00002 sketched alert_rule + alert; nothing ever
-- wrote them. Rules now live in the config (their target URLs hold tokens), so
-- alert_rule goes, and history is kept as incidents (one per root cause), the
-- alerts that joined each one, and the notifications sent for it.

-- +goose Up
DROP TABLE alert;
DROP TABLE alert_rule;

-- One root cause. `key` names it: service:<id> | device:<id> | link:<id>.
CREATE TABLE incident (
    id          INTEGER PRIMARY KEY,
    key         TEXT NOT NULL,
    title       TEXT NOT NULL,
    cause       TEXT NOT NULL DEFAULT '',
    roots       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(roots)),   -- the down things it was opened for
    covers      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(covers)),  -- keys whose problems join it
    device_id   TEXT REFERENCES device (id) ON DELETE SET NULL,
    service_id  INTEGER REFERENCES service (id) ON DELETE SET NULL,
    link_id     TEXT,                              -- no FK: links can be dropped, history stays
    notice      INTEGER NOT NULL DEFAULT 0 CHECK (notice IN (0, 1)),   -- one-off message, no recovery
    state       TEXT NOT NULL CHECK (state IN ('open', 'recovering', 'resolved')),
    opened_at   TEXT NOT NULL,
    cleared_at  TEXT NOT NULL DEFAULT '',          -- when the root cause cleared
    resolved_at TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX incident_by_state ON incident (state);

-- An event a rule matched. Pending until its root cause is decided; then it
-- belongs to an incident, as its root or suppressed by it.
CREATE TABLE alert (
    id                      INTEGER PRIMARY KEY,
    incident_id             INTEGER REFERENCES incident (id) ON DELETE CASCADE,
    rule                    TEXT NOT NULL,      -- rule name (rules live in the config)
    event_id                INTEGER REFERENCES event (id) ON DELETE SET NULL,
    kind                    TEXT NOT NULL,      -- the event kind
    subject                 TEXT NOT NULL,      -- key of what the event is about
    summary                 TEXT NOT NULL DEFAULT '',
    state                   TEXT NOT NULL CHECK (state IN ('pending', 'root', 'suppressed', 'dropped')),
    suppressed_by_device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    created_at              TEXT NOT NULL,
    recovered_at            TEXT NOT NULL DEFAULT ''
);
CREATE INDEX alert_by_incident ON alert (incident_id);
CREATE INDEX alert_pending ON alert (state) WHERE state = 'pending';

-- One message to one target: an incident's problem or recovery message, or a test.
CREATE TABLE notification (
    id          INTEGER PRIMARY KEY,
    incident_id INTEGER REFERENCES incident (id) ON DELETE CASCADE,
    rule        TEXT NOT NULL DEFAULT '',
    target      TEXT NOT NULL,                     -- target name (never its URL)
    kind        TEXT NOT NULL CHECK (kind IN ('problem', 'recovery', 'test')),
    state       TEXT NOT NULL CHECK (state IN ('queued', 'sent', 'failed', 'cancelled')),
    due_at      TEXT NOT NULL,
    sent_at     TEXT NOT NULL DEFAULT '',
    attempts    INTEGER NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT '',
    title       TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);
CREATE INDEX notification_by_incident ON notification (incident_id);
CREATE INDEX notification_queued ON notification (state) WHERE state = 'queued';

-- +goose Down
DROP TABLE notification;
DROP TABLE alert;
DROP TABLE incident;
CREATE TABLE alert_rule (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    match       TEXT NOT NULL CHECK (json_valid(match)),
    notify_urls TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(notify_urls)),
    cooldown_s  INTEGER NOT NULL DEFAULT 0,
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE TABLE alert (
    id                      INTEGER PRIMARY KEY,
    rule_id                 INTEGER NOT NULL REFERENCES alert_rule (id) ON DELETE CASCADE,
    event_id                INTEGER NOT NULL REFERENCES event (id) ON DELETE CASCADE,
    state                   TEXT NOT NULL,
    suppressed_by_device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    sent_at                 TEXT,
    created_at              TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

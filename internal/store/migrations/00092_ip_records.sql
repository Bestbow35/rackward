-- IP address records (decision 0199). Written only by the API; discovery never
-- reads or writes this table.

-- +goose Up

-- What someone wrote down about one address: one nothing discovers, one kept
-- for later, or a description of a discovered one. No foreign key to device:
-- the record outlives the device, whose last known name it keeps.
-- The API checks status, not the table, so another one needs no rebuild.
CREATE TABLE ip_record (
    id          INTEGER PRIMARY KEY,
    ip          TEXT NOT NULL UNIQUE,             -- IPv4 or IPv6, in its shortest form
    name        TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    contact     TEXT NOT NULL DEFAULT '',         -- who to ask about it
    status      TEXT NOT NULL DEFAULT 'in_use',   -- in_use | planned
    device_id   TEXT,                             -- NULL = no device: a virtual IP, something not bought yet
    device_name TEXT NOT NULL DEFAULT '',         -- the device's name when the record was saved
    interface   TEXT NOT NULL DEFAULT '',         -- the device's port or virtual interface that has it
    mac         TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    updated_by  TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE ip_record;

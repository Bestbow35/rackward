-- M8: manual devices and links, unmanaged-switch suggestions (decision 0017).
-- Manual devices and links are ordinary device / interface / link rows with
-- source = 'manual'. They are written only by the API (store/manual.go); a
-- collection cycle never upserts or deletes them.
--
-- suggestion: a switch port that looks like it leads to an unmanaged switch,
-- one row per port. Open ones follow discovery (gone when the port no longer
-- qualifies); dismissed and accepted ones are kept, so a dismissed port
-- doesn't come back.

-- +goose Up
CREATE TABLE suggestion (
    id                  TEXT PRIMARY KEY,           -- sug_<hash of device id + port>
    device_id           TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port                TEXT NOT NULL,
    state               TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'dismissed', 'accepted')),
    devices             TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(devices)),  -- known device IDs behind the port
    unknown             INTEGER NOT NULL DEFAULT 0,  -- MACs no source knows
    macs                TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(macs)),
    evidence            TEXT NOT NULL DEFAULT '',
    present             INTEGER NOT NULL DEFAULT 1 CHECK (present IN (0, 1)),  -- in the last cycle's result
    unmanaged_device_id TEXT REFERENCES device (id) ON DELETE SET NULL,      -- made by accepting it
    first_seen          TEXT NOT NULL,
    last_seen           TEXT NOT NULL,
    decided_at          TEXT,
    UNIQUE (device_id, port)
);
CREATE INDEX link_by_source ON link (source);

-- +goose Down
DROP INDEX link_by_source;
DROP TABLE suggestion;

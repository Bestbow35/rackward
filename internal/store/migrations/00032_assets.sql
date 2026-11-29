-- M24: assets and their lifecycle (decision 0039). Written only by the API;
-- discovery never touches this table.

-- +goose Up

-- One thing the lab owns: a device in the inventory (device_id), or anything
-- else (a spare SFP module, a disk in a drawer, a rack). No foreign key to
-- device: the record outlives the device (it's still owned, or was sold).
CREATE TABLE asset (
    id             INTEGER PRIMARY KEY,
    device_id      TEXT,
    name           TEXT NOT NULL,
    status         TEXT NOT NULL DEFAULT 'in_use' CHECK (status IN ('in_use', 'spare', 'retired')),
    vendor         TEXT NOT NULL DEFAULT '',
    model          TEXT NOT NULL DEFAULT '',
    serial         TEXT NOT NULL DEFAULT '',
    quantity       INTEGER NOT NULL DEFAULT 1 CHECK (quantity >= 1),
    purchased      TEXT NOT NULL DEFAULT '', -- YYYY-MM-DD
    price_cents    INTEGER,                  -- per unit, in the lab's currency; NULL = not recorded
    seller         TEXT NOT NULL DEFAULT '',
    warranty_until TEXT NOT NULL DEFAULT '', -- YYYY-MM-DD, the last day covered
    eol            TEXT NOT NULL DEFAULT '', -- YYYY-MM-DD, end of life / support
    location       TEXT NOT NULL DEFAULT '',
    bin            TEXT NOT NULL DEFAULT '', -- the spare-parts bin it's kept in
    note           TEXT NOT NULL DEFAULT '',
    -- The warranty_until a warranty_ending event was raised for: once per date.
    warned_for     TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    updated_by     TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX asset_device ON asset (device_id) WHERE device_id IS NOT NULL;

-- +goose Down
DROP TABLE asset;

-- Patch cords drawn in the rack view (decision 0019): one row per cable
-- between two drawn ports of items in the same rack. They document what no
-- source can see (a patch panel is passive) and never feed discovery.
-- A port is the item's interface name (a linked device) or a drawn port key
-- (a patch panel's "12", a switch's "p7" / "s2"). Each port takes one cable.

-- +goose Up
CREATE TABLE rack_cable (
    id     INTEGER PRIMARY KEY,
    a_item INTEGER NOT NULL REFERENCES rack_item (id) ON DELETE CASCADE,
    a_port TEXT NOT NULL CHECK (length(a_port) BETWEEN 1 AND 64),
    b_item INTEGER NOT NULL REFERENCES rack_item (id) ON DELETE CASCADE,
    b_port TEXT NOT NULL CHECK (length(b_port) BETWEEN 1 AND 64),
    color  TEXT NOT NULL DEFAULT 'blue',
    label  TEXT NOT NULL DEFAULT '',
    CHECK (NOT (a_item = b_item AND a_port = b_port))
);
CREATE UNIQUE INDEX rack_cable_a ON rack_cable (a_item, a_port);
CREATE UNIQUE INDEX rack_cable_b ON rack_cable (b_item, b_port);
CREATE INDEX rack_cable_by_b ON rack_cable (b_item);

-- +goose Down
DROP TABLE rack_cable;

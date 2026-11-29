-- Rack view (decision 0019): racks the user draws and what is mounted in them.
-- Written only by the API (store/rack.go), never by discovery. A device can
-- be mounted once; other gear (patch panels, shelves, PDUs…) is a labelled
-- item with no device.
--
-- position is the item's lowest rack unit (U1 = the bottom of the rack);
-- the item fills position .. position + height - 1.

-- +goose Up
CREATE TABLE rack (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 80),
    units      INTEGER NOT NULL CHECK (units BETWEEN 1 AND 60),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE TABLE rack_item (
    id        INTEGER PRIMARY KEY,
    rack_id   INTEGER NOT NULL REFERENCES rack (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('device', 'patch', 'shelf', 'cable', 'blank', 'pdu', 'ups', 'other')),
    device_id TEXT UNIQUE REFERENCES device (id) ON DELETE CASCADE,
    label     TEXT NOT NULL DEFAULT '',
    position  INTEGER NOT NULL CHECK (position >= 1),
    height    INTEGER NOT NULL CHECK (height BETWEEN 1 AND 60),
    CHECK ((kind = 'device') = (device_id IS NOT NULL))
);
CREATE INDEX rack_item_by_rack ON rack_item (rack_id);

-- +goose Down
DROP INDEX rack_item_by_rack;
DROP TABLE rack_item;
DROP TABLE rack;

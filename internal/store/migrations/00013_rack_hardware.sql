-- Racks, second pass (decision 0019): rack width (19" or a 10" mini rack) and
-- items that describe the hardware itself. kind is now the hardware type; any
-- item may link to an inventory device (a networked UPS, a server's iDRAC…),
-- and a device item from 00012 becomes the type its device is.
--   model:  free text, e.g. "Dell PowerEdge R740"
--   preset: the UI's look for it (a hardware library slug), '' = by kind
--   ports:  port / outlet / keystone count for the drawing (0 = default)

-- +goose Up
ALTER TABLE rack ADD COLUMN width INTEGER NOT NULL DEFAULT 19 CHECK (width IN (10, 19));

CREATE TABLE rack_item_new (
    id        INTEGER PRIMARY KEY,
    rack_id   INTEGER NOT NULL REFERENCES rack (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('server', 'storage', 'switch', 'router', 'patch', 'ups', 'battery', 'pdu',
                                            'kvm', 'console', 'shelf', 'cable', 'blank', 'fan', 'computer', 'other')),
    device_id TEXT UNIQUE REFERENCES device (id) ON DELETE CASCADE,
    label     TEXT NOT NULL DEFAULT '',
    model     TEXT NOT NULL DEFAULT '',
    preset    TEXT NOT NULL DEFAULT '',
    ports     INTEGER NOT NULL DEFAULT 0 CHECK (ports BETWEEN 0 AND 96),
    position  INTEGER NOT NULL CHECK (position >= 1),
    height    INTEGER NOT NULL CHECK (height BETWEEN 1 AND 60)
);
INSERT INTO rack_item_new (id, rack_id, kind, device_id, label, position, height)
SELECT i.id, i.rack_id,
       CASE
           WHEN i.kind != 'device' THEN i.kind
           WHEN d.kind IN ('switch', 'unmanaged') THEN 'switch'
           WHEN d.kind = 'router' THEN 'router'
           WHEN d.kind = 'server' THEN 'server'
           WHEN d.kind = 'nas' THEN 'storage'
           WHEN d.kind = 'client' THEN 'computer'
           ELSE 'other'
       END,
       i.device_id, i.label, i.position, i.height
FROM rack_item i LEFT JOIN device d ON d.id = i.device_id;
DROP INDEX rack_item_by_rack;
DROP TABLE rack_item;
ALTER TABLE rack_item_new RENAME TO rack_item;
CREATE INDEX rack_item_by_rack ON rack_item (rack_id);

-- +goose Down
CREATE TABLE rack_item_old (
    id        INTEGER PRIMARY KEY,
    rack_id   INTEGER NOT NULL REFERENCES rack (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('device', 'patch', 'shelf', 'cable', 'blank', 'pdu', 'ups', 'other')),
    device_id TEXT UNIQUE REFERENCES device (id) ON DELETE CASCADE,
    label     TEXT NOT NULL DEFAULT '',
    position  INTEGER NOT NULL CHECK (position >= 1),
    height    INTEGER NOT NULL CHECK (height BETWEEN 1 AND 60),
    CHECK ((kind = 'device') = (device_id IS NOT NULL))
);
INSERT INTO rack_item_old (id, rack_id, kind, device_id, label, position, height)
SELECT id, rack_id,
       CASE WHEN device_id IS NOT NULL THEN 'device'
            WHEN kind IN ('patch', 'shelf', 'cable', 'blank', 'pdu', 'ups') THEN kind
            ELSE 'other' END,
       device_id, label, position, height
FROM rack_item;
DROP INDEX rack_item_by_rack;
DROP TABLE rack_item;
ALTER TABLE rack_item_old RENAME TO rack_item;
CREATE INDEX rack_item_by_rack ON rack_item (rack_id);
ALTER TABLE rack DROP COLUMN width;

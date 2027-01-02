-- Rooms (decision 0215), and the racks' tables shaped for gear in a room and for cables with either end missing.
--   room:        a named place that holds gear; AUTOINCREMENT, so a removed room's id is never used again
--   rack_item:   in a rack or in a room, exactly one; spot = where in the room; it outlives its device (SET NULL)
--   rack_cable:  may end at a room (b_room; exit holds its name). a_item may be missing and an end may lack its port, for the
--                cable types to come: for now store/rack.go refuses both. The lists of kinds and cable types are checked there
--                too, so a new one needs no rebuild.
-- Dropping rack_item empties every table that cascades from it (foreign keys are on, and can't be turned off in a
-- transaction). Those rows are kept aside first and put back.
-- The kept undo steps are dropped: they are compared with the racks' rows.

-- +goose Up
CREATE TABLE room (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL COLLATE NOCASE CHECK (length(name) BETWEEN 1 AND 80),
    grp        TEXT NOT NULL DEFAULT '' COLLATE NOCASE CHECK (length(grp) <= 80),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (grp, name)
);
ALTER TABLE rack ADD COLUMN room_id INTEGER REFERENCES room (id) ON DELETE SET NULL;

CREATE TEMP TABLE keep_cable AS SELECT * FROM rack_cable;
CREATE TEMP TABLE keep_feed  AS SELECT * FROM power_feed WHERE rack_item_id IS NOT NULL;
CREATE TEMP TABLE keep_floor AS SELECT * FROM floor_item WHERE rack_item_id IS NOT NULL;
CREATE TEMP TABLE keep_bmc   AS SELECT * FROM device_bmc WHERE host_item_id IS NOT NULL;
DROP TABLE rack_cable;

-- shelf_id points at rack_item_new, not rack_item: otherwise dropping the old table deletes what stands on shelves
-- from the new one. The rename below changes it.
CREATE TABLE rack_item_new (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    rack_id   INTEGER REFERENCES rack (id) ON DELETE CASCADE,
    room_id   INTEGER REFERENCES room (id) ON DELETE CASCADE,
    spot      TEXT NOT NULL DEFAULT '',
    kind      TEXT NOT NULL,
    device_id TEXT UNIQUE REFERENCES device (id) ON DELETE SET NULL,
    label     TEXT NOT NULL DEFAULT '',
    model     TEXT NOT NULL DEFAULT '',
    preset    TEXT NOT NULL DEFAULT '',
    ports     INTEGER NOT NULL DEFAULT 0,
    position  INTEGER NOT NULL DEFAULT 0,
    height    INTEGER NOT NULL DEFAULT 0,
    shelf_id  INTEGER REFERENCES rack_item_new (id) ON DELETE CASCADE,
    slot      INTEGER NOT NULL DEFAULT 0,
    side      TEXT NOT NULL DEFAULT 'front',
    depth     TEXT NOT NULL DEFAULT '',
    gear      TEXT NOT NULL DEFAULT '',
    parts     TEXT NOT NULL DEFAULT '',
    mount     TEXT NOT NULL DEFAULT '',
    across    TEXT NOT NULL DEFAULT '',
    cols      INTEGER NOT NULL DEFAULT 0,
    edge      TEXT NOT NULL DEFAULT '',
    orientation TEXT NOT NULL DEFAULT '',
    panel_id  TEXT NOT NULL DEFAULT '',
    CHECK ((rack_id IS NULL) != (room_id IS NULL))
);
INSERT INTO rack_item_new (id, rack_id, kind, device_id, label, model, preset, ports, position, height, shelf_id, slot, side, depth, gear, parts, mount, across, cols, edge, orientation, panel_id)
SELECT id, rack_id, kind, device_id, label, model, preset, ports, position, height, shelf_id, slot, side, depth, gear, parts, mount, across, cols, edge, orientation, panel_id
FROM rack_item ORDER BY shelf_id IS NOT NULL, id;
DROP TABLE rack_item;
ALTER TABLE rack_item_new RENAME TO rack_item;
CREATE INDEX rack_item_by_rack ON rack_item (rack_id);
CREATE INDEX rack_item_by_room ON rack_item (room_id) WHERE room_id IS NOT NULL;

CREATE TABLE rack_cable (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    a_item     INTEGER REFERENCES rack_item (id) ON DELETE CASCADE,
    a_port     TEXT NOT NULL DEFAULT '',
    b_item     INTEGER REFERENCES rack_item (id) ON DELETE CASCADE,
    b_port     TEXT NOT NULL DEFAULT '',
    b_room     INTEGER REFERENCES room (id) ON DELETE SET NULL,
    exit       TEXT NOT NULL DEFAULT '',
    color      TEXT NOT NULL DEFAULT 'blue',
    label      TEXT NOT NULL DEFAULT '',
    media      TEXT NOT NULL DEFAULT '',
    speed_mbps INTEGER NOT NULL DEFAULT 0,
    link_id    TEXT NOT NULL DEFAULT '',
    jack_id    INTEGER REFERENCES floor_item (id) ON DELETE SET NULL,
    jack_port  INTEGER NOT NULL DEFAULT 0
);
INSERT INTO rack_cable (id, a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id, jack_id, jack_port)
SELECT id, a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id, jack_id, jack_port FROM keep_cable;
CREATE INDEX rack_cable_a ON rack_cable (a_item, a_port);
CREATE INDEX rack_cable_b ON rack_cable (b_item, b_port) WHERE b_item IS NOT NULL;
CREATE INDEX rack_cable_link ON rack_cable (link_id) WHERE link_id != '';
CREATE INDEX rack_cable_jack ON rack_cable (jack_id, jack_port) WHERE jack_id IS NOT NULL;

INSERT INTO power_feed SELECT * FROM keep_feed;
INSERT INTO floor_item SELECT * FROM keep_floor;
INSERT INTO device_bmc SELECT * FROM keep_bmc;
DROP TABLE keep_cable;
DROP TABLE keep_feed;
DROP TABLE keep_floor;
DROP TABLE keep_bmc;
DELETE FROM rack_undo;

-- +goose Down
-- Rooms go, with the gear in them; a cable from a rack to one leaves the rack to the room's name.
DELETE FROM rack_undo;
DELETE FROM rack_cable WHERE a_item IN (SELECT id FROM rack_item WHERE room_id IS NOT NULL)
    AND (b_item IS NULL OR b_item IN (SELECT id FROM rack_item WHERE room_id IS NOT NULL));
UPDATE rack_cable SET exit = (SELECT m.name FROM rack_item i JOIN room m ON m.id = i.room_id WHERE i.id = b_item), b_item = NULL, b_port = ''
    WHERE b_item IN (SELECT id FROM rack_item WHERE room_id IS NOT NULL);
UPDATE rack_cable SET exit = (SELECT m.name FROM rack_item i JOIN room m ON m.id = i.room_id WHERE i.id = a_item),
    a_item = b_item, a_port = b_port, b_item = NULL, b_port = ''
    WHERE a_item IN (SELECT id FROM rack_item WHERE room_id IS NOT NULL);
DELETE FROM rack_item WHERE room_id IS NOT NULL;

CREATE TEMP TABLE keep_cable AS SELECT * FROM rack_cable;
CREATE TEMP TABLE keep_feed  AS SELECT * FROM power_feed WHERE rack_item_id IS NOT NULL;
CREATE TEMP TABLE keep_floor AS SELECT * FROM floor_item WHERE rack_item_id IS NOT NULL;
CREATE TEMP TABLE keep_bmc   AS SELECT * FROM device_bmc WHERE host_item_id IS NOT NULL;
DROP TABLE rack_cable;
CREATE TABLE rack_item_old (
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
    height    INTEGER NOT NULL CHECK (height BETWEEN 1 AND 60),
    shelf_id  INTEGER REFERENCES rack_item_old (id) ON DELETE CASCADE,
    slot      INTEGER NOT NULL DEFAULT 0,
    side      TEXT NOT NULL DEFAULT 'front' CHECK (side IN ('front', 'rear')),
    depth     TEXT NOT NULL DEFAULT '' CHECK (depth IN ('', 'full', 'half')),
    gear      TEXT NOT NULL DEFAULT '',
    parts     TEXT NOT NULL DEFAULT '',
    mount     TEXT NOT NULL DEFAULT '' CHECK (mount IN ('', 'upright')),
    across    TEXT NOT NULL DEFAULT '' CHECK (across IN ('', 'left', 'right')),
    cols      INTEGER NOT NULL DEFAULT 0 CHECK (cols BETWEEN 0 AND 3),
    edge      TEXT NOT NULL DEFAULT '' CHECK (edge IN ('', 'top', 'bottom', 'left', 'right')),
    orientation TEXT NOT NULL DEFAULT '' CHECK (orientation IN ('', 'horizontal', 'vertical')),
    panel_id  TEXT NOT NULL DEFAULT ''
        CHECK (panel_id = '' OR (kind = 'patch' AND (panel_id GLOB '[A-Z]' OR panel_id GLOB '[A-Z][A-Z]')))
);
INSERT INTO rack_item_old (id, rack_id, kind, device_id, label, model, preset, ports, position, height, shelf_id, slot, side, depth, gear, parts, mount, across, cols, edge, orientation, panel_id)
SELECT id, rack_id, kind, device_id, label, model, preset, ports, position, height, shelf_id, slot, side, depth, gear, parts, mount, across, cols, edge, orientation, panel_id
FROM rack_item ORDER BY shelf_id IS NOT NULL, id;
DROP TABLE rack_item;
ALTER TABLE rack_item_old RENAME TO rack_item;
CREATE INDEX rack_item_by_rack ON rack_item (rack_id);

CREATE TABLE rack_cable (
    id         INTEGER PRIMARY KEY,
    a_item     INTEGER NOT NULL REFERENCES rack_item (id) ON DELETE CASCADE,
    a_port     TEXT NOT NULL CHECK (length(a_port) BETWEEN 1 AND 64),
    b_item     INTEGER REFERENCES rack_item (id) ON DELETE CASCADE,
    b_port     TEXT NOT NULL DEFAULT '' CHECK (length(b_port) <= 64),
    exit       TEXT NOT NULL DEFAULT '' CHECK (length(exit) <= 80),
    color      TEXT NOT NULL DEFAULT 'blue',
    label      TEXT NOT NULL DEFAULT '',
    media      TEXT NOT NULL DEFAULT '' CHECK (media IN ('', 'copper', 'fiber', 'dac')),
    speed_mbps INTEGER NOT NULL DEFAULT 0 CHECK (speed_mbps BETWEEN 0 AND 1000000),
    link_id    TEXT NOT NULL DEFAULT '',
    jack_id    INTEGER REFERENCES floor_item (id) ON DELETE SET NULL,
    jack_port  INTEGER NOT NULL DEFAULT 0,
    CHECK ((b_item IS NULL) = (b_port = '')),
    CHECK (b_item IS NOT NULL OR exit != ''),
    CHECK (NOT (a_item = b_item AND a_port = b_port))
);
INSERT INTO rack_cable (id, a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id, jack_id, jack_port)
SELECT id, a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id, jack_id, jack_port FROM keep_cable;
CREATE UNIQUE INDEX rack_cable_a ON rack_cable (a_item, a_port);
CREATE UNIQUE INDEX rack_cable_b ON rack_cable (b_item, b_port) WHERE b_item IS NOT NULL;
CREATE INDEX rack_cable_link ON rack_cable (link_id) WHERE link_id != '';
CREATE UNIQUE INDEX rack_cable_jack ON rack_cable (jack_id, jack_port) WHERE jack_id IS NOT NULL;

INSERT INTO power_feed SELECT * FROM keep_feed;
INSERT INTO floor_item SELECT * FROM keep_floor;
INSERT INTO device_bmc SELECT * FROM keep_bmc;
DROP TABLE keep_cable;
DROP TABLE keep_feed;
DROP TABLE keep_floor;
DROP TABLE keep_bmc;
UPDATE rack SET room_id = NULL;
ALTER TABLE rack DROP COLUMN room_id;
DROP TABLE room;

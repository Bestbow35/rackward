-- M23: floor plans, wall jacks, Wi-Fi (decision 0038).
-- wifi_info is written by SaveCycle (discovery); every other table here is
-- written only by the API: floors are drawn by the user, never discovered.

-- +goose Up

-- Each access point's radios and clients as of its last read (model.WiFiAP).
CREATE TABLE wifi_info (
    key     TEXT PRIMARY KEY,
    source  TEXT NOT NULL,
    read_at TEXT NOT NULL,
    data    TEXT NOT NULL
);

-- A floor plan: a rectangle in metres, optionally under an uploaded image
-- (stretched over the whole rectangle), with the user's walls and rooms.
CREATE TABLE floor (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    width_m    REAL NOT NULL CHECK (width_m > 0 AND width_m <= 500),
    height_m   REAL NOT NULL CHECK (height_m > 0 AND height_m <= 500),
    drawing    TEXT NOT NULL DEFAULT '{"walls":[],"rooms":[]}',
    image      BLOB,
    image_type TEXT NOT NULL DEFAULT '',
    image_sha  TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

-- Something placed on a floor, at (x, y) metres from its top-left corner:
-- an inventory device (an AP, a camera…), a wall jack, a rack, a patch panel
-- (a rack item) or anything else (a label and an icon).
CREATE TABLE floor_item (
    id           INTEGER PRIMARY KEY,
    floor_id     INTEGER NOT NULL REFERENCES floor (id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('device', 'jack', 'rack', 'panel', 'other')),
    device_id    TEXT REFERENCES device (id) ON DELETE SET NULL,
    rack_id      INTEGER REFERENCES rack (id) ON DELETE CASCADE,
    rack_item_id INTEGER REFERENCES rack_item (id) ON DELETE CASCADE,
    label        TEXT NOT NULL DEFAULT '',
    icon         TEXT NOT NULL DEFAULT '',
    ports        INTEGER NOT NULL DEFAULT 0 CHECK (ports BETWEEN 0 AND 24),
    x            REAL NOT NULL,
    y            REAL NOT NULL,
    CHECK (kind = 'jack' OR ports = 0),
    CHECK (kind != 'jack' OR (ports >= 1 AND label != '')),
    CHECK (kind = 'rack' OR rack_id IS NULL),
    CHECK (kind != 'rack' OR rack_id IS NOT NULL),
    CHECK (kind = 'panel' OR rack_item_id IS NULL),
    CHECK (kind != 'panel' OR rack_item_id IS NOT NULL),
    CHECK (kind IN ('device', 'other') OR device_id IS NULL)
);
CREATE INDEX floor_item_floor ON floor_item (floor_id);
CREATE UNIQUE INDEX floor_item_device ON floor_item (device_id) WHERE device_id IS NOT NULL;
CREATE UNIQUE INDEX floor_item_rack ON floor_item (rack_id) WHERE rack_id IS NOT NULL;
CREATE UNIQUE INDEX floor_item_panel ON floor_item (rack_item_id) WHERE rack_item_id IS NOT NULL;
CREATE UNIQUE INDEX floor_item_jack ON floor_item (floor_id, label) WHERE kind = 'jack';

-- A wall jack's port: its label, and the device port it's wired straight to
-- when no rack is in between (a run into a rack is a rack_cable below).
CREATE TABLE jack_port (
    item_id   INTEGER NOT NULL REFERENCES floor_item (id) ON DELETE CASCADE,
    port      INTEGER NOT NULL CHECK (port BETWEEN 1 AND 24),
    label     TEXT NOT NULL DEFAULT '',
    device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    iface     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (item_id, port)
);
CREATE UNIQUE INDEX jack_port_device ON jack_port (device_id, iface) WHERE device_id IS NOT NULL;

-- A rack cable that leaves the rack may end at a wall jack's port: the
-- in-wall run. exit keeps the jack's name, so the rack still says where it
-- goes if the jack is deleted.
ALTER TABLE rack_cable ADD COLUMN jack_id INTEGER REFERENCES floor_item (id) ON DELETE SET NULL;
ALTER TABLE rack_cable ADD COLUMN jack_port INTEGER NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX rack_cable_jack ON rack_cable (jack_id, jack_port) WHERE jack_id IS NOT NULL;

-- +goose Down
CREATE TABLE rack_cable_old (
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
    CHECK ((b_item IS NULL) = (b_port = '')),
    CHECK (b_item IS NOT NULL OR exit != ''),
    CHECK (NOT (a_item = b_item AND a_port = b_port))
);
INSERT INTO rack_cable_old (id, a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id)
SELECT id, a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id FROM rack_cable;
DROP TABLE rack_cable;
ALTER TABLE rack_cable_old RENAME TO rack_cable;
CREATE UNIQUE INDEX rack_cable_a ON rack_cable (a_item, a_port);
CREATE UNIQUE INDEX rack_cable_b ON rack_cable (b_item, b_port) WHERE b_item IS NOT NULL;
CREATE INDEX rack_cable_link ON rack_cable (link_id) WHERE link_id != '';
DROP TABLE jack_port;
DROP TABLE floor_item;
DROP TABLE floor;
DROP TABLE wifi_info;

-- Rack cables, second pass (decision 0019): cables may join ports in
-- different racks, or leave the rack (b_item NULL, exit = where it goes).
-- media / speed_mbps describe the cable (copper, fiber, dac; 0 = from the live
-- link). link_id ties cables to the discovered link they carry, so the rack
-- draws the route instead of the discovered line. A patch panel's back is the
-- port "r<N>" next to its front "<N>".

-- +goose Up
CREATE TABLE rack_cable_new (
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
INSERT INTO rack_cable_new (id, a_item, a_port, b_item, b_port, color, label)
SELECT id, a_item, a_port, b_item, b_port, color, label FROM rack_cable;
DROP TABLE rack_cable;
ALTER TABLE rack_cable_new RENAME TO rack_cable;
CREATE UNIQUE INDEX rack_cable_a ON rack_cable (a_item, a_port);
CREATE UNIQUE INDEX rack_cable_b ON rack_cable (b_item, b_port) WHERE b_item IS NOT NULL;
CREATE INDEX rack_cable_link ON rack_cable (link_id) WHERE link_id != '';

-- +goose Down
DELETE FROM rack_cable WHERE b_item IS NULL;
CREATE TABLE rack_cable_old (
    id     INTEGER PRIMARY KEY,
    a_item INTEGER NOT NULL REFERENCES rack_item (id) ON DELETE CASCADE,
    a_port TEXT NOT NULL CHECK (length(a_port) BETWEEN 1 AND 64),
    b_item INTEGER NOT NULL REFERENCES rack_item (id) ON DELETE CASCADE,
    b_port TEXT NOT NULL CHECK (length(b_port) BETWEEN 1 AND 64),
    color  TEXT NOT NULL DEFAULT 'blue',
    label  TEXT NOT NULL DEFAULT '',
    CHECK (NOT (a_item = b_item AND a_port = b_port))
);
INSERT INTO rack_cable_old (id, a_item, a_port, b_item, b_port, color, label)
SELECT id, a_item, a_port, b_item, b_port, color, label FROM rack_cable;
DROP TABLE rack_cable;
ALTER TABLE rack_cable_old RENAME TO rack_cable;
CREATE UNIQUE INDEX rack_cable_a ON rack_cable (a_item, a_port);
CREATE UNIQUE INDEX rack_cable_b ON rack_cable (b_item, b_port);
CREATE INDEX rack_cable_by_b ON rack_cable (b_item);

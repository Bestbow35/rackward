-- A map view's own grouping, independent of the discovered cables. Only
-- 'main' is used for now. Coordinates are absolute, like those in layout.
-- +goose Up
CREATE TABLE map_zone (
    view_id   TEXT NOT NULL,
    id        TEXT NOT NULL,
    parent_id TEXT,
    position  INTEGER NOT NULL,
    name      TEXT NOT NULL,
    color     TEXT NOT NULL,
    x         INTEGER NOT NULL,
    y         INTEGER NOT NULL,
    w         INTEGER NOT NULL,
    h         INTEGER NOT NULL,
    locked    INTEGER NOT NULL,
    PRIMARY KEY (view_id, id),
    FOREIGN KEY (view_id, parent_id) REFERENCES map_zone (view_id, id) DEFERRABLE INITIALLY DEFERRED
);

-- A device has at most one direct parent in a view. It keeps its place
-- while absent. Deleting the device removes only its assignment.
CREATE TABLE map_zone_member (
    view_id   TEXT NOT NULL,
    zone_id   TEXT NOT NULL,
    device_id TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    PRIMARY KEY (view_id, device_id),
    FOREIGN KEY (view_id, zone_id) REFERENCES map_zone (view_id, id) ON DELETE CASCADE
);
CREATE INDEX map_zone_member_zone ON map_zone_member (view_id, zone_id);

-- Zone moves translate pinned clients by their access point's delta.
CREATE INDEX layout_anchor ON layout (anchor_id) WHERE anchor_id IS NOT NULL;

-- +goose Down
DROP INDEX layout_anchor;
DROP TABLE map_zone_member;
DROP TABLE map_zone;

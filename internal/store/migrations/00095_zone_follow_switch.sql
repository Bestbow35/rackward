-- A zone can take in the clients plugged into its switches (decision 0205),
-- off unless someone turns it on. Who they are is read from the cables, not
-- stored. Their layout.anchor_id is the zone they were given a place in.
-- +goose Up
ALTER TABLE map_zone ADD COLUMN follow INTEGER NOT NULL DEFAULT 0;

-- Devices set to "No zone" by hand: they don't follow their switch.
CREATE TABLE map_zone_none (
    view_id   TEXT NOT NULL,
    device_id TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    PRIMARY KEY (view_id, device_id)
);

-- +goose Down
DROP TABLE map_zone_none;
ALTER TABLE map_zone DROP COLUMN follow;

-- Racks (decision 0111): several things on one shelf, gear on the rear rails, and undo.
--   shelf_id: the shelf this stands on (its rack, position, height and side are the shelf's); slot: its place, 0 = left
--   side:     the rails it is screwed to
--   depth:    '' = by kind (a server fills the rack's depth, a patch panel doesn't); full depth blocks both sides
-- rack_undo keeps the racks as they were before each change (racks, items and cables, plus what pointed at them).

-- +goose Up
ALTER TABLE rack_item ADD COLUMN shelf_id INTEGER REFERENCES rack_item (id) ON DELETE CASCADE;
ALTER TABLE rack_item ADD COLUMN slot INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rack_item ADD COLUMN side TEXT NOT NULL DEFAULT 'front' CHECK (side IN ('front', 'rear'));
ALTER TABLE rack_item ADD COLUMN depth TEXT NOT NULL DEFAULT '' CHECK (depth IN ('', 'full', 'half'));
CREATE TABLE rack_undo (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    at     TEXT NOT NULL,
    what   TEXT NOT NULL,             -- "Removed patch-01"
    merge  TEXT NOT NULL DEFAULT '',  -- changes with the same key soon after each other are one step
    before TEXT NOT NULL,
    after  TEXT NOT NULL              -- a hash: undone only while the racks are still as this change left them
);

-- +goose Down
DROP TABLE rack_undo;
DELETE FROM rack_item WHERE shelf_id IS NOT NULL OR side = 'rear';
ALTER TABLE rack_item DROP COLUMN depth;
ALTER TABLE rack_item DROP COLUMN side;
ALTER TABLE rack_item DROP COLUMN slot;
ALTER TABLE rack_item DROP COLUMN shelf_id;

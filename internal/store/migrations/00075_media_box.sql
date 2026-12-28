-- Media boxes (decision 0154): a rack whose positions are numbered mounting holes, and gear lying flat or standing
-- upright at the left, middle or right of its backboard.
--   rack.form:        '' = a rack counted in U, 'box' = a structured media enclosure counted in holes (hole 1 lowest)
--   rack_item.mount:  '' = lies flat, 'upright'
--   rack_item.across: 'left' | '' (middle) | 'right'
--   rack_item.cols:   the thirds of the box's width it takes, 1-3 (0 in a rack)
--   rack_item.edge:   the side of a box item its ports face ('' = up, or toward the middle when upright)
-- The kept undo steps are dropped: they are compared with the racks' rows, which now have more columns.

-- +goose Up
ALTER TABLE rack ADD COLUMN form TEXT NOT NULL DEFAULT '' CHECK (form IN ('', 'box'));
ALTER TABLE rack_item ADD COLUMN mount TEXT NOT NULL DEFAULT '' CHECK (mount IN ('', 'upright'));
ALTER TABLE rack_item ADD COLUMN across TEXT NOT NULL DEFAULT '' CHECK (across IN ('', 'left', 'right'));
ALTER TABLE rack_item ADD COLUMN cols INTEGER NOT NULL DEFAULT 0 CHECK (cols BETWEEN 0 AND 3);
ALTER TABLE rack_item ADD COLUMN edge TEXT NOT NULL DEFAULT '' CHECK (edge IN ('', 'top', 'bottom', 'left', 'right'));
DELETE FROM rack_undo;

-- +goose Down
DELETE FROM rack_undo;
DELETE FROM rack_item WHERE shelf_id IS NOT NULL AND rack_id IN (SELECT id FROM rack WHERE form = 'box');
DELETE FROM rack_item WHERE rack_id IN (SELECT id FROM rack WHERE form = 'box');
DELETE FROM rack WHERE form = 'box';
ALTER TABLE rack_item DROP COLUMN edge;
ALTER TABLE rack_item DROP COLUMN cols;
ALTER TABLE rack_item DROP COLUMN across;
ALTER TABLE rack_item DROP COLUMN mount;
ALTER TABLE rack DROP COLUMN form;

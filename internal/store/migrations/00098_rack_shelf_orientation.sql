-- A shelf item's display orientation in racks measured in U. Empty follows the model.
-- Old undo snapshots still work because the empty value is omitted.

-- +goose Up
ALTER TABLE rack_item ADD COLUMN orientation TEXT NOT NULL DEFAULT '' CHECK (orientation IN ('', 'horizontal', 'vertical'));

-- +goose Down
-- Older builds can't compare or restore undo steps containing this column.
DELETE FROM rack_undo;
ALTER TABLE rack_item DROP COLUMN orientation;

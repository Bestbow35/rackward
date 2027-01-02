-- A patch panel's printed port prefix. Existing panels keep their bare numbers.
-- Check uniqueness after a whole move or swap, when both shelves are in place.

-- +goose Up
ALTER TABLE rack_item ADD COLUMN panel_id TEXT NOT NULL DEFAULT ''
    CHECK (panel_id = '' OR (kind = 'patch' AND (panel_id GLOB '[A-Z]' OR panel_id GLOB '[A-Z][A-Z]')));

-- +goose Down
-- Older builds can't compare or restore undo steps containing this column.
DELETE FROM rack_undo;
ALTER TABLE rack_item DROP COLUMN panel_id;

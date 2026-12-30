-- DIN rails (decision 0195): a wall or a control panel with one or more rails, each counted as one unit (rail 1 lowest).
-- A rail is a rack_item of the kind 'shelf' and preset 'din-rail'; what is clipped on it stands on that shelf.
--   rack.form: '' = a rack counted in U, 'box' = a media box counted in holes, 'din' = rails
-- The CHECK can't be changed in place, so the column is made anew.
-- The kept undo steps are dropped: they are compared with the racks' rows.

-- +goose Up
ALTER TABLE rack ADD COLUMN form_new TEXT NOT NULL DEFAULT '' CHECK (form_new IN ('', 'box', 'din'));
UPDATE rack SET form_new = form;
ALTER TABLE rack DROP COLUMN form;
ALTER TABLE rack RENAME COLUMN form_new TO form;
DELETE FROM rack_undo;

-- +goose Down
DELETE FROM rack_undo;
DELETE FROM rack_item WHERE shelf_id IS NOT NULL AND rack_id IN (SELECT id FROM rack WHERE form = 'din');
DELETE FROM rack_item WHERE rack_id IN (SELECT id FROM rack WHERE form = 'din');
DELETE FROM rack WHERE form = 'din';
ALTER TABLE rack ADD COLUMN form_old TEXT NOT NULL DEFAULT '' CHECK (form_old IN ('', 'box'));
UPDATE rack SET form_old = form;
ALTER TABLE rack DROP COLUMN form;
ALTER TABLE rack RENAME COLUMN form_old TO form;

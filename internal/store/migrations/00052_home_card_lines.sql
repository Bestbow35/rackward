-- The lines a Home card shows (decision 0104): its own choice for each, over the page's.

-- +goose Up

-- NULL = as the page's settings say (show_address, show_device, show_guest, show_description in home_look);
-- 1 = shown on this card, 0 = hidden on it.
ALTER TABLE home_tile ADD COLUMN show_address INTEGER;
ALTER TABLE home_tile ADD COLUMN show_device INTEGER;
ALTER TABLE home_tile ADD COLUMN show_guest INTEGER;
ALTER TABLE home_tile ADD COLUMN show_description INTEGER;

-- +goose Down
ALTER TABLE home_tile DROP COLUMN show_description;
ALTER TABLE home_tile DROP COLUMN show_guest;
ALTER TABLE home_tile DROP COLUMN show_device;
ALTER TABLE home_tile DROP COLUMN show_address;

-- What a USB device is plugged into: that machine's device ID, '' when no scan has found it.

-- +goose Up
ALTER TABLE device ADD COLUMN attached_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE device DROP COLUMN attached_id;

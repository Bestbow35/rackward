-- Gear library (decision 0119): the exact model of a rack item and of a device, the parts in it, and the user's own gear.
--   gear:  a model of the library ("ubiquiti-udm-pro"), the user's own ("my/…") or a NetBox type ("nb/…"); '' = only preset
--   parts: JSON, slot → part, only where it differs from the model's usual parts
-- preset stays: it draws what has no exact model, and an older version still reads it.
-- Undo steps compare whole rows, so those saved before these columns can't be undone any more: they go.

-- +goose Up
ALTER TABLE rack_item ADD COLUMN gear TEXT NOT NULL DEFAULT '';
ALTER TABLE rack_item ADD COLUMN parts TEXT NOT NULL DEFAULT '';
ALTER TABLE faceplate_override ADD COLUMN parts TEXT NOT NULL DEFAULT '';
CREATE TABLE gear_custom (
    id         TEXT PRIMARY KEY CHECK (id LIKE 'my/%'),
    data       TEXT NOT NULL,         -- JSON, the fields of a gear file
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
DELETE FROM rack_undo;

-- +goose Down
DELETE FROM rack_undo;
DROP TABLE gear_custom;
ALTER TABLE faceplate_override DROP COLUMN parts;
ALTER TABLE rack_item DROP COLUMN parts;
ALTER TABLE rack_item DROP COLUMN gear;

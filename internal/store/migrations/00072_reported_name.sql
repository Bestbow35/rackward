-- Renamed devices (decision 0140): the name the source reports, kept next to the one the user gave (name, locked in manual_fields).

-- +goose Up
ALTER TABLE device ADD COLUMN reported_name TEXT NOT NULL DEFAULT '';
UPDATE device SET reported_name = name WHERE source <> 'manual';

-- +goose Down
ALTER TABLE device DROP COLUMN reported_name;

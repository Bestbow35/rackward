-- Your own type for a device (decision 0209): the type its source reports, kept next to the one the user chose (kind, locked in manual_fields).

-- +goose Up
ALTER TABLE device ADD COLUMN reported_kind TEXT NOT NULL DEFAULT '';
UPDATE device SET reported_kind = kind WHERE source <> 'manual';

-- +goose Down
ALTER TABLE device DROP COLUMN reported_kind;

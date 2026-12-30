-- How a guest was put there (decision 0183): its compose folder, Helm release, Proxmox helper script… (model.Install), '' when
-- its source doesn't say.

-- +goose Up
ALTER TABLE device ADD COLUMN install TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE device DROP COLUMN install;

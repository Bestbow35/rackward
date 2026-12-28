-- A container's port as other containers reach it, when its host publishes it under another number (decision 0169): a reverse
-- proxy on the same Docker network names that one, Rackward checks the published one. 0 = the same, or not known.

-- +goose Up
ALTER TABLE service_hint ADD COLUMN inner_port INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE service_hint DROP COLUMN inner_port;

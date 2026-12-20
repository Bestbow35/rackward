-- The Sonarr / Radarr app that handles a request and the item's page in it (decision 0087): the Media page links there.
-- Empty until known. held: the app says something holds the request up, though not for long enough to be stuck.

-- +goose Up
ALTER TABLE media_request ADD COLUMN manager TEXT NOT NULL DEFAULT '';
ALTER TABLE media_request ADD COLUMN manager_path TEXT NOT NULL DEFAULT '';
ALTER TABLE media_request ADD COLUMN held INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE media_request DROP COLUMN held;
ALTER TABLE media_request DROP COLUMN manager_path;
ALTER TABLE media_request DROP COLUMN manager;

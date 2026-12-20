-- Where a request's file sits in the library, as its Radarr / Sonarr names it, and where its download is, as the
-- download client names it (decision 0086): the Media page's trace shows them. Empty until known.

-- +goose Up
ALTER TABLE media_request ADD COLUMN path TEXT NOT NULL DEFAULT '';
ALTER TABLE media_request ADD COLUMN download_path TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE media_request DROP COLUMN download_path;
ALTER TABLE media_request DROP COLUMN path;

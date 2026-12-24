-- Requests made in a media server itself (decision 0127): the apps people ask for titles in, and a request someone
-- has to add by hand.

-- +goose Up
ALTER TABLE media_app ADD COLUMN takes_requests INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_request ADD COLUMN waits INTEGER NOT NULL DEFAULT 0;
UPDATE media_app SET takes_requests = 1 WHERE kind = 'seerr';

-- +goose Down
ALTER TABLE media_request DROP COLUMN waits;
ALTER TABLE media_app DROP COLUMN takes_requests;

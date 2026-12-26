-- Custom apps on the Media page (decision 0134): what one runs on (a device's ID) and which app it sends requests to.
-- unchecked: nothing says whether it is up, so its status "up" is not a finding.

-- +goose Up
ALTER TABLE media_source ADD COLUMN runs_on TEXT NOT NULL DEFAULT '';
ALTER TABLE media_source ADD COLUMN sends_to TEXT NOT NULL DEFAULT '';
ALTER TABLE media_app ADD COLUMN unchecked INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE media_app DROP COLUMN unchecked;
ALTER TABLE media_source DROP COLUMN sends_to;
ALTER TABLE media_source DROP COLUMN runs_on;

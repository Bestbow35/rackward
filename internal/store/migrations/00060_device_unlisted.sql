-- A guest or app missing from the last trusted list of the system it runs on (decision 0124): probably deleted. Alerts
-- about it wait until that is certain.

-- +goose Up
ALTER TABLE device ADD COLUMN unlisted INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE device DROP COLUMN unlisted;

-- A media server's library scan: running and how far, or how the last one ended (decision 0090). '' when it doesn't say.

-- +goose Up
ALTER TABLE media_app ADD COLUMN scan TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE media_app DROP COLUMN scan;

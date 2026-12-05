-- A Wi-Fi device dragged on the map is pinned where it was put. anchor_id is the access
-- point it was on when pinned: if it later joins another one, the pin is dropped and it is
-- placed under the new one (decision 0054). NULL for every other device.

-- +goose Up
ALTER TABLE layout ADD COLUMN anchor_id TEXT;

-- +goose Down
ALTER TABLE layout DROP COLUMN anchor_id;

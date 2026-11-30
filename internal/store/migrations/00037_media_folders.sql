-- Where each media app keeps things (decision 0046): its root folders, the
-- disks it sees, download folders or Plex libraries. Read every round; used to
-- find the NAS storage behind them.

-- +goose Up
ALTER TABLE media_app ADD COLUMN folders TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE media_app DROP COLUMN folders;

-- +goose Up
-- Optional user-specified speed (Mbps) on a manual link (0 = infer from port speed).
ALTER TABLE link ADD COLUMN speed_mbps INTEGER NOT NULL DEFAULT 0 CHECK (speed_mbps BETWEEN 0 AND 1000000);

-- +goose Down
ALTER TABLE link DROP COLUMN speed_mbps;

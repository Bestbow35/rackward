-- One fill level per pool, storage and filesystem per day, for when it will be full (decision 0133). Kept as long as
-- retention.check_rollups (a year).

-- +goose Up
CREATE TABLE storage_day (
    device_id TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL, -- pool | storage | filesystem
    name      TEXT NOT NULL,
    day       TEXT NOT NULL, -- YYYY-MM-DD, UTC
    used_pct  REAL NOT NULL,
    used      INTEGER, -- bytes; NULL when the source only gives a percentage
    total     INTEGER,
    PRIMARY KEY (device_id, kind, name, day)
) WITHOUT ROWID;
CREATE INDEX storage_day_day ON storage_day (day);

-- +goose Down
DROP TABLE storage_day;

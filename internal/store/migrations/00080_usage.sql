-- What machines use now (decision 0156): processor, memory, since when they run (model.Usage). One row per source and
-- machine, rewritten whole by every cycle. No history: only the last reading.

-- +goose Up
CREATE TABLE usage_info (
    key     TEXT PRIMARY KEY,
    source  TEXT NOT NULL,
    read_at TEXT NOT NULL,
    data    TEXT NOT NULL
);

-- +goose Down
DROP TABLE usage_info;

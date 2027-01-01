-- What CrowdSec blocks (decision 0211), as of its last read (model.Blocker).

-- +goose Up
CREATE TABLE blocker (
    source TEXT PRIMARY KEY,
    data   TEXT NOT NULL
);

-- +goose Down
DROP TABLE blocker;

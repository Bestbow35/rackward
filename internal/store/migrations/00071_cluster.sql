-- Kubernetes clusters (decision 0139): the apps of each and what in it uses what, as of its last read (model.Cluster).

-- +goose Up
CREATE TABLE cluster_info (
    source  TEXT PRIMARY KEY,
    read_at TEXT NOT NULL,
    data    TEXT NOT NULL
);

-- +goose Down
DROP TABLE cluster_info;

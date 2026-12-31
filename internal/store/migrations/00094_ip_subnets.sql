-- Subnet names (decision 0200). Written only by the API; discovery never reads
-- or writes this table.

-- +goose Up

-- The name someone gave a subnet. It is used instead of the one its sources
-- report, also when the subnet goes and comes back.
CREATE TABLE ip_subnet (
    cidr       TEXT PRIMARY KEY,           -- the network, like 10.0.20.0/24
    name       TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE ip_subnet;

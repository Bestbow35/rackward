-- Subnet VLANs said by hand and virtual addresses (decision 0206). Written only
-- by the API; a scan reads them and never changes them.

-- +goose Up
CREATE TABLE subnet_vlan (
    cidr       TEXT PRIMARY KEY,   -- the subnet, masked: 10.0.20.0/24
    vlan       INTEGER NOT NULL,   -- 1..4094
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);
-- An address that moves between devices (VRRP, keepalived, a cluster).
ALTER TABLE ip_record ADD COLUMN virtual INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE ip_record DROP COLUMN virtual;
DROP TABLE subnet_vlan;

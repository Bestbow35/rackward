-- M16: IPAM + VLAN matrix (decision 0031).

-- +goose Up

-- A port that passes every VLAN tag (no VLAN filtering), besides tagged_vlans.
ALTER TABLE interface ADD COLUMN vlan_all INTEGER NOT NULL DEFAULT 0 CHECK (vlan_all IN (0, 1));

-- Open IP conflicts: an address two or more devices carried in the same cycle.
-- Written only by SaveCycle from diff's State.Conflicts. device_ids is a JSON
-- list (sorted); missing_cycles counts cycles without the conflict (cleared
-- after gone_after_cycles).
CREATE TABLE ip_conflict (
    ip             TEXT PRIMARY KEY,
    device_ids     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(device_ids)),
    since          TEXT NOT NULL,
    last_seen      TEXT NOT NULL,
    missing_cycles INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE ip_conflict;
ALTER TABLE interface DROP COLUMN vlan_all;

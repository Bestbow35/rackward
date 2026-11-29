-- M13: what routers report about their networks (decision 0028).

-- +goose Up

-- One row per router source, as of the last cycle it answered. Rewritten
-- whole by SaveCycle (a source that failed keeps its row through diff).
-- device_id: the router's device, if known. The lists are JSON
-- (model.Network / Lease / Forward / VPNPeer).
CREATE TABLE router (
    source    TEXT PRIMARY KEY,               -- collector instance name
    kind      TEXT NOT NULL,                  -- openwrt | opnsense | pfsense
    device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    networks  TEXT NOT NULL DEFAULT '[]',
    leases    TEXT NOT NULL DEFAULT '[]',
    forwards  TEXT NOT NULL DEFAULT '[]',
    peers     TEXT NOT NULL DEFAULT '[]',
    missing   TEXT NOT NULL DEFAULT '[]'
);

-- +goose Down
DROP TABLE router;

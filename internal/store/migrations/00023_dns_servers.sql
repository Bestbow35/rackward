-- M15: what DNS / DHCP servers report (decision 0030).

-- +goose Up

-- One row per DNS / DHCP source, as of the last cycle it answered. Rewritten
-- whole by SaveCycle (a source that failed keeps its row through diff).
-- data: model.DNSServer as JSON (records, upstreams, blocking, pools, leases).
CREATE TABLE dns_server (
    source    TEXT PRIMARY KEY,               -- collector instance name
    kind      TEXT NOT NULL,                  -- pihole | adguard | technitium | kea
    device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    data      TEXT NOT NULL DEFAULT '{}'
);

-- +goose Down
DROP TABLE dns_server;

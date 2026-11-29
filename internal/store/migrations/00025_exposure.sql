-- M17: exposure audit (decision 0032).

-- +goose Up

-- A router's VPN servers (JSON list of model.VPNServer) and its UPnP state
-- (JSON model.UPnP, NULL = not read).
ALTER TABLE router ADD COLUMN vpn_servers TEXT NOT NULL DEFAULT '[]';
ALTER TABLE router ADD COLUMN upnp TEXT;

-- What the internet can reach, as of the last cycle: one row per exposure key
-- (forward | upnp | tunnel | domain | vpn). Written only by SaveCycle from diff's
-- State.Exposures (rewritten whole); missing_cycles counts cycles without it.
CREATE TABLE exposure (
    key            TEXT PRIMARY KEY,
    kind           TEXT NOT NULL,
    source         TEXT NOT NULL,
    label          TEXT NOT NULL,
    since          TEXT NOT NULL,
    last_seen      TEXT NOT NULL,
    missing_cycles INTEGER NOT NULL DEFAULT 0
);

-- Sources (routers, proxies, tunnels) whose exposures are already tracked: a
-- new exposure from one of them is news (exposure_new); a source read for the
-- first time (or on the first cycle after an upgrade) is inventory.
CREATE TABLE exposure_source (
    source TEXT PRIMARY KEY
);

-- +goose Down
DROP TABLE exposure_source;
DROP TABLE exposure;
ALTER TABLE router DROP COLUMN upnp;
ALTER TABLE router DROP COLUMN vpn_servers;

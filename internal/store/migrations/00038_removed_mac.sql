-- MAC addresses of deleted Proxmox guests (decision 0048): routers' ARP tables
-- and controllers' client lists name them for a while, which must not bring a
-- deleted guest back as a client. Rewritten by SaveCycle.

-- +goose Up
CREATE TABLE removed_mac (
    mac     TEXT PRIMARY KEY,
    seen_at TEXT NOT NULL                        -- deleted, or last mentioned
);

-- +goose Down
DROP TABLE removed_mac;

-- An access point's Wi-Fi group on the map (decision 0059): how its Wi-Fi devices are set out
-- in a grid under it, saved for the access point instead of per device, so devices that join,
-- leave or roam in are placed in it. Written only by the UI (PUT /api/wifi-groups/{id}).

-- +goose Up
CREATE TABLE wifi_group (
    ap_id      TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    by         TEXT NOT NULL CHECK (by IN ('rows', 'columns')),
    count      INTEGER NOT NULL CHECK (count BETWEEN 1 AND 99),
    gap_x      INTEGER NOT NULL CHECK (gap_x BETWEEN 0 AND 200),
    gap_y      INTEGER NOT NULL CHECK (gap_y BETWEEN 0 AND 200),
    -- The grid's top-left corner, relative to the access point's position.
    dx         REAL NOT NULL,
    dy         REAL NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Devices taken out of a Wi-Fi group by hand: they stay out, also after roaming away and back,
-- until they're added back.
CREATE TABLE wifi_group_out (
    ap_id     TEXT NOT NULL REFERENCES wifi_group (ap_id) ON DELETE CASCADE,
    device_id TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    PRIMARY KEY (ap_id, device_id)
);

-- +goose Down
DROP TABLE wifi_group_out;
DROP TABLE wifi_group;

-- Which access point a device is on, said by hand (decision 0136): for brands no source reads. One place per device; a
-- source that sees the device on Wi-Fi is believed first. Not a cable: it is never in link.

-- +goose Up
CREATE TABLE wifi_manual (
    device_id  TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    ap_id      TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    CHECK (ap_id <> device_id)
) WITHOUT ROWID;
CREATE INDEX wifi_manual_ap ON wifi_manual (ap_id);

-- +goose Down
DROP TABLE wifi_manual;

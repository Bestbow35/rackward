-- M21: power and UPS (decision 0036).

-- +goose Up

-- Each UPS / PDU / plug / server reading as of its last read
-- (diff.PowerState as JSON). Written only by SaveCycle (rewritten whole).
CREATE TABLE power_info (
    key     TEXT PRIMARY KEY,
    source  TEXT NOT NULL,
    read_at TEXT NOT NULL,
    data    TEXT NOT NULL
);

-- Hourly rollups of every reading (principle 6: no raw time series). A
-- reading without watts (a UPS that reports only its load) adds its load
-- percentage; internal/power turns it into watts with the rated power.
CREATE TABLE power_rollup (
    subject   TEXT NOT NULL, -- a reading's key: "ups:<device>/<name>"
    hour      TEXT NOT NULL, -- RFC 3339, the hour's start (UTC)
    samples   INTEGER NOT NULL DEFAULT 0,
    w_samples INTEGER NOT NULL DEFAULT 0,
    sum_w     REAL NOT NULL DEFAULT 0,
    max_w     REAL,
    l_samples INTEGER NOT NULL DEFAULT 0,
    sum_load  REAL NOT NULL DEFAULT 0,
    PRIMARY KEY (subject, hour)
);
CREATE INDEX power_rollup_hour ON power_rollup (hour);

-- What feeds what, typed in by the user (discovery never writes here): a
-- device, or a rack item not linked to one, plugged into a UPS, PDU or smart
-- plug (a reading's key), optionally at one of its outlets. A dual-PSU server
-- has two rows.
CREATE TABLE power_feed (
    id             INTEGER PRIMARY KEY,
    feed           TEXT NOT NULL,
    outlet         TEXT NOT NULL DEFAULT '',
    device_id      TEXT REFERENCES device (id) ON DELETE CASCADE,
    rack_item_id   INTEGER REFERENCES rack_item (id) ON DELETE CASCADE,
    created_at     TEXT NOT NULL,
    CHECK ((device_id IS NULL) != (rack_item_id IS NULL))
);
CREATE UNIQUE INDEX power_feed_device ON power_feed (feed, device_id) WHERE device_id IS NOT NULL;
CREATE UNIQUE INDEX power_feed_item ON power_feed (feed, rack_item_id) WHERE rack_item_id IS NOT NULL;

-- +goose Down
DROP TABLE power_feed;
DROP TABLE power_rollup;
DROP TABLE power_info;

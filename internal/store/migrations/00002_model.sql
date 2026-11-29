-- M2: the full data model (plan §4). Timestamps are UTC RFC 3339 text with ms.
-- IDs of discovered things are stable TEXT ids assigned by internal/diff, so a
-- device keeps its id across cycles and restarts. JSON columns are validated.
-- Every discovered row carries `source`; `manual_fields` lists fields the user
-- locked, which discovery never overwrites (enforced in the store's upserts).

-- +goose Up
CREATE TABLE device (
    id               TEXT PRIMARY KEY,
    correlate_id     TEXT,                       -- last correlate ID (a matching hint, not identity)
    kind             TEXT NOT NULL,              -- switch | router | ap | server | nas | unmanaged | client | other
    name             TEXT NOT NULL DEFAULT '',
    hostname         TEXT NOT NULL DEFAULT '',
    vendor           TEXT NOT NULL DEFAULT '',
    model            TEXT NOT NULL DEFAULT '',
    model_code       TEXT NOT NULL DEFAULT '',
    serial           TEXT NOT NULL DEFAULT '',
    os               TEXT NOT NULL DEFAULT '',
    os_version       TEXT NOT NULL DEFAULT '',
    mgmt_ip          TEXT NOT NULL DEFAULT '',
    chassis_id       TEXT NOT NULL DEFAULT '',
    macs             TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(macs)),
    parent_device_id TEXT REFERENCES device (id) ON DELETE SET NULL,  -- guest -> host
    guest_kind       TEXT NOT NULL DEFAULT '',   -- vm | lxc | container
    guest_id         TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'unknown',  -- up | down | unknown (as the source reports it)
    observed         INTEGER NOT NULL DEFAULT 0 CHECK (observed IN (0, 1)),
    source           TEXT NOT NULL,              -- unifi | mikrotik | swos | proxmox | manual …
    sources          TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(sources)),  -- collector names
    manual_fields    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(manual_fields)),
    present          INTEGER NOT NULL DEFAULT 1 CHECK (present IN (0, 1)),   -- 0 = gone
    missing_cycles   INTEGER NOT NULL DEFAULT 0,
    first_seen       TEXT NOT NULL,
    last_seen        TEXT NOT NULL,
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX device_by_parent ON device (parent_device_id);

CREATE TABLE interface (
    id                TEXT PRIMARY KEY,          -- <device id>/<name>  or  <device id>/mac:<mac>
    device_id         TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    name              TEXT NOT NULL DEFAULT '',
    label             TEXT NOT NULL DEFAULT '',
    aliases           TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(aliases)),
    mac               TEXT NOT NULL DEFAULT '',
    kind              TEXT NOT NULL DEFAULT '',  -- rj45 | sfp | sfp+ | qsfp | bond | bridge | vlan | virtual …
    port_index        INTEGER NOT NULL DEFAULT 0,
    speed_mbps        INTEGER NOT NULL DEFAULT 0,
    oper_up           INTEGER NOT NULL DEFAULT 0 CHECK (oper_up IN (0, 1)),
    poe_watts         REAL NOT NULL DEFAULT 0,
    native_vlan       INTEGER NOT NULL DEFAULT 0,
    tagged_vlans      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tagged_vlans)),
    bond_parent       TEXT NOT NULL DEFAULT '',  -- name of the bond interface on the same device
    bridge            TEXT NOT NULL DEFAULT '',
    lacp_partner      TEXT NOT NULL DEFAULT '',
    lacp_partner_port INTEGER NOT NULL DEFAULT 0,
    dom               TEXT CHECK (dom IS NULL OR json_valid(dom)),
    source            TEXT NOT NULL,
    manual_fields     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(manual_fields)),
    created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX interface_by_device ON interface (device_id);

-- Ends reference device + interface name: an end's port can be unknown ('').
CREATE TABLE link (
    id             TEXT PRIMARY KEY,
    a_device_id    TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    a_interface    TEXT NOT NULL DEFAULT '',
    a_bond         TEXT NOT NULL DEFAULT '',
    b_device_id    TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    b_interface    TEXT NOT NULL DEFAULT '',
    b_bond         TEXT NOT NULL DEFAULT '',
    source         TEXT NOT NULL,                -- lldp | lacp | fdb | manual
    confidence     INTEGER NOT NULL,             -- 100 lldp both, 80 lldp one, 60 lacp, 50 fdb, 100 manual
    evidence       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence)),
    sources        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(sources)),
    status         TEXT NOT NULL DEFAULT 'up' CHECK (status IN ('up', 'down')),
    missing_cycles INTEGER NOT NULL DEFAULT 0,
    first_seen     TEXT NOT NULL,
    last_seen      TEXT NOT NULL,
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX link_by_a ON link (a_device_id);
CREATE INDEX link_by_b ON link (b_device_id);

CREATE TABLE address (
    id         TEXT PRIMARY KEY,                 -- <device id>|<interface>|<ip>
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    interface  TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL,
    prefix_len INTEGER NOT NULL DEFAULT 0,
    vlan       INTEGER NOT NULL DEFAULT 0,
    source     TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX address_by_device ON address (device_id);
CREATE INDEX address_by_ip ON address (ip);

-- M5: services and checks.
CREATE TABLE "check" (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('tcp', 'http', 'icmp')),
    target     TEXT NOT NULL,
    interval_s INTEGER NOT NULL DEFAULT 60,
    timeout_s  INTEGER NOT NULL DEFAULT 5,
    expect     TEXT NOT NULL DEFAULT '',         -- e.g. status 200
    enabled    INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE service (
    id            INTEGER PRIMARY KEY,
    device_id     TEXT REFERENCES device (id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    port          INTEGER NOT NULL DEFAULT 0,
    protocol      TEXT NOT NULL DEFAULT '',
    url           TEXT NOT NULL DEFAULT '',
    source        TEXT NOT NULL,                 -- docker | proxmox | scan | manual
    manual_fields TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(manual_fields)),
    check_id      INTEGER REFERENCES "check" (id) ON DELETE SET NULL,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX service_by_device ON service (device_id);

CREATE TABLE check_result (                     -- raw, kept retention.check_results (7 d)
    id         INTEGER PRIMARY KEY,
    check_id   INTEGER NOT NULL REFERENCES "check" (id) ON DELETE CASCADE,
    ts         TEXT NOT NULL,
    ok         INTEGER NOT NULL CHECK (ok IN (0, 1)),
    latency_ms REAL,
    detail     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX check_result_by_check ON check_result (check_id, ts);

CREATE TABLE check_rollup (                     -- hourly, kept retention.check_rollups (1 y)
    check_id   INTEGER NOT NULL REFERENCES "check" (id) ON DELETE CASCADE,
    hour       TEXT NOT NULL,
    ok_count   INTEGER NOT NULL DEFAULT 0,
    fail_count INTEGER NOT NULL DEFAULT 0,
    p95_ms     REAL,
    PRIMARY KEY (check_id, hour)
);

-- M7: health.
CREATE TABLE health (
    id         INTEGER PRIMARY KEY,
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,                    -- disk | pool | storage | backup | sensor
    name       TEXT NOT NULL,
    status     TEXT NOT NULL,
    detail     TEXT CHECK (detail IS NULL OR json_valid(detail)),
    source     TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (device_id, kind, name)
);

CREATE TABLE event (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    ts         TEXT NOT NULL,
    kind       TEXT NOT NULL,
    device_id  TEXT REFERENCES device (id) ON DELETE SET NULL,
    link_id    TEXT,                             -- no FK: links can be dropped, the event stays
    service_id INTEGER REFERENCES service (id) ON DELETE SET NULL,
    summary    TEXT NOT NULL,
    before     TEXT CHECK (before IS NULL OR json_valid(before)),
    after      TEXT CHECK (after IS NULL OR json_valid(after)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX event_by_ts ON event (ts);
CREATE INDEX event_by_device ON event (device_id, ts);

-- M6: alerts.
CREATE TABLE alert_rule (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    match       TEXT NOT NULL CHECK (json_valid(match)),
    notify_urls TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(notify_urls)),
    cooldown_s  INTEGER NOT NULL DEFAULT 0,
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE alert (
    id                      INTEGER PRIMARY KEY,
    rule_id                 INTEGER NOT NULL REFERENCES alert_rule (id) ON DELETE CASCADE,
    event_id                INTEGER NOT NULL REFERENCES event (id) ON DELETE CASCADE,
    state                   TEXT NOT NULL,       -- pending | sent | suppressed | recovered
    suppressed_by_device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    sent_at                 TEXT,
    created_at              TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE alert;
DROP TABLE alert_rule;
DROP TABLE event;
DROP TABLE health;
DROP TABLE check_rollup;
DROP TABLE check_result;
DROP TABLE service;
DROP TABLE "check";
DROP TABLE address;
DROP TABLE link;
DROP TABLE interface;
DROP TABLE device;

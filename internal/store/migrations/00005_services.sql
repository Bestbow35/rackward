-- M5: service discovery, check state and uptime (decision 0011).
-- `service` and `check` were sketched in 00002; this adds what the check loop needs.

-- +goose Up

-- Port hints from collectors (a Proxmox guest's notes name "http://…:3000"). Written by
-- SaveCycle like addresses: replaced for devices a cycle fully reports. A hint is only a
-- port to try: discovery confirms it on the device's own addresses before it becomes a service.
CREATE TABLE service_hint (
    device_id  TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port       INTEGER NOT NULL,
    protocol   TEXT NOT NULL DEFAULT '',        -- http | https | tcp
    url        TEXT NOT NULL DEFAULT '',
    source     TEXT NOT NULL,
    PRIMARY KEY (device_id, port, protocol)
);

-- One discovered service per device port; manual services (config) are keyed by name.
ALTER TABLE service ADD COLUMN first_seen TEXT NOT NULL DEFAULT '';
ALTER TABLE service ADD COLUMN last_seen  TEXT NOT NULL DEFAULT '';  -- last time discovery found it open
CREATE UNIQUE INDEX service_discovered ON service (device_id, port) WHERE source <> 'manual';
CREATE UNIQUE INDEX service_manual ON service (name) WHERE source = 'manual';

-- Check state, updated with every result (the raw results are in check_result).
ALTER TABLE "check" ADD COLUMN insecure INTEGER NOT NULL DEFAULT 0 CHECK (insecure IN (0, 1)); -- skip TLS verify
ALTER TABLE "check" ADD COLUMN status TEXT NOT NULL DEFAULT 'unknown'
    CHECK (status IN ('unknown', 'up', 'down', 'paused'));
ALTER TABLE "check" ADD COLUMN fails INTEGER NOT NULL DEFAULT 0;          -- consecutive failures
ALTER TABLE "check" ADD COLUMN since TEXT NOT NULL DEFAULT '';            -- when status last changed
ALTER TABLE "check" ADD COLUMN last_ts TEXT NOT NULL DEFAULT '';
ALTER TABLE "check" ADD COLUMN last_ok INTEGER NOT NULL DEFAULT 0;
ALTER TABLE "check" ADD COLUMN last_latency_ms REAL;
ALTER TABLE "check" ADD COLUMN last_detail TEXT NOT NULL DEFAULT '';
ALTER TABLE "check" ADD COLUMN manual INTEGER NOT NULL DEFAULT 0 CHECK (manual IN (0, 1)); -- edited by the user

CREATE INDEX check_result_by_ts ON check_result (ts);
CREATE INDEX check_rollup_by_hour ON check_rollup (hour);

-- +goose Down
DROP INDEX check_rollup_by_hour;
DROP INDEX check_result_by_ts;
ALTER TABLE "check" DROP COLUMN manual;
ALTER TABLE "check" DROP COLUMN last_detail;
ALTER TABLE "check" DROP COLUMN last_latency_ms;
ALTER TABLE "check" DROP COLUMN last_ok;
ALTER TABLE "check" DROP COLUMN last_ts;
ALTER TABLE "check" DROP COLUMN since;
ALTER TABLE "check" DROP COLUMN fails;
ALTER TABLE "check" DROP COLUMN status;
ALTER TABLE "check" DROP COLUMN insecure;
DROP INDEX service_manual;
DROP INDEX service_discovered;
ALTER TABLE service DROP COLUMN last_seen;
ALTER TABLE service DROP COLUMN first_seen;
DROP TABLE service_hint;

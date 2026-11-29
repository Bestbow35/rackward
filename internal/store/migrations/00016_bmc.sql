-- Management controllers (decision 0019): a device that is another machine's
-- iLO / iDRAC / IPMI. Its host is a device, or a rack item that isn't linked to
-- one (a server that is off, whose controller is still on the network). Set by
-- the user only; discovery never writes here. One controller per host.

-- +goose Up
CREATE TABLE device_bmc (
    device_id      TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    host_device_id TEXT REFERENCES device (id) ON DELETE CASCADE,
    host_item_id   INTEGER REFERENCES rack_item (id) ON DELETE CASCADE,
    CHECK ((host_device_id IS NULL) != (host_item_id IS NULL)),
    CHECK (host_device_id IS NULL OR host_device_id != device_id)
);
CREATE UNIQUE INDEX device_bmc_host_device ON device_bmc (host_device_id) WHERE host_device_id IS NOT NULL;
CREATE UNIQUE INDEX device_bmc_host_item ON device_bmc (host_item_id) WHERE host_item_id IS NOT NULL;

-- +goose Down
DROP TABLE device_bmc;

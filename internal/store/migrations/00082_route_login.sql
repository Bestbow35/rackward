-- Pangolin (decision 0158): what a visitor must get past before a route's app, and ports published without a name.

-- +goose Up
-- The table is made anew because its UNIQUE has to know ports. Rewritten whole by SaveCycle, so nothing refers to its ids.
CREATE TABLE route_new (
    id        INTEGER PRIMARY KEY,
    source    TEXT NOT NULL,                 -- collector instance name
    proxy     TEXT NOT NULL,                 -- caddy | npm | traefik | cloudflare | kubernetes | pangolin
    name      TEXT NOT NULL DEFAULT '',      -- the proxy's name for it; a tunnel's name; a Pangolin site
    host      TEXT NOT NULL,                 -- the domain, '' for a port
    path      TEXT NOT NULL DEFAULT '',
    port      INTEGER NOT NULL DEFAULT 0,    -- a public port without a name
    protocol  TEXT NOT NULL DEFAULT '',      -- of that port: tcp | udp
    backend   TEXT NOT NULL,                 -- http://10.0.0.5:3000, or 10.0.0.5:3000 when the source doesn't say what it speaks
    login     TEXT NOT NULL DEFAULT '',      -- '' = not known, 'none', or what is asked for: 'a PIN'
    tls       INTEGER NOT NULL DEFAULT 0 CHECK (tls IN (0, 1)),
    enabled   INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    UNIQUE (source, host, path, port, protocol, backend)
);
INSERT INTO route_new (source, proxy, name, host, path, backend, tls, enabled, device_id)
    SELECT source, proxy, name, host, path, backend, tls, enabled, device_id FROM route;
DROP TABLE route;
ALTER TABLE route_new RENAME TO route;
CREATE INDEX route_by_host ON route (host);

-- +goose Down
DROP INDEX route_by_host;
CREATE TABLE route_old (
    id        INTEGER PRIMARY KEY,
    source    TEXT NOT NULL,
    proxy     TEXT NOT NULL,
    name      TEXT NOT NULL DEFAULT '',
    host      TEXT NOT NULL,
    path      TEXT NOT NULL DEFAULT '',
    backend   TEXT NOT NULL,
    tls       INTEGER NOT NULL DEFAULT 0 CHECK (tls IN (0, 1)),
    enabled   INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    UNIQUE (source, host, path, backend)
);
INSERT INTO route_old (source, proxy, name, host, path, backend, tls, enabled, device_id)
    SELECT source, proxy, name, host, path, backend, tls, enabled, device_id FROM route WHERE host <> '';
DROP TABLE route;
ALTER TABLE route_old RENAME TO route;
CREATE INDEX route_by_host ON route (host);

-- M11: reverse proxies' and tunnels' routes (decision 0025).

-- +goose Up

-- What a proxy or tunnel answers for and where it sends it, as of the last
-- cycle its source answered. Rewritten whole by SaveCycle (a source that
-- failed keeps its rows through diff). device_id: the proxy's device, if known.
CREATE TABLE route (
    id        INTEGER PRIMARY KEY,
    source    TEXT NOT NULL,                 -- collector instance name
    proxy     TEXT NOT NULL,                 -- caddy | npm | traefik | cloudflare
    name      TEXT NOT NULL DEFAULT '',      -- the proxy's name for it
    host      TEXT NOT NULL,                 -- the domain
    path      TEXT NOT NULL DEFAULT '',
    backend   TEXT NOT NULL,                 -- http://10.0.0.5:3000
    tls       INTEGER NOT NULL DEFAULT 0 CHECK (tls IN (0, 1)),
    enabled   INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    device_id TEXT REFERENCES device (id) ON DELETE SET NULL,
    UNIQUE (source, host, path, backend)
);
CREATE INDEX route_by_host ON route (host);

-- +goose Down
DROP INDEX route_by_host;
DROP TABLE route;

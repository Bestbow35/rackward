# internal/backend
What is behind an address or name and a port: `New(state, services)`, then `Find(host, port, proxy)` or `Route(route)` → the device
("" = not known) and the service checked there (nil = none). "localhost" is the proxy's own device. Reads nothing itself.
- `internal/api` draws the chains of Domains and Exposure with it; the check loop asks it which proxied names lead to something
  without a check (decision 0169), so both always agree.
- The check of a name (source `name`) never counts as what answers at a port of its device: its port is where the proxy listens.

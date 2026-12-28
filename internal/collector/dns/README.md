# collector/dns — M15 (decision 0030)
DNS and DHCP servers: `pihole` (v6 REST API), `adguard` (AdGuard Home), `technitium` (Technitium DNS Server), `telltaledns`
(TelltaleDNS, decision 0170), `kea`
(Kea DHCPv4, by itself in Kea 3 or through 2.x's Control Agent; DHCP only). Five kinds, one package. Each reader parses into one
vendor-neutral `info`; `build` (dns.go) makes the snapshot, so the five behave the same.

What a snapshot holds:
- **The server**: an observed device (kind server) with the address in its URL; it merges with the guest or device
  that has it.
- **Port hints** on it: 53/tcp (DNS servers) and the web UI port. Checks discovery probes a device that isn't a
  guest at its hinted ports only, so a server on bare metal is checked too and a stopped one is one alert.
- **Health** (`model.HealthDNS`, read every cycle): `blocking` (on ok, off warning with when it comes back, failed
  warning); AdGuard `dns server` (degraded when its DNS server isn't running); Kea `dhcp4` (degraded when the agent
  answers but kea-dhcp4 doesn't).
- **`Snapshot.DNS`** (`model.DNSServer`): records, upstreams, blocking, pools, leases (a reservation and its active
  lease are one entry, `Static`). Carried like M13's routers (correlate → diff → `dns_server` table). No events.
- **`Snapshot.Names`** (`model.NameHint`): reservations and named clients (`NameChosen`), lease hostnames
  (`NameLease`), local A/AAAA records whose address has exactly one name (`NameChosen`). Correlate applies them to
  devices other sources found; they never make or merge devices.

TelltaleDNS runs no DHCP server: `dhcp/leases` are its router's leases and mDNS names, so they are name hints only. In a
cluster its first `blocking` row is the node asked. Records other than A, AAAA and CNAME are dropped at fetch.

Read-only: TelltaleDNS GET with a bearer token of scope `read`. Pi-hole GETs plus one allow-listed `POST /api/auth` (the session is kept; one re-login on 401). AdGuard
GET with basic auth. Technitium GET with the token in the query string (its API's way; errors carry the path only);
its errors come with HTTP 200 and are read from `status`. Kea: `POST /` (allow-listed) with only `config-get` and
`lease4-get-all` (`keaAllowed`). Every answer is re-encoded through its wire type at fetch, so secrets in configs
(Technitium TSIG keys and proxy password, Kea's lease-database password, Pi-hole's other settings) are never kept.
Pi-hole's text lines (hosts, CNAMEs, dhcp-hosts) have wire types that read and write the same text with the names
in fields of their own, so the scrubber replaces them; dnsmasq `id:` / `set:` tags are dropped.

Raw files: one JSON per call (Technitium's zone records in `zones/<n>.json`, its scopes with their reservations in `scopes/<n>.json`), `_url.txt`, `_at.txt` (lease and
pause times are made absolute with it), `_missing.txt`.

Fixtures: `testdata/{pihole/synthetic-v6,adguard/synthetic-0.107,technitium/synthetic-13,telltaledns/synthetic-0.14,kea/synthetic-2.6}/`
(synthetic, from each API's docs). Tests: `dns_test.go` (parsers, each reader's fetch over httptest: logins,
session reuse, tokens, Kea's allow-list and offline daemon, secrets dropped; wire types), `correlate/names_test.go`.

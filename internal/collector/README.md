# internal/collector — M1
`Collector` interface + `Snapshot` (plan §5) + a registry keyed by config type.
`httpx/` is the shared HTTP client; `all/` links every kind in (blank import).

Contract for every subpackage:
- `Collect(ctx)` returns what the source sees. **No store writes, no merging, no guessing.**
  (Reporting one thing once is not merging: e.g. UniFi lists a camera as a device *and*
  a client — that is one device.)
- Implement `Fetcher`: `Fetch(ctx) (Raw, error)` does all I/O, `Parse(Raw)` is pure. Register
  the parser with `RegisterParser` so `rackward probe <kind> -replay dir` and tests can run it.
- Raw file names are relative paths (`stat/device.json`, `nodes/<node>/network.json`, `sys.b`)
  — they are also the fixture layout under `testdata/<kind>/<variant>/`.
- Honour `ctx` on every request; use `httpx` (per-request timeout, TLS verify on, `insecure`
  logged as a warning, `cert_sha256` accepts one certificate only (decision 0204: pass it wherever `insecure` goes), non-GET requests refused unless allow-listed, digest/basic/header auth).
- Export `WireType(file) any` for JSON sources: the fixture scrubber re-encodes captures through
  these types (dropping every unread field). Tag identifying strings `scrub:"name|host|label|serial"`.
- Keys (`Device.Key`) only need to be unique within one snapshot; `correlate` assigns IDs.
- Health (M7, decision 0016): read only when `collector.HealthDue(ctx, name)` (every `schedule.health`).
  Report the source's verdict as `Health.Status` + `Reasons`, the numbers as facts (`UsedPct`,
  `LifeLeftPct`, `TempC`, `LastScrub`, `LastSuccess`) and list the device keys read in `HealthRead`.
  Thresholds are applied centrally (`internal/health`). A slow health read must not fail the inventory.
- Logs (decision 0021): optionally implement `LogReader` — `FetchLogs(ctx, since)` (all I/O; a part the
  credentials can't read goes in `_missing.txt`, not an error) and pure `ParseLogs(raw)`. Entries carry a `Key`
  stable per source (re-reads upsert) and `Host` / `HostIP` / `GuestID` so `internal/logs` can put them on devices.
  Use `internal/logs/logparse` for syslog-style lines. Runs on the log loop, never in a cycle. Log fixtures are
  hand-written under `testdata/<kind>/synthetic-logs/` (no wire types: the scrubber drops log files).
- Adding a vendor = one new folder. That's the community contribution path.

| Package | Milestone | API |
|---|---|---|
| unifi | M1 (M23: Wi-Fi) | Controller / UniFi OS Network API |
| headscale | decision 0178 | a Headscale server's machines, routes and keys (`Snapshot.PrivateNets`), GET only although its key can do more |
| netbird | decision 0179 | a NetBird network's machines, open networks and sign-ins (`Snapshot.PrivateNets`), a service user with the role Auditor, GET only |
| crowdsec | decision 0211 | CrowdSec's Local API with a bouncer's key, which can only read: what it blocks, why, until when (`Snapshot.Blockers`); its blocklists are counted |
| omada | decision 0175 | TP-Link Omada controller's Open API, a client with the Viewer role, GET only but for the access token: one site's switches, access points, gateway, cabling, clients, radios, networks |
| mikrotik | M1 | RouterOS v7 REST (synthetic fixtures until recorded) |
| swos | M1 | MikroTik SwitchOS web UI data files (HTTP digest, unofficial; no LLDP) — decision 0004 |
| easysmart (`tplink_easysmart`) | decision 0188 | TP-Link Easy Smart (TL-SG108E / PE): four web pages, admin login, signed out after each read; **its GETs can write**: only the paths in `pages`. No MAC table, no LLDP |
| proxmox | M1 (inventory), M5 (guest IPs, port hints), M7 (health), M18 (backups), M19 (pending updates) | PVE REST, API token |
| pbs | M18 (decision 0033) | Proxmox Backup Server REST, Audit token, GET only: datastores + usage, newest backup per guest / host, verify / prune / sync / GC jobs, failed backup tasks |
| backupfile (`backup_status`) | M18 (decision 0033) | a JSON status file over HTTP(S) or `file://`: `restic snapshots --json`, `borg list|info --json`, Rackward's own format |
| docker | M14 (decision 0029) | Docker Engine API through a read-only socket proxy (or a unix socket), GET only: host, containers (guests), images + digests, published ports, macvlan/ipvlan addresses, health checks. Data source only |
| kubernetes | decision 0139 | Kubernetes API with a ServiceAccount token, GET only: nodes, workloads (never single pods) as guests of the cluster, services, Ingresses, what uses what; optional: Istio's request counts from a Prometheus |
| portainer | M14 (decision 0029) | Portainer API with an access token, GET only: every Docker environment it manages, through its Docker proxy |
| komodo, arcane, dockhand (package `docker`) | decision 0158 | each manager's own API: every Docker host it looks after. GET only; Komodo: `POST /read/<call>`, five allow-listed calls |
| pangolin (package `proxy`) | decision 0158 | Pangolin's integration API with a List Resources key, one GET: public names and ports, targets, what a visitor must get past first |
| truenas | M7, M18 | JSON-RPC over WebSocket (decisions 0005, 0016): system, NICs, apps; pools, disks, temperatures, disk alerts; replication / cloud sync / rsync / snapshot tasks, dataset names (M18); `update.status` (M19) |
| unraid | M12 | GraphQL API (`POST /graphql`, queries only), Viewer API key (decision 0026): system, NICs, containers, VMs; array, disks, cache pools, shares, parity |
| synology | M12 | DSM 7 Web API, dedicated user (decision 0026): system, NICs, packages (apps), containers, VMs; pools, volumes, drives, Hyper Backup |
| qnap | decision 0187 | QTS / QuTS hero's CGI calls, user with System Monitoring, only listed queries: system, NICs, usage, firmware update; volumes, shared folders, drives, pools |
| unifidrive (`unifi_drive`) | decision 0096 | UniFi Drive's own web API on a UniFi NAS (undocumented), local account, GET only: system, NICs, updates; pools, disks, SSD cache, shared drives |
| dns | M15 (decision 0030) | Pi-hole v6, AdGuard Home, Technitium, TelltaleDNS (decision 0170), Kea Control Agent (read-only where the server allows; GET only otherwise, plus allow-listed logins / commands): records, upstreams, blocking, DHCP pools, leases, reservations; name hints for devices |
| router | M13 (decision 0028), FRITZ!Box (decision 0080), Linksys Velop (decision 0137), EdgeOS (decision 0180), GenieACS (decision 0203) | OpenWrt (ubus over rpcd JSON-RPC, read-only ACL), OPNsense API and pfSense REST API v2 (GET only): the router, ARP, networks, VLANs, WAN gateways, leases, forwards, VPN peers. FRITZ!Box: TR-064 SOAP, only the reads a user with no rights may send (`fritzCalls`): the box, its hosts, DHCP leases, firmware updates; the WAN from the IGD. Velop: JNAP, eight reads only (`velopReads`), with the admin password: nodes, who is on whose Wi-Fi, leases, WAN, firmware. EdgeOS: its web UI's API as an Operator, GETs plus the login and one stream subscription (`edEndpoints`, `edSubscribe`): ports, networks, WAN, leases, forwards, firmware; no ARP. GenieACS: a TR-069 router from its ACS's API, `GET /devices/` only |
| snmp | M8, M21 | IF-MIB, LLDP-MIB, Q-BRIDGE-MIB/BRIDGE-MIB, ENTITY-MIB, IEEE8023-LAG-MIB; v1/v2c/v3, GET only (decision 0017). M21: APC PowerNet UPS + rPDU2, RFC 1628 UPS-MIB (decision 0036). VMware ESXi: VMWARE-SYSTEM-MIB, VMWARE-VMINFO-MIB (VMs as guests), hrStorageTable (decision 0051). Cisco: CDP, VTP, the MAC table per VLAN, wireless controllers (decision 0174) |
| nut | M21 (decision 0036) | Network UPS Tools upsd (3493): `LIST UPS`, `LIST VAR`, `LIST CLIENT`, `GET VAR` only, no login: each UPS (or PDU) with its status, battery, runtime, load, watts, upsmon clients |
| cups | decision 0202 | CUPS print server, one IPP `CUPS-Get-Printers` request (`POST /`, allowed byte for byte): USB printers as devices with toner / ink, names for network printers. No print jobs |
| plug (`smartplug`) | M21 (decision 0036) | One Shelly (Gen1 `/status`, Gen2+ RPC) or Tasmota (`Status 0` only) plug: watts, energy, relay |
| ilo | decision 0197 | HP iLO 3 over RIBCL: two fixed read-mode POSTs, account without privileges: power state, NIC MACs, serial hint, watts, temperatures, fans, PSUs, CPUs, DIMMs, drives |
| msa | decision 0197 | HP P2000 / MSA over its XML API, level monitor, listed paths only (GET writes there): management ports, controllers, vdisks, disks, volumes, PSUs, fans, sensors, host ports |
| storwize | decision 0197 | IBM Storwize over SSH, Monitor role, pinned host key, fixed `ls…` commands: ports, enclosures, canisters, PSUs, batteries, drives, arrays, pools, volumes, watts |
| redfish | M21 (decisions 0036, 0184) | A server's BMC over Redfish, GET + basic auth, read-only account: power state, NIC MACs, system serial hint, watts, temperatures, fans, PSUs |
| nodeexporter (`node_exporter`) | decision 0156 | Prometheus's node_exporter, `GET /metrics` (twice, 2 s apart, for the processor): a Linux host, its cards, filesystems, mdraid / ZFS, temperatures, usage; with the textfile scripts SMART, waiting updates, restart needed. Its records yield (`Yields`) |
| backupapps (`duplicati`, `kopia`, `backrest`, `urbackup`, `zerobyte`, `healthchecks`) | decisions 0157, 0212 | each program's own job list, read when health is due (`HealthSkipped`); jobs, newest copies and `Protect` for each. Fetch keeps only the wire types' fields: Duplicati's answer holds logins |
| powerx | M21 | Shared by the power collectors: a UPS reading's output + battery health items |

`Snapshot.Updates` (M19, decision 0034) is what a system says about its own updates (`model.UpdateInfo`: product,
running version, the newer one it offers, pending packages): Proxmox `apt/update`, TrueNAS `update.status` (both
with health), UniFi `upgradable` firmware, RouterOS `system/package/update` and RouterBOOT `upgrade-firmware`.
Reading it never starts a check. Carried like backups: a run that didn't read them keeps the last.

`Snapshot.Configs` (M20, decision 0035) are devices' configurations (`model.ConfigFile`): text rendered the same way
every time, **every secret masked by the collector before anything keeps it** (`internal/configs.Mask`; for a file
that arrives with secrets, at fetch time, so a recording never holds them). SwitchOS backup, RouterOS configuration
(GETs), UniFi device and site settings, Proxmox guest configs, OpenWrt UCI, OPNsense config.xml (optional privilege).
A config read replaces the last one of its key; one not read this time is kept.

`Snapshot.Power` (M21, decision 0036) is what UPSes, PDUs, plugs and servers' controllers report (`model.PowerInfo`):
watts when measured, a UPS's state, charge, load, runtime, flags, outlets. Read every cycle, carried per source like
updates. A UPS also reports two health items (`ups`, `battery`; `powerx.UPSHealth`) and lists its device in `HealthRead`
every cycle. A collector that reads UPSes implements `PowerWatcher` (one cheap read for the 30 s watch).

`Snapshot.Usage` (decision 0156) is what machines use now (`model.Usage`), read every cycle and carried like power: Proxmox (nodes, guests), node_exporter,
MikroTik, UniFi devices; TrueNAS its cores, memory size and uptime. Report it only from answers that are fetched anyway.

`Snapshot.WiFi` (M23, decision 0038) is what Wi-Fi controllers report about their access points (`model.WiFiAP`): each
radio (band, channel, power, gain) and each wireless client on it with its signal. UniFi, Velop, Cisco controllers and Omada. Carried per source
like power; it feeds the floor plans' coverage estimate, never correlation.

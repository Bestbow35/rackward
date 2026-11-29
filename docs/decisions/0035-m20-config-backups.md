# 0035 — M20: config backups and diffs
Status: accepted
Date: 2026-11-26
Amends: 0028 ("every answer is re-encoded through its wire type at fetch time, so secrets in configs are never
kept": configs are now kept, masked), 0013 (one more notice kind); continues past M13–M19 while their live checks wait
(owner's call: "keep building")

## Context
M20: a scheduled read of configs with the existing read-only access (RouterOS export, SwitchOS backup, UniFi
settings, OPNsense/pfSense config, OpenWrt UCI, Proxmox guest configs); versioned, deduplicated, secrets masked;
side-by-side diff; `config_changed`; download any version. Done-when: a switch setting changed by hand shows up as a
diff within one cycle.

Found while designing (live lab, 2026-11-26):
- **SwitchOS** serves `/backup.swb` to a GET (digest auth, the account the collector already uses): its data files
  in one document (`vlan.b:[…],lacp.b:{…},.pwd.b:{…},snmp.b:{…},…`, ~2 KB). It holds **the admin password**
  (`.pwd.b`, hex) and the **SNMP community**. The `.b` parser reads it once keys may contain `.`.
- **UniFi**'s View Only account reads `rest/networkconf`, `wlanconf`, `portconf`, `portforward`, `firewallrule`,
  `firewallgroup`, `routing`, `dynamicdns`, `radiusprofile`, `setting` and `v2/…/firewall-policies`. The controller
  leaves the secret fields (`x_*`) out for it. Two reads 5 minutes apart are identical except the firewall policies'
  `hits` / `last_hit`. A device's own settings (name, port overrides, LEDs, radios, SNMP, STP) are in the device list
  already read every cycle.
- **Proxmox**'s guest configs are read every cycle already (PVEAuditor).
- **RouterOS** REST has no GET export: `/export` is a command (a POST). Every menu is a GET.
- **OPNsense** serves config.xml at `GET /api/core/backup/download/this`; the privilege it needs is reported as
  *Diagnostics: Configuration History*, whose page can also **revert** the config: not a read-only privilege.
- **pfSense** has no config read in its REST API package; config.xml comes from `diag_backup.php`, a form POST with a
  web session and CSRF token.
- **OpenWrt**'s `uci get` returns every option of a package, WireGuard private keys and Wi-Fi keys included.

## Decision
- **One shape** (`model.ConfigFile`, `Snapshot.Configs`): a device's config as **text, rendered the same way every
  time** (stable order), **masked by the collector before anything keeps it** (a raw recording included). Name,
  format (for the diff's section names: `ini`, `routeros`, `uci`, `kv`, `xml`, `json`) and file extension.
- **What is read** (every collector cycle, 5 min by default; the extra requests are few and small):
  - SwitchOS: `/backup.swb`, masked at fetch (same format, so it still reads as a backup) and rendered one setting per
    line: per-port arrays one line per port (`nm Port5 = 'nas'`), port bitmasks as port lists (`en = ports 1-16`),
    strings as text, IPv4 fields dotted.
  - UniFi: per device *UniFi device settings* (`[settings]`, `[port N]` per override, `[radio X]`); per site *UniFi
    site settings*, on the gateway (one `[section "name id"]` per item; hit counters dropped).
  - Proxmox: per guest *VM config* / *Container config*, `key: value` sorted like `/etc/pve/…/<id>.conf`, without
    `digest`.
  - RouterOS: *RouterOS configuration*, an `/export`-like text built from GETs of the configuration menus
    (`configMenus`): static items only, state and counters left out, properties sorted. A read-only group without
    the `sensitive` policy gets no secrets; they're masked anyway (an SNMP community's name too).
  - OpenWrt: *OpenWrt configuration*, `uci export`-like, from `uci get` of system, network, wireless, dhcp,
    firewall, dropbear, uhttpd, upnpd (the four new ones optional: a package not installed is left out). rpcd is
    never read (the login's password hash). The setup guide's ACL gains the new packages.
  - OPNsense: config.xml, **only if the user was given *Diagnostics: Configuration History*** (not in the setup
    guide's default steps, because it can also revert the config; a 403 is the default and isn't a part missing).
    Secret elements masked (passwords, API keys and secrets, certificate private keys, OpenVPN static keys, TOTP
    seeds, PSKs, SNMP communities).
  - **pfSense: not read** (no read path; the backup page is a form POST with a web session).
- **Masking** (`internal/configs`): by field name (password, secret, psk, private key, token, community, `x_*` …)
  plus each source's own list. A masked value is `[masked 3fa1]`: 4 hex digits of an HMAC of the field and value,
  keyed from the install's secret key (`secret.key`, derived), so **a changed secret shows as a changed line
  without being readable**; 16 bits are too few to test guesses against. Without the key (probe), `[masked]`.
  `serve` and `cycle` both set it. An empty value stays empty.
- **Versions** (store, migration `00028`): `config_blob` (gzip text by SHA-256, once), `config` (each config's
  latest, rewritten by SaveCycle), `config_version` (a row each time a read differs from the one before; the same
  text coming back is a new row, not a new blob). 500 versions per config kept; texts nothing uses are dropped.
- **`config_changed`** (diff `configs.go`): a fresh read whose hash differs from the latest kept; never on first sight
  or the baseline. Summary with the line count and the sections touched ("sw-core-01: SwitchOS backup changed
  (+1 −1 lines): link.b"); before/after carry both hashes, so the event links to its diff. A notice kind, in no
  preset; Logs *config* category. A config not read this cycle (a part failed) is kept while its device is in the
  inventory: **a gone device keeps its last config** (the one to restore a replacement from).
- **API**: `GET /api/configs[?device=]`, `GET /api/configs/versions?key=`, `GET /api/configs/diff?key=&to=[&from=]
  [&context=N|all]` (rows side by side, unchanged runs collapsed), `GET /api/configs/text?key=&hash=[&download=1]`
  (a file named after the device, the config and the version's time). **UI**: Monitoring → *Configs* (every config,
  latest changes; a config's versions, a side-by-side diff against the previous or any version, the whole file,
  download), and a *Config* card on the device page.
- **The demo** reads configs too: sw-agg-01's RouterOS configuration (a port comment changes once, 4 minutes in) and
  every guest's.

## Consequences
- Downloads are masked: they document and diff, but a restore needs the secrets put back. Restorable backups would
  need the secrets, which Rackward never keeps.
- OPNsense configs need a privilege that isn't read-only; Rackward still only GETs. pfSense configs aren't kept.
- RouterOS's rendering is built from the REST menus, not `/export` itself: close to it, not identical (no `[ find
  default-name=… ]` for built-in ports, defaults shown).
- Recorded fixtures keep what the scrubber's wire types keep: a scrubbed UniFi device list or Proxmox guest config
  has fewer fields than a live read, and UniFi's new site files aren't kept by `make fixtures` (no wire types); the
  tests use synthetic files for them.
- RouterOS, OPNsense and OpenWrt configs aren't verified on the lab (SwitchOS stays the switch's OS; no OPNsense; the
  OpenWrt VM waits for M13's live check). SwitchOS, UniFi and Proxmox are read live.

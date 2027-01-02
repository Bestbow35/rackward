# Setup guide — connecting Rackward to your network

Rackward discovers your network **automatically**. You never list devices or cables.
You give it **one entry per source** (a controller, hypervisor, switch or NAS) with an
address and **read-only** credentials, and it finds every device, port, cable, VM and
container those sources can see.

This guide walks through creating that read-only access for each supported source,
proving it works *and* that it really is read-only, and adding it to the config.

> Addresses in this guide are examples (`10.0.0.0/8`). The Rackward host is `10.0.0.5`.

## Contents
0. [In the app: Get started](#0-in-the-app-get-started)
1. [Before you start](#1-before-you-start)
2. [Proxmox VE](#2-proxmox-ve)
3. [UniFi Network](#3-unifi-network)
   - 3a. [TP-Link Omada](#3a-tp-link-omada)
4. [MikroTik — RouterOS](#4-mikrotik--routeros)
5. [MikroTik — SwitchOS](#5-mikrotik--switchos)
   - 5a. [OpenWrt](#5a-openwrt)
   - 5b. [OPNsense](#5b-opnsense)
   - 5c. [pfSense](#5c-pfsense)
   - 5d. [DNS and DHCP servers](#5d-dns-and-dhcp-servers-pi-hole-adguard-home-technitium-telltaledns-kea)
   - 5e. [FRITZ!Box](#5e-fritzbox)
   - 5f. [Linksys Velop](#5f-linksys-velop)
   - 5g. [Ubiquiti EdgeRouter](#5g-ubiquiti-edgerouter)
   - 5h. [TR-069 routers (GenieACS)](#5h-tr-069-routers-genieacs)
   - 5h. [TP-Link Easy Smart](#5h-tp-link-easy-smart)
6. [TrueNAS](#6-truenas)
   - 6a. [Unraid](#6a-unraid)
   - 6b. [Synology](#6b-synology)
   - 6c. [UniFi NAS (UNAS)](#6c-unifi-nas-unas)
   - 6d. [QNAP](#6d-qnap)
   - 6e. [HP P2000 / MSA](#6e-hp-p2000--msa)
   - 6f. [IBM Storwize](#6f-ibm-storwize)
7. [Linux servers — `lldpd`](#7-linux-servers--lldpd)
   - 7a. [Linux hosts (node_exporter)](#7a-linux-hosts-node_exporter)
   - 7b. [CUPS printers](#7b-cups-printers)
8. [Docker hosts (optional)](#8-docker-hosts-optional)
   - 8a. [Portainer](#8a-portainer)
   - 8b. [Kubernetes / K3s](#8b-kubernetes--k3s)
   - 8c. [Komodo, Arcane, Dockhand](#8c-komodo-arcane-dockhand)
9. [Generic SNMP devices](#9-generic-snmp-devices)
   - 9a. [Devices no source can see (dumb switches)](#9a-devices-no-source-can-see-dumb-switches)
   - 9b. [VMware ESXi (over SNMP)](#9b-vmware-esxi-over-snmp)
   - 9c. [Cisco](#9c-cisco)
10. [Bonds and LAGs](#10-bonds-and-lags)
11. [Service checks](#11-service-checks)
    - 11a. [The start page (Home)](#11a-the-start-page-home)
    - 11b. [Reverse proxies, tunnels and certificates](#11b-reverse-proxies-tunnels-and-certificates)
    - 11c. [Headscale](#11c-headscale)
    - 11d. [NetBird](#11d-netbird)
    - 11e. [CrowdSec](#11e-crowdsec)
12. [Alerts](#12-alerts)
13. [Media stack (Seerr, Sonarr, Radarr, …)](#13-media-stack-seerr-sonarr-radarr-)
14. [Health (disks, pools, storage, backups)](#14-health-disks-pools-storage-backups)
    - 14a. [Logs (sign-ins, SSH, ports, changes, everything)](#14a-logs-sign-ins-ssh-ports-changes-everything)
    - 14b. [IP addresses and VLANs](#14b-ip-addresses-and-vlans)
    - 14c. [Exposure: what the internet can reach](#14c-exposure-what-the-internet-can-reach)
    - 14d. [Backups (Proxmox, PBS, TrueNAS, Synology, restic / Borg)](#14d-backups-proxmox-pbs-truenas-synology-restic--borg)
    - 14e. [Updates and versions](#14e-updates-and-versions)
    - 14f. [Configs: every version, side by side](#14f-configs-every-version-side-by-side)
    - 14g. [Power and UPS](#14g-power-and-ups)
    - 14h. [Actions (optional, off by default)](#14h-actions-optional-off-by-default)
15. [Troubleshooting](#15-troubleshooting)

### What's been verified

| Source | Verified against | Status |
|---|---|---|
| Proxmox VE | PVE 9.2 | ✅ every step in §2 |
| UniFi Network | UniFi OS console (UDM-SE), Network app | ✅ every step in §3, incl. networks, port VLANs, reservations and forwards (M16, View Only account, 2026-11-25) |
| TP-Link Omada (§3a) | Software controller 6.4.0, new and without devices | ⚠️ the credential, sign-in, site, networks and port profiles read without a refusal, and a *Viewer* is refused changes (2026-12-28); switches, access points, gateway, cabling, clients and Wi-Fi: written from TP-Link's API description, synthetic fixtures only |
| MikroTik SwitchOS | SwOS 2.18 on CRS317-1G-16S+ | ✅ every step in §5 (incl. `lacp.b`, `sfp.b`, 2026-11-21; `fwd.b` + an empty `vlan.b`, 2026-11-25) |
| TrueNAS | TrueNAS 25.10.3, 25.10.8 | ✅ every step in §6, incl. the M7 collector (2026-11-22); 25.10.8 read over API v25.10.5 (older versions fail there), 2026-11-27 |
| Health (disks, SMART, pools, storage, backups) | PVE 9.2 (10 disks, 2 pools, 8 storages, vzdump), TrueNAS 25.10.3 (4 pools, 26 disks) | ✅ §14: all visible; a disk taken offline → pool degraded → 1 message, 1 on recovery (2026-11-22) |
| `lldpd` | Proxmox VE 9.2 (Debian 13) | ✅ every step in §7 |
| CUPS printers (§7b) | CUPS 2.4.10 in a Debian container, made-up printers; and a real CUPS server with one USB printer | ⚠️ the steps in §7b, a refused address, a refused server name, a login, a USB printer, a network printer that only gives a name, a stopped queue (2026-12-30). On the real server: the USB printer with its serial, location and machine; switched off without a job, CUPS kept calling it idle (2026-12-31). Not seen on a real printer: a warning (offline, low toner) |
| Service checks (guest IPs, probing, checks) | PVE 9.2 guests (15 LXC, 9 VM) | ✅ every step in §11 and the §2 guest-IP calls (2026-11-21) |
| Proxies, tunnels, certificates (§11b) | Nginx Proxy Manager 2.17.1, Cloudflare Tunnel API | ✅ routes, chains to the switch port, certificates by handshake; a 90-day certificate with 2 days left → 1 alert, renewed → 1 recovery (2026-11-23) |
| Traefik (§11b) | Traefik 3.6.25 (a contributor's) | ✅ 57 routers: 47 listed, the other 10 rightly left out (internal services, a second router for the same address, a `HostRegexp` without a name) (2026-12-27) |
| Caddy (§11b) | Caddy 2.6.2 (Debian's) and 2.11.9 | ✅ the read-only window (changes and other paths answer 403); one and several names, wildcard sites, `handle_path`, two targets, an HTTPS target, a login in front, other ports; certificates of its local CA (2026-12-28) |
| Headscale (§11c) | Headscale 0.29.9 with four Tailscale clients | ✅ machines, connected or not, approved and waiting routes, keys that end soon or ended, Rackward's own key, a wrong key, an event for a newly approved route (2026-12-28). ⚠️ matching with known devices: the demo only; versions before 0.29: from its release notes |
| NetBird (§11d) | NetBird 0.86.1, own server, with four clients | ✅ machines, a network with a subnet and a host name, an older route, an exit node, a user's sign-in with its end, the token's end, a wrong token, changes refused to the roles Auditor and User (2026-12-28). ⚠️ the hosted service, routers given as groups, the newer exit node list: from its API description; matching by MAC or serial number: tests only |
| CrowdSec (§11e) | CrowdSec 1.8.3 in Docker | ✅ its own SSH ban, bans and a captcha by hand (address, range, country), 20,000 listed addresses counted, a wrong key, another program's address, a change refused to the key, the commands to unblock and to allow (2027-01-01). ⚠️ the community blocklist, AppSec and the console's blocks: from its source and documentation; a package install's steps: from its documentation |
| Start page: app pages and icons (§11a) | 35 web services on PVE 9.2 guests + Proxmox, TrueNAS, UniFi, SwOS UIs | ✅ 30 recognised, 17 own icons, forwards folded (2026-11-23) |
| Alerts (targets, rules, one message per root cause) | dev lab, `generic+http` webhook target | ✅ §12 incl. test send; host cut off → 1 message (2026-11-21) |
| Media stack | Seerr 3.3, Sonarr 4.0, Radarr 6.3, Prowlarr 2.4, qBittorrent 4.5, FlareSolverr 3.3, Byparr, FileFlows 26.07, Plex 1.43 | ✅ every step in §13 incl. the route (2026-11-21) and in-app setup (2026-11-22); FileFlows 26.11 without a subscription: up + version only (web page), test and suggestion (2026-11-22); FileFlows 26.12 with its Fenrus Dashboard Endpoint: counts and space saved (2026-12-19); qBittorrent 5.3 read, paused and resumed (2026-12-28) |
| Emby and Jellyfin on the Media page (§13) | Emby 4.10, Jellyfin 12.4 | ✅ real servers: found, libraries, movies, shows, episodes, scans, streaming; 🟨 a request through a Seerr that uses them: stand-ins only (2026-12-19) |
| Tofa on the Media page (§13) | Tofa 0.14 (its published API description) | 🟨 a stand-in only: found, the key, libraries, shows, episodes, the last scan, streaming, requests from approval to ready with and without Radarr and Sonarr (2026-12-23); no real server yet |
| HolyArrs on the Media page (§13) | HolyArrs 1.4.16 (real), with Jellyfin and SABnzbd | ✅ the key, the read-only key's commands, health, libraries counted and compared, finished requests; on a second one with states written into its database: finding it, requests in each state, downloads, and decisions; album downloads followed from start to end, and albums that need a decision (2026-12-27); 🟨 a request for music: a stand-in only |
| Media libraries, torrent counts and NAS storage (§13 *Library & storage*) | Radarr 6.3, Sonarr 4.0, Plex 1.43, qBittorrent 4.5, TrueNAS 25.10 | ✅ libraries, counts and dataset sizes read live (2026-11-29) |
| Media: Bazarr (§13) | Bazarr 1.6 (real) for finding it, the key, its warnings and working providers; a stand-in for missing subtitles and failing providers | ⚠️ connection, providers and warnings ✅ (2026-12-20); counts above 0 not compared yet |
| Media: Lidarr and Navidrome (§13) | Lidarr 3.1 and Navidrome 0.65 (real, newly installed and empty) for finding them, the key, the login and their warnings; stand-ins for artists, songs, downloads and playing | ⚠️ connection and warnings ✅ (2026-12-20); Navidrome 0.66 with nine songs ✅ (2026-12-28); Lidarr's counts above 0 and a real download not tried yet |
| Media: Audiobookshelf and Chaptarr (§13) | Audiobookshelf 3.0 (real, one book) for finding it, the key, books, hours, the scan and who listens; Chaptarr 0.9 (real, newly installed and empty) for finding it, the key and its warnings; stand-ins for the rest | ⚠️ connection and warnings ✅ (2026-12-20); podcasts, lost files, Chaptarr's counts and a real book download not tried yet |
| Media: custom apps (§13) | the demo | 🟨 up, down and the diagram on the demo (2026-12-26); no real bot yet |
| Media: SABnzbd (§13) | SABnzbd 5.2 (real) for finding it, the key and an empty queue; a stand-in for downloads | ⚠️ connection ✅ (2026-12-19); no real download followed yet |
| Unraid and Synology storage sizes (§6a, §6b, §13) | Unraid API schema and reports from real servers; DSM API as used by other projects; synthetic fixtures | ⚠️ no such NAS in the lab |
| MikroTik RouterOS (§4) | RB3011UiAS, RouterOS 7.24.5 (a user's) | ✅ interfaces, MAC table and LLDP neighbours read without warnings (2026-12-27); ⚠️ clients from the ARP table, bonds and bridge VLANs: written from MikroTik docs, synthetic fixtures |
| Backups: Proxmox vzdump + TrueNAS tasks (§14d) | PVE 9.2 (PVEAuditor token: 1 job, 6 runs' logs, 26 guests), TrueNAS 25.10.3 (3 snapshot tasks, 14 datasets) | ✅ every guest with its last copy (23 backed up, 3 new ones "not yet"), the NAS's 7 datasets with no off-pool copy; a job to an offline storage → 1 `backup_failed` naming the guest (2026-11-26) |
| Backups: Proxmox Backup Server (§14d) | PBS 4.2.15 (a contributor's), Audit token, 2 datastores (one on S3) | ✅ 18 groups, 251 snapshots, verify, prune and GC jobs the same as the server says, a failed verify job included; sync jobs that push since v1.25.0. For a datastore on S3, the size and the "full" date are the local cache's: that is what the server reports (2026-12-27) |
| Backups: restic and Borg files (§14d) | restic and Borg as Debian 13 ships them | ✅ `restic snapshots --json` and `borg info --json --last 10`: hosts, times, sizes, joined to their machine (2026-12-28) |
| Backups: TrueNAS replication / cloud sync (§14d) | — | ⚠️ written from TrueNAS 25.10 API reference (synthetic fixtures); none in the lab |
| Backups: Duplicati, Kopia, Backrest, UrBackup (§14d) | Duplicati 2.4.1, Kopia 0.23.1, Backrest 1.15.1, UrBackup 2.5.39 on Debian 13 | ✅ good, failed, partly failed and never run jobs, times, sizes and reasons the same as each program says; wrong passwords; an UrBackup user that sees only Status; a script's check-in; the Home widgets (2026-12-28). Rackward v1.26.0 can't read Kopia; newer ones can. ⚠️ UrBackup images: from its source |
| Backups: Zerobyte, Healthchecks (§14d) | Zerobyte 0.47.1, Healthchecks 5.1 in Docker on Debian 13 | ✅ good, failed, switched off and never run jobs, a mirror, a good backup that then failed → 1 `backup_failed` with its last good copy; wrong keys, Healthchecks' writing key refused, an unknown tag (2027-01-01). ⚠️ a failed mirror: from Zerobyte's API description; healthchecks.io itself |
| Check-in links and restore reminders (§14d) | — | ⚠️ called over HTTP on a test instance (2026-12-27); no real script yet |
| TrueNAS apps (§6) | TrueNAS 25.10 API reference; the lab's 25.10.8 answered `app.query` with no apps installed (2026-11-28) | ⚠️ synthetic fixture for the details; live: the lab's only app was read, and removed after it was deleted (`docker.network.query` works with the read-only role, 2026-12-23) |
| Updates: what systems report themselves (§14e) | PVE 9.2 (PVEAuditor token: `/nodes/<n>/apt/update`, 38 pending, pve-manager 9.2.32 → 9.3.1), TrueNAS 25.10.3 (Read-only Administrator key: `update.status` → 25.10.8), UniFi OS console (7 devices' firmware, all current) | ✅ read live; a Proxmox upgrade 9.2.32 → 9.3.1 and a TrueNAS one 25.10.3 → 25.10.8 → 1 `version_changed` each (2026-11-27) |
| Configs: SwitchOS backup, UniFi device and site settings, Proxmox guest configs (§14f) | SwOS 2.18 (`/backup.swb`, admin password and SNMP community masked), UniFi OS console (View Only: 7 devices, 11 site settings endpoints), PVE 9.2 (26 guest configs) | ✅ read live, no false changes; a SwOS port renamed by hand → 1 `config_changed` with its diff in one scan, renamed back → 1 more (2026-11-26) |
| Configs: RouterOS (GETs of the configuration menus), OpenWrt UCI, OPNsense config.xml (§14f) | MikroTik REST docs, OpenWrt ubus `uci get`, OPNsense `core/backup/download/this` | ⚠️ synthetic fixtures (OpenWrt UCI read live 2026-11-26); pfSense configs aren't read (no read path) |
| Updates: RouterOS `/system/package/update`, online lookups (GitHub, MikroTik, OpenWrt, Plex, registries, NVD), Rackward releases (§14e) | NVD's CPE dictionary (product names checked 2026-11-26) | ⚠️ RouterOS from MikroTik docs (synthetic fixture); the lookups against fakes of each service |
| Updates: the steps under *How to update* (§14e) | Docker 28 and k3s 1.37 on a test machine | ✅ the page's own commands run as shown (2026-12-29): a compose service, a container without a compose file, a deployment changed and put back, a Helm release upgraded and put back. ⚠️ Proxmox containers (snapshot, helper script), swarm, Argo CD, Flux, k3s's own update and the menus of NAS and router systems: from their documentation or code |
| Updates: versions web apps say (§14e) | public instances of Alertmanager, Audiobookshelf, evcc, Forgejo, Frigate, Gitea, Grafana, Immich, Jellyfin, Prometheus, RomM and Vikunja (2026-12-27) | ⚠️ those 12 read live with their newest release; the others from each app's source code; Home Assistant, Paperless-ngx and Syncthing against a stand-in |
| Exposure (§14c) | UniFi (UDM-SE: 1 forward, WireGuard + IPsec servers, UPnP off), Cloudflare Tunnel (12 names) | ✅ every forward, tunnel and VPN listed and traced; a forward added by hand → 1 `exposure_new`, deleted → 1 `exposure_gone` after 2 scans (2026-11-26) |
| IP addresses + VLAN matrix (§14b) | UniFi (UDM-SE, 3 switches), SwOS 2.18, PVE 9.2, TrueNAS 25.10.3 | ✅ every lab subnet listed with its use; two guests on one address → 1 `ip_conflict`, one stopped → 1 `ip_conflict_cleared` after 2 scans (2026-11-26) |
| Wi-Fi for floor plans: UniFi AP radios + client signal (§3, M23) | UniFi OS console (UDM-SE), 3 APs (U6 family, one with 6 GHz), View Only account | ⏳ parsed from the scrubbed lab capture (radios with running channel and power, every wireless client on its AP); coverage on a drawn plan checked on the demo, live check pending |
| Wi-Fi connections on the map: UniFi (§3, decision 0045) | UniFi OS console (UDM-SE), 3 APs, 2 Protect cameras on Wi-Fi, View Only account | ✅ read live: both cameras joined to their access point with band, channel and signal, neither given an Ethernet port (2026-11-29) |
| Power: APC UPS over SNMP (§14g) | Smart-UPS X 3000, AP9630 card (AOS 5.1.3, PowerNet-MIB, v2c) | ✅ read live: state, charge, runtime, load, volts, self-test, outlet groups; merged with its UniFi client; mains pulled → 1 `ups_on_battery` within ~20 s, back → 1 `ups_on_mains` (2026-11-26) |
| Power: NUT (§14g) | NUT on a Synology NAS (DSM 7, `usbhid-ups`) with an APC Back-UPS (a contributor's), no login | ✅ state, charge, runtime, load, voltage and self-test the same as `upsc`; not tested on battery (2026-12-27) |
| Power: APC rPDU2 and UPS-MIB over SNMP, Shelly, Tasmota, Redfish (§14g) | PowerNet-MIB, RFC 1628, Shelly Gen1/Gen2 and Tasmota API docs, DMTF Redfish schemas | ⚠️ synthetic fixtures; plugs and Redfish also against fakes over the network. The lab's iDRAC needs a read-only account first |
| SNMP v1/v2c (§9) | SwOS 2.18 agent on CRS317-1G-16S+ (v2c, swos collector off) | ✅ §9 + §5 note: gate, map and ports graded with the switch read over SNMP alone (2026-11-22) |
| SNMP v3 (§9) | ESXi 6.7 U3 and 8.0 U3 agents; net-snmp 5.9.4 on Debian 13 | ✅ ESXi with SHA1 + AES128 (2026-12-02); net-snmp with MD5, SHA1, SHA224, SHA256, SHA384 and SHA512, and with DES, AES128, AES192 and AES256 (2026-12-28) |
| LLDP-MIB, Q-BRIDGE (§9) | lldpd on Debian 13 through net-snmp, for LLDP-MIB | ✅ LLDP-MIB: a neighbour with its name and ports (2026-12-28). ⚠️ Q-BRIDGE: written from the MIB (synthetic fixture); no lab device serves it |
| VMware ESXi over SNMP (§9b) | ESXi 6.7 U3 (mini PC, 4 VMs), ESXi 8.0 U3 (nested under VMware Workstation, 1 VM) | ✅ every step in §9b: v3 user by `esxcli`, VMs with MACs and port groups, hardware, datastores and OSDATA with sizes matching `esxcli storage filesystem list`, a SET ignored (8.0), firewall limited to one address (8.0) (2026-12-02). VMs on the map behind a switch port: not checked (no switch read in that network) |
| Junos EX over SNMP (§9) | 2× EX2200-C-12P-2G, Junos 12.3R12, non-ELS (v2c), reported by a contributor | ⚠️ two switches shown as two devices, four cables as four links (two LAG members under `ae0`) with the name rule (2026-12-03). The ifStackTable path and the chassis-ID veto (decision 0058) are not yet checked on a live Junos switch |
| FortiSwitch over FortiLink (§9) | FortiGate 120G (FortiOS 8.0.3), FortiSwitch 124G and 124G-FPOE (FortiSwitchOS 8.0.0), v3 with SHA256 + AES256, recorded by a contributor | ⚠️ the recordings replayed over the network (v2c): trunks with their ports, the FortiGate's cable on both exact ports, a two-cable aggregate as two cables. The contributor's FortiGate and six FortiSwitches read live (2026-12-29): every cable between them on both exact ports, the aggregate's two by their traffic after three minutes. Their MAC tables read live too (2026-12-30): 50 scans of the six switches, 80 to 150 entries each |
| Centec (§9) | V530-24T8X, CentecOS 6.0.1.r1 (v2c), recorded by a contributor | ✅ read live: model, serial, 32 ports with their kinds and state, its LLDP cable from the switch next to it, and an existing "other" device that became a switch with its name, place and cable (2026-12-30). ⚠️ The front panel isn't checked with a photo |
| Cisco (§9c) | — | ⚠️ no Cisco device in the lab. Recordings of real ones (Catalyst 2960-X, 3560-X, 3850, 9300, CBS350, Nexus 3064, Catalyst 9800, CBW240AC) replayed over the network: model, ports, VLANs, port channels, the MAC table per VLAN, CDP neighbours, access points and clients (2026-12-28). SNMP v3 contexts through net-snmp 5.9.4. Access points without a controller: written from the MIBs (synthetic fixture) |
| Devices and cables added by hand, suggestions (§9a) | dev lab | ✅ a suggested port accepted, a dumb switch added and cabled in the UI (2026-11-22) |
| Unraid (§6a) | — | ⚠️ written from the Unraid API's GraphQL schema (synthetic fixtures); no Unraid server in the lab |
| QNAP (§6d) | TS-864eU, QTS 5.2.11 | ⚠️ login works in the app; volumes, thick-only pools and a port trunk checked by replaying the NAS's answers; drives, temperatures, the firmware update and QuTS hero not compared (fixtures are synthetic) |
| HP iLO 3 (§14g), HP P2000 / MSA (§6e), IBM Storwize (§6f) | — | ⚠️ written from HP's and IBM's manuals and the answers other open-source readers expect (synthetic fixtures), read from stand-ins over the network: an iLO with only TLS 1.0, a P2000 with either login, a Storwize with only old SSH algorithms. No real device yet |
| Synology (§6b) | — | ⚠️ written from DSM 7 Web API answers recorded by py-synologydsm-api (synthetic fixtures); no Synology in the lab |
| UniFi NAS (§6c, §13) | a UniFi NAS | ✅ checked on a real one (2026-12-26). Still unknown: the lowest role that can read shared drives |
| OpenWrt (§5a) | OpenWrt 24.10.2 (a VM, read from its WAN side) | ✅ read-only login, writes refused; router merged with its VM, networks, forwards, leases, ARP, config history; an OpenVPN tunnel listed as a VPN (2026-11-26) |
| OPNsense (§5b), pfSense (§5c) | — | ⚠️ written from their API docs (synthetic fixtures); no OPNsense or pfSense in the lab |
| FRITZ!Box (§5e) | — | ⚠️ written from FRITZ!'s TR-064 documents (First Steps v60, Hosts v36, UserInterface v25; synthetic fixtures, a fake box over HTTP with digest auth); no FRITZ!Box in the lab |
| Linksys Velop (§5f) | 2 × MX62, firmware 1.0.14.216738, bridge mode (a user's) | ✅ nodes and who is on their Wi-Fi (2026-12-27); ⚠️ the rest written from the field names pyvelop 2026.12.2 reads (synthetic fixture, a stand-in over HTTP) |
| EdgeRouter (§5g) | EdgeRouter X, EdgeOS 3 | ✅ read once with an Operator login on EdgeOS 3.0.1 (2026-12-29): ports, VLANs, DHCP, WAN state. Port forwards, PPPoE and EdgeOS 2: synthetic fixtures only. ⚠️ `snmp_community`: the same table was read from this router with the SNMP source (2026-12-29); from this source only against a stand-in agent |
| TR-069 routers through GenieACS (§5h) | Huawei Home Gateway PSDN-AX30-40, firmware 3.0.0.43(09), TR-098 | ✅ model, firmware, LAN, WAN state, connected devices and Wi-Fi with its clients read from the real router. ⚠ port forwards (the router had none) and TR-181: from the standards and made-up devices in the tests. Other models may need other paths in the provision script |
| TP-Link Easy Smart (§5h) | TL-SG108E V3, firmware 1.0.0 Build 20171214; TL-SG108PE V3, 1.0.0 Build 20200415 | ✅ sign-in, ports, speeds, VLANs (2026-12). ⚠️ LAGs and the place on the map: from the web pages in TP-Link's V3 firmware (synthetic fixture, a stand-in over HTTP) |
| Pi-hole, AdGuard Home, Technitium, Kea (§5d) | Pi-hole 6.7, AdGuard Home 1.0.3, Technitium 15.6.2; Kea 3.0.4 | ✅ records, upstreams, pools, leases and reservations with a real DHCP client on a closed network, client names, blocking switched off, a stopped server, wrong logins, Technitium's view-only token (2026-12-28); Kea with a pool, a reservation and a lease (2026-12-26). ⚠️ Kea 2 |
| TelltaleDNS (§5d) | TelltaleDNS 0.14.0 in Docker | ✅ records, upstreams, names of configured devices, blocking paused for one group and for everyone, a wrong token, a change refused with the read token, the Home widget (2026-12-28). ⚠️ Names from a router or mDNS, and clusters: from its API document |
| Linux hosts: node_exporter (§7a) | Debian 13's packages in a VM and an LXC container; node_exporter 1.12.1 on Debian 12 (its makers' public demo, 2026-12-27) | ✅ system, disks, memory, waiting updates with the security ones, the restart flag, a virtual disk without a verdict, joined to their guest (2026-12-28). ⚠️ SMART of real disks, arrays and temperatures: from node_exporter's own test output and the scripts' source code |
| Docker hosts (§8) | Docker 29.10.2 and rootless Podman 5.4.2 on Debian 13; Docker Engine 29.7.2 (a contributor's) | ✅ containers, states, images, digests, ports, health checks, macvlan and ipvlan addresses, a container in another's network, `homepage.*` labels the same as Docker says; the proxy refuses changes, and the firewall rule holds after a Docker restart; a stop, start and deletion give one event each (2026-12-28); 46 containers and 35 health checks (2026-12-27). Podman doesn't report health checks |
| Portainer (§8a) | Portainer Community Edition 2.45.6 | ✅ its own host and one behind an agent: the same as Docker says; an environment that is down keeps its containers; a wrong token, and a standard user's token that sees nothing (2026-12-28). ⚠️ Business Edition, edge agents and Swarm: from its API reference (2.27) |
| Komodo (§8c), Arcane (§8c), Dockhand (§8c) | Komodo 2.4.0, Arcane 3.5.1, Dockhand 1.0.62 (free edition) on Docker 29.10.2, Debian 13 | ✅ all three on the same two hosts, the second behind each one's agent: containers, states, images, digests, ports and health checks the same as Docker says; stopped, started, deleted, a host cut off, wrong keys, a Komodo key that can only read (2026-12-28). ⚠️ Komodo 1 and 2.2, Arcane 1.20, swarm services and Dockhand's paid roles: from their source and stand-ins |
| Pangolin (§11b) | Pangolin 1.28.3, community edition, SQLite | ✅ 211 names over two pages; sign-in, PIN, password, header login, e-mail code, open, off, no target, a TCP port, each compared with what a visitor gets; wrong key and organization; a key that can only list (2026-12-28, a test domain on the LAN). ⚠️ 1.0 and 1.12, wildcard names, client certificates, sites behind Newt: from its source and a stand-in |
| Kubernetes / K3s (§8b) | K3s 1.37.4 with one node on Debian 13; a five-node K3s cluster by its contributor, with an earlier version | ✅ the read-only account (Secrets and changes refused), apps, images, how many run, the Ingress, NodePort and LoadBalancer ports, an app stopped, updated, broken and deleted (2026-12-28). ⚠️ several nodes as it is now, Knative, Istio: against a stand-in |
| Gateway API (§8b) | K3s 1.37.4 with three nodes, Envoy Gateway 1.10.1 | ✅ names from HTTPRoutes on ListenerSets and two Gateways, on the Domains page with their Gateway. ⚠️ routes directly on a Gateway: with made-up answers only |
| Logs: Proxmox task list (§14a) | PVE 9.2, PVEAuditor token | ✅ `/cluster/tasks` read: web shells, consoles, file copies, tasks with user and result (2026-11-22) |
| Logs: Proxmox journal (§14a) | PVE 9.2, PVEAuditor + `Sys.Syslog` token | ✅ 24 h read (~50,000 lines, 6 MB): 44 kept (SSH logins/logouts/aborted, console logins); `since` alone (with `lastentries` PVE answers an empty body); zone from the cursor when `/time` is refused (2026-11-23) |
| Logs: TrueNAS audit (§14a) | TrueNAS 25.10.3, Read-only Administrator key | ✅ `audit.query` per database (MIDDLEWARE, SUDO, SMB): sign-ins, sign-outs, admin changes; Rackward's own logins left out (2026-11-22). No sudo entries on the lab yet |
| Logs: UniFi system log (§14a) | UniFi OS console (UDM-SE), View Only account | ✅ `system-log/all`: admin access with IP, changes, clients, Teleport VPN, firewall blocks, STP flap (2026-11-22) |
| Logs: RouterOS `/rest/log` (§14a) | — | ⚠️ written from MikroTik docs (synthetic fixture) |
| Logs: syslog listener (§14a) | `logger` (util-linux) on the Rackward host, UDP and TCP | ✅ SSH failure, sudo and link-down lines received and sorted (2026-11-22) |
| Actions (§14h): Wake-on-LAN, Proxmox guest power, Docker / Portainer restart, SSH service restart, UniFi AP reboot and PoE cycle, qBittorrent pause, upgrade | Proxmox VE, Docker Engine, Portainer, UniFi and qBittorrent API docs; stand-ins in tests (an in-process SSH server for the restart) | ✅ restarts of containers (Docker 29.10 through its own proxy, Portainer 2.45.6 with an agent) and of a service over SSH (Debian 13); refused: a changed host key, another Docker host at the address, anything not listed (2026-12-28). ✅ the upgrade: Debian 13 LXC on Proxmox VE, an update from the app, one that couldn't be downloaded and one that didn't start (2026-12-27); Docker 29.10 on Debian 13: the same, another image, and a volume that lets no programs run (2026-12-28). ✅ qBittorrent 5.3 paused and resumed (2026-12-28). ⚠️ the others not yet run against live systems |

When you verify an unverified section, update this table.

---

## 0. In the app: Get started

A new install opens on **Get started**, a checklist that ticks itself off: (1) connect your network (router,
switches, Wi-Fi controller), (2) add your servers and storage, (3) let the first scan finish, (4) set up alerts.
A step that isn't for you can be skipped, and put back later. DNS, DHCP and private-network sources (Pi-hole, Kea,
NetBird, …) don't tick step 1: they give your devices names, but only a router or a switch draws the map.
Every source on the **Sources** page has these same steps beside its form (what you need, what to do on the
device, how to tell the access is read-only, common failures). The sections below are the long form, with
commands to check each access by hand.

Step 1 has **Find my router**: on a click, Rackward reads the web page of the gateway its host uses (its default
route) with a plain GET, over http then https, without logging in, at most 10 seconds. When the page says which app it
is (UniFi OS, OPNsense, OpenWrt's LuCI, …), it offers that source's form with the address filled in; otherwise it says
it isn't sure and points to the list. Nothing else is contacted, and nothing is saved.

## 1. Before you start

### The Rackward host
- Linux, running the Rackward binary (see `docs/decisions/0002`).
- Must reach every source's management address:

| Source | Port | Needed from |
|---|---|---|
| UniFi OS console / self-hosted controller | 443/tcp / 8443/tcp | M1 |
| MikroTik RouterOS REST | 443/tcp | M1 |
| MikroTik SwitchOS web UI | 80/tcp | M1 |
| Proxmox VE API | 8006/tcp | M1 |
| TrueNAS API | 443/tcp | M7 |
| QNAP (QTS / QuTS hero web page) | 443 or 8080/tcp | 0187 |
| OpenWrt (ubus) / OPNsense / pfSense API | 80 or 443/tcp | M13 |
| EdgeRouter web page; its SNMP agent (optional) | 443/tcp; 161/udp | 0180, 0186 |
| Docker hosts (optional) | 2375/tcp via read-only proxy | M14 |
| Kubernetes API (optional) | 6443/tcp, a token that can only read | 0139 |
| Portainer (optional) | 9443/tcp | M14 |
| Komodo / Arcane / Dockhand (optional) | 9120 / 3552 / 3000 tcp | 0158 |
| Pangolin's integration API (optional) | 443 or 3003/tcp | 0158 |
| Pi-hole / AdGuard Home / Technitium / TelltaleDNS / Kea (2.x: Control Agent) | 80 / 3000 / 5380 / 8053 / 8004 (8000) tcp (and 53/tcp for the check) | M15 |
| SNMP | 161/udp | M8 |
| Services on Proxmox guests (checks, §11) | the guests' service ports (TCP), ICMP for ping checks | M5 |

Quick check from the Rackward host:
```sh
for t in 10.0.0.1:443 10.0.0.2:443 10.0.0.10:8006 10.0.0.20:443; do
  timeout 3 bash -c "</dev/tcp/${t%:*}/${t#*:}" && echo "ok   $t" || echo "FAIL $t"
done
```

### Secrets
- Secrets never go in `config.yaml` directly. The config references environment variables
  with `${VAR}`, and the values live in an env file only you can read:
  ```sh
  install -m 600 /dev/null rackward.env        # then add lines like:
  # RACKWARD_PROXMOX_TOKEN_SECRET=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
  set -a; . ./rackward.env; set +a             # load for a test run
  ```
  Installed with `deploy/install.sh` (README, "Install"), that file is `/etc/rackward/rackward.env`
  (root:rackward, mode 0640) and the systemd unit loads it with `EnvironmentFile=`; the config is
  `/etc/rackward/config.yaml`. `install.sh --env FILE` appends a file's `RACKWARD_*` lines to it.
  Check a config the way the service reads it with
  `sudo -u rackward sh -c 'set -a; . /etc/rackward/rackward.env; rackward check-config -ready -config /etc/rackward/config.yaml'`.
- Format: `NAME=value`, no spaces around `=`, no quotes needed.
- In `config.yaml`, a `${VAR}` inside inline `{ … }` YAML must be quoted: `password: "${VAR}"`.

### Testing without leaking secrets
The verification commands below read credentials from env vars into a private temp **file**
(`curl -H @file`, `-d @file`, `--netrc-file file`), so they never appear in your shell history
or in the process list (`curl -u user:pass` would show them to every user on the machine).
Each block deletes its file at the end.
Put anything containing `!` in **single quotes**: inside double quotes, interactive bash
treats `!` as history expansion.

### Self-signed certificates
Most devices sign their own certificate, so nobody vouches for it. Rackward remembers it instead: from then on it accepts
only that certificate, and sends no password or key to a server that presents another (decision 0204).
- **In the app** this happens when you type the address. The form shows the certificate's SHA-256 fingerprint; to be sure it is
  your device, compare it with the one your browser shows (the icon beside the address → certificate). For a source you added
  before, open it, press **Check the certificate**, then **Remember this certificate**.
- **In `config.yaml`** it is `cert_sha256`, in place of `insecure: true`, for any source or action with an `https://` address:
  ```yaml
      cert_sha256: "AB:CD:…"     # 64 hex digits, with or without colons
  ```
  Read it with
  ```sh
  openssl s_client -connect 10.0.0.2:443 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256
  ```
- **When the certificate changes,** because you renewed it or reset the device, the source fails and says so, until you remember the
  new one the same way. A certificate that is replaced on its own every few weeks or months, or that differs between the
  servers behind one address, is better verified by its authority: `ca_file` with the authority's certificate.
- `insecure: true` still accepts any certificate. Then nobody can tell the server from an impostor: use it only on a network you trust.

### The security model
- Every source gets a **dedicated, read-only** identity named `rackward`, never your admin login.
- "The login works" proves nothing about permissions. Every section below includes a step
  that proves the account **cannot** do admin things.
- **A stored password or key goes only to the server you entered it for.** Change a source's, media app's or widget's
  address to another server and Rackward asks for it again. Put no username or password into an address: it's refused.
- Rackward only issues reads (plan §1). The one exception is SwitchOS, which has no
  read-only accounts (§5); there Rackward only sends GET requests.
- **Rackward is read-only unless you turn actions on** (§14h): then only what `config.yaml`
  lists, with separate credentials, and only when someone signed in asks.

### Logging in to Rackward itself
The map shows your whole network, so the UI and API need a login by default (`server.auth`,
decision 0009). Pick one:
- **`password`** (default): one admin account. On a fresh install there is none: the first visit to the
  web page asks you to **create it** (username + password, like Nginx Proxy Manager), and logs you in. Do it
  right away: whoever opens the page first sets it. Change it later on the **Account** page.
  **Save the recovery code** shown after you create the account (or make one on the Account page): with it,
  *Forgot your password?* on the sign-in page sets a new password. It works once, and you get a new one. Without a
  code: on the Rackward host run `rackward reset-login`, restart Rackward, and create the account again (sources,
  alerts and settings are kept).

  To set the password in the config, store only its bcrypt hash. The initial username is
  `admin`. You can change both on the **Account** page. Replacing the hash in the config, even for the same
  password, keeps the username you chose there. The configured password takes over and the previous recovery
  code stops working. If an older version let someone else take that name, sign in as `admin` instead.
  **Logs** explains which login applies. Running `rackward reset-login` and restarting restores `admin` with
  the configured password.
  ```sh
  ./rackward hash-password                      # prompts twice, prints $2a$10$…
  # rackward.env — single quotes: the hash contains '$'
  # RACKWARD_SERVER_ADMIN_PASSWORD_HASH='$2a$10$…'
  ```
  A login lasts `server.session_ttl` (7 days), across restarts and updates. Logging out ends it, and changing the
  password ends every other browser's.
  After 5 wrong passwords from one address, logins from it are refused for a minute. Behind a reverse proxy on
  another host, list the proxy in `server.trusted_proxies`: otherwise everybody behind it counts as one address.
  The account can only be created from your own network. To set it up from outside, put a password hash in the
  config (below) or go through an SSH tunnel.
- **`proxy`**: your reverse proxy (Authelia, authentik, oauth2-proxy…) logs users in and sends
  their name in `server.proxy_header` (default `Remote-User`). Rackward trusts that header
  **only** from `server.trusted_proxies` (default: loopback). Make the proxy overwrite the
  header so clients can't set it themselves.
- **`none`**: no login, logged as a warning at start-up. Use it only when something else
  already protects the port, e.g. `listen: 127.0.0.1:8080` behind an SSH tunnel.
  There are no users and no tokens without a login.
  Without a login Rackward answers only to an IP address, a local name (`nas`, `rackward.lan`, `….local`,
  `….home.arpa`, `….internal`) and the name in `base_url`. That keeps a website you visit from reading your
  network through your browser. Opened under another name it says so: add that name to `server.allowed_hosts`.

If `base_url` is `https://…`, the session cookie is marked `Secure`.

**View-only users.** For someone else at home, a tablet on the wall or a monitoring program: **Users and access** (under
Settings) → *Add a view-only user*. They sign in with their own name and password, open every page about the lab and change
nothing; the server refuses it, not only the page. Notes, logs, config backups, the recovery plan, sources, alert targets and the
users themselves stay closed to them. A camera card on Home is visible to them.
- *Stay signed in for a year* is for a wall tablet: its login isn't cut to `session_ttl`.
- Without a password they can't sign in and only hold API tokens. That is what *Connect a program* makes.
- Switching a user off, deleting them or giving them a new password ends their logins at once. Switched off or deleted, their
  tokens stop too.
- `rackward reset-login` is about the admin account only.

**Sign in with another app** (Pocket ID, authentik, Authelia or anything else with OpenID Connect; needs `auth: password`). On
**Users and access** → *Sign in with another app*, pick the app. The page shows these steps with your exact return address:
`https://<rackward>/api/oidc/callback`. Use Rackward's https address there if it has one; some apps accept nothing else.

| App | In the app | Its address (issuer) |
|---|---|---|
| Pocket ID | *Administration → Clients → Add client*, with the return address as Callback URL. On the *Access* tab choose who may sign in: at first that is nobody. | the one you open it with |
| authentik | *Applications → New Application*, type OAuth2/OIDC, the return address as redirect URI (strict). **Choose a Signing Key**; without one Rackward refuses its answers. Leave the issuer mode as it is. | `https://<authentik>/application/o/<slug>/` |
| Authelia | A client in its configuration file; the page shows it ready to copy, with the command that makes the secret. | the one you open it with |

Then enter the address, client ID and client secret, press *Check* and save. The sign-in page now has a second button.
- Whoever the app lets in can look at once and change nothing. Switch on *New people wait for my OK* to decide first.
- Make someone an admin under *Users*, or name a group whose members are admins. With a group, it decides at every sign-in.
- Your name and password keep working, also when the app is down.
- Someone removed in the app stays signed in to Rackward until `session_ttl`. Switch them off under *Users* to sign them out at once.
- It says the sign-in didn't work: the reason is in Rackward's log (`journalctl -u rackward`), never on the page. The usual ones are a wrong secret, a
  return address that isn't the same in both places, and a clock that is off.
- A certificate from your own CA: paste the CA's certificate under *Own certificate authority*.

Verified on real ones (2026-12-28): Pocket ID 3.5, authentik 2026.11 and Authelia 4.39, each behind Caddy with a certificate of its own authority.

**View-only behind a proxy** (`auth: proxy`). Everyone the proxy lets in is an admin, unless you say which groups are:
```yaml
server:
  auth: proxy
  proxy_groups_header: Remote-Groups      # Authelia; authentik sends X-authentik-groups
  proxy_admin_groups: ["admins"]          # in one of these: admin; everyone else only looks
```
Set both or neither. Like the name, the groups count only from `server.trusted_proxies`, and the proxy has to overwrite that
header too. Someone who comes without it only looks.

---

## 2. Proxmox VE

**Rackward reads:** nodes, VMs, LXCs, bridges, bonds and NICs, guest NIC MACs, guest IPs, disks +
SMART, storage, backup jobs.
M1 reads `/version`, `/cluster/status`, `/nodes`, `/cluster/resources?type=vm`,
`/nodes/<node>/network` and each guest's `/config`. `/nodes/<node>/qemu`, and `/qemu/<vmid>/status/current` of a VM that is being
backed up, tell a VM that runs from one that only its backup started (decision 0140). M5 adds each running container's
`/lxc/<vmid>/interfaces` and, for running VMs with the agent option on, the guest agent's
`/qemu/<vmid>/agent/network-get-interfaces` (the guests' IPs, for service checks, §11), plus the
port numbers in URLs in a guest's **Notes**. M7 adds health, read every `schedule.health` (15 min) per
node: `/nodes/<node>/disks/list` (disks, SMART verdict, SSD wearout), `/disks/smart?disk=…` per
disk (temperature, reallocated/pending sectors), `/disks/zfs` + `/disks/zfs/<pool>` (pool state,
last scrub, vdev errors), `/storage` (usage, active), `/tasks?typefilter=vzdump` (backup results),
`/time` (the node's timezone: zpool prints local times), and `/cluster/backup` +
`/cluster/backup-info/not-backed-up` (jobs, guests in no job). All need only `Sys.Audit` /
`Datastore.Audit`, which PVEAuditor has (§14 has the details).

### Create read-only access
On any cluster node, as root:
```sh
pveum user add rackward@pve --comment "Rackward read-only"
pveum acl modify / --users rackward@pve --roles PVEAuditor
# Privilege-separated token: gets only what its own ACL grants (∩ the user's privileges)
pveum user token add rackward@pve rackward --privsep 1
pveum acl modify / --tokens 'rackward@pve!rackward' --roles PVEAuditor
```
Copy the printed secret (a UUID; it's shown **once**) to `RACKWARD_PROXMOX_TOKEN_SECRET`.

### Verify
```sh
umask 077
printf 'Authorization: PVEAPIToken=rackward@pve!rackward=%s\n' "$RACKWARD_PROXMOX_TOKEN_SECRET" > /tmp/pve.h
P=https://10.0.0.10:8006/api2/json
curl -sk -H @/tmp/pve.h $P/version                       # 200 + version → token works
curl -sk -H @/tmp/pve.h $P/access/permissions             # what the token may do (see below)
curl -sk -H @/tmp/pve.h $P/cluster/resources              # nodes, VMs, LXCs
curl -sk -H @/tmp/pve.h $P/nodes/<node>/network           # bridges, bonds, NICs
curl -sk -H @/tmp/pve.h $P/nodes/<node>/qemu/<vmid>/config   # net0: virtio=<MAC>,bridge=…
curl -sk -H @/tmp/pve.h $P/nodes/<node>/lxc/<vmid>/interfaces # running container: its IPs (M5)
curl -sk -H @/tmp/pve.h $P/nodes/<node>/qemu/<vmid>/agent/network-get-interfaces  # VM IPs; 500 = no agent (M5)
curl -sk -H @/tmp/pve.h $P/nodes/<node>/disks/list        # M7: disks + SMART verdict (slow: runs smartctl)
curl -sk -H @/tmp/pve.h "$P/nodes/<node>/disks/smart?disk=/dev/sda"   # M7
curl -sk -H @/tmp/pve.h $P/nodes/<node>/disks/zfs         # M7: ZFS pools (then /disks/zfs/<pool>)
curl -sk -H @/tmp/pve.h $P/nodes/<node>/storage           # M7 (can take ~20 s with a slow NFS/iSCSI storage)
curl -sk -H @/tmp/pve.h "$P/nodes/<node>/tasks?typefilter=vzdump&limit=30"   # M7: backup runs
curl -sk -H @/tmp/pve.h $P/cluster/backup                 # M7: backup jobs
rm /tmp/pve.h
```
**Read-only proof:** `/access/permissions` should list only `*.Audit` privileges on `/`.
On PVE 9.2: `Datastore.Audit, Mapping.Audit, Pool.Audit, SDN.Audit, Sys.Audit, VM.Audit,
VM.GuestAgent.Audit`. Anything like `VM.PowerMgmt` or `Sys.Modify` means the wrong role.

### Config

**In the app (easiest):** Sources → **Proxmox VE** → fill in the same values, **Test**, **Save**. The secret is stored
encrypted and the source is read on the next scan, with no restart. For every source with an `https://` address, the
form reads its certificate: a trusted one is verified as usual, and a self-signed one is remembered, so that only the server
that has it is accepted (*Self-signed certificates* in §1). A trusted certificate with the wrong name or past its date isn't
accepted, and the form says why. **Or** in `config.yaml`:
```yaml
collectors:
  proxmox:
    - name: pve-01
      enabled: true
      url: "https://10.0.0.10:8006"
      token_id: "rackward@pve!rackward"
      token_secret: ${RACKWARD_PROXMOX_TOKEN_SECRET}
      insecure: true            # Proxmox's default self-signed certificate
```
One entry covers a whole cluster.

### So every VM and container shows up fully
Every guest is listed from the first scan. Its **address**, and so its web apps and checks (§11), needs the guest
running and its address known. **Containers** report theirs by themselves. **VMs** need the QEMU guest agent
(the same steps are in the app, in the Proxmox source's guide):

| Guest | Inside the VM |
|---|---|
| Debian / Ubuntu | `apt update && apt install -y qemu-guest-agent` |
| Fedora / Rocky / Alma | `dnf install -y qemu-guest-agent` |
| Alpine | `apk add qemu-guest-agent && rc-update add qemu-guest-agent && rc-service qemu-guest-agent start` |
| OpenWrt | `opkg update && opkg install qemu-ga` (24.10 and older) or `apk update && apk add qemu-ga` |
| Windows | `virtio-win-guest-tools.exe` from the VirtIO driver ISO |
| OPNsense | *System → Firmware → Plugins → os-qemu-guest-agent* |
| Home Assistant OS | built in |

1. Install it, then turn on the VM's *Options → QEMU Guest Agent* (or `qm set <vmid> --agent enabled=1`).
2. **Shut the VM down and start it** from Proxmox. A reboot from inside isn't enough.
3. Check, in the Proxmox shell:
```sh
for id in $(qm list | awk 'NR>1 && $3=="running" {print $1}'); do
  if qm agent "$id" ping >/dev/null 2>&1; then echo "VM $id: agent answers"; else echo "VM $id: no answer"; fi
done
```

Also: the Rackward host must reach the guests (for a network behind a router VM, add a route to it and let the
Rackward host through that router's firewall); a URL with a port in a guest's *Notes* adds that port to discovery;
logs from inside guests are in §14a; `lldpd` on each Proxmox host (§7) puts the host on its switch port.

### Notes
- **Deleted guests:** a VM or container that Proxmox no longer lists is removed from Rackward after two scans, with its
  services and their check history; events, notes and asset records stay. A failed read removes nothing, and neither
  does an answer with no guests at all (a token that lost its permission): those are only marked *gone*. A token
  limited to some guests removes the ones it can no longer see.
- **Guest IPs** (M5): containers report theirs through `/lxc/<vmid>/interfaces` (`VM.Audit`).
  VMs need the **QEMU guest agent** running inside them and the VM's *Options → QEMU Guest Agent*
  on. Reading it is in PVEAuditor on **PVE 9** (`VM.GuestAgent.Audit`); on **PVE 8** it needs
  `VM.Monitor`, which PVEAuditor lacks. It's optional: a VM's IP also comes from a UniFi
  controller's client list (same MAC).
- **Notes as hints** (M5): if a guest's *Notes* contain a URL with a port, such as
  `http://10.0.0.40:8096`, Rackward also tries that port on the guest (§11). Only the scheme and
  port are used. An old IP in the notes does no harm.
- HTTP **500** from that call = the QEMU guest agent isn't running *inside that guest*;
  **403** = missing privilege.
- **Logs** (§14a): the task list (`/cluster/tasks`) needs only PVEAuditor. Each node's journal
  (SSH logins, sudo, failed web logins, NIC link changes) needs one more read-only privilege,
  `Sys.Syslog`, granted on `/` (not `/nodes`: see §14a); without it the app says so on
  *Logs → Where logs come from* and reads the rest.
- **Backups** (§14d): the jobs (`/cluster/backup`, `/cluster/backup-info/not-backed-up`) and the
  logs of each node's 6 newest vzdump tasks (`/nodes/<n>/tasks/<upid>/log`), read with health.
  PVEAuditor can't list a storage's backup files (that needs `VM.Backup` or
  `Datastore.AllocateSpace`, neither read-only), so each guest's last backup comes from the logs.
- **Updates** (§14e): each node's pending package updates (`/nodes/<n>/apt/update`, the list from the node's own
  last apt check: reading it starts none), read with health. In PVEAuditor (`Sys.Audit`).
- **Config history** (§14f): every guest's config (`/nodes/<n>/<qemu|lxc>/<vmid>/config`, read every cycle anyway)
  is kept as *VM config* / *Container config*, the lines of `/etc/pve/…/<vmid>.conf` sorted. Proxmox already hides
  `cipassword`.
- **NIC MACs:** the network API has no MAC field. Rackward reads each NIC's MAC from its
  systemd `enx<mac>` altname, which PVE 9.2 lists under `altnames`. A NIC without one has
  no known MAC, and Rackward then identifies the host by its IP addresses instead.

---

## 3. UniFi Network

**Rackward reads:** every UniFi device (model, ports, PoE, VLANs, LLDP neighbors, uplinks),
every client and the switch port it's on, plus Protect / Access / Talk devices with
their product names. For the IP addresses page (M16, §14b) it also reads the site's **networks**
(`rest/networkconf`: subnets, VLAN IDs, DHCP ranges, VPN and WAN networks), **port profiles**
(`rest/portconf`), **known clients** (`rest/user`, for DHCP reservations of clients that are offline) and
**port forwards** (`rest/portforward`). For the Exposure page (M17, §14c) it reads the gateway's **UPnP setting**
(`rest/setting`: only `upnp_enabled`) and lists its **VPN servers** from the networks (WireGuard / OpenVPN / L2TP
server ports, site-to-site peers). For the floor plans' Wi-Fi coverage (M23) it keeps, from the same `stat/device` and
`stat/sta` it already reads, each access point's **radios** (band, channel, width, transmit power, antenna gain, clients,
channel use) and each wireless client's **AP, band, channel and signal** (how well the AP hears it). An access point without a
cable (a wireless uplink, such as a U6 Extender) is joined to the access point it is on in the same way. The map uses the
same to join a wireless device on it (a Wi-Fi camera) to its access point (its Wi-Fi button shows every device on
your access points), and device pages to say which access point a device is on and what each access point carries. No new endpoint,
no new permission. Passwords and keys in the network config and the settings are never kept: a View
Only account doesn't get them, and the config history (§14f) masks any it finds.

### Create read-only access
UniFi OS console → *Admins & Users → Add Admin*:
- **Restrict to local access only**, username `rackward`, strong password
- Network role: **View Only** (no access to other apps is needed)
- Optional: **View Only** for Protect, Access or Talk as well, to see their updates (§14e). A console only names the
  apps the account has a role in. Such a role opens more than versions: Protect's includes live video and recordings,
  Access's the visitors, Talk's the call log. Rackward reads none of that, but whoever has the password could. Connect
  and InnerSpace only offer *Full*: leave them on *None*
- MFA **off** for this account (API logins can't answer MFA)

Copy the password to `RACKWARD_UNIFI_PASSWORD`.

### Verify
```sh
B=https://10.0.0.1
umask 077; printf '{"username":"rackward","password":"%s"}' "$RACKWARD_UNIFI_PASSWORD" > /tmp/u.json
curl -sk -c /tmp/uc -H 'content-type: application/json' -d @/tmp/u.json $B/api/auth/login -o /dev/null -w '%{http_code}\n'   # 200
curl -sk -b /tmp/uc $B/proxy/network/api/self | grep -o '"is_super":[a-z]*'              # "is_super":false
curl -sk -b /tmp/uc $B/proxy/network/api/stat/admin -o /dev/null -w '%{http_code}\n'     # 403 (admin-only)
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/stat/device | head -c 300; echo      # devices
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/stat/sta    | head -c 300; echo      # clients
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/rest/networkconf | head -c 300; echo # networks + VLANs (M16)
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/rest/portconf    | head -c 300; echo # port profiles (M16)
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/rest/user -o /dev/null -w '%{http_code}\n'        # 200 (M16)
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/rest/portforward | head -c 300; echo # forwards (M16)
curl -sk -b /tmp/uc $B/proxy/network/api/s/default/rest/setting | grep -o '"upnp_enabled":[a-z]*'      # UPnP (M17)
curl -sk -b /tmp/uc $B/api/system | grep -o '"updateAvailable":[^,}]*'                    # the apps' updates (0210)
rm /tmp/u.json /tmp/uc
```
**Read-only proof:** `is_super` must be `false` **and** `stat/admin` must return `403`.
If `is_super` is `true`, the account is a super admin: set its Network role to **View Only**.
Don't test with a write request. UniFi may answer a bad write with `400` (bad data) before
checking permissions, which proves nothing.

UniFi OS Server (UniFi OS on your own machine): the same as a console, at `https://<host>:11443`
(`flavor: unifi-os`; not yet tried on a live one).

Self-hosted controller (not UniFi OS): log in with `POST https://<host>:8443/api/login`, and
drop the `/proxy/network` prefix from every path.

### Config

**In the app (easiest):** Sources → **UniFi Network** → fill in the same values, **Test**, **Save**. The secret is stored
encrypted and the source is read on the next scan, with no restart. **Or** in `config.yaml`:
```yaml
collectors:
  unifi:
    - name: unifi
      enabled: true
      url: "https://10.0.0.1"
      flavor: unifi-os          # unifi-os | controller
      site: default
      username: rackward
      password: ${RACKWARD_UNIFI_PASSWORD}
      insecure: true
```
One entry covers every UniFi device that console manages.

### Notes
- **Removed devices:** a switch, access point or gateway that you remove in UniFi leaves Rackward too, about 15 minutes after it was
  last seen. Its gear stays in the rack, with the cables on it. One that is only off or unplugged stays: UniFi still lists it as offline. A
  failed read removes nothing, and neither does an answer without any device. Cameras and other Protect or Access devices stay as *gone*.
- The API reports **model codes** (`USPM24P`, `UAPA693`), not names. Rackward resolves them
  automatically from Ubiquiti's public device catalog (decision 0003). Nothing to configure.
- UniFi devices see each other via LLDP from both ends, so UniFi-to-UniFi cables are
  identified with full confidence.
- UniFi switches also answer SNMP (§9), but the UniFi collector already reads everything SNMP
  would. Only enable it to try the SNMP collector.
- **Networks and VLANs** (M16): each LAN network's subnet, VLAN and DHCP range, the VPN subnets and the WAN
  (its address from the gateway's `wan1`/`wan2`; a WAN configured with nothing plugged in is left out) show on the
  gateway's device page and the IP addresses page. A port's VLANs come from its own settings or its port profile:
  the default network is VLAN 1 (untagged), "Allow all" tags every other VLAN network, "Block all" none, "Custom"
  all but the excluded ones; the gateway's WAN port carries none. APs aren't read for VLANs.
- **Leases:** UniFi doesn't give lease end times. A client that got its address by DHCP from the gateway (it has
  `dhcpend_time`, which is a duration, not a time) is a lease; a fixed IP is a reservation. Clients with an
  address and neither (a static address set on the device, or DHCP the gateway didn't see) show as *in pool* or
  *static* by where the address is.
- **UPnP** (M17): UniFi says whether UPnP is on but has no endpoint that lists the ports it opened; with UPnP on, the
  Exposure page says so and that the mappings can't be listed.
- If a `rest/*` call is refused, the rest is still read: no networks means no port VLANs and no named subnets;
  no `rest/portforward` is listed on the device page as a missing part.
- **Firmware updates** (§14e): each device's `upgradable` / `upgrade_to_firmware` from the device list it already
  reads: the controller's own firmware check.
- **Config history** (§14f): each device's settings (name, port overrides, LEDs, radios, SNMP, STP: the setting
  fields of the device list) and the site's settings: `rest/networkconf`, `wlanconf`, `portconf`, `portforward`,
  `firewallrule`, `firewallgroup`, `routing`, `dynamicdns`, `radiusprofile`, `setting` and
  `v2/api/site/<site>/firewall-policies` (zone firewall, Network 9+), all GETs a View Only account may make. The
  controller leaves secret fields (`x_passphrase` and the other `x_*`) out for a View Only account; they'd be masked
  anyway. Firewall hit counters are left out.
- **Logs** (§14a): the Network app's system log is read every minute with
  `POST /proxy/network/v2/api/site/<site>/system-log/all`. It's a query (a time window and a page),
  the one POST besides login/logout the collector may send, on its own session. A View Only account
  can read it.

---

## 3a. TP-Link Omada

> ⚠️ Not tried with real devices yet. Built from TP-Link's description of the Open API and tried on a new controller without devices (6.4, 2026-12-28). If something is missing or wrong, please open an issue.

**Rackward reads,** from an Omada controller (OC200, OC300, OC400, or the software controller), one site: its **switches, access points and gateway** (model, serial, firmware, state, processor and memory),
every switch port with speed, PoE, LAG and VLANs, the **cables** between them (the switches' LLDP tables, and the controller's own topology for what those don't name), every **client** with the
port or access point it's on, each access point's **radios** and how well it hears each client, and the **networks**: subnets, VLANs, DHCP ranges, leases, reservations, WAN, port forwards, VPN servers
and whether UPnP is on (decision 0175).

You need controller **6.4 or newer**. Older ones from 5.15 on have the same Open API with fewer parts; Rackward reads what they answer and lists the rest as *not read*. Devices without a controller
(standalone mode) can't be read this way; a managed switch can over SNMP (§9).

### Create read-only access
In the controller, choose the **global view** at the top (all sites, not one), then *Settings → Platform Integration → Open API → Add New Credential* (*Add New App* before 6.4):
- Name `rackward`, mode **Client** (before 6.4: *Client Credentials*)
- Role **Viewer**
- *Site Privileges*: the site to show, or all sites
- *Validity Period*: **Permanent**. With an end date, Rackward stops reading on that day.

**Apply**, then copy the **client ID** and the **client secret**: the secret is shown only once. It goes in `RACKWARD_OMADA_SECRET`.

### Verify
```sh
B=https://10.0.0.3:8043        # an OC200, OC300 or OC400: no port
ID=<client id>
C=$(curl -sk $B/api/info | grep -o '"omadacId":"[^"]*' | cut -d'"' -f4)
umask 077; printf '{"omadacId":"%s","client_id":"%s","client_secret":"%s"}' "$C" "$ID" "$RACKWARD_OMADA_SECRET" > /tmp/o.json
T=$(curl -sk -H 'content-type: application/json' -d @/tmp/o.json "$B/openapi/authorize/token?grant_type=client_credentials" | grep -o '"accessToken":"[^"]*' | cut -d'"' -f4)
curl -sk -H "Authorization: AccessToken=$T" "$B/openapi/v1/$C/sites?page=1&pageSize=10"; echo      # your sites, with their siteId
curl -sk -H "Authorization: AccessToken=$T" "$B/openapi/v1/$C/sites/<siteId>/devices?page=1&pageSize=10" | head -c 400; echo
rm /tmp/o.json
```
**Read-only proof:** the controller itself refuses changes made with the role *Viewer* (tried on 6.4: error −1007, *does not have permissions*), and Rackward sends nothing but GET requests and the one that asks for the token.

### Config

**In the app (easiest):** Sources → **TP-Link Omada** → address, client ID and secret, **Test**, **Save**. **Or** in `config.yaml`:
```yaml
collectors:
  omada:
    - name: omada
      enabled: true
      url: "https://10.0.0.3:8043"
      client_id: "<client id>"
      client_secret: ${RACKWARD_OMADA_SECRET}
      # site: Office            # its name; empty = the first site
      insecure: true
```
One source reads one site. For another site add a second source with its name; the same credential can serve both.

### Notes
- **Removed devices:** a switch, access point or gateway you *forget* in Omada leaves Rackward too, about 15 minutes after it was last seen. One that is only off stays: Omada still lists it. A device that
  waits to be adopted isn't shown.
- **VLANs on ports:** *Allow all* tags every other network, *Block all* none. For *Custom* the controller's port list doesn't say which networks were chosen: Rackward takes them from the port's profile, and a port
  with a choice of its own shows only its untagged VLAN.
- **An access point on another one's Wi-Fi** (mesh) is joined to that access point, without a cable.
- **The Home widget** (§11a) signs in with a user's name and password instead, and works from controller 4 on.
- **Another make's router:** without an Omada gateway, the networks' names and VLANs are shown but not their subnets and DHCP ranges. Those are settings nothing uses there.
- **Not read:** newer firmware the controller offers, its event log, its settings for the config history, the port of an OpenVPN or SSL VPN server, and when a lease ends.

---

## 4. MikroTik — RouterOS

> ⚠️ Written from MikroTik documentation. A user reads an RB3011 on RouterOS 7.24.5 with it: interfaces, MAC table and neighbours. The rest isn't verified on a live device yet.
> Verify it and update the table at the top.

**Rackward reads:** identity, model + serial, interfaces, bonds, MAC table, LLDP neighbors,
IP addresses, the ARP table (clients), Wi-Fi clients and CAPs (wifi package), LACP partners, bridge VLANs (M16: each port's PVID and tagged VLANs; SFP diagnostics come later).
GET `/rest/system/identity`, `/system/resource`, `/system/routerboard`, `/interface`,
`/interface/bonding`, `/interface/bridge/host`, `/interface/bridge`, `/interface/bridge/port`,
`/interface/bridge/vlan`, `/ip/neighbor`, `/ip/address`, `/ip/arp`, `/interface/wifi`, `/interface/wifi/registration-table`,
`/interface/wifi/radio`, `/interface/wifi/capsman/remote-cap`, `/interface/wifi/configuration` (when the wifi package is there), plus one
read-only command per 802.3ad bond: `POST /rest/interface/bonding/monitor-slaves`
`{"bond":"<name>","once":""}` (LACP partner data). Rackward's HTTP client refuses every
other non-GET request.
**RouterOS is optional.** Where the hardware can run either OS (CRS3xx dual-boots), RouterOS
gives more data: LLDP (confirmed cables), HTTPS, a read-only user and SNMPv3. SwitchOS is
fully supported (§5), so stay on it if RouterOS doesn't suit your network. Moving resets the
switch's config, and RouterOS's L2 setup must be rebuilt correctly to keep hardware offload.

### Create read-only access
```routeros
/user group add name=rackward-ro policy=read,api,rest-api
/user add name=rackward group=rackward-ro password=<strong> address=10.0.0.5/32

# HTTPS for REST (self-signed: Rackward remembers it, or use ca_file with the exported CA)
/certificate add name=rackward-ca common-name=rackward-ca key-usage=key-cert-sign,crl-sign
/certificate sign rackward-ca
/certificate add name=rest common-name=10.0.0.2 subject-alt-name=IP:10.0.0.2
/certificate sign rest ca=rackward-ca
/ip service set www-ssl certificate=rest disabled=no address=10.0.0.5/32

# LLDP on every port
/ip neighbor discovery-settings set discover-interface-list=all protocol=cdp,lldp,mndp
```
Copy the password to `RACKWARD_MIKROTIK_PASSWORD`.

### Verify
```sh
umask 077; printf 'machine 10.0.0.2 login rackward password %s\n' "$RACKWARD_MIKROTIK_PASSWORD" > /tmp/mt.netrc
R=https://10.0.0.2/rest; C="curl -sk --netrc-file /tmp/mt.netrc"
$C $R/system/routerboard        # model + serial
$C $R/interface                 # ports
$C $R/interface/bridge/host     # MAC table
$C $R/ip/neighbor               # LLDP neighbors
$C $R/interface/bonding         # bonds
$C $R/interface/bridge/vlan     # bridge VLANs: tagged / untagged ports (M16)
$C $R/interface/bridge/port     # each port's PVID (M16)
$C $R/interface/wifi/registration-table   # Wi-Fi clients (wifi package)
$C $R/interface/wifi/capsman/remote-cap   # CAPs (on a CAPsMAN)
$C -X POST $R/interface/bonding/monitor-slaves \
   -H 'content-type: application/json' -d '{"bond":"<bond>","once":""}'            # LACP partners
$C -X POST $R/interface/ethernet/monitor \
   -H 'content-type: application/json' -d '{"numbers":"sfp-sfpplus1","once":""}'   # SFP diagnostics (M4)
rm /tmp/mt.netrc
```
**Read-only proof:** a change must be refused, e.g. `PATCH $R/system/identity` → 401/403.
If `monitor-slaves` or `ethernet/monitor` is refused for the read-only group, record which
policy it needs before granting anything extra. Without `monitor-slaves`, bonds to hosts
without LLDP (e.g. a NAS) can't be linked.

### Config

**In the app (easiest):** Sources → **MikroTik RouterOS** → fill in the same values, **Test**, **Save**. The secret is stored
encrypted and the source is read on the next scan, with no restart. **Or** in `config.yaml`:
```yaml
collectors:
  mikrotik:
    - name: sw-core-01
      enabled: true
      url: "https://10.0.0.2"
      username: rackward
      password: ${RACKWARD_MIKROTIK_PASSWORD}
      cert_sha256: "AB:CD:…"    # its fingerprint (§1), or ca_file: /etc/rackward/mikrotik-ca.pem
```

**Clients (decision 0161):** the hosts in the ARP table (`GET /rest/ip/arp`) are listed as clients with their addresses, named by the router's own DHCP leases if it gives any out. With DHCP somewhere else
(Pi-hole, §13a), that source names them. RouterOS keeps an entry long after its device has left, so one it hasn't just confirmed counts only while the bridge's MAC table has the device too. What is on the
internet's side is left out: the interfaces in the list `WAN` (`/interface list member`), or without that list the one the default route uses. If your provider's gateway shows up as a client, add that interface
to the list.

**Wi-Fi (decision 0198):** with the wifi package (RouterOS 7.13 and later), the registration table puts each Wi-Fi client on its access point, with its band
and signal, also when it has no ARP entry yet. On a CAPsMAN each CAP is an access point, and a client goes to its CAP when the CAP is clear by MAC address, or
by an identity no other CAP has. Give your CAPs their own identities: two CAPs named `MikroTik` that their MAC addresses don't tell apart leave their clients
without an access point. The legacy `wireless` package and `/caps-man` aren't read.

**VLANs (M16):** a bridge port's untagged VLAN is its `pvid` (none with `frame-types=admit-only-vlan-tagged`); its
tagged VLANs are the `/interface/bridge/vlan` rows that list it in `current-tagged` (or `tagged`). A bond's VLANs show
on its member ports too. On a bridge with `vlan-filtering=no`, every port passes every tag. Not verified on a live
RouterOS bridge (synthetic fixtures).

**Config history (M20, §14f):** RouterOS's REST API has no GET export (`/export` is a command, a POST), so the
configuration is built from GETs of its menus (identity, clock, NTP, logging, user groups, interfaces, Ethernet,
bridge / ports / VLANs, bonding, VLAN, WireGuard and peers, interface lists, IP addresses, pools, DHCP server /
networks / leases, DHCP client, DNS and static DNS, routes, firewall filter / NAT / mangle, IP services, IPv6
addresses and filter, SNMP and communities, RoMON) and rendered like `/export`: static items only, counters and state
left out. The `read,api,rest-api` group has no `sensitive` policy, so RouterOS sends no secrets; an SNMP community's
name is masked anyway. A menu of a package that isn't installed is left out.

**Updates (M19, §14e):** `GET /rest/system/package/update` returns the result of the last *Check for updates* (run it
in WinBox or `/system package update check-for-updates`, or turn on *Auto check*: Rackward never starts one), and
`/system/routerboard` says when RouterBOOT firmware is waiting to be installed. Both need only the `read` policy.

### Moving a CRS3xx from SwitchOS to RouterOS
The switch boots with a different config. **Everything behind it is offline until RouterOS is
configured**, so do this in a maintenance window.
1. Screenshot every SwitchOS tab (Link, VLAN, VLANs, LAG, Forwarding, System).
2. Have out-of-band access: the management port cabled to a laptop, ideally the serial console too.
3. Switch OS using MikroTik's dual-boot procedure in the CRS3xx manual (check the exact steps
   for your SwOS version). To return later: `/system routerboard settings set boot-os=swos`.
4. Rebuild L2 so the switch chip still forwards in hardware:
   ```routeros
   /interface bonding add name=bond-srv1 mode=802.3ad transmit-hash-policy=layer-3-and-4 \
       slaves=sfp-sfpplusX,sfp-sfpplusY
   /interface bridge add name=bridge vlan-filtering=no
   /interface bridge port add bridge=bridge interface=bond-srv1
   /interface bridge port add bridge=bridge interface=sfp-sfpplusN    # each port in use
   # recreate VLANs (/interface bridge vlan …), then in Safe Mode (Ctrl-X):
   # /interface bridge set bridge vlan-filtering=yes
   /interface bridge port print      # every port should show "H" (hardware offload)
   ```
5. Upgrade to current RouterOS v7 stable, then follow the steps above.

---

## 5. MikroTik — SwitchOS

**Rackward reads** (web UI data files, HTTP digest auth, GET only): model, serial, version,
port link/speed, the MAC table (which MAC is on which port and VLAN), LAG membership and
each LAG port's LACP partner, SFP module info, and each port's VLANs (M16). Files: `sys.b`, `link.b`, `!dhost.b`,
`lacp.b`, `sfp.b`, `fwd.b`, `vlan.b`.
**SwitchOS limits:** no API, no HTTPS, **no LLDP**, one admin account. Cables on a SwitchOS
switch are inferred from MAC tables and LACP rather than confirmed by LLDP. See §4 for moving
to RouterOS (optional).

### Secure it first
SwitchOS ships with a **blank admin password**. Check yours:
```sh
curl -s -o /dev/null -w '%{http_code}\n' --digest -u 'admin:' http://10.0.0.2/link.b   # 401 = good, 200 = BLANK
```
In the web UI, **System** tab:
- set a strong password, then copy it to `RACKWARD_SWOS_PASSWORD`
- **Allow From**: one address or network that holds both the Rackward host and your admin workstation (leave
  yours out and you lock yourself out). Plain HTTP is the only option, so this is the main protection.

### Verify
```sh
umask 077; printf 'machine 10.0.0.2 login admin password %s\n' "$RACKWARD_SWOS_PASSWORD" > /tmp/sw.netrc
C="curl -s --digest --netrc-file /tmp/sw.netrc"
$C http://10.0.0.2/sys.b      | head -c 200; echo    # model, serial, version
$C http://10.0.0.2/link.b     | head -c 200; echo    # ports
$C 'http://10.0.0.2/!dhost.b' | head -c 200; echo    # MAC table
$C http://10.0.0.2/lacp.b     | head -c 200; echo    # LAG groups + LACP partner MACs
$C http://10.0.0.2/sfp.b      | head -c 200; echo    # SFP modules
$C http://10.0.0.2/fwd.b      | head -c 200; echo    # per-port VLAN mode, receive filter, default VLAN (M16)
$C http://10.0.0.2/vlan.b     | head -c 200; echo    # the VLAN table ([] when it's empty) (M16)
rm /tmp/sw.netrc
```
The output looks like `{en:0x0001ffff,spd:[0x07,…]}`. It's not JSON, and that's expected
(format: `internal/collector/swos/README.md`). A `303` means a wrong file name.

### Config

**In the app (easiest):** Sources → **MikroTik SwitchOS** → fill in the same values, **Test**, **Save**. The secret is stored
encrypted and the source is read on the next scan, with no restart. **Or** in `config.yaml`:
```yaml
collectors:
  swos:
    - name: sw-core-01
      enabled: true
      url: "http://10.0.0.2"
      username: admin
      password: ${RACKWARD_SWOS_PASSWORD}
```
Rackward logs a warning at startup that SwitchOS is plain HTTP. That's expected.
For a dual-boot switch, keep a `mikrotik` *and* a `swos` entry and enable the one matching
the running OS.

### Notes
- Port names in SwitchOS are free-text labels and go stale. Rackward never uses them to
  decide what's connected. It names the ports `Port1`…`PortN` by position and shows the
  label next to the name: `Port16 (UpLink)`.
- No LLDP means cables on this switch are inferred: from MAC tables on both sides
  (switch-to-switch), a port that holds exactly one known device, or a LAG's LACP partner
  (bond-level).
- **VLANs (M16):** from the VLAN tab (`fwd.b`) and the VLANs table (`vlan.b`): the untagged VLAN is the port's
  *Default VLAN ID*; tagged are the table's VLANs the port is a member of; a port in VLAN mode *disabled* or
  *optional* also passes every other tag (shown as "passes every tag"). *VLAN Receive: only tagged* means no
  untagged VLAN, *only untagged* nothing tagged. Verified on SwOS 2.18 with an empty VLAN table (every port
  optional, VLAN 1); the table's format (`vid`, `mbr`) is MikroTik's documented one.
- **Config history** (§14f): `GET /backup.swb`, the file *System › Backup* downloads, read every cycle (~2 KB). It
  holds the **admin password** and the **SNMP community**: both are masked the moment it's read, before anything
  keeps it. It's kept as text, one setting per line (`nm Port5 = 'nas'`, `en = ports 1-16`).
- SNMP (M8, §9): SwitchOS 2.18 answers **v1 and v2c** (no v3), with the community set on its
  SNMP tab (default `public`). Over SNMP it gives ports, link/speed, the MAC table, model and
  serial, but no LACP: a LAG shows as one bond-level link from a `BridgePort<n>`, its member ports
  unknown. Keep the swos collector for member ports and LACP partners; SNMP is the fallback.

---

## 5a. OpenWrt

**Rackward reads** (OpenWrt 21.02 or newer with LuCI), every cycle, over ubus (rpcd's JSON-RPC at `/ubus`, the
endpoint LuCI uses): the router (`system board`), its interfaces and their state (`network.interface dump`,
`network.device status`), the network, firewall and DHCP config (`uci get`: VLANs, which zone is WAN, port
forwards, DHCP pools, reservations, WireGuard peers' names), DHCP leases and host names (`luci-rpc`), the ARP
table (`/proc/net/arp`), WireGuard's live state (`luci.wireguard`, when luci-proto-wireguard is installed) and, for
the Exposure page (M17, §14c), UPnP: miniupnpd's config (`uci get upnpd`) and the ports devices opened
(`luci.upnp get_status`, when luci-app-upnp is installed; without miniupnpd neither exists and UPnP isn't listed).
A WireGuard interface with a `listen_port` is listed as a VPN server.
Every request is a `POST /ubus` (ubus over JSON-RPC is always a POST): Rackward sends `session login` and only the
calls listed in the ACL below, and refuses anything else before it leaves the process. The network config holds
WireGuard private keys and PPPoE passwords: they're masked as the answer arrives (the config history, §14f, keeps
the settings, never the secrets), so they're never kept, stored or logged.

### Create read-only access
On the router as root (SSH), once:
```sh
cat > /usr/share/rpcd/acl.d/rackward.json <<'ACL'
{
  "rackward-read": {
    "description": "Rackward: read-only",
    "read": {
      "ubus": {
        "system": ["board"],
        "network.interface": ["dump"],
        "network.device": ["status"],
        "uci": ["get"],
        "luci-rpc": ["getDHCPLeases", "getHostHints"],
        "luci.wireguard": ["getWgInstances"],
        "luci.upnp": ["get_status"],
        "file": ["read"]
      },
      "uci": ["network", "firewall", "dhcp", "upnpd", "system", "wireless", "dropbear", "uhttpd"],
      "file": { "/proc/net/arp": ["read"] }
    }
  }
}
ACL
uci add rpcd login
uci set rpcd.@login[-1].username='rackward'
uci set rpcd.@login[-1].password="$(uhttpd -m 'a-long-password')"
uci add_list rpcd.@login[-1].read='rackward-read'
uci commit rpcd
/etc/init.d/rpcd restart
```
The login has a `read` list and no `write` list, so rpcd refuses every call that changes something, whatever is
sent. `uhttpd -m` stores the password as a hash. `system`, `wireless`, `dropbear` and `uhttpd` are read for the
config history only (§14f; added in M20: an older ACL without them still works, those packages are just left out of
the config). `rpcd` is deliberately not in the list: it holds this login's password hash.

If Rackward reaches the router from its **WAN side** (a router VM, or Rackward on the upstream network), OpenWrt's
firewall drops it by default. Allow only the Rackward host to the web port:
```sh
uci add firewall rule
uci set firewall.@rule[-1].name='rackward-read'
uci set firewall.@rule[-1].src='wan'
uci set firewall.@rule[-1].src_ip='<rackward-ip>'
uci set firewall.@rule[-1].proto='tcp'
uci set firewall.@rule[-1].dest_port='80 443'
uci set firewall.@rule[-1].target='ACCEPT'
uci commit firewall
service firewall restart
```

### Verify
```sh
R=http://10.0.0.1/ubus
SID=$(curl -s $R -d '{"jsonrpc":"2.0","id":1,"method":"call","params":["00000000000000000000000000000000","session","login",{"username":"rackward","password":"a-long-password"}]}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["result"][1]["ubus_rpc_session"])')
curl -s $R -d '{"jsonrpc":"2.0","id":1,"method":"call","params":["'$SID'","system","board",{}]}'
```
**Read-only proof:** a write is refused with `[6]` (permission denied):
```sh
curl -s $R -d '{"jsonrpc":"2.0","id":1,"method":"call","params":["'$SID'","uci","set",{"config":"system","section":"@system[0]","values":{"hostname":"x"}}]}'
# → {"jsonrpc":"2.0","id":1,"result":[6]}
```
Rackward also checks the login's ACLs when it logs in and warns if any group can write.

### Config
```yaml
collectors:
  openwrt:
    - name: openwrt
      enabled: true
      url: "http://10.0.0.1"          # https:// with luci-ssl; then insecure: true for its self-signed certificate
      username: rackward
      password: ${RACKWARD_OPENWRT_PASSWORD}
```
**In the app:** Sources → **OpenWrt** → address, user, password, **Test**, **Save**.

### Notes
- **The router is a device** of kind router, with its ports, bridges and VLAN interfaces and their addresses. A
  router running in a VM merges with that VM (by MAC), so the Proxmox guest *is* the router.
- **The ARP table feeds correlation:** each host the router sees becomes an observed record that merges with the
  device or guest that has its MAC (a known device gains its address on that network); unknown ones are clients,
  named from DHCP when the router knows the name.
- **WAN:** a network in a masquerading zone (or named `wan*`) is the WAN, except one on a `tun` / `tap` device (an
  OpenVPN tunnel: listed as a VPN, up when the device is). Its state is a **gateway** health item
  (up / down → `health_degraded` → one alert, one recovery). The WAN address is shown as public, private (double
  NAT: the router sits behind another one) or CGNAT, from the address itself; nothing on the internet is asked.
- **VPN tunnels are watched:** each tunnel interface (WireGuard, OpenVPN, or one on a `tun` / `tap` device) is a
  health item. It raises `health_degraded` when it is **down**, and when it is up but **nothing comes back**: bytes go
  in and none arrive for a cycle (OpenVPN with `persist-tun` keeps the device after losing the server). `health_ok`
  when it recovers. Seen within one collector cycle for a dropped tunnel, two for a silent one. A tunnel that carries
  no traffic at all can't be judged, and an interface set not to start (`auto '0'`) isn't watched. OpenWrt only.
- **Networks and VLANs** come from the interfaces' running state and the network config (802.1q devices and DSA
  bridge VLANs). **Port forwards** are the firewall's DNAT redirects, each tied to the device and checked service
  it reaches. **DHCP:** pools from the config, leases with their device, reservations marked.
- **WireGuard** peers with their last handshake (connected = a handshake in the last 3 minutes) when
  luci-proto-wireguard is installed; without it, the configured peers without state.
- **LLDP:** Rackward doesn't read the router's own LLDP table. Install `lldpd` on the router and its neighbours'
  LLDP tables (UniFi, RouterOS, SNMP switches) name it, so its cables are found at confidence 100/80.

## 5b. OPNsense

> ⚠️ Not yet verified on a live firewall. Written from OPNsense's API documentation (synthetic fixtures).

**Rackward reads** (OPNsense 24.1 or newer), every cycle, **GET requests only** with an API key + secret: system
information, interfaces (`interfaces/overview/export`), VLANs, gateway status (`routes/gateway/status`), the ARP
table, DHCP leases (Dnsmasq, Kea or ISC, whichever answers), port forwards (`firewall/d_nat`, **26.1+**: older
releases have no API for them), WireGuard (`wireguard/service/show`) and OpenVPN sessions. OPNsense makes every
change through POST, which the shared HTTP client refuses before it leaves the process.

### Create read-only access
1. *System › Access › Groups › Add*: name `rackward`. Assigned privileges, only: **Dashboard (all)**, **Status:
   Interfaces**, **Status: Gateways**, **Interfaces: Other Types: VLAN**, **Diagnostics: ARP Table**, **Status: DHCP
   leases** (or *Services: Dnsmasq DNS/DHCP* / *Kea DHCP: Leases*, whichever serves DHCP), **Firewall: NAT: Port
   Forward**, **VPN: WireGuard**, **Status: OpenVPN**.
2. *System › Access › Users › Add*: `rackward`, a long random password, member of `rackward` only.
3. Edit the user › *API keys* › **+**: a file with the key and secret downloads (shown once). Put them in
   `RACKWARD_OPNSENSE_KEY` / `RACKWARD_OPNSENSE_SECRET`.

### Verify
```sh
curl -sk -u "$RACKWARD_OPNSENSE_KEY:$RACKWARD_OPNSENSE_SECRET" https://10.0.0.1/api/routes/gateway/status
```
**Read-only proof:** the user's group holds only the pages above; a page outside them answers 403. A part Rackward
can't read is listed on the source with the privilege it needs (*"forwards: not allowed (give the user Firewall:
NAT: Port Forward)"*); the rest still works.

### Config
```yaml
collectors:
  opnsense:
    - name: opnsense
      enabled: true
      url: "https://10.0.0.1"
      api_key: ${RACKWARD_OPNSENSE_KEY}
      api_secret: ${RACKWARD_OPNSENSE_SECRET}
      insecure: true                  # the default self-signed certificate
```
**In the app:** Sources → **OPNsense** → address, key, secret, **Test**, **Save**.

### Notes
- Each gateway dpinger monitors is a **gateway** health item: online → ok, packet loss / high latency → warning,
  down → degraded (one alert, one recovery). Everything else as for OpenWrt (§5a notes): the router as a device,
  ARP feeding correlation, the WAN address kind, forwards tied to what they reach. `os-lldpd` makes it visible to
  its neighbours' LLDP.
- **Config history (optional, §14f):** config.xml (`GET /api/core/backup/download/this`) needs the privilege
  **Diagnostics: Configuration History**. That page can also *revert* the configuration, so it isn't a read-only
  privilege, and it isn't in the steps above: add it only if you want OPNsense's config versions in Rackward and
  accept that. Rackward still only sends GETs; passwords, API keys and secrets, certificate private keys, OpenVPN
  static keys, TOTP seeds and PSKs are masked before anything is kept. Without it nothing is listed as missing.

## 5c. pfSense

> ⚠️ Not yet verified on a live firewall. Written from the REST API package's v2 documentation (synthetic fixtures).

**Rackward reads** (pfSense CE 2.7+ or Plus, with the **REST API package v2**; pfSense has no API of its own),
every cycle, **GET requests only** with an API key: version and hostname, interface status, VLANs, gateway status,
the ARP table, DHCP leases, port forwards, WireGuard peers (as configured: the package doesn't report their state)
and OpenVPN servers with their clients.

### Create read-only access
1. Install the package from its [GitHub releases](https://github.com/pfrest/pfSense-pkg-RESTAPI/releases)
   (`pkg-static add <release URL for your version>`; **install it again after every pfSense upgrade**, which removes
   it), then *System ›
   REST API › Settings*: enabled, authentication methods include **API Key**.
2. *System › User Manager › Add*: `rackward`, a long random password. Privileges, only these `-get` ones:
   `api-v2-system-version-get`, `api-v2-system-hostname-get`, `api-v2-status-interfaces-get`,
   `api-v2-interface-vlans-get`, `api-v2-status-gateways-get`, `api-v2-diagnostics-arp_table-get`,
   `api-v2-status-dhcp_server-leases-get`, `api-v2-firewall-nat-port_forwards-get`,
   `api-v2-vpn-wireguard-peers-get`, `api-v2-status-openvpn-servers-get`. No WebCfg pages.
3. *System › REST API › Keys › Add* for `rackward`; copy the key (shown once) to `RACKWARD_PFSENSE_KEY`.

### Verify
```sh
curl -sk -H "X-API-Key: $RACKWARD_PFSENSE_KEY" https://10.0.0.1/api/v2/status/gateways
```
**Read-only proof:** every privilege above is a `-get` one, so the key can read those endpoints and nothing else
(a POST answers 403).

### Config
```yaml
collectors:
  pfsense:
    - name: pfsense
      enabled: true
      url: "https://10.0.0.1"
      api_key: ${RACKWARD_PFSENSE_KEY}
      insecure: true
```
**In the app:** Sources → **pfSense** → address and key, **Test**, **Save**.

### Notes
- As for OPNsense (§5b notes); WireGuard peers are listed without a connected / last-handshake state.
- **No config history** (§14f): the REST API package has no way to read config.xml, and the backup page is a form
  POST with a web session. Use pfSense's own *AutoConfigBackup* or a scheduled `scp` of `/cf/conf/config.xml`.

---

## 5d. DNS and DHCP servers (Pi-hole, AdGuard Home, Technitium, TelltaleDNS, Kea)

> ✅ Tried on real ones: Pi-hole 6.7, AdGuard Home 1.0.3 and Technitium 15.6 (2026-12-28), Kea 3.0.4 (2026-12-26). Decision 0030.
>
> ✅ TelltaleDNS 0.14.0 in Docker (2026-12-28); its names from a router or mDNS, and clusters, not yet. Decision 0170.

**What you get**, whichever server you add:
- **Real names for your devices.** A DHCP reservation's name, a local DNS record (`nas.lan → 10.0.0.20`), or a
  client you named in AdGuard names the device with that MAC or address, unless the device reports its own name
  (Proxmox, a switch) or you named it by hand. A lease's hostname names a device that has nothing better. Names
  never make a device of their own: a stale record names nothing. Several names on one address (a reverse proxy's
  services) don't rename that address's device.
- **The server is checked**: its DNS port (53, TCP) and its web UI, on bare metal too. A stopped server is **one
  alert** (its ports group under it), and one recovery.
- **Blocking** (Pi-hole, AdGuard, Technitium, TelltaleDNS): turned off is a *warning* (a notice, `health_warning`), with when it
  comes back on if it's a timed pause; on again is `health_ok`.
- **On its device page**: upstreams, local records (each linked to the device it points at), DHCP pools with how
  much is in use, leases and reservations (each linked to its device).

The server itself merges with the guest or device that has the address in its URL.

### Pi-hole (v6)
Pi-hole 5 isn't supported (no REST API): update first. Pi-hole has no read-only login. Create an **app password**:
*Settings › Web interface / API* (switch *Basic* at the top right to *Expert*) › **Configure app password** › copy it (shown once) to
`RACKWARD_PIHOLE_PASSWORD`. Rackward logs in once (`POST /api/auth`, the only non-GET request it sends), keeps the
session, and otherwise sends GET requests only: `/api/info/version`, `/api/info/host`, `/api/config/dns`,
`/api/config/dhcp`, `/api/dhcp/leases`, `/api/dns/blocking`. A Pi-hole without a password needs none.
```sh
curl -s -X POST http://10.0.0.5/api/auth -d '{"password":"<app password>"}'    # → "valid": true and a sid
```

### AdGuard Home
AdGuard Home has no read-only user. Use its login, or add a second user to `users:` in `AdGuardHome.yaml` (a bcrypt
password: `htpasswd -B -n -b rackward '<password>'`). Stop AdGuard Home before editing (it overwrites the file
while running), then start it. Rackward sends GET requests only (every change
in AdGuard's API is a POST): `/control/status`, `/control/dns_info`, `/control/rewrite/list`, `/control/dhcp/status`,
`/control/clients`. If its web UI answers but its DNS server isn't running, the server shows *degraded*.
```sh
curl -s -u rackward:'<password>' http://10.0.0.6:3000/control/status
```

### Technitium DNS Server
1. *Administration › Groups › Add* `rackward`, then *Administration › Permissions*: give it **View** only on
   Dashboard, Zones, Settings and DHCP Server. Each zone also has its own permissions: give the group View there too, or its records stay out.
2. *Administration › Users › Add* `rackward` (a long random password), member of that group only.
3. *Administration › Sessions › Create Token* for `rackward`; copy it (shown once) to `RACKWARD_TECHNITIUM_TOKEN`.

The group can only view, so Technitium refuses any change. Rackward sends GET requests only: settings, the zone
list, the records of your own primary zones (not reverse or built-in ones; up to 20), DHCP scopes with their reservations, and leases. The
token goes in the query string, as Technitium's API expects; Rackward never logs a URL.
```sh
curl -s "http://10.0.0.7:5380/api/settings/get?token=$RACKWARD_TECHNITIUM_TOKEN" | head -c 200
```

### TelltaleDNS
In TelltaleDNS open *Settings › API tokens* and create a token named `rackward`, of the kind *a role*, with the scope **read**.
Copy it (shown once) to `RACKWARD_TELLTALEDNS_TOKEN`.

The scope can only view, so TelltaleDNS refuses any change. Rackward sends GET requests only: `/api/v1/system/info`, `/blocking`,
`/upstreams`, `/records`, `/clients` and `/dhcp/leases` (and `/stats/summary` for the widget on Home).
- A device you named in TelltaleDNS by MAC or address gets that name; so do devices it knows from your router or mDNS.
- It runs no DHCP server: for pools and leases, add your router as a source.
- Blocking paused for one group only still counts as on.
- In a cluster, add one node, or each node to have each one checked.
```sh
curl -s -H "Authorization: Bearer $RACKWARD_TELLTALEDNS_TOKEN" http://10.0.0.9:8053/api/v1/system/info | head -c 200
```

### Kea (DHCPv4)
**Kea 3:** the DHCP server answers by itself. Add an `http` entry to `control-sockets` in `kea-dhcp4.conf` (a file from
Kea 2 has `control-socket`, one entry: move it into the list), and restart `kea-dhcp4`:
```json
"control-sockets": [
  { "socket-type": "http", "socket-address": "10.0.0.8", "socket-port": 8004,
    "authentication": { "type": "basic", "clients": [ { "user": "rackward", "password": "…" } ] } }
]
```
**Kea 2.x:** through its **Control Agent** (`kea-ctrl-agent`), which Kea 3.0 deprecated and 3.2 removed. Make it listen
where Rackward can reach it (`http-host` in `kea-ctrl-agent.conf`; 127.0.0.1 by default) and give it the same
`authentication` block. Its port is 8000.

Either way, firewall the port to the Rackward host: whoever reaches it can change the DHCP server. For leases, load the `lease_cmds` hook in `kea-dhcp4.conf` (`libdhcp_lease_cmds.so`); without it Rackward reads
subnets, pools and reservations only and says so. Every command is a POST; Rackward sends only `config-get` and
`lease4-get-all`, refuses any other before it's sent, and keeps only subnets, pools and reservations from the
config (the lease database's password in it is dropped as it arrives). If the agent answers but `kea-dhcp4`
doesn't, the server shows *degraded* (one alert).
```sh
curl -s -u rackward:'<password>' -H 'Content-Type: application/json' \
  -d '{"command":"config-get","service":["dhcp4"]}' http://10.0.0.8:8004/ | head -c 200       # Kea 2.x: 8000
```

### Config
```yaml
collectors:
  pihole:
    - name: pihole
      enabled: true
      url: "http://10.0.0.5"
      password: ${RACKWARD_PIHOLE_PASSWORD}     # an app password; omit if it has none
  adguard:
    - name: adguard
      enabled: true
      url: "http://10.0.0.6:3000"
      username: rackward
      password: ${RACKWARD_ADGUARD_PASSWORD}
  technitium:
    - name: technitium
      enabled: true
      url: "http://10.0.0.7:5380"
      token: ${RACKWARD_TECHNITIUM_TOKEN}
  telltaledns:
    - name: telltaledns
      enabled: true
      url: "http://10.0.0.9:8053"
      token: ${RACKWARD_TELLTALEDNS_TOKEN}
  kea:
    - name: kea
      enabled: true
      url: "http://10.0.0.8:8004"               # Kea 2.x: the Control Agent, port 8000
      username: rackward                        # only with basic auth on
      password: ${RACKWARD_KEA_PASSWORD}
```
**In the app:** Sources → **Pi-hole** / **AdGuard Home** / **Technitium DNS** / **TelltaleDNS** / **Kea DHCP**, **Test**, **Save**.

---

## 5e. FRITZ!Box

> ⚠️ Not yet verified on a live box. Written from FRITZ!'s TR-064 documents (synthetic fixtures).

**Rackward reads** (FRITZ!OS 7.x or 8.x, over **TR-064** on port 49000, or 49443 for https), every cycle, with a
FRITZ!OS user that has **no rights ticked**:
the box itself (model, MAC, FRITZ!OS version, from `tr64desc.xml`, which needs no login), every device the box knows
(`Hosts:1 GetGenericHostEntry`: name, address, MAC, Wi-Fi or cable, online or not, DHCP or static, lease time left),
the firmware state (`UserInterface:1 GetInfo`: is an update offered, which version) and, when the box shares it over
UPnP, the internet connection's state and public address (the IGD's `WANIPConnection:1`, no login).
Online devices go on the map like a router's ARP table; DHCP leases are kept for all of them.

Not read: port forwards, DHCP ranges, Wi-Fi settings. The box shows those only to users with the *FRITZ!Box
settings* right, which can also change them.

### Create read-only access
1. *Home Network › Network › Network Settings*: tick **Allow access for applications** (TR-064). For the internet
   connection's state also tick **Transmit status information over UPnP**. *Apply*.
2. *System › FRITZ!Box Users › Add User*: `rackward`, a long random password. Under the rights, **untick
   everything** (internet access, FRITZ!Box settings, voice messages and call list, Smart Home, NAS). *Apply*;
   the box may ask you to confirm on a phone or with a button.

### Verify
```sh
# The description: no login. It names every service and its control URL.
curl -s http://10.0.0.1:49000/tr64desc.xml | grep -A3 'service:Hosts:1'

# The number of devices, as the rackward user (its control URL from the line above):
curl -s --anyauth -u "rackward:$RACKWARD_FRITZBOX_PASSWORD" http://10.0.0.1:49000/upnp/control/hosts \
  -H 'Content-Type: text/xml; charset="utf-8"' \
  -H 'SOAPACTION: "urn:dslforum-org:service:Hosts:1#GetHostNumberOfEntries"' \
  -d '<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:GetHostNumberOfEntries xmlns:u="urn:dslforum-org:service:Hosts:1"/></s:Body></s:Envelope>'
```
**Read-only proof:** ask for something that needs the settings right, like the box's own details:
```sh
curl -s --anyauth -u "rackward:$RACKWARD_FRITZBOX_PASSWORD" http://10.0.0.1:49000/upnp/control/deviceinfo \
  -H 'Content-Type: text/xml; charset="utf-8"' \
  -H 'SOAPACTION: "urn:dslforum-org:service:DeviceInfo:1#GetInfo"' \
  -d '<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:GetInfo xmlns:u="urn:dslforum-org:service:DeviceInfo:1"/></s:Body></s:Envelope>'
```
It answers with UPnP error **606** (action not authorized): the user can't even read settings, let alone change
them. Rackward also sends only the six reads named above (`fritzCalls`); any other action is refused before it
leaves Rackward.

### Config
```yaml
collectors:
  fritzbox:
    - name: fritzbox
      enabled: true
      url: "http://10.0.0.1"          # TR-064's port 49000 is used by itself
      username: rackward
      password: ${RACKWARD_FRITZBOX_PASSWORD}
```
With `https://` Rackward uses port 49443 and the box's self-signed certificate: add `insecure: true`.

**In the app:** Sources → **FRITZ!Box** → address, user and password, **Test**, **Save**. A recognised FRITZ!Box card
on Home offers this form with its address filled in.

### Notes
- **"refused the login"**: wrong user or password. After a few wrong tries the box answers **503** for a while.
- Connection refused on port 49000: *Allow access for applications* is off.
- A **FRITZ!Repeater** or a second box in mesh is its own TR-064 device: add it as a source too for the devices on it.
- One SOAP request per device the box remembers (up to 1,000), which takes a second or two on a box that has seen many.
- Firmware updates show on the Updates page as the box reports them; Rackward never starts a check
  (`X_AVM-DE_CheckUpdate` isn't sent).

---

## 5f. Linksys Velop

> ⚠️ Not yet verified on a live mesh. Linksys doesn't document this API; it was written from what the pyvelop library reads.

**Rackward reads**, every cycle, from the main (parent) node: the nodes (name, model, firmware, online or not), how the nodes reach each other, every device with the
node it is on, Wi-Fi or cable, band and signal, the LAN and its DHCP pool, reservations and leases, the internet connection's state, and the newer firmware each node has
found. In bridge mode the main node is an access point and the router parts are left out.

### This one isn't read-only on the device
Linksys has **no login that can only read**. Rackward needs the Velop's **admin password**, which can change everything. What keeps it to reading is Rackward itself:
- It sends eight reads (`velopReads` in `internal/collector/router/velop.go`), all named `Get…`. Anything else is refused before it leaves.
- The password is stored encrypted. Over `http://` it crosses your network readable, as it does when you sign in to the Velop's own page.
- After a refused password it waits an hour, because a Velop locks its admin account after some wrong ones.

If you'd rather not store the password, add the nodes by hand and put devices on them with *Add → Wi-Fi* (§9a).

### Verify
```sh
# Which model and services: no login. "result": "OK" means the mesh answers.
curl -s http://10.0.0.1/JNAP/ -H 'Content-Type: application/json' \
  -H 'X-JNAP-Action: http://linksys.com/jnap/core/GetDeviceInfo' -d '{}'

# The devices, with the admin password (user: admin):
curl -s http://10.0.0.1/JNAP/ -H 'Content-Type: application/json' \
  -H 'X-JNAP-Action: http://linksys.com/jnap/devicelist/GetDevices3' \
  -H "X-JNAP-Authorization: Basic $(printf 'admin:%s' "$RACKWARD_VELOP_PASSWORD" | base64 -w0)" -d '{}'
```
`_ErrorUnauthorized` is a wrong password: don't try many times.

### Config
```yaml
collectors:
  velop:
    - name: velop
      enabled: true
      url: "http://10.0.0.1"          # the main node
      password: ${RACKWARD_VELOP_PASSWORD}
```
With `https://` the certificate is self-signed: add `insecure: true`.

**In the app:** Sources → **Linksys Velop** → address and admin password, **Test**, **Save**.

### Notes
- **"this is one of the other nodes"**: use the main node's address.
- **No signal beside a device**: the nodes measure only now and then, and Rackward doesn't make them. A reading older than an hour isn't shown.
- A device the mesh knows no address of is listed without one. Another source that knows its MAC fills it in.
- Devices on a cable are listed without a cable on the map: the Velop names the node, not the port. Add the cable by hand (§9a).

---

## 5g. Ubiquiti EdgeRouter

> Checked on an EdgeRouter X with EdgeOS 3.0.1. Port forwards, PPPoE and the EdgeOS 2 login are not yet tried on a real one.

**Rackward reads** (EdgeOS 2 or 3), every cycle, over the API of the router's own web page: the configuration (host name, interfaces, VLANs, DHCP servers and reservations, port
forwards, NAT rules), the firmware version and whether a newer one is offered, the routes, the DHCP leases, and each port's state. Passwords and keys in the configuration are dropped as
they arrive. EdgeOS doesn't document this API. A UniFi gateway is another source (§1).

### Create read-only access
Web page → *Users → Add User*: username `rackward`, a long random password, level **Operator**. Not *Administrator*: Rackward logs a warning if it is one.

### Verify
```sh
# Log in, keeping the cookie; then ask which level this user has. Expected: "level": "operator"
curl -sk -c /tmp/edge.txt -o /dev/null --data-urlencode username=rackward \
  --data-urlencode "password=$RACKWARD_EDGEOS_PASSWORD" https://10.0.0.1/api/login2
curl -sk -b /tmp/edge.txt https://10.0.0.1/api/info; rm /tmp/edge.txt
```
**Read-only:** besides GETs, Rackward sends only the login and one subscription to the port state (`/ws/stats`). Its HTTP client refuses everything else before it leaves.

### Config
```yaml
collectors:
  edgeos:
    - name: edgerouter
      enabled: true
      url: "https://10.0.0.1"
      username: rackward
      password: ${RACKWARD_EDGEOS_PASSWORD}
      snmp_community: ${RACKWARD_EDGEOS_COMMUNITY}   # optional: the devices behind the router
      insecure: true                  # the default self-signed certificate
```
**In the app:** Sources → **Ubiquiti EdgeRouter** → address, user, password, optionally the SNMP community, **Test**, **Save**.

### Notes
- **The internet connection** is a **gateway** health item: degraded when the port has no link, no address or when there is no default route. A provider that is down behind a modem that
  is up isn't noticed.
- **Devices behind it:** EdgeOS gives its ARP table only over SNMP, and a lease doesn't say a device is there. Turn on the router's SNMP agent (*System → SNMP Agent*, a long random community) and
  set `snmp_community`. Rackward then reads that one table over SNMP v2c (UDP 161) and names the devices from the reservations and leases. If SNMP doesn't answer, the source gives a warning, reads
  the rest and leaves the devices as they were. For an agent on SNMP v3 or another port, leave it empty and add the router as an SNMP device too (§9).
- **UPnP:** Rackward sees that it is on, not which ports devices opened with it.
- Not read: VPN peers, config history.

---

## 5h. TR-069 routers (GenieACS)

> ⚠️ Tried on one real router (TR-098, a Huawei gateway). TR-181 and port forwards are written from the standards.

A router with TR-069 management reports to a server (an ACS). Rackward isn't one: the router reports to [GenieACS](https://genieacs.com), and Rackward reads what GenieACS has stored.

**Rackward reads**, every cycle: model, serial and firmware, ports, networks, DHCP pool, leases and reservations, the internet connection, connected devices, port forwards, Wi-Fi radios and
their clients. The router's settings are shown as *TR-069 configuration* on its device page, starting with which Wi-Fi settings it lets TR-069 change. Rackward itself changes nothing.

### On the router
| Setting | Value |
|---|---|
| TR069 management | on |
| ACS server address | `http://<genieacs-ip>:7547` |
| ACS username / password | what your GenieACS asks routers for; a new one asks for nothing |
| Connection request username / password | your own choice; Rackward doesn't need them |
| Inform interval | `300` |

If your provider manages the router over TR-069, changing the ACS address ends that.

### In GenieACS
GenieACS keeps few values up to date by itself. Add this under *Admin → Provisions* as `rackward`, then a preset under *Admin → Presets* with that provision and everything else as it is.
It only reads from the router:
```js
const now = Date.now(300 * 1000);
const roots = {
  InternetGatewayDevice: [
    "DeviceInfo.*", "ManagementServer.*",
    "LANDevice.*.LANHostConfigManagement.*", "LANDevice.*.LANHostConfigManagement.IPInterface.*.*",
    "LANDevice.*.LANHostConfigManagement.DHCPStaticAddress.*.*", "LANDevice.*.LANEthernetInterfaceConfig.*.*",
    "LANDevice.*.Hosts.Host.*.*", "LANDevice.*.WLANConfiguration.*.*", "LANDevice.*.WLANConfiguration.*.PreSharedKey.1.*",
    "LANDevice.*.WLANConfiguration.*.AssociatedDevice.*.*", "WANDevice.*.WANEthernetInterfaceConfig.*",
    "WANDevice.*.WANConnectionDevice.*.WANIPConnection.*.*", "WANDevice.*.WANConnectionDevice.*.WANIPConnection.*.PortMapping.*.*",
    "WANDevice.*.WANConnectionDevice.*.WANPPPConnection.*.*", "WANDevice.*.WANConnectionDevice.*.WANPPPConnection.*.PortMapping.*.*"
  ],
  Device: [
    "DeviceInfo.*", "ManagementServer.*", "Ethernet.Interface.*.*", "IP.Interface.*.*", "IP.Interface.*.IPv4Address.*.*",
    "Routing.Router.*.IPv4Forwarding.*.*", "NAT.InterfaceSetting.*.*", "NAT.PortMapping.*.*",
    "DHCPv4.Server.Pool.*.*", "DHCPv4.Server.Pool.*.StaticAddress.*.*", "DHCPv4.Server.Pool.*.Client.*.*",
    "DHCPv4.Server.Pool.*.Client.*.IPv4Address.*.*", "Hosts.Host.*.*", "WiFi.Radio.*.*", "WiFi.SSID.*.*",
    "WiFi.AccessPoint.*.*", "WiFi.AccessPoint.*.Security.*", "WiFi.AccessPoint.*.AssociatedDevice.*.*"
  ]
};
for (const root in roots)
  for (const p of roots[root])
    declare(root + "." + p, {path: now, value: now});
```

### Verify
```sh
curl -s 'http://10.0.0.5:7557/devices/?projection=_id,_lastInform'
```
**Read-only:** Rackward sends only `GET /devices/`; its HTTP client refuses every other method. GenieACS's API has no login and can change routers, so let only the Rackward host reach port 7557.

### Config
```yaml
collectors:
  genieacs:
    - name: tr069-router
      enabled: true
      url: "http://10.0.0.5:7557"
      device_id: "00AABB-Router-SERIAL0001"   # may be left out when GenieACS has one device
```
**In the app:** Sources → **TR-069 router (GenieACS)** → API address and device ID, **Test**, **Save**. One source per router.

### Notes
- Values are as old as the router's last inform. After three missed ones (at least an hour) the router's state is unknown, and its devices and internet connection are left as they were.
- Passwords and keys are masked before anything is stored. Routers usually report an empty Wi-Fi password over TR-069; that doesn't mean the network is open.
- A part the router or GenieACS doesn't have is listed as a warning. Vendors' own parameters (`X_…`) are shown in the configuration when writable, but mostly not interpreted.
- *Reboot* is shown as not verified: it is a TR-069 command, which the parameters say nothing about.

---

## 5h. TP-Link Easy Smart

> Read from a real TL-SG108E and TL-SG108PE, both hardware **V3**. Other versions may work.

**Rackward reads** from a TL-SG108E or TL-SG108PE, every cycle: name, model, firmware, MAC and IP address (`SystemInfoRpm.htm`), each port's state, speed
and LAG (`PortSettingRpm.htm`), and with 802.1Q VLANs on, each port's untagged and tagged VLANs (`Vlan8021QRpm.htm`, `Vlan8021QPvidRpm.htm`).
**Limits of these switches:** no API, no SNMP, no LLDP, no HTTPS, one admin account, and **no page with the MAC table**. The SG108PE V3 doesn't show
what its PoE ports give either.

### Access
There is **no login that can only read**: Rackward needs the admin password. What keeps it to reading is Rackward itself. These switches change settings
with ordinary GET requests, so it asks only for the four pages above, from a fixed list (`pages` in `internal/collector/easysmart/easysmart.go`).
- Set a strong password: **System → User Account**. It crosses your network readable, as it does when you sign in yourself: keep the switch on a trusted network.
- The user name can be changed there too: give Rackward the one you sign in with. V3 takes at most 16 characters of a password, and a browser drops
  the rest without saying so.
- V3 seems to know who is signed in by **IP address**. Rackward signs out after every scan. If you open the switch's page from the Rackward host itself,
  a scan can sign you out.

### Verify
From the Rackward host; it signs in, prints the switch's name and firmware, and signs out:
```sh
S=http://10.0.0.8
curl -s -o /dev/null "$S/logon.cgi" --data-urlencode "password=$RACKWARD_EASYSMART_PASSWORD" -d 'username=admin&logon=Login'
curl -s "$S/SystemInfoRpm.htm" | head -30
curl -s -o /dev/null "$S/Logout.htm"
```

### Config
**In the app:** Sources → **TP-Link Easy Smart** → address and admin password, **Test**, **Save**. **Or** in `config.yaml`:
```yaml
collectors:
  tplink_easysmart:
    - name: sw-desk-01
      enabled: true
      url: "http://10.0.0.8"
      username: admin
      password: ${RACKWARD_EASYSMART_PASSWORD}
```

### Notes
- **Its place on the map** comes from the other switches: when one port holds this switch's MAC and no other switch, router or access point, the two
  are linked, and the other devices on that port are put behind it. So add the switch or router next to it as a source too.
- **The devices behind it have no port.** Add a cable by hand (§9a) to give one its port. It then counts instead of the guess.
- **Not linked:** an access point or a second switch behind the same port makes it unclear what is behind what.
  So does a device no source knows, because it could be a switch in between. Add the cable between the two switches by hand.
- Port-based and MTU VLANs aren't read, only 802.1Q.

---

## 6. TrueNAS

**Rackward reads:** system info, NICs and bonds and the installed apps (every cycle); pools incl. the boot
pool, disks, temperatures, scrub/resilver state, SMART/temperature alerts and each dataset's size (every `schedule.health`). Methods
sent: `auth.login_with_api_key`, `auth.me` (once, to warn if the key's user can do more than read),
`system.info`, `interface.query`, `app.query`, `docker.network.query` (only when no app is listed), `pool.query`, `boot.get_state`, `disk.query`, `disk.temperatures`,
`alert.list`, plus the backup and update calls under *Notes*. Any other method is refused inside Rackward before
it's sent.
TrueNAS 25.10 has no SMART API any more: a disk's health comes from its state in its pool (ONLINE,
OFFLINE, FAULTED, REMOVED…), its read/write/checksum error counters, and TrueNAS's own SMART and
temperature alerts.
A pool's size, used and free space are the ones on TrueNAS's own *Storage* page (usable space, without parity).

### Create read-only access
*Credentials → Users → Add*: username `rackward`, role **Read-only Administrator**, no shell.
Then *API Keys → Add*, bound to `rackward`. Copy the key to `RACKWARD_TRUENAS_API_KEY`.

> ⚠️ Only ever use the key over **https**. TrueNAS revokes an API key sent over plain http.

### Verify
TrueNAS 25.x serves its API as **JSON-RPC over WebSocket**. **Don't test with the old REST
API:** on 25.10 every authenticated REST call returns `403`, even with a valid key
(decision 0005). Anonymous check of what's served:
```sh
curl -sk https://10.0.0.20/api/versions      # e.g. ["v25.04.0", …, "v25.10.2"]
```
Key + role check (Python standard library only; prints roles, never the key):
```python
# save as truenas_check.py, run:  python3 truenas_check.py 10.0.0.20
import base64, json, os, socket, ssl, struct, sys
host = sys.argv[1]
ctx = ssl.create_default_context(); ctx.check_hostname = False; ctx.verify_mode = ssl.CERT_NONE
s = ctx.wrap_socket(socket.create_connection((host, 443), timeout=15), server_hostname=host)
s.sendall((f"GET /api/current HTTP/1.1\r\nHost: {host}\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
           f"Sec-WebSocket-Key: {base64.b64encode(os.urandom(16)).decode()}\r\nSec-WebSocket-Version: 13\r\n\r\n").encode())
buf = b""
while b"\r\n\r\n" not in buf: buf += s.recv(1)
def rx(n):
    b = b""
    while len(b) < n: b += s.recv(n - len(b))
    return b
def frame():                      # one complete message (joins fragments, skips control frames)
    msg = b""
    while True:
        h = rx(2); fin, op, ln = h[0] & 0x80, h[0] & 0x0F, h[1] & 0x7F
        ln = struct.unpack(">H", rx(2))[0] if ln == 126 else struct.unpack(">Q", rx(8))[0] if ln == 127 else ln
        data = rx(ln)
        if op >= 8: continue           # ping/pong/close control frames
        msg += data
        if fin: return json.loads(msg)
def call(i, method, *params):
    data = json.dumps({"jsonrpc": "2.0", "id": i, "method": method, "params": list(params)}).encode()
    mask, n = os.urandom(4), len(data)
    hdr = bytes([0x81]) + (bytes([0x80 | n]) if n < 126 else bytes([0xFE]) + struct.pack(">H", n))
    s.sendall(hdr + mask + bytes(b ^ mask[k % 4] for k, b in enumerate(data)))
    while True:
        msg = frame()
        if msg.get("id") == i: return msg.get("result"), msg.get("error")
print("login:", call(1, "auth.login_with_api_key", os.environ["RACKWARD_TRUENAS_API_KEY"])[0])
me, _ = call(2, "auth.me")
roles = me["privilege"]["roles"]; roles = roles.get("$set", roles) if isinstance(roles, dict) else roles
print("user:", me["pw_name"], "| non-read roles:", [r for r in roles if not (r.endswith("_READ") or r == "READONLY_ADMIN")] or "none ✓")
print("version:", call(3, "system.info")[0]["version"])
```
**Read-only proof:** `non-read roles: none ✓`.

### Config
```yaml
collectors:
  truenas:
    - name: nas-01
      enabled: true
      url: "https://10.0.0.20"
      api_key: ${RACKWARD_TRUENAS_API_KEY}
      api: jsonrpc
      insecure: true
```
**In the app:** Sources → **TrueNAS** → address + API key, **Test**, **Save** (the key is stored encrypted).

### Notes
- **API version:** Rackward reads `/api/versions` (anonymous) and connects to the newest version
  it was checked against (`v25.10.2` … `v25.04.0`), so an upgrade can't change response shapes
  under it. If none is served it uses the newest one and logs a warning.
- **TrueNAS older than 25.04** (REST only) isn't supported: `api: rest` is a config error.
- **Names:** once TrueNAS is a source, the NAS shows on the map under its own hostname (System →
  General → Hostname), not a controller's client alias.
- **Logs** (§14a): `audit.query` (in the Read-only Administrator role), one call per audit database
  (25.10 refuses more than one per call): MIDDLEWARE (web/API sign-ins, failed ones, sign-outs, settings
  changed), SUDO, and SMB sign-ins (file access is left out: far too chatty). Entries by the API key's
  own user are filtered out, so Rackward's logins every cycle don't fill the log. Use a dedicated user
  for Rackward's key.
- **Backups** (§14d): `replication.query`, `cloudsync.query`, `rsynctask.query`,
  `pool.snapshottask.query` and `pool.dataset.query` (names, mount points and sizes: used, available, held by
  snapshots; the sizes are for Media → *Library & storage*, §13), read with health. All in the
  Read-only Administrator role.
- **Updates** (§14e): `update.status`, the result of the NAS's own last update check (TrueNAS 25.04 and
  later), read with health. Read-only Administrator role; nothing is downloaded or applied.
- **Apps** (`app.query`, every cycle; in the Read-only Administrator role): each installed app appears under the
  NAS, like a guest, with whether it runs, the TCP ports it publishes (checked, and on the start page), a health
  item (degraded when it or one of its containers crashed), and, with the update call above, its version and
  whether TrueNAS offers a newer one. Rackward asks with `retrieve_config: false`: an app's settings, which hold
  its passwords, are never requested or stored. Containers started some other way (not listed on the *Apps*
  screen) aren't in this answer; §8 reads those.
  - Check what Rackward will see: the TrueNAS *Apps* screen lists the same apps.
  - An app you delete leaves the inventory after 2 scans, without a "down" message (decision 0124). When no app is listed at
    all, Rackward also asks for the names of Docker's networks (`docker.network.query`, same role): an answer means that the
    app service runs and there really are none, not that it's down.

---

## 6a. Unraid

**Rackward reads** (Unraid 7.2 or newer, where the API is built in; on 6.12–7.1 install the **Unraid Connect**
plugin, which brings the same API): the server, its NICs and addresses, Docker containers (with the ports they
publish and their WebUI address) and VMs every cycle; the array, its disks, cache pools, shares and parity-check
history every `schedule.health` (the array's and each pool's size are used by Media → *Library & storage*, §13;
Unraid reports no size per share). It sends only GraphQL **queries** (no mutations) to `POST /graphql`: the request
is a POST because GraphQL is, and any document other than a query is refused inside Rackward before it's sent.

### Create read-only access
*Settings › Management Access › API Keys › Create*: name `rackward`, role **Viewer** ("read-only access to all
resources"), no extra permissions. Copy the key to `RACKWARD_UNRAID_API_KEY`.

### Verify
```sh
curl -sk https://10.0.0.21/graphql -H "x-api-key: $RACKWARD_UNRAID_API_KEY" -H 'Content-Type: application/json' \
  -d '{"query":"query { me { name roles } info { os { hostname } versions { core { unraid } } } }"}'
```
**Read-only proof:** `"roles":["VIEWER"]`. Rackward checks this once and logs a warning if the key has another role.

### Config
```yaml
collectors:
  unraid:
    - name: tower
      enabled: true
      url: "https://10.0.0.21"
      api_key: ${RACKWARD_UNRAID_API_KEY}
      insecure: true            # Unraid's self-signed certificate; or use its myunraid.net name, or http:// on the LAN
```
**In the app:** Sources → **Unraid** → address + API key, **Test**, **Save**.

### Notes
- **Health:** the array is a pool item (started or not, how full, the last parity check and its errors, the shares
  in its details); each assigned disk is a disk item under its slot name (`parity`, `disk1`, `cache`) with its
  state (a disabled, missing or wrong disk is *degraded*), error count and temperature (none while spun down);
  each cache pool is a pool item graded on how full it is. Disks outside the array show as *unassigned*. The
  USB flash Unraid boots from is left out. Unraid's API gives SMART only as OK / unknown.
- **Containers:** each one is a guest of the server. One on a custom network named after a host interface
  (`br0`, `eth0`, `bond0`, `br0.10`: macvlan/ipvlan) has its own address and MAC. The others share the server's
  address: their service checks use the server's address **at the ports they publish only** (decision 0026).
- **Older Unraid API versions** that lack a field Rackward asks for: it retries without that field (for example
  without the container WebUI address), and lists what it couldn't read as a warning on the source.

---

## 6b. Synology

**Rackward reads** (DSM 7): the system and its NICs, the packages you installed, Container Manager containers
and Virtual Machine Manager guests every cycle; disks, storage pools, volumes, shared folders with how much each
uses (for Media → *Library & storage*, §13; DSM counts that on btrfs volumes) and Hyper Backup tasks every
`schedule.health`. One session per cycle: a login (`SYNO.API.Auth`, the only POST, password in the body), then
these reads only, then a logout: `SYNO.API.Info query`, `SYNO.DSM.Info getinfo`, `SYNO.DSM.Network list`,
`SYNO.Core.System info` (network only, when advertised and no physical port MAC was read or there is a bond),
`SYNO.Core.Network.Bond list` (when advertised and the network list reports a bond),
`SYNO.Core.Package list`, `SYNO.Docker.Container list`, `SYNO.Virtualization.Guest list`,
`SYNO.Storage.CGI.Storage load_info`, `SYNO.Core.Share list` (with `share_quota`), `SYNO.Backup.Task list` /
`status`. Any other API or method is refused
inside Rackward before it's sent.

### Create access
DSM has **no read-only administrator**: disks, pools and volumes (`SYNO.Storage.CGI.Storage`) answer only a
user in the *administrators* group. Make a dedicated user that can't do anything else:
1. *Control Panel › User & Group › Create*: name `rackward`, a long random password.
2. *User Groups*: **administrators** (without it Rackward reads the system, NICs, packages and what else DSM
   allows, and lists the rest as "not read").
3. *Assign shared folders permissions*: **No access** on every folder.
4. *Assign application permissions*: **Deny** every application.
5. If 2-step verification is enforced (*Control Panel › Security › Account*), exempt this user; Rackward can't
   answer a one-time code.

Put the password in `RACKWARD_SYNOLOGY_PASSWORD`.

### Verify
```sh
NAS=https://10.0.0.22:5001
curl -sk "$NAS/webapi/query.cgi?api=SYNO.API.Info&version=1&method=query&query=SYNO.API.Auth,SYNO.Storage.CGI.Storage"
SID=$(curl -sk "$NAS/webapi/entry.cgi" -d api=SYNO.API.Auth -d version=6 -d method=login -d account=rackward \
  --data-urlencode "passwd=$RACKWARD_SYNOLOGY_PASSWORD" -d session=Rackward -d format=sid \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["sid"])')
curl -sk "$NAS/webapi/entry.cgi?api=SYNO.Storage.CGI.Storage&version=1&method=load_info&_sid=$SID" | head -c 300; echo
curl -sk "$NAS/webapi/entry.cgi?api=SYNO.API.Auth&version=6&method=logout&session=Rackward&_sid=$SID"
```
`{"error":{"code":105},"success":false}` on the storage call: the user isn't in *administrators*.

### Config
```yaml
collectors:
  synology:
    - name: nas-02
      enabled: true
      url: "https://10.0.0.22:5001"
      username: rackward
      password: ${RACKWARD_SYNOLOGY_PASSWORD}
      insecure: true            # DSM's self-signed certificate
```
**In the app:** Sources → **Synology** → address, user and password, **Test**, **Save**.

### Match the NAS to a switch port

If the switch sees a MAC address that DSM reports for a physical interface, Rackward can put the cable on
the corresponding LAN jack. Keep the HTTPS name that matches the certificate. No extra source is needed
on the NAS. A switch or controller still has to report where it sees the device.

If you grouped LAN ports in DSM, open the NAS's device page and look under **Cabling per NIC**.
When DSM reports the members, each port shows its group, for example **eth0 (LAN 1) ∈ bond0**.
The switch end can stay blank even when both ports are up. The bond list alone gives no cable mapping.

With a matching UniFi port group and an IEEE 802.3ad bond in DSM, open **Map** and look
for **Bond · 2G** between the groups for two active 1G ports. The number is their combined
capacity. Hover over the line to see the members of each group, for example
**LAN 1 + LAN 2** and **Port 1 + Port 2**. Rackward leaves the individual jacks
unassigned when the data only identifies the groups. If another device shares the group or
a member is down, the map can still show a single port instead.

If the cable ends at a separate client and DSM cannot identify the card, open the NAS's device page and
choose **Match LAN ports…**. Select the observed client or type the MAC from the NAS. Check the printed
LAN number on the NAS before entering it. Leave it blank if you only know which NAS owns the address.
Save to apply the assignment on the next scan. Remove a row and save to undo it.

Rackward remembers the card and the NAS serial. Moving the cable to another switch port needs no edit.
A conflicting report from DSM takes precedence. If the switch cannot report the connection, use a manual
cable. An address alone cannot locate a jack on an unmanaged switch.

### Notes
- **Health:** each storage pool is a pool item (its RAID type, failed drives, a repair in progress), each volume a
  storage item graded on how full it is, each drive a disk item (DSM's status and SMART verdict, bad sectors and
  endurance over DSM's limits, uncorrectable errors, endurance left, temperature). Each Hyper Backup task is a
  backup item: its last result, and its last good run against `health.backup_max_age`; it is a job on the Backups page too (§14d). Hyper Backup's times have
  no time zone: they're read in the Rackward host's zone.
- **Apps and containers:** installed packages are *apps* of the NAS (DSM's own built-in packages are left out);
  Container Manager containers are guests; their published TCP ports are checked on the NAS's address (§6a's
  rule).
- A health read that fails for a moment (not a missing permission) keeps what was stored, rather than items
  vanishing and coming back.

---

## 6c. UniFi NAS (UNAS)

> Ubiquiti publishes no API for UniFi Drive: this reads what its own web app reads, and an update can change it.

**Rackward reads:** the NAS's name, model, versions and ports and its UniFi OS and UniFi Drive updates every cycle;
storage pools, RAID state, disks, SSD cache and shared drives with their sizes (for Media → *Library & storage*, §13)
every `schedule.health`. One session per cycle: `POST /api/auth/login`, then
`GET /proxy/drive/api/v2/systems/device-info`, `/api/system`, `/proxy/drive/api/v2/storage` and
`/proxy/drive/api/v2/drives`, then `POST /api/auth/logout`. Anything else is refused inside Rackward before it's sent.
Personal drives, the owner's account and the public address are dropped as they arrive.

### Create read-only access
The NAS is a UniFi console of its own: an account made on your gateway doesn't exist there.
1. Open `https://<nas-ip>` (not the gateway) › *Admins & Users › Create New › Admin*.
2. Tick *Restrict to local access only*; username `rackward`, a long random password, MFA off.
3. Give it **View Only** for Drive. If Rackward then says the shared drives can't be read, that version needs a higher
   role for them. Rackward still only reads.

An API key isn't offered: UniFi Drive doesn't list shared drives to one.

Put the password in `RACKWARD_UNIFI_DRIVE_PASSWORD`.

### Verify
```sh
NAS=https://10.0.0.23
curl -sk -c /tmp/unas.cookie -o /dev/null -w '%{http_code}\n' "$NAS/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"rackward\",\"password\":\"$RACKWARD_UNIFI_DRIVE_PASSWORD\"}"      # → 200
curl -sk -b /tmp/unas.cookie "$NAS/proxy/drive/api/v2/storage" | head -c 300; echo
curl -sk -b /tmp/unas.cookie "$NAS/proxy/drive/api/v2/drives" | head -c 300; echo       # your shared drives
rm /tmp/unas.cookie
```

### Config
```yaml
collectors:
  unifi_drive:
    - name: nas-03
      enabled: true
      url: "https://10.0.0.23"
      username: rackward
      password: ${RACKWARD_UNIFI_DRIVE_PASSWORD}
      insecure: true            # the NAS's self-signed certificate
```
**In the app:** Sources → **UniFi NAS (UNAS)** → address, user and password, **Test**, **Save**.

### Notes
- **Health:** each pool is graded on UniFi Drive's status, how many failed disks its RAID survives, and how full it is;
  each disk on Drive's state and risk reasons, uncorrectable sectors, temperature and SSD endurance. A pool set up to grow
  into a higher RAID level later isn't a problem. The last scrub's age counts only when scrubbing is scheduled.
- **Quotas:** a shared drive's free space is what its quota or its pool leaves, whichever is less.
- **Not read:** backup tasks, snapshots, users and logs.

---

## 6d. QNAP

**Rackward reads** (QTS, QuTS hero): the system, its ports, processor and memory use every cycle; every
`schedule.health` also the volumes and shared folders with their sizes, the drives (SMART verdict, temperature), the
storage pools and the firmware update the NAS offers. One session per cycle: a login (`authLogin.cgi`, the only POST,
password in the body), these reads only, then a logout. The CGI scripts behind them can also change things, so
Rackward sends only these exact queries:

| Request | Gives |
|---|---|
| `management/manaRequest.cgi?subfunc=sysinfo&hd=no&multicpu=1` | system, ports, usage |
| `management/chartReq.cgi?chart_func=disk_usage&disk_select=all&include=all` | volumes, shared folders |
| `disk/qsmart.cgi?func=all_hd_data` | drives |
| `disk/disk_manage.cgi?func=extra_get&…` | storage pools, and which volume is on which |
| `sys/sysRequest.cgi?subfunc=firm_update` | firmware update |

Not read yet: apps (QPKG), Container Station, Virtualization Station, backup jobs. QTS doesn't say at what speed a port is linked (only
what it can do), so none is shown; adding the NAS as an SNMP source as well should give it. For containers, add
the NAS's Docker with a read-only socket proxy (§8).

### Create access
1. Control Panel → Users → **Create a user**: `rackward`, a long random password, no access to shared folders.
2. Control Panel → Privilege → **Delegated Administration**: give it **System Monitoring**.
3. Leave 2-step verification off for this user.
4. Sign in to the NAS once as `rackward`, to get the first-login questions out of the way.

Which parts the role covers depends on the version. Whatever it doesn't is listed as "not read" (the firmware
update may need more); an administrator reads everything.

### Config
```yaml
collectors:
  qnap:
    - name: nas-04
      url: "https://10.0.0.24"   # or http://10.0.0.24:8080
      username: rackward
      password: ${RACKWARD_QNAP_PASSWORD}
      insecure: true             # the NAS's self-signed certificate
```

**In the app:** Sources → **QNAP** → address, user and password, **Test**, **Save**.

---

## 6e. HP P2000 / MSA

For the HP P2000 G3, and MSA arrays with the same XML API. Everything comes over the array's **management ports**, so it makes
no difference whether your servers are attached by SAS, FC or iSCSI.

**Rackward reads:** the array, its firmware and both management ports every cycle; every `schedule.health` also the
controllers, enclosures, vdisks, disks, volumes, power supplies, fans, sensors and host ports. One session per cycle:
a login, these commands only (`show system`, `network-parameters`, `versions`, `controllers`, `enclosures`, `vdisks`, `disks`,
`volumes`, `power-supplies`, `fans`, `sensor-status`, `ports`), then a logout. The array makes changes over GET as well, so
Rackward refuses every other address before it's sent.

### Create read-only access
In the array's web page: right-click the system → *Configuration → Users → Add New User*. User name `rackward`, level **Monitor**,
only the **WBI** interface. Or in its command line (SSH or Telnet), which then asks for the password:
```
create user interfaces wbi level monitor rackward
```
Put the password in `RACKWARD_MSA_PASSWORD`.

### Verify
```sh
MSA=https://10.0.0.41
read -rsp 'Password: ' P; H=$(printf 'rackward_%s' "$P" | md5sum | cut -d' ' -f1); unset P
curl -sk "$MSA/api/login/$H" | grep -E 'name="(response|return-code)"'      # → return-code 1 and a session key
```
Old firmware may need `--tlsv1.0 --ciphers DEFAULT@SECLEVEL=0`. Newer MSAs want `sha256sum` instead of `md5sum`; Rackward tries both.

### Config
```yaml
collectors:
  msa:
    - name: san-01
      url: "https://10.0.0.41"   # either controller's management port
      username: rackward
      password: ${RACKWARD_MSA_PASSWORD}
      insecure: true             # the array's self-signed certificate
```
**In the app:** Sources → **HP P2000 / MSA disk array** → address, user and password, **Test**, **Save**.

### Notes
- **Health:** a vdisk that lost a disk is a warning while another may fail (RAID 6), and degraded when none may. A failed disk, a
  controller that is down and a power supply without input are degraded. A *leftover* disk is a warning: it isn't used.
- **Fill level:** a vdisk given out completely to volumes is normal, so it isn't shown as full. How full a volume is only the
  server using it knows.
- **Old encryption:** Rackward accepts TLS 1.0 and 1.1 from this source. Use a password you use nowhere else.

---

## 6f. IBM Storwize

For the Storwize V3500, V3700, V5000 and V7000 with IBM's own software, over SSH.

**Rackward reads:** the system and its network ports every cycle; every `schedule.health` also enclosures, canisters, power
supplies, batteries, power and temperature, drives, arrays, pools and volumes. It only ever sends these commands: `lssystem`,
`lsportip`, `lsenclosure`, `lsenclosurecanister`, `lsenclosurepsu`, `lsenclosurebattery`, `lsenclosurestats`, `lsdrive`,
`lsarray`, `lsmdiskgrp`, `lsvdisk`.

### Create read-only access
In its web page: *Access → Users → Create User*, name `rackward`, user group **Monitor**, with a password. Or:
```sh
ssh superuser@10.0.0.51
mkuser -name rackward -usergrp Monitor -password '<password>'
```
Put the password in `RACKWARD_STORWIZE_PASSWORD`.

### Verify, and get the SSH key's fingerprint
```sh
ssh-keyscan 10.0.0.51 2>/dev/null | ssh-keygen -lf -      # → SHA256:… (one line per key)
ssh rackward@10.0.0.51 lssystem                           # → id, name, code_level…
```
Rackward names the key it was shown when you test without one, and doesn't send the password before the fingerprint matches.

### Config
```yaml
collectors:
  storwize:
    - name: san-02
      enabled: true
      target: "10.0.0.51"        # the management address, port 22
      username: rackward
      password: ${RACKWARD_STORWIZE_PASSWORD}
      host_key: "SHA256:…"
```
**In the app:** Sources → **IBM Storwize** → address, user and password, **Test**, copy the fingerprint, **Test**, **Save**.

### Notes
- **Health:** a degraded or offline RAID array, an offline drive, canister or power supply is degraded; a rebuild, and a
  battery near the end of its life, is a warning.
- **Fill level:** a pool counts as filling up only when its volumes were promised more than there is.
- **Linux or Proxmox on the controllers** instead of IBM's software: add it as a Linux host (§7a) or as Proxmox (§2).

---

## 7. Linux servers — `lldpd`

Hosts need **no agent and no SSH access** from Rackward. Running `lldpd` makes each server
announce itself on every cable, so the switch reports exactly which server NIC is on which
port. Do this on every physical server (Proxmox hosts included).

### Install (Debian / Ubuntu / Proxmox)
```sh
apt update && apt install -y lldpd
cat >/etc/lldpd.d/rackward.conf <<'EOF'
# Announce the interface name (eno1) as the port ID instead of its MAC
configure lldp portidsubtype ifname
# Physical NICs only. Without this, on Proxmox lldpd talks to itself over the per-VM
# firewall links (fwpr*/fwln*) and leaks LLDP into guest networks.
configure system interface pattern *,!fw*,!veth*,!tap*,!vmbr*
EOF
systemctl enable --now lldpd && systemctl restart lldpd
```
On Proxmox, a `401` from `enterprise.proxmox.com` during `apt update` is only the paid repo.
It doesn't block the install.

### Verify (wait ~30 s; lldpd announces every 30 s)
```sh
lldpcli show neighbors summary
```
- Neighbors on your physical NICs = working.
- **Empty** is correct when the switch doesn't speak LLDP (e.g. SwitchOS).
- A neighbor whose `SysName` is **this host itself** means the interface pattern is missing.

### Check the NIC driver
```sh
ethtool -i <nic> | head -1
```
**Intel `i40e` (X710/XL710) or `ice` (E810):** the card's firmware swallows LLDP, so neither
side sees the other. Disable it and persist it (on Proxmox, as a `post-up` line in
`/etc/network/interfaces`):
```sh
ethtool --set-priv-flags <nic> disable-fw-lldp on    # i40e
ethtool --set-priv-flags <nic> fw-lldp-agent off     # ice
```
Other drivers (e.g. Broadcom/QLogic `bnx2x`) need nothing. If LLDP still never appears on
such a card while the switch *does* speak LLDP, check whether DCB/DCBX is enabled in the
card's firmware.

---

## 7a. Linux hosts (node_exporter)

A Linux machine that isn't a Proxmox host, a NAS or a Docker host is otherwise seen from the network only. With
[node_exporter](https://github.com/prometheus/node_exporter) on it, Rackward also knows its system and version, network cards,
how full its disks are, RAID arrays (mdadm) and ZFS pools, processor and NVMe temperatures, processor and memory in use, and
since when it runs. Debian's scripts add each disk's SMART verdict, the updates that wait and whether a restart is needed.
Add one source for each machine. A VM or container works too: it joins the guest Rackward already shows.

### Install
Debian, Ubuntu, Proxmox, Raspberry Pi OS, openmediavault:
```sh
sudo apt update
sudo apt install prometheus-node-exporter prometheus-node-exporter-collectors smartmontools nvme-cli
```
The scripts run every 15 minutes, so updates and disks appear a little later. Other systems have node_exporter without them:
Fedora `node-exporter`, Arch and Alpine `prometheus-node-exporter`. In Docker it needs the machine's own network and folders:
```sh
docker run -d --name node-exporter --restart unless-stopped --net host --pid host \
  -v /:/host:ro,rslave prom/node-exporter:latest --path.rootfs=/host
```

### Keep it to your network
The page needs no login. It holds no passwords, but says what the machine runs. With a firewall on the machine, let only the
Rackward host in, for example `sudo ufw allow from <rackward-ip> to any port 9100 proto tcp`. Or give node_exporter a login
(its [web configuration](https://github.com/prometheus/exporter-toolkit/blob/master/docs/web-configuration.md)) and fill it in.

### Verify
```sh
curl -s http://<host-ip>:9100/metrics | grep -E 'node_uname_info|node_reboot_required|apt_upgrades_pending'
```

### Config
```yaml
collectors:
  node_exporter:
    - name: web-01
      enabled: true
      url: "10.0.0.30"      # port 9100 and /metrics unless you write others
```

### Notes
- **Where it shows:** the device's page (*In use now*, *Health*, *Versions*), Health, Updates, and the alerts for disks and storage. *A
  system needs a restart to finish its updates* is a choice of its own on Alerts, off until you switch it on.
- **What counts when two sources see a machine:** the Proxmox, NAS or router source's own disks, pools, updates and names.
  node_exporter adds what they don't say, such as how full a VM's disks are when it has no guest agent.
- **Memory** in use leaves out what Linux only keeps as a cache. Proxmox counts that for a VM, so its figure is higher.
- **LXC containers** show their host's hardware as their own: temperatures, disks and arrays are left out there.
- **Shares** mounted from another machine aren't counted, and a ZFS pool's datasets count once.
- **Processor** use is measured over two seconds at each scan. Rackward keeps the last figure only, no graphs.
- Proxmox (nodes and guests), MikroTik and UniFi devices show processor, memory and running time from their own sources;
  TrueNAS shows its cores, memory size and running time.

---

## 7b. CUPS printers

> Tried on CUPS 2.4.10 in a container with made-up printers, and on a real server with one USB printer. That printer never gave a warning, so offline
> and low toner are only tried with made-up printers.

**Rackward reads** from a CUPS print server, every cycle and with one request (the list of printers): each queue's name, description, location,
model, state and warnings, toner and ink levels, and how the printer is connected. It never reads print jobs.

A **USB printer** is a device on the map, with a dashed "USB" line to the machine it is plugged into. A **network printer** Rackward knows and has no
name for gets its name from CUPS. Classes, PDF printers and printers of other servers are left out.

### Access
CUPS has no list-only access by address: an address that may list printers may usually print too. Rackward itself refuses to send anything but the
question for the list.

The Rackward host must reach TCP 631 on the CUPS server. On that server:

1. Keep a copy of its settings (`-n` keeps the first copy if you do this again):
   ```sh
   sudo cp -n /etc/cups/cupsd.conf /etc/cups/cupsd.conf.before-rackward
   ```
2. Let CUPS listen on the network. In `/etc/cups/cupsd.conf`, change the line `Listen localhost:631` into `Port 631`, or keep it and add
   `Listen <cups-address>:631`.
3. In the `<Location />` part of the same file, add this line for Rackward's address only. Don't remove the `Allow` lines already there: other
   computers that print on this server need them.
   ```
   Allow from <rackward-address>
   ```
4. Check the file and restart CUPS:
   ```sh
   sudo cupsd -t && sudo systemctl restart cups
   ```

**Undo:** put the copy back and restart CUPS:
```sh
sudo cp /etc/cups/cupsd.conf.before-rackward /etc/cups/cupsd.conf
sudo systemctl restart cups
```

### Verify
From the Rackward host; it lists the printers (`lpstat` is in the package `cups-client`):
```sh
lpstat -h <cups-address>:631 -v
```

### Config
**In the app:** Sources → **CUPS printers** → address `http://<cups-address>:631` (not `localhost`), **Test**, **Save**. **Or** in `config.yaml`:
```yaml
collectors:
  cups:
    - name: print-01
      enabled: true
      url: "http://10.0.0.11:631"
      # username: …                        # only if CUPS asks for them
      # password: ${RACKWARD_CUPS_PASSWORD}
```

### Notes
- **CUPS in a container:** publish port 631, and use the address of the Docker host.
- **Rackward in Docker on the CUPS machine itself:** CUPS sees a Docker address, not the LAN address, so that is the one to allow. To see it, add the
  line `AccessLogLevel all` to `cupsd.conf`, restart CUPS and press **Test**: the last line of `/var/log/cups/access_log` starts with the address. Take
  the line out again after that. In Rackward, always use the machine's LAN address, not `172.17.0.1` or `host.docker.internal`.
- **HTTP 400:** CUPS doesn't know itself by this address. Add a `ServerAlias` line with it to `cupsd.conf` and restart CUPS.
- **HTTP 426:** CUPS wants encryption. Start the address with `https://`. With a login on `http://`, the password goes over the network unencrypted.
- **Status "unknown" is normal:** CUPS doesn't notice that an idle printer is off. When it does say that a printer is offline, you get a printer warning.
- **Behind a reverse proxy:** a path works too, but write the port: `https://proxy.example:443/cups` (without one it is 631). If the proxy runs on another machine, a USB printer is drawn on the
  proxy's machine, so use the CUPS machine's own address when you can.
- **No USB line?** The machine must be known from another source, with this address.
- **Moved a printer to another CUPS server?** Delete its queue on the old one, or Rackward can't tell which machine it is on.
- Two printers of one model without a serial number show as one.
- A printer on both USB and Wi-Fi can show twice.

---

## 8. Docker hosts (optional)

> ✅ Tried on real hosts: Docker 29.10 on Debian 13 with the proxy and firewall rule below, and rootless Podman 5.4 (2026-12-28).

Skip this section unless you have machines running Docker (or Podman) whose containers you want to see. Rackward
reads each host's Engine API.

**Rackward reads**, every cycle, **GET requests only**: the host (`/info`: hostname, OS), its containers
(`/containers/json?all=1`: name, state, image, published ports, networks, health-check result), images
(`/images/json`: registry digests) and networks (`/networks`: which are macvlan/ipvlan). For containers on the host's
network it also reads, once per image, which TCP ports the image declares (`/images/<id>/json`). Every answer is cut down to
those fields as it arrives: commands, environment variables and mounts are never kept, and of the labels only
Homepage's `homepage.*` ones are (M36), minus any whose name carries a credential word (`key`, `password`, `token`,
`secret`, `username`, `auth` and the like). At most 64 per container.

What you get:
- **The host** merges with the device that has the address Rackward reached it at: a Proxmox VM or LXC, a server
  another source reports, or a device of its own when nothing else knows it. Its **containers are guests** under it
  (running / stopped; a container that keeps restarting counts as stopped), named by their container name.
- **Ports a container publishes** are checked on the host's address, at those ports only, and get their start
  page tile. A host that is itself a VM or LXC stops claiming those ports for itself; a port it already held moves to
  the container, with its history (decision 0029). Ports bound to `127.0.0.1` can't be reached and are skipped.
- **Containers on the host's network** (`network_mode: host`) publish nothing, so they're checked at the TCP ports their image
  declares, unless another container could own that port too (decision 0125).
- **A container you delete** leaves the inventory after `gone_after_cycles` scans, with its services and checks, and doesn't
  alert as gone (decision 0151). A stopped one stays and alerts. The same goes for hosts read through Portainer (§8a).
- **A container that only your reverse proxy reaches** is checked over its name, with that proxy as a source (§11b).
- **Containers that aren't checked** are listed at the bottom of Services with the reason: no published port, UDP only,
  another container's network, nothing answered. That's normal for databases and background jobs.
- **macvlan / ipvlan** containers have an address (and MAC) of their own on the LAN and are checked there like
  any guest.
- **Health checks** (`HEALTHCHECK` in the image or `healthcheck:` in compose): healthy → ok, unhealthy →
  *degraded* (one alert, one recovery), starting → unknown. Containers without one have no health item.
- **Image and digest** are kept on each container (for the update tracker, M19). A locally built image has no
  digest.
- **Homepage labels** (`homepage.name`, `homepage.group`, `homepage.icon`, `homepage.description`,
  `homepage.widget.*`…) become suggestions on the container's Home card in edit mode. Nothing is applied until you
  press *Use them* or *Add the widget*. A widget's key is never read from a label: type it in the widget editor.

### Create read-only access
Never expose the Docker socket itself over TCP: it gives full control of the host. Run a **socket proxy** that
passes only the read sections Rackward needs (`POST: 0` refuses every change), bound to the host's LAN address:
```yaml
# ~/rackward-proxy/compose.yaml on the Docker host, then: docker compose up -d
services:
  docker-proxy:
    image: tecnativa/docker-socket-proxy
    environment: { CONTAINERS: 1, IMAGES: 1, NETWORKS: 1, INFO: 1, POST: 0 }
    volumes: ["/var/run/docker.sock:/var/run/docker.sock:ro"]
    ports: ["10.0.0.30:2375:2375"]     # the host's LAN address only
    restart: unless-stopped
```
Allow only the Rackward host to that port. **`ufw` can't do this: Docker's published ports bypass it.** Put the
rule in Docker's `DOCKER-USER` chain, kept across reboots by a small service (on the Docker host, as root):
```sh
cat > /etc/systemd/system/rackward-proxy-firewall.service <<'EOF'
[Unit]
Description=Only Rackward may reach the Docker socket proxy
After=docker.service
Requires=docker.service
[Service]
Type=oneshot
ExecStart=/usr/sbin/iptables -I DOCKER-USER -p tcp -m conntrack --ctorigdstport 2375 --ctdir ORIGINAL ! -s <rackward-ip> -j DROP
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload && systemctl enable --now rackward-proxy-firewall
```
Check from a third computer that port 2375 times out. **Podman:** run its Docker-compatible service (`systemctl --user enable --now
podman.socket`, and `loginctl enable-linger` so it runs without you signed in) and mount `/run/user/<uid>/podman/podman.sock` into the proxy instead. Podman's list doesn't say whether health checks
pass, so its containers have no health item. Rootless Podman's ports obey the machine's own firewall: use `ufw` there instead of the service above.

Docker on the **Rackward host itself**: `unix:///var/run/docker.sock` works, but Rackward's user must then be in the
`docker` group, which is root on that machine. Prefer the proxy on `127.0.0.1` there too.

### Verify
```sh
curl -s http://10.0.0.30:2375/containers/json | head -c 300; echo
curl -s -o /dev/null -w '%{http_code}\n' -X POST http://10.0.0.30:2375/containers/x/stop   # → 403
```
**Read-only proof:** the POST answers 403 (the proxy refuses it); Rackward also refuses every non-GET request
before it leaves the process. A section left off answers 403 too, and the source lists it: *"images (digests): not
allowed (IMAGES=1)"*.

### Config
```yaml
collectors:
  docker:
    - name: docker-01
      enabled: true
      url: "tcp://10.0.0.30:2375"     # the socket proxy (plain HTTP on the LAN); https:// with ca_file if you put TLS in front
```
**In the app:** Sources → **Docker host** → address, **Test**, **Save**.

### Notes
- Docker's TLS mode (port 2376 with client certificates) isn't supported: a client certificate gives full control
  of the daemon. Use the proxy.
- Containers on Docker's default bridge have addresses private to the host (172.17.x): they're never used.
- Container identity is its name: recreating a container (an update, `docker compose up`) keeps it the same guest.

## 8a. Portainer

> ✅ Tried on Portainer Community Edition 2.45.6 with its own host and an agent (2026-12-28). Business Edition and edge agents aren't.

**Rackward reads** every Docker environment one Portainer server manages, through Portainer's own Docker proxy
(`/api/endpoints/<id>/docker/…`): the same reads as §8 per environment, GET only, with an access token. Local-socket
environments are the Portainer host's own Docker; agents' hosts are found by the address in their URL; edge agents
by their host name. An environment Portainer marks down is listed on the source and skipped (its containers keep
their last state). Kubernetes environments are skipped.

### Create access
- **Business Edition:** *Administration › User-related › Users › Add user* `rackward`, then give it the **Read-only
  user** role on every environment (each environment's *Manage access*, or through a team).
- **Community Edition** has no read-only role, and a standard user may not see containers created outside
  Portainer. Use an administrator's token; Rackward sends GET requests only (every change in Portainer is a POST,
  PUT or DELETE, refused inside Rackward before it's sent).

Logged in as that user: user menu › *My account* › *Access tokens* › **Add access token**, description `rackward`.
Copy it (shown once) to `RACKWARD_PORTAINER_TOKEN`.

### Verify
```sh
curl -sk -H "X-API-Key: $RACKWARD_PORTAINER_TOKEN" 'https://10.0.0.32:9443/api/endpoints?excludeSnapshots=true' | head -c 300
```

### Config
```yaml
collectors:
  portainer:
    - name: portainer
      enabled: true
      url: "https://10.0.0.32:9443"
      api_key: ${RACKWARD_PORTAINER_TOKEN}
      insecure: true                  # Portainer's self-signed certificate
```
**In the app:** Sources → **Portainer** → address and token, **Test**, **Save**.

### Notes
- **A container you delete** leaves Rackward after two scans, as with a Docker host (§8), when Portainer shows all containers of that host. Rackward compares the list with the number Docker gives. With a token that
  can't see them all, with containers hidden in Portainer's settings, or in a Swarm, it stays as *gone*: press **I removed it** on its page or on the alert.
- Don't add a host both as a Docker host (§8) and through Portainer: it would be read twice (it still shows once).

---

## 8b. Kubernetes / K3s

Rackward reads the cluster's nodes, its apps (Deployments, StatefulSets, DaemonSets and the like, not every pod), services, Ingresses and the Gateway API's `HTTPRoute`s. The **Cluster** page shows which
name leads to which app and what each app uses (decision 0139). Nodes merge with the VMs or machines they are.

1. **An account that can only read**, on a machine with `kubectl`:

   ```bash
   kubectl create namespace rackward
   kubectl create serviceaccount rackward -n rackward
   kubectl apply -f - <<'EOF'
   apiVersion: rbac.authorization.k8s.io/v1
   kind: ClusterRole
   metadata:
     name: rackward-read
   rules:
     - apiGroups: [""]
       resources: [nodes, pods, services]
       verbs: [get, list]
     - apiGroups: [apps]
       resources: [deployments, statefulsets, daemonsets]
       verbs: [get, list]
     - apiGroups: [networking.k8s.io]
       resources: [ingresses]
       verbs: [get, list]
     - apiGroups: [gateway.networking.k8s.io]
       resources: [gateways, listenersets, httproutes]
       verbs: [get, list]
     - apiGroups: [serving.knative.dev]
       resources: [domainmappings]
       verbs: [get, list]
   EOF
   kubectl create clusterrolebinding rackward-read --clusterrole=rackward-read --serviceaccount=rackward:rackward
   ```

   It can't read Secrets. A cluster without the Gateway API or Knative takes this role too.
2. **Its token**, one that doesn't run out:

   ```bash
   kubectl apply -f - <<'EOF'
   apiVersion: v1
   kind: Secret
   metadata:
     name: rackward-token
     namespace: rackward
     annotations:
       kubernetes.io/service-account.name: rackward
   type: kubernetes.io/service-account-token
   EOF
   kubectl get secret rackward-token -n rackward -o jsonpath='{.data.token}' | base64 -d; echo
   ```
3. **In Rackward**: Sources → *Kubernetes / K3s*, or `config.yaml`:

   ```yaml
   collectors:
     kubernetes:
       - name: k3s
         enabled: true
         url: "https://10.0.0.10:6443"      # a control plane node
         token: "${RACKWARD_K3S_TOKEN}"
         insecure: true                     # the cluster signs its own certificate; better ca_file with its CA, or cert_sha256 (§1)
         # namespaces: "apps,monitoring"    # only these
         # prometheus: "http://10.0.0.10:9090"  # only with Istio: requests between apps. cert_sha256 doesn't cover it: with https:// its certificate must be a trusted one
   ```

**Read-only:** GET requests only. Of the apps' environment variables, only names of services in the cluster (`db.apps.svc`) are kept; anything else in them, passwords too, is dropped as the
answer is decoded.

**Names, ports and certificates** (decision 0143): a name in an Ingress, an `HTTPRoute` or a Knative domain gets an uptime check and a card on Home once it answers. For that the machine Rackward runs on must
resolve it, as your own computer does, to a private address or your router's; a name that leads to a tunnel or another public proxy isn't checked. For the certificates Rackward connects
to port 443 of the cluster. A NodePort or LoadBalancer port is checked under its app.

**Gateway API** (decision 0192): if you set up the role before, run the `kubectl apply` command of step 1 again: it updates the role, and the token stays the same. A warning about a missing annotation is normal the first time. Routes on a `ListenerSet` are read too.

**Not read yet:** Traefik's `IngressRoute`, `GRPCRoute` and `TLSRoute`, volumes. An app that names another one by its short name (`db`) gets no line on the Cluster page.

To take it away: `kubectl delete clusterrolebinding,clusterrole rackward-read; kubectl delete namespace rackward`.

---

## 8c. Komodo, Arcane, Dockhand

> ✅ Verified with Komodo 2.4.0, Arcane 3.5.1 and Dockhand 1.0.62 (free edition) on Docker 29.10, each with a second host behind its own agent (2026-12-28). Komodo 1 and Arcane 1 and 2: written
> from their source code and run against stand-ins.

**Rackward reads** every Docker host one of these managers looks after: each host, and its containers with their image and its digest, state, health check and published ports, the same as §8
(decision 0158). One the manager can't reach is skipped and its containers keep their last state; **Test** on the source
and Rackward's log say which.

| | Komodo 1.19 or newer | Arcane 1.20 or newer | Dockhand |
|---|---|---|---|
| Address | `http://<host>:9120` | `http://<host>:3552` | `http://<host>:3000` |
| Access | a service user with **Read** on *Server*, its API key and secret | an API key with `environments:list`, `containers:list`, `images:list`, `images:read`, `networks:list`, `system:read` | an API token (none if it has no login) |
| Calls | `POST /read/…`: `GetVersion`, `ListServers`, `GetSystemInformation`, `ListContainers`, `ListImages` (before 2.3 `ListDocker…`) | GET `/api/agents` (before 3 `/api/environments`) and below it `/containers`, `/images`, `/networks`, `/system/docker/info`, `/images/<id>` | GET `/api/environments`, `/api/containers`, `/api/images`, `/api/networks`, `/api/host` |
| Can the key change things? | no | no (in Arcane 1 and 2 a key can do what its user can) | yes, in the free edition a token can do what its user can |

Rackward itself refuses every other request before it is sent. Labels, commands and environments are never kept, except `homepage.*` labels without a credential (§8).

### Verify
```sh
curl -s -H "X-Api-Key: $KEY" -H "X-Api-Secret: $SECRET" -H 'Content-Type: application/json' -d '{}' http://10.0.0.33:9120/read/ListServers | jq '.[].name'
curl -s -H "X-API-Key: $KEY" http://10.0.0.34:3552/api/agents | jq '.data[].name'
curl -s -H "Authorization: Bearer $TOKEN" http://10.0.0.35:3000/api/environments | jq '.[].name'
```

### Configure
```yaml
collectors:
  komodo:
    - { name: komodo, enabled: true, url: "http://10.0.0.33:9120", api_key: "${RACKWARD_KOMODO_KEY}", api_secret: "${RACKWARD_KOMODO_SECRET}" }
  arcane:
    - { name: arcane, enabled: true, url: "http://10.0.0.34:3552", api_key: "${RACKWARD_ARCANE_KEY}" }
  dockhand:
    - { name: dockhand, enabled: true, url: "http://10.0.0.35:3000", api_key: "${RACKWARD_DOCKHAND_TOKEN}" }
```
**In the app:** Sources → **Komodo**, **Arcane** or **Dockhand** → address and key, **Test**, **Save**.

### Notes
- **Which machine it is.** A host joins the VM, container or server that has its address. The manager's own machine is found by the manager's address, so use the machine's own IP address
  rather than a name on a reverse proxy. An agent that calls its manager (Komodo 2, Arcane 3) leaves no address: that host joins the one machine with its host name (decision 0166). When two
  have it, or it is a name like `debian`, it stays on its own. A Komodo agent in a container doesn't know its machine's name either: enter the machine's IP as the server's *External
  Address* in Komodo. It isn't needed for the machine Komodo itself runs on.
- **Keys that run out.** Komodo suggests 90 days for a new key: choose *Never*. Leave *Expires* empty in Arcane, and choose *No expiration* in Dockhand.
- **Containers on the host's network** have no port to check in Komodo and Dockhand: they don't say it, or only with a right that shows every container's passwords. *Check a port…* at the
  bottom of Services adds it by hand.
- **Komodo** names a container's networks but not its addresses, so a container with an address of its own (macvlan) is listed without it.
- **Dockhand** leaves out containers with the label `dockhand.hidden=true`.
- Don't add a host here and as a Docker host (§8) too, or to two managers: it would be read twice (it still shows once, each container too).

---

## 9. Generic SNMP devices

> ✅ v1/v2c verified (SwOS 2.18, 2026-11-22). v3 + LLDP-MIB + Q-BRIDGE: written from the MIBs.

For switches and routers with no supported API. Rackward reads, **GET/GETNEXT/GETBULK only** (it
never sends SET):

| MIB | Gives |
|---|---|
| SNMPv2-MIB system | name, description, vendor (sysObjectID), layer (sysServices) |
| IF-MIB (+ ifXTable, ifStackTable) | ports, MAC, link, speed, label (ifAlias), the port under a logical interface |
| IP-MIB ipAddrTable | the device's IPv4 addresses |
| IP-MIB ipNetToMediaTable | a router's ARP table: the devices on its networks (not on the interface of its default route) |
| BRIDGE-MIB / Q-BRIDGE-MIB | MAC table (with VLAN), port VLANs (PVID, tagged) |
| LLDP-MIB | neighbours (confirmed cables) |
| ENTITY-MIB | model, vendor, serial, software version |
| IEEE8023-LAG-MIB | LAG members and LACP partner |
| FORTISWITCH, ifXTable's byte counters (only from a FortiSwitch) | which ports are in which trunk, and which cable of a trunk is in which port |
| BRIDGE-MIB's address and bridge port columns (only from a FortiSwitch) | whose MAC address each row of its MAC table is, and on which port |

What a device doesn't serve is skipped, not an error. Prefer **v3** with authentication and
privacy. Use v2c/v1 only when the device offers nothing else: the community travels in clear text,
so keep SNMP on a management network.
```yaml
collectors:
  snmp:
    - name: sw-edge-01
      enabled: true
      target: "10.0.0.3"            # host or host:port (default 161)
      version: v3                   # v1 | v2c | v3
      username: rackward
      auth_protocol: SHA256         # MD5 | SHA | SHA224 | SHA256 | SHA384 | SHA512
      auth_password: ${RACKWARD_SNMP_AUTH}   # at least 8 characters
      priv_protocol: AES            # DES | AES | AES192 | AES256 | AES192C | AES256C
      priv_password: ${RACKWARD_SNMP_PRIV}   # at least 8 characters
    - name: sw-old-01
      enabled: true
      target: "10.0.0.4"
      version: v2c
      community: ${RACKWARD_SNMP_COMMUNITY}
```
Or add it on the **Sources** page (kind "SNMP device"). The community and passwords are stored
encrypted.

Verify from the Rackward host:
```sh
# v2c / v1: model and name
snmpget -v2c -c "$RACKWARD_SNMP_COMMUNITY" 10.0.0.4 1.3.6.1.2.1.1.1.0 1.3.6.1.2.1.1.5.0
# v3: LLDP neighbour names (empty if the device has no LLDP-MIB)
snmpwalk -v3 -l authPriv -u rackward -a SHA-256 -A "$RACKWARD_SNMP_AUTH" -x AES -X "$RACKWARD_SNMP_PRIV" 10.0.0.3 1.0.8802.1.1.2.1.4.1.1.9
# what Rackward makes of it
rackward probe sw-edge-01
```

### Notes
- Port names come from ifName (or ifDescr). On **MikroTik SwitchOS** those are the labels typed
  in its web UI, so Rackward names the ports `Port1`…`PortN` like the SwitchOS collector, and shows
  the label beside them.
- A switch that puts a LAG's MACs on a bridge port with no interface (SwitchOS does) gets a
  `BridgePort<n>` entry. The LAG's cables show there at bond level. Which member carries which
  cable is unknown without LLDP or the LAG MIB.
- A **Cisco** device is recognised and read further (§9c).
- **FortiSwitches** managed by a FortiGate (FortiLink): add the FortiGate and each switch. The trunks FortiLink makes by itself show as bonds with their ports. Between two switches with
  more than one cable, the switches don't say which port goes to which, so a cable first shows as in "port25 or port26" on one side. Rackward then compares what each port sent and received
  from scan to scan, and names the port as soon as only one fits. That needs some traffic (10 MiB in an hour or two), and not the same on every cable. If it stays open, add one of
  two cables by hand, and the other one is exact too. The source can warn that the MAC table "changed during each of 4 reads": on a busy switch that happens now and then, and the scan then uses
  the table of an earlier one.
  The factory address of Fortinet devices, 192.168.1.99, isn't listed while the device doesn't use it, so it is no IP conflict.
- **Centec** switches (CentecOS) show no MAC table over SNMP. Turn on LLDP on the switches and servers next to it, and read those too: their side is enough for the cable. Without it, a
  neighbouring switch's MAC table can still place the switch on the map, with its port unknown. Otherwise add the cable by hand.
- One device read by two collectors (e.g. UniFi API + SNMP) is merged by serial/MAC as usual, but
  its port names may differ between them. Read each device with one collector. The exception is an EdgeRouter whose SNMP agent uses v3 or another port (§5g): both.

## 9a. Devices no source can see (dumb switches)

Nothing has to be set up. Two ways to get a dumb switch, a patch panel or a device without an API
onto the map:
- **Suggestions.** When one switch port's MAC table holds two or more devices with no cable or LLDP
  to any of them, the map shows *Possible unmanaged switch*. **Accept** adds an unmanaged switch
  (name it, or keep the default) cabled to that port, and the devices on that port then hang off
  it. **Dismiss** when it isn't a switch (a PC with a bridged VM or a BMC shares a port too). That
  port isn't suggested again.
- **By hand.** *Add device* on the map (kind, optional port count, optional cable to a switch
  port) and *Add cable* between any two devices. A cable added by hand wins its ports. Edit or
  remove them from the side panel; discovery never changes or removes them.
  If Rackward already found the device, such as a switch your router lists by its address, choose it under *Same as a device
  Rackward found*, when you add it or later under *Edit*. It's then on the map once, with your name, type and ports, and its address and whether it's on come from
  the scans. Otherwise it's there twice, with an IP address conflict. *They're two devices* under *Edit* undoes it. If you add a source
  that reads the device itself, such as SNMP, that one shows on its own again, with its real ports: then remove yours.
- **On Wi-Fi.** *Add → Wi-Fi* on the map puts a device on an access point, for brands no source reads: phones, smart
  plugs, or a mesh node that reaches the next one over Wi-Fi. When you add a device, choose *Wi-Fi* instead of *Cable*.
  It stays on that access point until you change it, and shows no signal, because nothing measures it. If a source
  sees the device on Wi-Fi, the map shows what the source says.

**Patch panels.** In *Racks → Arrange hardware*, click a patch panel and set *Panel ID* to the letters
on the panel. For two 24-port panels, use A and B to see A1–A24 and B1–B24. New panels start with the
first available ID in that rack. Clear it to keep plain numbers. Changing an ID leaves the cables in place.

On *Floor plans*, choose *Place… → Wall jack*, give it a name and click its location. For each port,
choose *Into a rack*, the panel and the back of the port. The plan shows the patch point under the name,
for example **Rack 01-B7**. Select the jack and follow that link to find the panel, even before you
connect the front to a switch.

**Your own names.** *Rename* on a device's page or in the map's side panel works for every device, also the
ones a source found. Rackward shows your name everywhere; the device and its source aren't touched. What refers
to the old name (a service, an alert rule or an action in `config.yaml`, a log's sender) keeps working, and
search finds both. *Use the source's name* in the same window goes back to it.

**What a device is.** *Change type* next to it says what a device a source found really is, when the source takes it for
something else: your provider's router is a client to the router behind it. Scans keep your choice. Anything but a client
is on the map even when its cable isn't known, and Rackward can tell you when it is gone. What a source can do with a
device (its actions, a Synology's port assignments) still goes by what the source says. A VM or container has no such choice, and one
added by hand has its type under *Edit*.

## 9b. VMware ESXi (over SNMP)

> ✅ Verified on ESXi 6.7 U3 (a mini PC, 4 VMs) and ESXi 8.0 U3 (nested under VMware Workstation), 2026-12-02.

A standalone ESXi host is an ordinary SNMP source (§9). Rackward recognises the agent (decision 0051) and also
reads:

| MIB | Gives |
|---|---|
| VMWARE-SYSTEM-MIB | OS and version: `VMware ESXi 6.7.0 U3 (build 15160138)` |
| VMWARE-VMINFO-MIB | every VM (name, guest OS, power state) and its network cards (MAC, port group, connected) |
| ENTITY-MIB | the host hardware's vendor, model and serial |
| HOST-RESOURCES-MIB hrStorageTable | VMFS and NFS datastores, size and use (with health, §14) |

The VMs' MACs are what places them on the map, behind the switch port they're seen on. ESXi's agent serves no
MAC table, LLDP or IP table. It has **no SET support at all**: a SET gets no answer and changes nothing, whatever
the user's rights.

### Create read-only access
The agent is off by default. Turn on SSH (host client: *Manage → Services → TSM-SSH → Start*), log in as root,
and put each v3 password (8+ characters) in a file of its own. `esxcli system snmp hash` reads them from the
files, so neither ends up in the shell history:
```sh
printf '%s' 'auth-password' > /tmp/snmp-auth
printf '%s' 'privacy-password' > /tmp/snmp-priv
chmod 600 /tmp/snmp-auth /tmp/snmp-priv
esxcli system snmp set --authentication SHA1 --privacy AES128   # the only ones 6.7 and 8.0 offer
esxcli system snmp set --enable true                 # generates the engine ID the hashes depend on
esxcli system snmp hash --auth-hash /tmp/snmp-auth --priv-hash /tmp/snmp-priv
#   Authhash: <a>    Privhash: <p>
esxcli system snmp set --users rackward/<a>/<p>/priv
rm /tmp/snmp-auth /tmp/snmp-priv
esxcli system snmp get                               # Enable: true, Users: rackward/…/priv
```
Change the engine ID later (`--engineid`) and the hashes no longer match: run `hash` and `--users` again.
ESXi opens the `snmp` firewall ruleset itself when the agent starts (8.0 shows it off until then); it allows any
address. To allow only the Rackward host:
```sh
esxcli network firewall ruleset set -r snmp --allowed-all false
esxcli network firewall ruleset allowedip add -r snmp -i 10.0.0.5
```

### Verify
From the Rackward host:
```sh
# the system group and the VM names
snmpget  -v3 -l authPriv -u rackward -a SHA -A "$RACKWARD_SNMP_AUTH" -x AES -X "$RACKWARD_SNMP_PRIV" 10.0.0.20 1.3.6.1.2.1.1.1.0
snmpwalk -v3 -l authPriv -u rackward -a SHA -A "$RACKWARD_SNMP_AUTH" -x AES -X "$RACKWARD_SNMP_PRIV" 10.0.0.20 1.3.6.1.4.1.6876.2.1.1.2
# it can't change anything: no answer (Timeout), and sysContact reads back unchanged
snmpset  -v3 -l authPriv -u rackward -a SHA -A "$RACKWARD_SNMP_AUTH" -x AES -X "$RACKWARD_SNMP_PRIV" -r 0 10.0.0.20 1.3.6.1.2.1.1.4.0 s test
snmpget  -v3 -l authPriv -u rackward -a SHA -A "$RACKWARD_SNMP_AUTH" -x AES -X "$RACKWARD_SNMP_PRIV" 10.0.0.20 1.3.6.1.2.1.1.4.0
# what Rackward makes of it
rackward probe esxi-01
```

### Config
```yaml
collectors:
  snmp:
    - name: esxi-01
      enabled: true
      target: "10.0.0.20"
      version: v3
      username: rackward
      auth_protocol: SHA            # esxcli SHA1
      auth_password: ${RACKWARD_SNMP_AUTH}
      priv_protocol: AES            # esxcli AES128
      priv_password: ${RACKWARD_SNMP_PRIV}
```
Or on the **Sources** page: *Servers and virtual machines* → **VMware ESXi** (decision 0060). Its form has only what
ESXi uses, with v3, `SHA` and `AES` already set, and its guide is this section's steps; it is read as an SNMP source.

### Notes
- **Datastores show by UUID** (`612bb77e-…`), not by name: ESXi's agent only gives each volume's path
  (`esxcli storage filesystem list` maps UUIDs to names). Boot banks and scratch (RAM disks) are left out.
  ESXi 7 and later also list the **OSDATA** system volume (VMFS-L) as a disk, so it shows as a storage item too.
- **No guest IPs**: the agent doesn't serve them. A VM's address has to come from another source.
- A VM's OS is what VMware Tools reports. Without Tools ESXi reports none ("E: tools not installed"), and the
  OS stays empty.
- A VM that has never been powered on has no MAC yet (ESXi reports zeros), so it isn't placed on the map until
  it runs.
- A VM's ID (`vm:<n>`) is the host's own, as `vim-cmd vmsvc/getallvms` lists it.
- A VM deleted on the host stays in the inventory as gone, like other guests. Only Proxmox's guests, TrueNAS's
  apps and a Docker host's containers are removed (decisions 0048, 0124, 0151).
- 6.7 and 8.0 serve the same tables. The OS version reads `6.7.0 U3 (build …)` on 6.x and `8.0.3 (build …)`
  from 7.0, where the third number is the update.

---

## 9c. Cisco

> ⚠️ Not tried on a real device yet. Built from Cisco's MIBs and checked against recordings of real switches and controllers (2026-12-28). If something is missing or wrong, please open an issue.

A Cisco switch or wireless controller is an SNMP source (§9) that Rackward recognises (decision 0174). What it reads beside §9's MIBs, **GET/GETNEXT/GETBULK only**:

| MIB | Gives |
|---|---|
| BRIDGE-MIB, once per VLAN | which device is on which port, in every VLAN |
| CISCO-CDP-MIB | neighbours (confirmed cables); Cisco access points, phones, switches and routers among them as devices |
| CISCO-VTP-MIB, CISCO-VLAN-MEMBERSHIP-MIB | each port's VLANs, trunks, the voice VLAN |
| CISCO-PAGP-MIB | port channel members |
| CISCO-POWER-ETHERNET-EXT-MIB | the watts each PoE port gives |
| AIRESPACE-WIRELESS-MIB, CISCO-LWAPP-DOT11-CLIENT-MIB | a controller's access points, radios and Wi-Fi clients |
| CISCO-DOT11-ASSOCIATION-MIB, CISCO-DOT11-IF-MIB | the clients and channels of an access point without a controller |

### Catalyst (IOS, IOS XE)
With **v2c**, a read-only community only the Rackward host may use:
```
configure terminal
ip access-list standard RACKWARD
 permit host 10.0.0.5
exit
snmp-server community <community> RO RACKWARD
end
```
With **v3**. The second line opens the MAC table of each VLAN; without it only devices in VLAN 1 get a cable:
```
configure terminal
snmp-server group RACKWARD v3 priv
snmp-server group RACKWARD v3 priv context vlan- match prefix
snmp-server user rackward RACKWARD v3 auth sha <auth-password> priv aes 128 <privacy-password>
end
```
An older IOS that refuses `match prefix` takes one line per VLAN: `snmp-server group RACKWARD v3 priv context vlan-20`.

CDP is on by default. Turn LLDP on too, for other makers' devices, and save:
```
configure terminal
cdp run
lldp run
end
write memory
```

### Small business switches (SG, CBS, C1200, C1300)
On the web page, in the advanced view: turn on the SNMP service under *Security → TCP/UDP Services*, then add a read-only community, or a v3 user in a read-only group, under *SNMP*.

### Access points
- **With a controller:** add the controller as a source of its own. A Catalyst 9800 takes the commands above; an AireOS controller has communities under *Management → SNMP → Communities*.
  The access points answer no SNMP themselves. Without the controller Rackward still shows those the switch hears over CDP, with model, address and cable, but not who is on their Wi-Fi.
- **Without a controller** (autonomous IOS): add each one, like a switch.
- **Meraki** is managed in Meraki's cloud and can't be read. A Catalyst they are plugged into still shows them.

### In Rackward
Sources → **Cisco** → address and community, or the v3 user; **Test**, **Save**. In `config.yaml` it goes under `collectors: snmp:` as in §9. The switch says `auth sha` for `SHA`, `priv aes 128` for `AES`,
and `priv aes 192` / `256` for `AES192C` / `AES256C`.

Verify from the Rackward host:
```sh
# the MAC table of VLAN 20
snmpbulkwalk -v2c -c "$RACKWARD_SNMP_COMMUNITY@20" 10.0.0.2 1.3.6.1.2.1.17.4.3.1.2
snmpbulkwalk -v3 -l authPriv -u rackward -a SHA -A "$RACKWARD_SNMP_AUTH" -x AES -X "$RACKWARD_SNMP_PRIV" -n vlan-20 10.0.0.2 1.3.6.1.2.1.17.4.3.1.2
# neighbours over CDP
snmpbulkwalk -v2c -c "$RACKWARD_SNMP_COMMUNITY" 10.0.0.2 1.3.6.1.4.1.9.9.23.1.2.1.1.6
```

### Notes
- Several switches: add each one. A stack is one switch, shown with the model and serial of its first member.
- A computer plugged into a desk phone shows no cable: the port leads to the phone.
- Temperatures, fans and power supplies aren't read.

## 10. Bonds and LAGs

Bonded links (LACP / 802.3ad) appear as several cables between the same two devices.
- With LLDP on both sides, each member cable is identified exactly.
- Without LLDP (e.g. SwitchOS), Rackward still links the **bond** via LACP, but can't tell
  which member cable goes to which NIC.

To see the per-member mapping yourself on any Linux host (Proxmox, TrueNAS shell, …), no
unplugging needed:
```sh
awk '/^Slave Interface/{s=$3} /partner lacp pdu/{p=1} p&&/port number/{print s, "-> switch port", $3; p=0}' /proc/net/bonding/bond0
```
Example output: `eno5 -> switch port 14`. The partner `system mac address` in the same file
is the switch's MAC.

---

## 11. Service checks

> ✅ Verified 2026-11-21 against the dev lab (PVE 9.2; 36 services found on 18 guests).

Rackward finds the services on your **running Proxmox guests** by itself and checks them every
`schedule.checks` (60 s). There's nothing to set up on the guests.

**How services are found.** For each running guest with a known IPv4 address (§2 "Guest IPs"),
Rackward opens a TCP connection to ~110 common homelab ports (SSH, web UIs on 80/443/3000/8080/…,
the usual media, monitoring and home-automation ports). It also tries any port named in the guest's
Notes. On each open port it sends one `GET /`, over HTTPS first, then HTTP, to choose an HTTP(S)
check or a plain TCP check. That happens when a guest first appears, when its IPs change, and once
a day. Nothing is changed on the guest. It's a TCP connect and one request per open port.
- Don't want it? `services.discover: false` turns probing off (only `services.manual` is checked).
- Another tool already does your monitoring? `services.checks: false` turns service checks off altogether: no checks, no
  probing, no page reads for the start page, and no service alerts. Services found before are kept, paused. The
  Services page and each device page say checks are off, and `rackward check-config` prints `checks off`.
  `services.skip_ports: [22]` drops ports you don't care about (e.g. SSH), and
  `services.extra_ports` adds your own.
- The Rackward host must reach the guests' IPs. A guest behind NAT shows up where it's reachable:
  ports forwarded by a router VM show up as that VM's services.
- A self-signed HTTPS certificate still gets a check, marked **cert not verified** in the UI. Turn
  verification on per check (Services → the service → *Edit check*) if the certificate is real.

**What "down" means.** HTTP checks pass on any status 200–499 (the service answered; a login
redirect or 401 counts). TCP checks pass when the connection is accepted. After **3 failures in a
row** the service is **down** and a `service_down` event is recorded. A failing check is retried
every `services.retry` (20 s), so a stopped service is reported down in under 2 minutes. One
success brings it back up (`service_up`).

**A service you don't want?** Open it on the Services page and use *Remove*: it goes with its history, and
Rackward doesn't look at that port any more. *Removed services* under the list brings it back. Services from `services.manual` are removed
from the config instead.

**A container is missing?** Open *running containers aren't checked* at the bottom of the Services page: it lists every running container
without a service, and why. If its port can't be found (an app on the host's network whose image declares none), press
**Check a port…** beside it and type the port. The same button is on every device's page. Rackward looks there within half a minute, finds
out whether it speaks HTTPS, HTTP or plain TCP, and checks it from then on. If nothing answers it tries again every five minutes; *Remove*
stops that. Nothing changes on the device.

**Uptime.** The Services page shows 24 h / 7 d / 30 d uptime and bars per hour or day. Raw results
are kept `retention.check_results` (7 d), hourly summaries `retention.check_rollups` (1 y).

**Check a service by hand** (writes to the database in `storage.path`):
```sh
rackward checks -config config.yaml        # probe guests, run every check once, print the table
```

**Other checks** (a host Rackward doesn't know, an ICMP ping, a health URL) go in the config:
```yaml
services:
  manual:
    - name: gateway ping
      kind: icmp            # tcp (host:port) | http (URL) | icmp (host)
      target: 10.0.0.1
      device: gw-01         # optional: the device it runs on
    - name: app health
      kind: http
      target: "https://app.lab.example/health"
      expect: "200"
```
**ICMP** needs either unprivileged ping (`sysctl net.ipv4.ping_group_range` includes Rackward's
group; the default on most distributions, `0 2147483647`) or `CAP_NET_RAW` (the systemd unit, M9).

## 11a. The start page (Home)

> ✅ Verified 2026-11-23 against the dev lab: 35 web services and 4 source UIs; 30 apps recognised,
> 17 with their own icon, 4 router port forwards folded, 10 Node Exporters hidden. A fresh install
> fills it in under a minute.

**Home** in the sidebar lists every web app Rackward found, with its own icon and live status. It
uses what Rackward already reads, so **there's nothing to set up**:
- every HTTP(S) service from §11 (found on guests, or from `services.manual`);
- the web UI of each source that has one (Proxmox, TrueNAS, UniFi, MikroTik), at the address in
  the source's settings, with its status from the source's last read.

**How apps are recognised.** Once a day (and right after a service is found) Rackward sends one
`GET /` to each web service and follows up to 3 redirects **on the same address** (most apps
redirect to `/login`). It reads the page title, the `WWW-Authenticate` realm, a few headers and
body markers, and matches them against ~330 common homelab apps. It never guesses from a port
number. It then fetches the app's **own icon** (the one the page links to, or `/favicon.ico`,
≤ 128 KiB, same address only). Nothing is sent to any other host, and no logos ship with Rackward.
Service checks and `services.timeout` are unaffected. TLS follows the service's check (a
self-signed certificate is read as discovery found it) or the source's `insecure` or `cert_sha256` setting.
- An app whose every page needs a login (Sonarr with basic auth) gets its name from the realm or
  from the guest's name (a guest called `sonarr` or `sonarr-4k`), and a colored letter tile.
- Unknown apps are named by their page title, or `<guest> · :<port>`.
- Metrics endpoints (Node Exporter, cAdvisor) start under **Hidden**.
- Ports a router VM forwards to another guest fold into that guest's tile ("also via openwrt").
- Don't want the pages read? `services.identify: false`: tiles then use service and guest names, and web apps aren't
  asked for their version (§14e).

**Make it yours.** *Edit* renames, regroups, pins (Favorites), hides and moves tiles and adds
links by hand. *Make this my start page* opens Rackward on Home instead of the map, on every
browser; the map, racks and the other pages that show the lab have the same button. Your changes are stored on the
server and never overwritten by a scan. Press `/` to search and Enter to open the first match.

**Remove a card.** *Edit*, click the card, *Remove card*. A card you added goes. One that Rackward found and whose app doesn't
answer any more goes too, with its check, history and widgets; if the app answers again, it comes back. While the app
still answers, the card only leaves Home: it waits under *Hidden*, and the app stays checked.

**Arrange it your way.** In *Edit*, every group has a width in its row: *Auto*, ¼, ⅓, ½, ⅔, ¾ or *Full*. Groups go
left to right and a new row starts when the next one doesn't fit. Drag a group's right edge to change its width, or
pick it in the group's settings (click its name). *Auto* keeps the old behaviour: a group with stacked cards shares
its row with its stacked neighbours, and any other group takes the whole row. A group can also sit inside another
group, which then becomes a **section** with a heading over the groups inside it, like *Services* over *Media*,
*Apps* and *Network*. Drag a group into a section, or pick the section under *Sits in*. Sections go one level deep,
and the groups inside one follow its tab. On a phone every group takes the whole width.

**Home as YAML.** For fine control, *Edit → More → Edit as YAML* shows all of Home as one YAML file: the page
settings, the groups in order with their sections, widths and layouts, every card (name, group, description, icon,
width, colour, hidden, pinned) with its widgets, the bookmarks and the info strip. It is checked as you type. A
problem shows with its line, and the list underneath says exactly what *Apply* will change, including anything it
would remove. Nothing changes until you press *Apply*.
- A section you leave out (`page`, `groups` or `info`) stays as it is.
- Inside an entry, a setting you leave out goes back to its default.
- Cards are matched by their `key`. A card with no key is a new link, and a link you leave out is removed. A card
  Rackward found can only be hidden here.
- Keys and passwords never appear in the file. To replace a widget's key, write `keys: {key: …}` under it.

*Download* saves the file, and *Open a file* loads one back. Homepage's own files still go through *Import from
Homepage*, which now keeps Homepage's nested groups as sections.

**The sidebar** starts with Home, Map, Racks, Services, Backups, Power, Updates, Alerts, Logs, Media and Sources;
**Account** is always at the very bottom. **Settings** lists every page: switch one on to
keep it in the sidebar. Drag the tabs to change their order, or press *Rearrange tabs* (on a phone: then drag a
tab by its grip, or use its arrows). Settings also has the theme and size (top corner) and **Export**: the port map (a PDF, or CSV spreadsheets with
a row per port or per cable), which the map, Racks, Models and each device's page offer too.

## 11b. Reverse proxies, tunnels and certificates

> ✅ Verified 2026-11-23 against the dev lab: Nginx Proxy Manager 2.17.1 (native LXC, View Only user) and
> Cloudflare Tunnel (5 tunnels, 12 hostnames, a Tunnel-Read-only token). ✅ Caddy 2.6 and 2.11 (2026-12-28) and
> Traefik 3.6 (a contributor's) are tried on real ones.

Add your reverse proxy or tunnel as a source and Rackward shows, on **Domains**, every name it serves, the
certificate behind it, and the path from the name to the switch port: *domain → proxy → service → guest →
host → port*. Start page tiles open on the name. Every source is read-only.

**Certificates** are read every `schedule.health` (15 min) with a TLS handshake to the proxy's HTTPS port
(`tls_port`, default 443), once per name. Nothing is sent over that connection. A certificate with 14 days
left is a **warning**; 3 days or expired is **degraded** and sends an alert, with a recovery when it's
renewed. Short-lived certificates (Caddy's local CA: 12 h) use a fifth / a twelfth of their lifetime
instead, so they only warn when renewal failed. Change the limits with `health.cert_warn` / `cert_degraded`.

**Names are checked** (decision 0169) when nothing behind them is yet, such as a container that publishes no port and that only
the proxy reaches: an uptime check over the name itself and a card on Home that opens it, once it has answered. For that the machine
Rackward runs on must resolve the name, to an address of your own network. Wildcards, tunnels and ports other than 443 (80 without
HTTPS) are left out. With a login in front (`forward_auth`) an answer may only mean that the login works. Don't want one? Hide its
card, or remove the service on Services: it stays away.

### Caddy

Caddy's admin API (`localhost:2019`) has **no authentication and can rewrite your config**: never expose it.
Instead add a **read-only window** to your Caddyfile: a site on another port that passes only
`GET /config/apps/http` to the admin API, behind a password.
```
:2020 {
	basic_auth {          # Caddy older than 2.8: basicauth
		rackward <output of: caddy hash-password --plaintext 'a-password'>
	}
	@read {
		method GET
		path /config/apps/http
	}
	handle @read {
		reverse_proxy localhost:2019 {
			header_up Host localhost:2019
		}
	}
	respond 403
}
```
Not the whole `/config`: with a DNS challenge it holds your DNS provider's API key in plain text, also when the Caddyfile
takes it from the environment. **A window made before v1.28.0** passes `/config /config/*`: it keeps working, but change its
`path` line to the one above. Keep the password: `apps/http` can still hold password hashes and headers set for an app.

`systemctl reload caddy`, then verify from the Rackward host:
```sh
curl -s -u rackward:a-password http://<caddy>:2020/config/apps/http | head -c 200     # JSON
curl -s -o /dev/null -w '%{http_code}\n' -u rackward:a-password http://<caddy>:2020/config/   # 403
curl -s -o /dev/null -w '%{http_code}\n' -u rackward:a-password -X POST http://<caddy>:2020/load   # 403
```
Source: **Caddy**, address `http://<caddy>:2020`, user `rackward` and the password. Debian's own package is 2.6: write `basicauth` there. Names that only serve files or redirect aren't listed:
nothing stands behind them. A login in front (`forward_auth`) isn't shown as the app.

### Nginx Proxy Manager

In NPM: **Users → Add User** (e.g. `rackward@…`, not an administrator) → **Permissions**: *Item Visibility*
**All Items**, *Proxy Hosts* **View Only**, *Certificates* **View Only**, everything else **Hidden**. Set a
password for it. Verify:
```sh
TOKEN=$(curl -s http://<npm>:81/api/tokens -H 'Content-Type: application/json' \
  -d '{"identity":"rackward@…","secret":"…"}' | jq -r .token)
curl -s -H "Authorization: Bearer $TOKEN" http://<npm>:81/api/nginx/proxy-hosts | jq '.[].domain_names'
```
**NPMplus** has the same API, but its admin page is `https://<npmplus>:81` and it answers the login with a cookie instead of
a token. Rackward handles both (NPMplus not yet tried on a live one). Use a user without two-step sign-in:
```sh
curl -sk -c /tmp/npm.cookie https://<npmplus>:81/api/tokens -H 'Content-Type: application/json' \
  -d '{"identity":"rackward@…","secret":"…"}'
curl -sk -b /tmp/npm.cookie https://<npmplus>:81/api/nginx/proxy-hosts | jq '.[].domain_names'; rm /tmp/npm.cookie
```
Source: **Nginx Proxy Manager**, address `http://<npm>:81`, the user's email and password. Rackward logs in
(one POST to `/api/tokens`) and only reads after that.

### Traefik

Traefik's API is read-only. Enable it (`api: {}` with a router to `api@internal`, or `api.insecure: true` on
port 8080 on a trusted network), ideally behind basic auth. Verify:
`curl -s http://<traefik>:8080/api/http/routers | jq '.[].rule'`. Source: **Traefik**, the API address.

### Cloudflare Tunnel

Cloudflare dashboard → **My Profile → API Tokens → Create Token → Custom token**: Permissions **Account ›
Cloudflare Tunnel › Read**, Account Resources: your account. Nothing else. Verify:
```sh
curl -s -H "Authorization: Bearer <token>" https://api.cloudflare.com/client/v4/user/tokens/verify | jq .result.status   # "active"
curl -s -H "Authorization: Bearer <token>" \
  "https://api.cloudflare.com/client/v4/accounts/<account id>/cfd_tunnel?is_deleted=false" | jq '.result[].name'
```
Source: **Cloudflare Tunnel**, the token and your **Account ID** (on your account's home page in the
dashboard, right column). A token that can only read tunnels can't list accounts, so `/accounts` above
answers an empty list: that's expected. Public hostnames come from
tunnels managed in the dashboard; a tunnel run from a local `config.yml` is listed with a note. Cloudflare's
own edge certificates are Cloudflare's to renew and aren't checked.

### Pangolin

> ✅ Verified with Pangolin 1.28.3 (community edition, its usual SQLite database, a local site) on a test domain (2026-12-28). Rackward v1.26.0 can't read such a Pangolin; newer ones can.
> ⚠️ Older versions, wildcard names and client certificates: from its source code only.

Rackward reads the public resources of one organization: names and plain ports, the target behind each, and what a visitor must get past first (decision 0158).

1. On your own server, switch the integration API on in `config/config.yml` and restart Pangolin:
   ```yaml
   flags:
     enable_integration_api: true
   ```
   It listens on port 3003, which the usual `docker-compose.yml` doesn't publish: add `ports: ["3003:3003"]` to the pangolin container to use it over a VPN or your LAN, never from the
   internet. Pangolin's documentation (*Self-host → Integration API*) has the few Traefik lines that serve it at `https://api.<your domain>`.
2. Your organization → **Management → API Keys → Generate API Key**, with only **List Resources** ticked.
3. The organization's ID is in the dashboard's address, right after the domain.

Verify: `curl -s -H "Authorization: Bearer <key>" https://api.example.com/v1/org/<id>/resources | jq '.data.resources[].fullDomain'`.
Source: **Pangolin**, the API's address (not the dashboard's), the key and the ID.

Domains shows for each name what it asks for: a Pangolin sign-in, a code by e-mail, a PIN, a password, a username and password or a client certificate. Exposure grades with it (§14c).
A resource's own rules (paths or countries let through without signing in) aren't in the list, so such a name still shows as asking. Private resources aren't public and aren't listed.
Pangolin looks after its certificates; they aren't checked.

**How a name is matched to your lab.** The proxy is placed on the guest that has its address (the URL's
host). A backend is matched by its address, or by a device's name (`wiki-01:8000`), or `localhost` (the
proxy itself), and then to the service on that port.

---

## 11c. Headscale

**Rackward reads,** from your own Headscale server: every machine in the network, whether it is connected, its addresses there, what it opens to the others, and when its key ends (decision 0178). The Tailscale
service itself isn't read.

You need Headscale **0.26 or newer**.

### Create an API key
On the server (in Docker, put `docker exec headscale` in front):
```sh
headscale apikeys create --expiration 365d
```
It is shown only once. Copy it to `RACKWARD_HEADSCALE_KEY`.

> ⚠️ **Headscale has no read-only keys.** This one could change everything on the server, so give it to nothing else. Rackward sends three GET requests per read, and its HTTP client refuses everything else.

### Verify
```sh
curl -s -H "Authorization: Bearer $RACKWARD_HEADSCALE_KEY" https://headscale.example.com/api/v1/node | head -c 400
```

### Config

**In the app (easiest):** Sources → **Headscale** → address and key, **Test**, **Save**. **Or** in `config.yaml`:
```yaml
collectors:
  headscale:
    - name: headscale
      enabled: true
      url: "https://headscale.example.com"   # server_url in Headscale's config
      api_key: ${RACKWARD_HEADSCALE_KEY}
```

### Notes
- **Where it shows:** the list is on the page of the machine Headscale runs on. A device that is in the network has its address there on its own page, and a *VPN* tag on the map.
- **Which device is which:** by an address there that the device reports itself, else by host name, when exactly one device has it. Rackward never merges devices by name; this only links them.
- **Exposure** lists the approved routes and exit nodes under *Open to your private network*, and a new one raises an event. What your Headscale policy forbids isn't taken into account.
- **Keys:** a warning 14 days before one ends, and again 3 days before (`health.cert_warn`, `health.cert_degraded`), for Rackward's own key too. Machines that signed in as *ephemeral* are left out, and so is a key
  that ended more than 30 days ago.

---

## 11d. NetBird

**Rackward reads,** from the hosted service or your own server: every machine in the network, whether it is connected, its addresses there, what is open through it, and when its sign-in ends (decision 0179).

### Create a read-only token
In NetBird, as owner or admin:
1. **Team → Service Users → Create Service User.** Name `rackward`, role **Auditor**, or **User** where Auditor isn't offered: a service user with either can look at everything and change nothing. Not Admin.
2. Open that user → **Create Access Token**, up to 365 days. It is shown only once. Copy it to `RACKWARD_NETBIRD_TOKEN`.

### Verify
```sh
curl -s -H "Authorization: Token $RACKWARD_NETBIRD_TOKEN" https://api.netbird.io/api/peers | head -c 400
```

### Config

**In the app (easiest):** Sources → **NetBird** → address and token, **Test**, **Save**. **Or** in `config.yaml`:
```yaml
collectors:
  netbird:
    - name: netbird
      enabled: true
      url: "https://api.netbird.io"   # or your own server's address
      token: ${RACKWARD_NETBIRD_TOKEN}
```

### Notes
- **Where it shows:** as for Headscale (§11c). With the hosted service it runs on no machine of yours: the list is on the page of a device named after the source.
- **Which device is which:** by serial number or MAC, then by an address there that the device reports itself, else by host name when exactly one device has it.
- **Exposure** lists enabled routes, the resources of your networks (subnets, hosts, names) and exit nodes. Which groups your policies let through isn't taken into account.
- **Sign-ins:** a warning 14 days before one ends, and again 3 days before, only where sign-ins last 30 days or longer. Machines added with a setup key never have to sign in again. The end of Rackward's own token is
  told when the service user has only that one.
- **Not kept:** where a machine connects from (its public address and city) and the e-mail addresses of your users.

---

## 11e. CrowdSec

**Rackward reads,** from CrowdSec's Local API: which addresses it blocks by its own decision or yours, why, and until when; and how many more its blocklists hold (decision 0211).

### Create a key
On the CrowdSec host (in Docker, put `docker exec crowdsec` in front):
```sh
cscli bouncers add rackward
```
It is shown only once. Copy it to `RACKWARD_CROWDSEC_KEY`. CrowdSec calls anything that reads its decisions a *bouncer*. Such a key **can only read**: CrowdSec itself refuses it a change (HTTP 401).

### Let Rackward reach it
Installed as a package, the Local API answers only on its own machine (`127.0.0.1:8080`). To open it to your network:
1. In `/etc/crowdsec/config.yaml`, under `api` → `server`, set `listen_uri` to that machine's address, e.g. `10.0.0.5:8080`.
2. Set the same address as `url` in `/etc/crowdsec/local_api_credentials.yaml`, and in the configuration of each bouncer on that machine, or they lose the connection.
3. `sudo systemctl restart crowdsec`

In Docker, publish port 8080 to your network. Never open it to the internet.

### Verify
```sh
curl -s -H "X-Api-Key: $RACKWARD_CROWDSEC_KEY" "http://10.0.0.5:8080/v1/decisions?origins=crowdsec,cscli" | head -c 400; echo   # null = nothing blocked
curl -s -X DELETE -H "X-Api-Key: $RACKWARD_CROWDSEC_KEY" http://10.0.0.5:8080/v1/decisions/0 -o /dev/null -w '%{http_code}\n'         # 401: it can't change anything
```

### Config
**In the app (easiest):** Sources → **CrowdSec** → address and key, **Test**, **Save**. **Or** in `config.yaml`:
```yaml
collectors:
  crowdsec:
    - name: crowdsec
      enabled: true
      url: "http://10.0.0.5:8080"
      api_key: ${RACKWARD_CROWDSEC_KEY}
```

### Notes
- **Where it shows:** *Exposure*. An address of yours among them (a device, your network, your own internet address) is at the top, with the commands that let it in again and keep it in. Rackward only shows them.
- **A message** when that happens, and one when it is over (`own_blocked`, `own_unblocked`): *Alerts → Choose notifications → Security → CrowdSec blocks one of your own devices*.
- **Blocklists** (the community list, lists you subscribe to or import) hold tens of thousands of addresses: they are only counted, with health (`schedule.health`). Whether one of yours is on such a list isn't looked up.
- **CrowdSec decides, a bouncer blocks.** Whether you have a bouncer in your firewall or proxy can't be read with this key; `cscli bouncers list` shows it. Rackward is on that list too, and blocks nothing.
- The newest 200 blocks are kept. Which machine was attacked, and when, isn't in what a bouncer may read.

---

## 12. Alerts

Rackward sends a message when something breaks, and one when it's back. It sends **one message per
root cause**: when a host goes away you get "pve-01 unreachable: its links to sw-core-01 Port13,
Port14 are down", not one message per service on it.

**In the app (easiest):** the Alerts page walks you through it in two steps. (1) *Where should alerts go?*: pick
ntfy, Discord, Telegram, email, Slack, Gotify, Pushover, WeCom （企业微信）, Feishu （飞书）, DingTalk （钉钉）, a webhook or any shoutrrr URL, fill in its few fields
(each service's own steps are shown beside them; Rackward builds the URL), **Send a test message**, **Save**.
(2) *What do you want to hear about?*: the useful notifications are switched on already; change what you like and turn
them on. A target's settings are stored encrypted and never shown again.

**Choose notifications** (a tab of the Alerts page) lists everything Rackward can tell you about, by category, each with a
switch. Change it whenever you like: a switch saves by itself and counts from then on.
- *Serious only*, *Recommended*, *Everything* and *Nothing* set all switches at once. **Undo** takes it back.
- The search finds a switch by what it's about ("disk", "wifi"); *On* and *Off* show only those.
- Each switch says how often that happened in the last 30 days. *often* means many messages a day.
- What needs a source you don't have is folded at the end of its category.
- With more than one target, the small share button beside a switch, or the arrow under a category's name, picks where it goes.
- An alert's page says which switch sent it, with a link to change it.

Ready-made rules from before v1.17.0 that you didn't edit become switches by themselves. **Rules for special cases** (same tab,
below) are for what a switch can't do: only some devices or services, a cooldown or reminders of its own, urgent. Or use the config:

**1. Pick where messages go.** Any [shoutrrr](https://shoutrrr.nickfedor.com) URL works: ntfy,
Telegram, Discord, Slack, Gotify, Pushover, Matrix, email (SMTP), or a generic webhook. WeCom
（企业微信）, Feishu （飞书） and DingTalk （钉钉） group robots work too, with Rackward's own URL
forms: `wecom://<key>` (the `key=` of the robot's webhook URL), `feishu://<token>` and
`dingtalk://<token>` (the last part / `access_token=` of theirs); add `?secret=<secret>` when the
Feishu or DingTalk robot is set to verify signatures. The URL
contains your token, so put it in an env var, not in the config file:
```sh
# /etc/rackward/env  (or lab/secrets.env while testing; single-quote anything with $ or !)
RACKWARD_NOTIFY_NTFY='ntfy://ntfy.sh/your-long-random-topic'
```

**2. Add targets and rules** to `config.yaml`:
```yaml
alerts:
  targets:
    ntfy: ${RACKWARD_NOTIFY_NTFY}
  rules:
    - name: services
      match: { kind: [service_down] }
      notify: [ntfy]
    - name: infra
      match: { kind: [device_down, device_gone, guest_stopped, link_down] }
      notify: [ntfy]
      cooldown: 30m
```
`match.kind` takes problems (`service_down guest_stopped device_down device_gone link_down
health_degraded media_stage_down media_request_stuck`) and `health_warning` (needs a look, but works), which get a message by themselves when they are over,
and one-off notices (`device_new ip_changed link_moved media_request_available ip_conflict ip_conflict_cleared own_blocked own_unblocked exposure_new exposure_gone backup_failed backup_missing restore_test_due version_changed config_changed warranty_ending port_up port_down port_speed port_flapping
source_failing source_answers update_available security_issue`; also `wifi_roamed`, a device moving to another access point: phones do that all day,
and `login_failures`, 5 failed logins or SSH attempts from one address within 10 minutes, at most once an hour per address, see §14a).
Narrow a rule with `match.device: ["pve-*"]` (a guest matches its host's name too) or
`match.service: ["HTTP*"]`.

**Reminders and acknowledging.** A problem is one message, however long it lasts, and one when it is over. You hear again only when it gets worse: a disk with
another fault or more bad sectors, a pool that loses one more disk.
- *Want to be reminded while it lasts?* Press the small clock beside a switch, or beside a category's name for all of it: every 6 hours, every day, every week, or your own number
  of hours. In a rule it is under *Only for some devices…*, or `remind: 24h` in the config (1h to 720h).
- *Know about it already?* Press **Acknowledge** on the alert. Its reminders stop; it stays on the page and is still watched. *Undo acknowledge* takes it back. If it gets worse,
  you are told and it counts as not acknowledged again.

Early warnings (a disk with its first errors, storage filling up) are listed under **Needs a look** until they are over. You get a message when one has been fine again for 10 minutes and at
two readings in a row.

**Critical services: `immediate: true`.** A rule with `immediate: true` sends its problems as
soon as they're recorded. That's about 1–2 minutes after the stop, because a check needs 3
failures in a row. It skips the fresh look and the group wait, which saves about 45–75 s.
Its root cause is decided on what Rackward already knows. If the service's host is already known
to be down, you get the host's message, not the service's. If the host dies at the same moment,
you get the critical service's message first and the host's a minute later. Put the critical
services in their own rule and keep the default rule for the rest:
```yaml
    - name: critical
      match: { kind: [service_down], device: ["plex", "home-assistant"] }
      notify: [ntfy]
      immediate: true
    - name: services                # everything else: one message per root cause
      match: { kind: [service_down] }
      notify: [ntfy]
```
A service both rules match is still sent once per target. The cooldown still applies.

**3. Test each target** (restart Rackward after editing the config):
```sh
rackward alerts test ntfy -config config.yaml    # or: Alerts page → Send test
```
A failure shows the service's error with the URL (and its token) removed.

**What to expect.** A stopped service is detected in under 2 minutes (§11). Rackward then takes a
fresh look before it sends anything: it runs a collection cycle and re-runs the checks on the same
host. Then it waits `alerts.group_wait` (30 s) so related problems join the same message. Expect
the message about 2.5–3 minutes after the stop. It walks up from the problem (service → its guest →
the host → the host's uplink → the switch → …) and blames the topmost thing that is down: a stopped
VM, a device its controller reports offline, a device whose switch ports went down, or a host none
of whose services answer. If a problem clears before its message is due, nothing is sent. The
recovery message goes out when the root cause and what it took down are back, also when the problem message couldn't be
sent, as when the internet was out. Anything still down
`alerts.recovery_wait` (10 min) later alerts on its own. `cooldown` (default 10 min) holds back a
repeat about the same thing. It's dropped if it clears in the meantime.

**A VM or container that may be off?** Turn on *Fine when it's off* on its page, or for all of them with the button in the alert. It then doesn't alert for
being off, and neither does anything in it; its checks rest until it runs again (decision 0141).

**A NAS, server or PC that may be off?** The same switch is on its page. While it's off, there is no alert for it, what runs on it, its cable or the source that reads it. Rackward keeps
checking it, so it notices when it's back (decision 0190). A share of it on Proxmox is a problem of its own: say *Fine as it is…* there.

**A problem you know about and don't want to fix?** *Fine as it is…*, under Health, on the device's page or in the alert, with a comment if you like. It isn't counted and sends no alert, also
when it comes and goes. If something else goes wrong with it, or it gets worse, it counts again. *Acknowledge* is for one alert only: it stops the reminders until that alert is over.

**History:** the Alerts page (or `rackward alerts list`) shows every incident, the alerts folded
into it, and each message with its delivery state. A message that can't be delivered is tried again, first after a minute and
then less often, up to every half hour: as long as the problem lasts, and for a day for an "it's back" message. That also holds
across a restart. Until it arrives, the Alerts page shows it as *not delivered yet*, with the reason.

---

## 13. Media stack (Seerr, Sonarr, Radarr, …)

Rackward can show your media stack as one pipeline: each app's health, how they're connected,
and recent requests followed from Seerr all the way to Plex, Emby or Jellyfin. Tofa is a media server here too, and the requests made in it are followed as Seerr's are. [HolyArrs](https://github.com/HolyArrs/HolyArrs) is Seerr, Sonarr, Radarr, and Lidarr in one. It reads every app with **GET
requests only**.

**First: add your network and servers.** Rackward finds the apps on the VMs and containers its other
sources discovered (Proxmox, TrueNAS, Unraid, Synology) and suggests them on the Media page under *Found on
your network*, address filled in. With no server source it finds nothing, and the Media page says so. Add the
apps' servers on the Sources page first (§2–§6b), wait for the first scan, then come back.

**The keys are admin keys.** Except for Tofa and HolyArrs, none of these apps offers a read-only API key: a Sonarr key can
change Sonarr. Rackward only ever sends GET requests with them (its HTTP client refuses anything
else), never stores them in its database, and never records them. If you don't want to hand
it these keys, leave this section out: the apps' ports are still checked (§11).

**1. Reach every app.** The Rackward host must reach each app's own address. Apps on a LAN behind
a router VM (OpenWrt…) need a route to that LAN on the Rackward host, plus a firewall rule on the
router that lets only the Rackward host in. For example, on a NetworkManager host:
```sh
sudo nmcli connection modify "<your connection>" +ipv4.routes "192.168.1.0/24 <router VM's WAN IP>"
sudo nmcli device reapply <interface>
```
and on OpenWrt, a `wan` → `lan` ACCEPT rule with `src_ip` = the Rackward host. Check with
`nc -zv <app IP> <port>`.

**2. Set them up in the app:** Media → **Set up apps**. Rackward lists the media apps it found on your
guests (it recognises them from their public pages, without any key). Click **Set up** on each, paste its key,
**Test**, **Save**. Apps it didn't find (another host, a port discovery doesn't try) are added with
**Add an app by hand**. Changes apply on the next round, with no restart.

Where the keys are:
- **Seerr / Overseerr / Jellyseerr:** Settings → General → API Key
- **Sonarr, Radarr, Lidarr, Chaptarr, Prowlarr:** Settings → General → Security → API Key
- **Plex token:** on the Plex server, `sudo grep -o 'PlexOnlineToken="[^"]*"' "/var/lib/plexmediaserver/Library/Application Support/Plex Media Server/Preferences.xml"`,
  or in Plex Web: an item → ⋯ → Get Info → View XML, the URL ends in `X-Plex-Token=…`. It is your
  account's token.
- **Jellyfin:** Dashboard → API Keys → add one named Rackward. If the server has a base URL, include it in the address.
- **Emby:** Settings → Advanced → API Keys → add one named Rackward. `/emby` in the address is optional.
- **Tofa** (0.13.2 or newer): Admin → Settings → API → create an API key named Rackward and set its *Access* to **Read only**. Copy it: it is shown once. Use the
  server's own address (`http://<ip>:33333`): the key doesn't work through Tofa's relay. It stops working when the admin who made it is no longer
  one. Rackward sends only a fixed list of reads with it.
  Requests made in Tofa are followed when Tofa takes them: that needs its Supporter plan, with *Show Discover* and *Allow requests* on under Admin → Settings →
  General. Add the Radarr and Sonarr that Tofa sends them to as well, so Rackward can see what becomes of them.
- **[HolyArrs](https://github.com/HolyArrs/HolyArrs):** sign in with the owner's account, or one that may change settings and manage the library, then Settings → API keys → create one named Rackward and copy it: it is shown once.
  Keys made on that page can change things. Its API also makes **read-only** ones, which are enough here:
  ```sh
  H=http://10.0.1.132:6262; J=$(mktemp)          # HolyArrs' address
  read -rp 'Name: ' N; read -rsp 'Password: ' P; echo
  C=$(jq -n --arg n "$N" --arg p "$P" '{name:$n,password:$p}' | curl -sc "$J" -H 'Content-Type: application/json' -d @- "$H/api/v1/auth/login" | jq -r .csrf)
  curl -sb "$J" -H "X-CSRF-Token: $C" -H 'Content-Type: application/json' -d '{"label":"Rackward","scopes":["read"]}' "$H/api/v1/auth/keys" | jq -r .key
  curl -sb "$J" -H "X-CSRF-Token: $C" -X POST "$H/api/v1/auth/logout" >/dev/null; rm -f "$J"; unset P
  ```
  With two-factor sign-in on, this doesn't work: use a key from the page. To see that a key can't change anything,
  `curl -s -o /dev/null -w '%{http_code}\n' -X POST -H "X-Api-Key: <key>" "$H/api/v1/asks"` says 403.
  Rackward sends only a fixed list of reads with either kind. Its port is 6262. Add the download client, Prowlarr, and the media server as well, each at the same address HolyArrs
  uses for it: that is how Rackward draws the lines between them.
- **qBittorrent:** no key, if *Settings → Web UI → Bypass authentication for clients in whitelisted IP
  subnets* lists the Rackward host (keep that list narrow: one /32, or your management network; never
  `0.0.0.0/0`). Rackward doesn't log in.
- **SABnzbd:** Config → General → **API Key**, not the *NZB Key* (that one can only add downloads). With SABnzbd's
  base URL or without it, the address works. Rackward sends three reads and refuses to send anything else: in
  SABnzbd's API even deleting is a plain GET request. SABnzbd takes its key in the address, so a proxy in front of it
  may log it: use SABnzbd's own address. Its port is 8080, or 7777 when the
  Proxmox community script installed it. If it answers only on its own machine, set *SABnzbd Host* to `0.0.0.0`
  on the same page and restart it, or Rackward can't reach or find it. If it refuses the key, Rackward waits 30 minutes before trying that key again.
- **Bazarr:** Settings → Application → General → Security → API Key (before 1.6: Settings → General). Bazarr has one key and no read-only one; Rackward only sends
  GET requests with it. Its port is 6767.
- **Navidrome:** Settings → Users → add a user named rackward with its own password (no administrator), and enter both. Navidrome 0.65 and newer can give
  an API key instead: leave the user empty and enter the key as the password. Rackward never sends the password itself, and
  sends nothing but three reads. If the login is refused, Rackward waits 30 minutes before trying it again, because Navidrome blocks an address that keeps failing. Its port is 4533.
  Only an administrator is told why a folder scan failed.
- **Audiobookshelf** (2.26 and newer): Settings → API Keys → Add API Key, with no expiry date, and copy it: it is shown once. *Act on behalf of
  user* decides what it may see: an administrator also gives how many people are listening; any other user who can
  access all libraries gives the rest. Rackward sends only a fixed list of reads with it. Its port is 13378 in most installs.
- **FlareSolverr / Byparr:** nothing.
- **FileFlows:** older versions, whose API answers without a login, need nothing and are read in full (queue,
  processing, failed files). Newer ones (26.11) keep that API behind a subscription; Rackward then reads how many files
  wait, are being processed, are done and failed from FileFlows' own page, with nothing to set up. To see the space saved
  as well, or when FileFlows asks for a sign-in, turn on the **Fenrus Dashboard Endpoint** in FileFlows (free, off by
  default), copy its **Token**, and enter it as the app's token (`api_key` in `config.yaml`). The address stays
  FileFlows' own, without `/webhook/fenrus`. FileFlows blocks an
  address that keeps sending a wrong token, so Rackward waits 30 minutes before it tries a refused one again. Its
  default port, 19200, is scanned, so it's suggested under *Found on your network*.

- **Custom app:** for an app Rackward doesn't know that sends requests to Seerr, HolyArrs or Tofa, like a Discord bot. No key and no login: **Add a custom app**, a name,
  and what it *runs on* (a container, VM, NAS app or machine Rackward already sees). It is up or down with that; whether the bot itself works isn't
  checked. If it has a web page, give its address as well: Rackward then checks that something answers there (any answer but a server error), and
  that decides. With neither, it says *not checked*. Its card stands before the app it *sends requests to*. Rackward can't tell which requests came through
  it. When it goes down, the alert is the same as for the other media apps. Choose its *Icon* in the same form, or upload one (`icon: discord` in `config.yaml`).

Use each app's **own** address (not a port forward), and its IP rather than a name, so Rackward can place it
on its guest. Tick *Don't verify the TLS certificate* for Plex on an IP address (its certificate is issued for
its `plex.direct` name).

**The folders they need.** A key lets Rackward read an app; the app itself also has to reach the files:

| App | Folders |
|---|---|
| Radarr, Sonarr, Lidarr, Chaptarr, HolyArrs | the downloads and their library, to read and write |
| qBittorrent, SABnzbd | the downloads, to read and write |
| Bazarr, FileFlows | movies and TV, to read and write |
| Plex, Emby, Jellyfin, Tofa, Navidrome, Audiobookshelf | their libraries; read-only is enough |

Use the same path in every app, so a download client and Radarr mean the same folder. *Folders it needs*, in the setup form
and in an app's details on the Media page, shows what an app has and the commands for what it lacks. By hand:
- **Proxmox container:** add the NAS folder under Datacenter → Storage (NFS or SMB), then in the host's shell
  `pct set <id> -mp0 /mnt/pve/<storage>,mp=/mnt/downloads` (next folder: `-mp1`; read-only: add `,ro=1`) and `pct reboot <id>`.
  Don't use a number the container has already (`pct config <id>`): it would replace that mount.
- **VM or other Linux machine:** mount the NAS folder inside it, in `/etc/fstab`:
  `<NAS address>:<folder> /mnt/downloads nfs rw,_netdev,nofail 0 0`, then `sudo mount -a`.
- **Docker:** also add the folder to the container as a volume, with the same path on both sides.

**How keys are kept.** Encrypted in Rackward's database (AES-256-GCM) with a key in `secret.key` next to the
database (mode 0600, made on first start), or `RACKWARD_SECRET_KEY` (base64 of 32 random bytes:
`head -c 32 /dev/urandom | base64`). They are never shown again, logged or sent anywhere but their own app.
**Back up `secret.key` together with the database**: without it, the keys have to be entered again.

**Or in `config.yaml`** (hosts managed as code; these appear in the app as read-only):
```yaml
media:
  apps:
    - { name: seerr,    kind: seerr,        url: "http://10.0.1.23:5055",  api_key: "${RACKWARD_SEERR_API_KEY}" }
    - { name: sonarr,   kind: sonarr,       url: "http://10.0.3.14:8989", api_key: "${RACKWARD_SONARR_API_KEY}" }
    - { name: radarr,   kind: radarr,       url: "http://10.0.3.18:7878", api_key: "${RACKWARD_RADARR_API_KEY}" }
    - { name: prowlarr, kind: prowlarr,     url: "http://10.0.3.16:9696", api_key: "${RACKWARD_PROWLARR_API_KEY}" }
    - { name: flaresolverr, kind: flaresolverr, url: "http://10.0.3.20:8191" }  # also Byparr
    - { name: qbittorrent,  kind: qbittorrent,  url: "http://10.0.3.11:8090" }
    - { name: sabnzbd,      kind: sabnzbd,      url: "http://10.0.3.12:8080", api_key: "${RACKWARD_SABNZBD_API_KEY}" }
    - { name: bazarr,       kind: bazarr,       url: "http://10.0.3.22:6767", api_key: "${RACKWARD_BAZARR_API_KEY}" }
    - { name: lidarr,       kind: lidarr,       url: "http://10.0.3.23:8686", api_key: "${RACKWARD_LIDARR_API_KEY}" }
    - { name: navidrome,    kind: navidrome,    url: "http://10.0.3.24:4533", api_key: "${RACKWARD_NAVIDROME_LOGIN}" }  # user:password, or an API key
    - { name: chaptarr,     kind: chaptarr,     url: "http://10.0.3.25:8789", api_key: "${RACKWARD_CHAPTARR_API_KEY}" }
    - { name: audiobookshelf, kind: audiobookshelf, url: "http://10.0.3.26:13378", api_key: "${RACKWARD_AUDIOBOOKSHELF_API_KEY}" }
    - { name: fileflows,    kind: fileflows,    url: "http://10.0.2.27:19200", api_key: "${RACKWARD_FILEFLOWS_TOKEN}" }  # token: newer versions
    - { name: plex, kind: plex, url: "https://10.0.1.126:32400", api_key: "${RACKWARD_PLEX_TOKEN}", insecure: true }
    - { name: jellyfin, kind: jellyfin, url: "http://10.0.1.127:8096", api_key: "${RACKWARD_JELLYFIN_API_KEY}" }
    - { name: emby, kind: emby, url: "http://10.0.1.128:8096", api_key: "${RACKWARD_EMBY_API_KEY}" }
    - { name: tofa, kind: tofa, url: "http://10.0.1.129:33333", api_key: "${RACKWARD_TOFA_API_KEY}" }
    - { name: holyarrs, kind: holyarrs, url: "http://10.0.1.132:6262", api_key: "${RACKWARD_HOLYARRS_API_KEY}" }
    - { name: Discord bot, kind: custom, runs_on: bot-01, sends_to: seerr, icon: discord }  # runs_on: the name of a device; url and icon: optional
```

**What is read** (GET only), besides each app's status and version:

| App | What |
|---|---|
| Seerr | the latest requests and their state, which Sonarr / Radarr and Plex / Emby / Jellyfin it uses; the title of a request neither Sonarr nor Radarr has yet (`/api/v1/movie/<id>`, `/api/v1/tv/<id>`) |
| Sonarr, Radarr | the queue with the reason an entry waits, health warnings, download clients, indexers, root folders, disk space, and the titles the requests are about |
| Lidarr | the same as Sonarr and Radarr (`/api/v1/…`), and the list of artists: how many, their tracks and size |
| Navidrome | `/rest/ping`, `/rest/getScanStatus` (songs, the folder scan) and `/rest/getNowPlaying` (only how many play; who listens to what is dropped) |
| Chaptarr | the same as Lidarr (`/api/v1/…`), with authors and books |
| Audiobookshelf | `/status`, `/api/libraries` (books, podcasts, hours, size, folders, the last scan), `/api/tasks` (only whether a scan runs), `/api/sessions/open` (only how many listen; who listens to what is dropped) and `/api/libraries/<id>/items?filter=issues` (only how many have lost their files) |
| Prowlarr | indexers and which of them fail, the apps and proxies it's connected to |
| qBittorrent | transfer speed, the torrents' state, progress, size and folder |
| SABnzbd | `/api?mode=queue`, `mode=history` (the last 100) and `mode=fullstatus`: speed, what waits, downloads, is unpacked or failed and why, the finished folder, and whether the news servers work. Release names and archive passwords are dropped |
| Bazarr | how many movies and episodes miss subtitles (not which), the subtitle providers and why one waits, its health messages, and whether it reaches Sonarr and Radarr (`/api/badges`, `/api/movies/wanted`, `/api/episodes/wanted`, `/api/providers`, `/api/system/health`, `/api/system/status`) |
| FileFlows | its queue and failed files, where its API answers without a login; else how many files wait, are processed, are done and failed, from its own page; with a token also the space saved (`/webhook/fenrus`) |
| Plex | libraries and their folders, what is playing (a count), and the items the requests are about |
| Emby, Jellyfin | the same as Plex: `/System/Info`, `/Library/VirtualFolders` (Emby: `…/Query`), `/Sessions` (only whether something plays; who watches what is dropped), `/ScheduledTasks` (only the library scan) and `/Items` |
| Tofa | `/api/v1/system/info`, `/api/v1/libraries` (names, folders, sizes), `/api/v1/system/activity/now-playing` (only how many play; who watches what is dropped), `/api/v1/updates/status`, `/api/v1/libraries/<id>/scan/status` and `…/scan/runs` (the library scan), `/api/v1/media/files`, and, when it takes requests, `/api/v1/requests` (titles and how far they are; who asked and why one was declined are dropped). Radarr and Sonarr are then asked whether they have a requested title (`/api/v3/movie?tmdbId=…`, `/api/v3/series?tvdbId=…`) |
| HolyArrs | `/api/v1/health` (version), `/api/v1/health/checks`, `/api/v1/health/disks`, `/api/v1/library-folders`, `/api/v1/downloaders`, `/api/v1/sources` and `/api/v1/media-servers` (only their names and addresses; the last needs an account that may change settings, and is left out without one), `/api/v1/downloads/view`, `/api/v1/needs-decision` (which titles and why), and `/api/v1/asks` (titles and how far they are); who asked, who decided, and their notes are dropped |
| Custom app | its address, if you gave one: only whether something answers |

**3. Check it:** the **Media** page draws the route with each app on it, and lists every followed request under what
it's waiting for, with a link to the page where you deal with it (the links use the app's Home card address);
`rackward media -config config.yaml -pipeline` prints the same.

**How things are linked.** Never by names: Seerr → Sonarr/Radarr by the API key Seerr stores (so
port forwards don't matter), Seerr → Plex, Emby or Jellyfin by the server's own ID, Sonarr/Radarr → their download client
and Prowlarr by address, Prowlarr → its apps and FlareSolverr/Byparr by address, and Sonarr/Radarr →
FileFlows and the media server when the same file (path relative to each app's library) shows up in both. Tofa doesn't say which
Radarr and Sonarr it uses: they are asked for each requested title by its TMDB or TVDB ID. HolyArrs → its download client, Prowlarr
and media server by address. It has several cards on the diagram: where titles are asked for, and where movies, shows, and music are found.

**Stages of a request:** waiting for approval → sending to Sonarr/Radarr → (not released yet) →
searching → downloading → importing → processing (FileFlows) → adding to the media server → ready to watch. With no
media server set up, a request is ready when Seerr says it is available. A request
is **stuck** after `media.stuck_after` at a stage (searching 24 h, downloading 6 h, importing 1 h,
processing 2 h, adding 1 h, sending 30 min), or at once on an explicit failure (FileFlows failed, an
import blocked). When Sonarr or Radarr says why a finished download isn't imported, or nobody is sending a download,
the page shows it as *held up* right away; it counts as stuck after the same time. If an app it waits on is **down**, it's *blocked*: held at its stage, and stuck
after `stuck_after.blocked` (15 min). A request made in Tofa that neither
Radarr nor Sonarr has *waits to be added*: Tofa keeps it in its list for someone to add by hand, so it never counts as stuck. HolyArrs says itself
where each of its requests is, and Rackward takes its word; one it needs a decision for is stuck at once, and one it isn't told to keep up to date waits. Alert on `media_stage_down` and `media_request_stuck` (§12):
a stopped stage gives one message, with every request stuck behind it folded in.

### Library & storage

Media → **Library & storage** counts and sizes what Radarr, Sonarr, Lidarr, Chaptarr, HolyArrs, Audiobookshelf and your media server (Plex, Emby, Jellyfin or Tofa) hold, shows qBittorrent's
torrents and SABnzbd's queue by state, and how much room each takes on your NAS. The same keys as above; nothing more to set up
in the apps.

**What is read** (GET only):

| App | Request | When |
|---|---|---|
| Radarr | `/api/v3/movie` (every movie) | every 15 min |
| Sonarr | `/api/v3/series` (every series) | every 15 min |
| Plex | `/library/sections/{library}/all` (movies; shows and episodes), 500 at a time | every 15 min |
| Emby, Jellyfin | `/Items` per library (movies; shows and episodes), 250 at a time | every 15 min |
| Tofa | `/api/v1/media/files` per library, 1000 at a time | every 15 min |
| HolyArrs | `/api/v1/titles` (every movie, show, and artist) | every 15 min |
| qBittorrent | `/api/v2/torrents/info` (state, progress, size, save path; not names) | every round |
| SABnzbd | `/api?mode=queue` and `mode=history` (state, progress, size; not names) | every round |

**Settings** (the *Settings* button on that view):
- **Reading the libraries:** on or off, and every 5 min, 15 min, 1 h, 6 h or day. *Read now* reads at once.
  With tens of thousands of items, read less often.
- **Media server libraries to compare:** untick the ones Sonarr and Radarr don't manage (home videos…).
- **Where it's stored on the NAS:** found automatically (below); untick *automatic* for a kind to pick the
  datasets, shares or volumes yourself.

**NAS storage fills in by itself.** Add the NAS on the Sources page (§6 TrueNAS, §6a Unraid, §6b Synology, §6c UniFi NAS) and
the media apps: within a scan, each kind shows where it is kept. Nothing more to set. Rackward goes by what the
apps say: Radarr's and Sonarr's root folders and the disks they see, qBittorrent's save paths and SABnzbd's finished folder, and Plex's
library folders when there is no Radarr / Sonarr.

1. A disk an app sees with the same used and free space as a dataset, volume or array is that one.
2. Otherwise the folder names must match (`/data/media/movies` → `tank/media/movies`).
3. If no app says where a kind is kept, an area named for it (`movies`, `tv`, `downloads`…) is taken.

It never guesses between two fits: you're asked (one click). A folder that matches nothing is named as not
found. *Found automatically* · *change* shows why when you hover it.

| NAS | What has a size | Notes |
|---|---|---|
| TrueNAS | every dataset: total, and how much of it is snapshots | a plain folder inside a dataset is shown as "inside" it and not counted |
| Unraid | the array and each cache pool | **shares have no size**: Unraid reports the whole array's or pool's usage for them. The share is found and the array's size shown beside it |
| Synology | each volume, and each shared folder on **btrfs** | shared folders on ext4 have no size: the volume's is shown beside them |
| UniFi NAS | each storage pool, and each shared drive | a folder inside a shared drive has no size: keep movies, TV and downloads on separate shared drives to see each |

Sizes are read with health (every 15 minutes). Radarr's and Sonarr's figures leave out snapshots and anything
they don't manage, so a dataset is often larger than the library in it.

**Reading the comparison.** While the server scans its libraries, what it hasn't reached yet is listed as missing; the
page says when a scan is running. With Emby, Jellyfin or Tofa, read their name for Plex. Tofa may not tell a read-only key that a scan is running, and gives sizes per library only: with a library that
mixes movies and shows, no size is shown. Titles are matched by their TMDB / TVDB / IMDb IDs, else by the same file or
series folder, never by title.

| List | Usually means |
|---|---|
| Downloaded, but not in Plex | the folder isn't in a Plex library, or Plex hasn't scanned it yet |
| Different episode counts | Plex hasn't scanned new episodes, or Sonarr needs a rescan of the series |
| In Plex, but Radarr / Sonarr says it isn't downloaded | its path in the app isn't where the file is: rescan it there |
| In Plex only | added by hand, removed from the app, or matched to another title in Plex |
| Listed twice in one Plex library | two Plex entries for one title: merge them, or remove a copy |

Plex needs to give IDs for its items (the current Plex agents do; libraries on very old agents match by
path only).

---

## 14. Health (disks, pools, storage, backups)

Comes from the sources you already have; there's nothing to install. **Proxmox** (§2): every disk
with its SMART verdict, SSD endurance and temperature, ZFS pools, each storage's usage, and backup
results per node. **TrueNAS** (§6): every pool (incl. the boot pool), every disk with its state in its
pool, error counters and temperature. Health is read every `schedule.health` (15 min), with the first
collection cycle that's due, and shown on the **Health** page, on each device page, and as a badge on
the map (`2 degraded`, `1 warning`, `health ok`).

**Disk space inside guests (decision 0091).** Every running Proxmox container's root disk, and every filesystem of a VM
whose QEMU guest agent answers (`/nodes/<node>/qemu/<vmid>/agent/get-fsinfo`; the permission is the one for guest IPs,
§2), graded like a storage. A VM without the agent shows as *unknown* with the steps to install it. On a warning, *How to
fix this* shows the commands for that guest, here and in the alert; Rackward doesn't run them. **Disk space** at the top of
Health lists everything with a fill level, what will be full soon first and then the fullest, with these steps from 70% on (decision 0097). Extra container volumes (`mp0`…) aren't watched.

**Statuses.** `ok`; `warning` = works, needs a look; `degraded` = broken or at risk now. The
source's own verdict always counts: a pool that isn't ONLINE, a disk that's OFFLINE/FAULTED/REMOVED,
SMART FAILED, a storage that isn't active, a failed backup run are **degraded**; a resilver, error
counters, reallocated sectors, backup warnings are **warnings**. Numbers add to that:
```yaml
health:
  storage_warn: 85        # % used → warning (storages and pools)
  storage_degraded: 95    # % used → degraded
  life_left_warn: 10      # SSD endurance left ≤ 10 % → warning
  scrub_max_age: 840h     # no finished scrub for 35 days → warning
  backup_max_age: 192h    # no good backup for 8 days → warning (set it to your schedule)
  full_within: 720h       # will be full within 30 days → warning; 0 = never
```

**When it will be full** (decision 0133). Rackward keeps how full every pool, storage and guest disk is, one level a day, and draws a
straight line through the last 30 days. *Full in about 3 weeks* then stands under the bar, with what it rests on when you point at it. Within
`full_within` it is a warning and goes to the top of **Disk space**. It needs about a week of readings, and says nothing for what
isn't growing or is more than two years away. Proxmox keeps a month of its storages itself, so those have a date on the first day
(`GET /nodes/<node>/storage/<storage>/rrddata`, once a day). One big copy and a clean-up don't bend the line.

**Events and alerts.** → degraded: `health_degraded` (a problem: one message per root cause, one
recovery message when it's no longer degraded). ok → warning: `health_warning` (a one-off notice).
Better again: `health_ok`. A failing disk and the pool it degrades are one incident on their device,
and nothing is sent about a device that is itself down (its host's message covers it):
```yaml
alerts:
  rules:
    - name: infra
      match: { kind: [device_down, device_gone, guest_stopped, link_down, health_degraded] }
      notify: [ntfy]
```

**Backups (Proxmox).** One item per node, named `vzdump`: the newest finished backup run on that
node decides the status (OK / WARNINGS / failed). Proxmox's task list doesn't say which job started a
run, so with several jobs per node they're graded together; the jobs and the number of guests in no
job are listed in the detail. Since M18 these items raise no health events: `backup_failed` and
`backup_missing` (§14d) say it, per guest.

**Test it safely** (verified 2026-11-22): on a pool with redundancy, take one disk offline
(TrueNAS: Storage → pool → Manage Devices → disk → **Offline**). Within `schedule.health` the pool and
the disk show **degraded** and one message is sent. Bring it **Online**: the pool resilvers what it
missed (shown as a warning), then goes back to ok, with one recovery message. **Don't do this on a
RAIDZ1 or a two-way mirror you can't afford to lose**: while the disk is offline it has no redundancy.

**Notes**
- Disks are named as the system names them (`sda`…). After a reboot that reorders them, the old
  names drop out and the new ones appear (no events, unless one is unhealthy).
- `/storage` on Proxmox asks every storage for its status; a slow NFS/iSCSI target can make it take
  20 s. Health reads run alongside the inventory and stop 3 s before `collector_timeout`: if they run
  late, only health is skipped for that round (a warning in the log), never the map.

## 14a. Logs (sign-ins, SSH, ports, changes, everything)

The **Logs** page is one timeline of everything that happened, newest first, with categories
(Sign-ins, SSH & shell, Ports, Network, Devices, Clients, Services, Health, Tasks, Changes, Security,
System), a severity timeline, search, filters kept in the URL (so a filtered view can be bookmarked),
a detail panel and CSV / JSON export. Each device page shows its own recent activity. Decision 0021
has the reasoning.

Where entries come from:

| From | What | Needs |
|---|---|---|
| Rackward itself | every sign-in (failed ones too, with address and browser), sign-out, every change made in the app (sources, racks, cables, checks, alert targets…), scans | nothing |
| Events | devices and guests appearing/going/down/up, IP changes, cables up/down/moved, **ports** up/down and speed changes (a slower speed is a warning), services, media, health | nothing |
| Port flapping | a port that went up and down 6 times in 30 min gets one warning | nothing |
| Sources failing | a source that stops answering, and when it answers again | nothing |
| Proxmox (§2) | task list: who started/stopped/backed up what, web shells and consoles; with `Sys.Syslog`, each node's journal (SSH, sudo, failed web logins, link changes) | PVEAuditor (+ `Sys.Syslog`) |
| TrueNAS (§6) | audit log: sign-ins, sudo, settings changed, SMB sign-ins | Read-only Administrator |
| UniFi (§3) | system log: admin sign-ins and changes, clients, VPN, firewall blocks, port and WAN trouble | View Only |
| RouterOS (§4) | its log: logins (SSH, Winbox, web), failed logins, link changes, config changes | `read` group |
| Syslog | anything a host sends: SSH logins and failures, sudo/su, console logins, NIC link changes, firewall drops, OOM kills, failed systemd units, SMART warnings | send it to Rackward |

Sources' logs are read every `logs.interval` (1 min); the first read goes back `logs.backfill` (24 h).

### Syslog
Rackward listens on **UDP and TCP 5514** (`logs.syslog_listen`) and accepts RFC 5424 and BSD (RFC 3164)
messages, newline-framed or octet-counted over TCP. Only private, link-local and loopback senders are
accepted by default (`logs.syslog_allow`), at most 200 messages a second each (`logs.syslog_rate`).
Syslog isn't authenticated: anyone allowed to send can write entries, so keep the allow list to your
LAN. What a guest sends is filtered on arrival, because apps log a lot that nobody reads:
- lines Rackward recognises (sign-ins, SSH, sudo, failed services, link changes, OOM kills…) are always kept;
- other lines are kept from `logs.syslog_level` up (default `notice`). Apps that write to stdout reach syslog
  at "info" whatever they meant, so the level they print in the line wins (`[debug]`, `level=warn`, `ERROR`,
  zerolog's `WRN`), and terminal colour codes are removed;
- routine noise is dropped: timers starting and finishing, a failing unit's extra lines (one warning per
  failure is kept), QEMU guest-agent pings, cron and PAM sessions (`logs.keep_debug: true` keeps these).

On the lab (12 senders) this took a day from about 40,000 lines to 3,300, 3,000 of them one broken timer.
The **Recurring problems** box on the Logs page groups warnings and errors that keep coming back (a timer
failing every two minutes is one row with a count, and the devices it's on).
*Logs → Where logs come from* shows the address and copy-paste setup for each kind of device, and
which hosts are sending.

Any Linux host (Debian, Ubuntu, Proxmox). **This needs root:** run it as root or with `sudo` as shown. As a
regular user every step fails ("Permission denied", "are you root?") and nothing is sent. Already root, or no
`sudo` installed (many Proxmox containers)? Leave out `sudo`.
```sh
sudo apt install -y rsyslog
echo '*.info;auth,authpriv.*  @@10.0.0.5:5514' | sudo tee /etc/rsyslog.d/90-rackward.conf   # @@ = TCP, @ = UDP
sudo systemctl restart rsyslog
logger -p user.notice "hello from $(hostname)"   # a test line: it shows on the Logs page within seconds
```
After the test line a quiet host stays quiet: SSH logins, sudo, failed services and notices are kept, everyday
info lines aren't.

**Failed logins as an alert.** Failed SSH attempts (wrong password or key, a user that doesn't exist, too many
tries), failed console logins and failed web sign-ins are kept as warnings with the user name tried and the address
they came from. When one address fails **5 times within 10 minutes**, on one machine or across several, Rackward
raises `login_failures`: one message per address per hour at most, naming the machines and the user names tried.
Its switch is *Alerts → Choose notifications → Security → Someone keeps failing to log in* (or `match.kind: [login_failures]`).

Every Proxmox guest at once: *Logs → Where logs come from → Proxmox* has two copy-paste blocks for the
Proxmox host's shell, **Every container at once** (`pct exec`) and **Every VM at once** (QEMU guest agent,
`qm guest exec`), with Rackward's address filled in. Each running Debian/Ubuntu guest gets rsyslog (installed
if missing) and the line above, and OpenWrt its built-in remote log (`uci set system.@system[0].log_ip=…`); Rackward's own guest, Windows and non-Debian guests are skipped; nothing is
restarted. A VM whose agent doesn't answer gets the agent option turned on and a note: install
`qemu-guest-agent` in it, shut it down and start it from Proxmox, run the block again. The same as one script:
`deploy/forward-guest-logs.sh <rackward-ip>:5514 [--skip IDS]`.

Proxmox journal through the API instead (no change on the node; names as in §2). Grant it on `/`, next
to PVEAuditor:
```sh
pveum role add RackwardLogs -privs "Sys.Syslog"
pveum acl modify / --users rackward@pve --roles RackwardLogs
pveum acl modify / --tokens 'rackward@pve!rackward' --roles RackwardLogs
```
> ⚠️ Not on `/nodes`: in Proxmox a role granted on a deeper path **replaces** what is inherited there
> for that user or token, so the token keeps only `Sys.Syslog` on the nodes and loses PVEAuditor's
> `Sys.Audit` (the node time, some health reads). If you granted it there, move it:
> ```sh
> pveum acl delete /nodes --users rackward@pve --roles RackwardLogs
> pveum acl delete /nodes --tokens 'rackward@pve!rackward' --roles RackwardLogs
> ```
> then run the two `/` lines above. `pveum user token permissions rackward@pve rackward` shows the result:
> `/nodes` should list the Audit privileges *and* `Sys.Syslog`.

PVE keeps ~50,000 journal lines a day per node; Rackward keeps only the ones its classifier knows
(SSH logins, failures, aborted attempts and logouts, sudo / su, console logins, failed web logins, NIC
and bond link changes, OOM kills, failed units, SMART). PVE logs a "successful auth" for every ticket
renewal (every 15 min per open browser tab), so those aren't kept; failed ones are. Journal times are
local: the zone comes from `/nodes/<node>/time`, or, when the token can't read that, from the journal's
own cursor.

OpenWrt (nothing to install; dropbear SSH and LuCI logins become sign-ins):
```sh
uci set system.@system[0].log_ip='10.0.0.5'; uci set system.@system[0].log_port='5514'
uci set system.@system[0].log_proto='udp'; uci commit system && /etc/init.d/log restart
```

TrueNAS: *System → Advanced Settings → Syslog*: server `10.0.0.5:5514`. UniFi: *Settings*, search for
"Syslog" (Activity Logging / SIEM server). RouterOS:
```
/system logging action add name=rackward target=remote remote=10.0.0.5 remote-port=5514
/system logging add topics=info action=rackward
/system logging add topics=account action=rackward
```

### Verify
```sh
logger -n 10.0.0.5 -P 5514 -T -t sshd -p auth.info "Failed password for invalid user test from 10.0.0.66 port 1 ssh2"
```
Within a few seconds the Logs page shows it under **SSH & shell** as a failed attempt by `test` from
`10.0.0.66`, and the failed-sign-ins banner names that address.

### Config
```yaml
logs:
  syslog_listen: ":5514"   # "off" to turn the listener off
  syslog_allow: []         # default: private, link-local and loopback ranges
  syslog_rate: 200         # messages/s per sender
  syslog_level: notice     # lines Rackward doesn't recognise: keep this level and up
  read_sources: true       # read each source's own log
  interval: 1m
  backfill: 24h
  retention: 2160h         # 90 days
  max_entries: 500000      # the oldest go first; 0 = no cap. Received messages and Rackward's own records
                           # (sign-ins, changes, events) count apart, so a flood can't push those out
  keep_debug: false
```

### Notes
- Request bodies are never logged (they can hold passwords and keys): a change is recorded as what was
  done and to what ("Changed source gw-01"), by whom, from where.
- Entries are put on devices by the guest a source names (Proxmox VMID), the sender's address, then the
  host name. A name two devices share isn't used.
- Small devices with an unset clock: a syslog time more than 7 days off is replaced by the time it arrived.
- The exports are capped at 50,000 entries; spreadsheet formulas in cells are neutralised.

---

## 14b. IP addresses and VLANs

Nothing to set up: the **IP addresses** page (Network → IP addresses) is built from the sources you already have
(M16, decision 0031).

**Subnets** come from:
- routers: UniFi's networks (§3), OpenWrt / OPNsense / pfSense networks (§5a–§5c): name, VLAN, gateway, DHCP pool;
- DHCP servers (§5d): their pools;
- every device's own addresses with a prefix (Proxmox, TrueNAS, Unraid, Synology, RouterOS, routers…), so a
  network no router reports still shows up (unnamed).

Container and VM plumbing isn't a subnet: addresses on `docker*`, Docker's `br-<id>` bridges, `veth*`, `virbr*`,
`lxcbr*`, `podman*`, CNI / Flannel / Calico / Cilium devices and Proxmox's `fw*` bridges are left out, as are
loopback and link-local addresses.

**Each address** shows its device(s), the sources that report it, when it was last seen, and its use:

| Use | Meaning |
|---|---|
| gateway | the router's own address in the subnet |
| reserved | a DHCP reservation (static lease) |
| dynamic | a DHCP lease |
| in pool | inside a DHCP pool with no lease Rackward sees: most likely DHCP, maybe a static address in the pool |
| static | outside every pool and no lease: set on the device |

A device that's gone keeps its address on the page (greyed, with when it was last seen) and the address isn't
offered as free. **Free** lists the free ranges of an IPv4 subnet up to a /16, split where the DHCP pool starts and
ends, and the **next free address outside the pool** (for a static address), with a copy button. WAN subnets are
the ISP's: only the router's address is shown. Addresses no subnet explains are listed under *Outside every known
subnet*.

**Name a subnet** with *Add a name* or the pencil next to its name. It's used instead of the one your router or DHCP
server gives it, which you still see when you open the subnet. Empty the field to go back to that one. Nothing changes on
the router.

**All addresses** is one list of every address, with its name, description, use, subnet, asset record and where
Rackward knows it from. Search it, filter it (*Discovered*, *By hand*, *Planned*, *Not written down*, *To check*, one subnet), or
take it along as a CSV file for a spreadsheet.

**Write an address down** (optional) when Rackward can't see it, or to say what it's for:
- *Add address* starts with the next free address of a subnet. Give it a name or a description, and if you like who to
  ask, a device with its interface, or a MAC address. It saves by itself.
- *Add a description* does the same for a discovered address.
- *Planned* keeps an address for later: it isn't offered as free, and doesn't count as in use. When something shows up on
  it, the list says so and you can mark it as in use.
- For an address that DHCP hands out, what you write stays with the address, not with the device that has it today.

It's kept in Rackward only. Your router and DHCP server aren't changed, and a scan never changes what you wrote: if
another device is on the address, the list shows both. View-only users can read it all; API tokens and AI assistants get
only the name and whether it's in use or planned.

**To check** lists the addresses where what you wrote down and the network disagree. The filter, and its count at the top
of the page, are only there when there is something:
- **Another device is there** than the one you wrote down, or one with another MAC address.
- **Planned, but in use.** *Mark as in use* settles it.
- **The device moved** to another address.
- **The device isn't in the inventory any more**, such as a virtual machine that was deleted.
- **The device hasn't been seen for 30 days.** One that is switched off shows up too, unless it's marked *Fine when it's off* on its
  page (a switch, router or access point can't be). A device you added by hand never does: no source reads it, so Rackward can't tell.

*Change the record* opens what you wrote, with the device or address that was found one click away. Nothing changes until
you do, and a line goes away once the two agree. It says nothing about an address without a device or MAC address in its
record (whoever is there is fine: a failover address, a panel Rackward can't see), or about DHCP giving an address to
the next device. There are no alerts about it.

**A subnet's VLAN:** open the subnet, pick one of the VLANs your sources report or choose *Another number…* and type it in, then *Assign*.
A number that a source reports links the subnet to that VLAN, with its name. What the sources report for the subnet stays beside it, and *Remove assignment* goes back to that. Your router and switches aren't changed.

**Virtual IPs:** an address that is meant to move between devices (keepalived, VRRP, a cluster) isn't a conflict. Press
*It's a virtual IP* beside it under *IP conflicts*, or check *Virtual IP* in what you write down about it. From the next
scan on, it isn't reported as a conflict or as a changed address.

**IP conflicts:** when two or more devices seen in the same cycle (and not reported down: a stopped VM's
configured address isn't on the network) carry one address, Rackward raises **`ip_conflict`** at once, and
**`ip_conflict_cleared`** once it's been gone for `gone_after_cycles` cycles. Both are notices, one
switch under *Internet and network* (§12). A conflict on the very first scan is reported along with the baseline.

**VLANs:** each VLAN with its name (from the router), subnet, the number of switch ports that carry it and the
devices on it (an address in its subnet, a VLAN interface, or a guest NIC tagged with it). The **matrix** shows each
switch's ports × VLANs: **U** untagged (the port's PVID), **T** tagged, **·** passes every tag (no VLAN filtering
on that port). Port VLANs come from UniFi (§3), SwitchOS (§5), RouterOS (§4) and SNMP Q-BRIDGE-MIB (§9).

---

## 14c. Exposure: what the internet can reach

Nothing to set up: the **Exposure** page (Network → Exposure) lists what the internet can reach, from the sources you
already have (M17, decision 0032):

| What | From |
|---|---|
| Port forwards | routers: UniFi (§3), OpenWrt (§5a), OPNsense (§5b), pfSense (§5c) — enabled ones; turned-off ones listed apart |
| UPnP mappings | OpenWrt with luci-app-upnp (§5a); UniFi says only whether UPnP is on |
| Tunnel names | Cloudflare Tunnel, and Pangolin with its plain ports (§11b) |
| VPN servers | UniFi (WireGuard / OpenVPN / L2TP servers, site-to-site tunnels), OpenWrt (WireGuard with a listen port) |
| Proxied names | a reverse proxy's names (§11b) when a forward on 80 / 443 goes to the proxy |

Each one is **traced** like a domain (§11b): forward → the service at its address and port → its guest → host →
switch port. And **graded**:

- **Fix**: a port that shouldn't face the internet (SSH, RDP, VNC, SMB, databases, the Docker API, Proxmox's
  8006, SNMP, DNS…), an app that manages the lab (Proxmox, TrueNAS, Portainer, routers, NPM's admin…), or an app
  with no login out of the box (Homepage, Dashy, FlareSolverr, Prometheus…).
- **Check**: plain HTTP, a web page Rackward can't tell asks for a login, a port no known service answers, an
  address no known device has, a UPnP mapping.
- **OK**: HTTPS (or a tunnel) to an app with its own login or a page that answers 401 / 403; a VPN server.

**Behind a sign-in of Pangolin** a name is OK whatever the app is, except one that manages the lab, which stays at Check. A name that Pangolin lets everyone reach is graded like any other,
and says that nothing in front asks for a login.

**Meant to be there?** *Accept…* it, with a comment if you like: it turns green and isn't counted any more. If it later leads somewhere else, or is graded worse, it comes
back (decision 0141).

The app and the login come from the start page's read of each service's page (§11a). Whether it's outdated comes
with update tracking (M19).

**Events:** something new becoming reachable is **`exposure_new`** (a notice; its
switch under *Security* is a recommended one, §12); something no longer reachable for `gone_after_cycles` cycles is **`exposure_gone`**. A source read for
the first time (or the first scan after upgrading) is inventory: its forwards and names don't each raise an event.
A failed source keeps its last state; a removed source's exposures are dropped without events.

## 14d. Backups (Proxmox, PBS, TrueNAS, Synology, restic / Borg)

The **Backups** page (Monitoring → Backups) lists every VM, container and NAS dataset with its newest
good copy, from any system Rackward reads, the jobs with their last runs, backup datastores, and copies
nothing else claims (M18, decision 0033). Read every `schedule.health`.

| What | From | Setup |
|---|---|---|
| Proxmox guests and vzdump jobs | the Proxmox source: its backup jobs and the logs of each node's last 6 backup runs | nothing more (§2) |
| Proxmox Backup Server | datastores, usage and when it reckons they will be full, the newest backup of every guest and host, verify / prune / sync / garbage-collection jobs, failed backups | a `pbs` source, below |
| NAS datasets | TrueNAS: replication, cloud sync and rsync tasks, snapshot tasks | nothing more (§6) |
| Synology Hyper Backup | its tasks | nothing more (§6b) |
| Duplicati, Kopia, Backrest, UrBackup, Zerobyte | every job, folder, plan or computer with its last runs | a source each, below |
| Healthchecks | every job that calls it | a source per project, below |
| Your own script, whatever it uses | a link it calls when it finishes | *Add a script* on the Backups page, below |
| restic, Borg | a status file the script writes | a `backup_status` source, below |

**What counts.** A guest counts copies from any system: Proxmox's own, and PBS's when the PBS backup's
comment is the guest's name (Proxmox's default notes template, `{{guestname}}`). A dataset counts only
copies its NAS makes elsewhere: push replication, cloud sync, rsync. Snapshot tasks keep copies on
the same pool, which die with it: those datasets show **Snapshots only**. The datasets listed are each
pool's direct children (or the pool itself, if it has none), never TrueNAS's own.

| Status | Means |
|---|---|
| **Backed up** | a good copy less than `health.backup_max_age` (8 days) old |
| **Not yet** | in a backup job, first seen less than `backup_max_age` ago, and no run since |
| **Snapshots only** | only snapshot tasks on the same pool |
| **Too old** | the last good copy is older than `backup_max_age` |
| **Failed** | the newest attempt failed after the last good copy, or the newest copy failed verification (PBS) |
| **No backup** | in no backup job, or in one whose last run left it out |

**No backup on purpose?** *Ignore* it on the Backups page: it isn't counted and raises no alert. *Ignored* lists it, with
*Show again*.

Set `backup_max_age` to your schedule (a weekly job wants more than 7 days, a monthly one 32):
```yaml
health:
  backup_max_age: 192h
```

**Events:** a failed run is **`backup_failed`** (once per run: the job's on Proxmox, TrueNAS, Synology and
status files; each guest's on PBS, which has no backup jobs of its own). A VM, container or dataset going
**No backup** or **Too old** is **`backup_missing`** (once). Both are notices; their
switches under *Backups* are recommended ones (§12). A source read for the first time (or the first scan after upgrading) is inventory:
what's already missing is shown, not sent.

### Proxmox Backup Server

On the backup server as root (*Administration → Shell* works), a user and a token, both with the read-only
**Audit** role (tokens don't inherit their user's rights):
```bash
proxmox-backup-manager user create rackward@pbs --comment "Rackward read-only"
proxmox-backup-manager acl update / Audit --auth-id rackward@pbs
proxmox-backup-manager user generate-token rackward@pbs rackward
proxmox-backup-manager acl update / Audit --auth-id 'rackward@pbs!rackward'
# Sync jobs with a remote are left out of the list, without an error, for who can't see the remote:
proxmox-backup-manager acl update /remote RemoteAudit --auth-id rackward@pbs
proxmox-backup-manager acl update /remote RemoteAudit --auth-id 'rackward@pbs!rackward'
```
Copy the token's `value` (a UUID). Verify (read-only):
```bash
curl -sk -H "Authorization: PBSAPIToken=rackward@pbs!rackward:$RACKWARD_PBS_TOKEN_SECRET" \
  https://<pbs-ip>:8007/api2/json/admin/datastore | jq '.data[].store'
```
```yaml
collectors:
  pbs:
    - name: pbs-01
      enabled: true
      url: "https://10.0.0.12:8007"
      token_id: "rackward@pbs!rackward"
      token_secret: ${RACKWARD_PBS_TOKEN_SECRET}
      insecure: true            # PBS's default self-signed certificate
```
Read (GET only): `/version`, `/admin/datastore`, `/status/datastore-usage`, each store's `namespace`,
`groups` and `snapshots` (only each group's newest is kept), `/admin/verify|prune|sync|gc` (sync jobs that pull and that push), and
`/nodes/localhost/tasks?typefilter=backup` (a backup that failed after a group's last good one).

### Duplicati, Kopia, Backrest, UrBackup, Zerobyte, Healthchecks

Each is a source with its address and login (Sources → Add). They are read every `schedule.health`, and what each lists
(a job, a folder, a plan, a computer) is judged like a guest: *Too old* after `backup_max_age`, *Failed*, *Not yet*.
One you gave up on purpose: *Ignore* it.

| Program | You need | Sent, and nothing else |
|---|---|---|
| Duplicati 2.1 or newer | the password of its page; *Allow remote access* on | `POST /api/v1/auth/login`, `GET /api/v1/backups`, `GET /api/v1/notifications` |
| Kopia server | the `--server-username` and `--server-password` it was started with | `GET /` (its web page, for the token it wants) and `GET /api/v1/sources` |
| Backrest 1.6 or newer | one of its users, if it asks for a login | `POST /v1.Backrest/GetSummaryDashboard` with an empty body: it only reads |
| UrBackup server | a user whose only right is *status* | `POST /x?a=salt`, `login`, `status` |
| Zerobyte 0.40 or newer | an API key of the account that made the backups (*Settings → API keys*); other accounts don't see them | `GET /api/v1/backups`, a backup's `/mirrors`, and a repository's `/snapshots` after a run that wasn't good |
| Healthchecks 2.10 or newer, or healthchecks.io | the project's **read-only** key (*Settings → API Access*) | `GET /api/v3/checks/`, and `/flips/` of a check that is down |

Only UrBackup and Healthchecks have a login that can do no more than look. With the others Rackward's HTTP client refuses every call that isn't in
the table. Duplicati's answer holds each destination's login and each job's settings: neither is kept, nor is what Zerobyte says of its volumes and repositories.
```yaml
collectors:
  duplicati:
    - name: duplicati
      enabled: true
      url: "http://10.0.0.21:8200"
      password: ${RACKWARD_DUPLICATI_PASSWORD}
  kopia:
    - name: kopia
      enabled: true
      url: "https://10.0.0.21:51515"
      username: rackward
      password: ${RACKWARD_KOPIA_PASSWORD}
      insecure: true            # Kopia's own certificate
  backrest:
    - {name: backrest, enabled: true, url: "http://10.0.0.21:9898", username: rackward, password: "${RACKWARD_BACKREST_PASSWORD}"}
  urbackup:
    - {name: urbackup, enabled: true, url: "http://10.0.0.21:55414", username: rackward, password: "${RACKWARD_URBACKUP_PASSWORD}"}
  zerobyte:
    - {name: zerobyte, enabled: true, url: "http://10.0.0.21:4096", api_key: "${RACKWARD_ZEROBYTE_API_KEY}"}
  healthchecks:
    - {name: healthchecks, enabled: true, url: "https://healthchecks.io", api_key: "${RACKWARD_HEALTHCHECKS_API_KEY}", tag: backup}
```
What they don't say: Kopia keeps nothing of a run that failed altogether (you are told when the last snapshot gets too old), and
Backrest's summary has no reason for a failure.

- **Zerobyte** sends copies on to other repositories (*mirrors*): each is listed on its own, as `documents → offsite`, because it can
  fail while the backup itself is fine.
- **Healthchecks** watches more than backups: with `tag`, only the checks that have it are read. A check that is down is *Failed*, with
  the reason: the job said so, or it didn't call in time. Healthchecks itself never tells you about a check that was not called even
  once; here it turns to *No backup* after `backup_max_age`. Paused checks don't count.

### Your own scripts: a check-in link

For rsync, rclone, restic, Borg or anything else that runs by itself. On **Backups → Your own scripts → Add a script** say how
often it runs and how late it may be. You get a link, shown once, and the line for a script, cron, systemd or Windows:
```bash
restic backup /srv
curl -fsS -m 10 --retry 5 --retry-connrefused "http://10.0.0.5:8080/checkin/rwc_…/$?"
```
- `$?` is the exit code of the command before it: 0 is a good run, anything else a failed one. `/fail` and `/ok` work too.
- **It failed:** `backup_failed`, at once. **No call came:** `backup_missing`, once the interval and the allowance are over.
- With *What it backs up* set, a good run counts as that machine's backup.
- The secret in the link can only say that this script ran. *New link* replaces it. Opening it in a browser counts as a run.
- If a login page (Authelia, authentik) sits in front of Rackward, let `/checkin/` through, or call Rackward's own address.
- A call that comes while Rackward is off is tried again by `--retry` for about half a minute; after that it is missing.

### Trying a restore

**Backups → Restores you have tried** lists every system that holds copies. Write down the day you brought something back and what
it was. Half a year later `restore_test_due` reminds you (3 months, a year or never: *Remind me*). For a system you never
tried, the time counts from when Rackward first listed it.

### Backup status files (restic, Borg, scripts)

Rackward reads a JSON file your backup script writes, over HTTP(S) or from a path on the Rackward host.
It never talks to the repository and needs no repository password (restic's REST server and Borg
repositories are encrypted: reading them would need the backups' key, so they aren't read).

- restic: `restic snapshots --json > /var/www/html/restic-status.json` after each backup. The newest
  snapshot per host and set of paths is its copy.
- Borg: `borg info --json --last 10 "$BORG_REPO" > …`. Its archives name their host; those of `borg list --json` don't, and without
  `--last` (or an archive's name) `borg info` lists none. Borg writes times without a zone, and Rackward takes them as its own: if the
  two machines differ, put Rackward's zone in front, `TZ=UTC borg info …`.
- Your own, to report failures too (restic and Borg list only what worked):
```json
{"rackward_backup_status": 1, "jobs": [
  {"name": "nightly", "host": "web-01", "paths": ["/srv"], "tool": "restic", "dest": "b2 bucket",
   "last_run": "2026-11-26T02:00:00Z", "status": "failed", "error": "repository is already locked",
   "last_success": "2026-11-25T02:03:00Z", "next_run": "2026-11-27T02:00:00Z"}]}
```
`status` is `ok`, `warning` or `failed`; times are RFC 3339.
```yaml
collectors:
  backup_status:
    - name: restic-web
      enabled: true
      url: "https://10.0.0.20/restic-status.json"   # or file:///var/lib/backup/status.json
      # username / password: if the web server asks for them
```
Hosts backed up this way are listed under *Other copies*, linked to their device by name.

---

## 14e. Updates and versions

*Monitoring → Updates* lists what every device, container and app runs, whether a newer version is known, and known
CVEs for the version that runs. Every version change is kept with its date (a `version_changed` event): on the
device's page under *Versions*, on the Updates page and in Logs (*config* category). No setup is needed for what
systems say about themselves; everything that asks the internet is **off until you turn it on**.

**How to update** beside a row has the steps for that very thing: the menu to open, or the commands with that container's
number, a snapshot or copy of the settings first, and what is offline meanwhile. Rackward only shows them (decision 0183).
It knows how things were installed from what the sources already read: Docker's compose labels (folder, project, service),
the marks of Helm, Argo CD, Flux and k3s on a workload, and the tag `community-script` that the Proxmox helper scripts set.

**Always read, with the access you already gave** (nothing is checked, downloaded or installed):

| Source | What | Read with |
|---|---|---|
| Proxmox VE | pending package updates, Proxmox VE's newer version (`pve-manager`) — §2 | health (`schedule.health`) |
| TrueNAS | the NAS's own last update check (`update.status`) and, for each app, the version it offers — §6 | health |
| UniFi | each device's firmware the controller offers (`upgradable`), and the console's applications with the version it offers (`/api/system`): Network, and Protect, Access and Talk when the account may view them — §3 | every cycle |
| RouterOS | `/system/package/update` (the result of the last *Check for updates*; Rackward never starts one) and RouterBOOT's `upgrade-firmware` — §4 | every cycle |
| Media apps, DNS servers, containers | the version they report (their image and digest for containers) | every round |
| Web apps in containers, VMs and other machines | the version the app itself says, see below | every hour |

**Web apps** need no setup: Rackward asks the apps it recognises on Home, on their own address, with one plain GET and no
login. That works for Actual Budget, Alertmanager, Audiobookshelf, Emby, evcc, FlareSolverr, Forgejo, Frigate, Gitea,
Gotify, Grafana, Immich, InfluxDB, Jellyfin, Linkding, Mealie, Nextcloud, Ollama, Open WebUI, Plex, Portainer, Prometheus, RomM,
SABnzbd, Seerr, Stirling-PDF, Vaultwarden and Vikunja.
- **Home Assistant, Paperless-ngx and Syncthing** say it only after a login. Add their widget to their card on Home: Rackward
  reads the version with that login, still with GETs only.
- Under the list, *apps don't say their version* names the recognised ones that couldn't be read, and why.
- An app in a Docker container or installed by TrueNAS is listed by its image or its catalog, not twice.
- An app that doesn't answer keeps the version it last said. *Check now* asks all of them again.
- To switch it off: `services.identify: false` (Home then doesn't recognise apps either).

**Online lookups (opt-in).** Turn on *Look up newer versions online* on the Updates page (or `updates.online: true`).
Once a day Rackward then asks:
- **GitHub** for the latest release of the apps it knows a repository for (Sonarr, Radarr, Prowlarr, FlareSolverr,
  AdGuard Home, Technitium, TelltaleDNS, OPNsense and the web apps above), **Codeberg** for Forgejo's. InfluxDB 1, 2 and 3 are
  each compared with their own newest release;
- **MikroTik** (`upgrade.mikrotik.com`) for RouterOS's newest stable version, **OpenWrt** (`downloads.openwrt.org`)
  for its current release, **Plex** (`plex.tv`) for the newest Plex Media Server;
- the **registry** of each container image (Docker Hub, GHCR, lscr.io, any OCI registry; anonymous pull tokens,
  public images only) for newer tags of the same form (`1.27` → `1.29`, `1.27.3-alpine` → `1.28.0-alpine`) and the
  digest its tag points at now (a `latest` image rebuilt since you pulled it shows as *newer image*). The newest is the
  version the image's own `latest` is, so an app with a long-term line (Portainer) doesn't get the short-term one suggested;
- **NVD** (`updates.cves`, on by default) for every CVE listed against each product it knows by name (RouterOS,
  OpenWrt, OPNsense, pfSense, Proxmox VE, Synology DSM, Unraid, Pi-hole, AdGuard Home, Technitium, Sonarr, Plex,
  qBittorrent, and most of the web apps above). The versions are matched in Rackward.

**Don't want one?** *Ignore* on the Updates page, until something newer comes (another version or another CVE) or always.
It isn't counted and raises no alert; *Ignored* lists it, with *Show again*.

What leaves the host: the product names, image names and image tags being looked up, with the User-Agent
`rackward`. Never the versions you run (except an image's tag), addresses, names or anything else about the lab.
Lookups are spaced out (NVD: one every 6.5 s without a key) and cached; a failed one is retried after 6 hours.
Optional keys raise the services' limits:
```yaml
updates:
  online: true
  # github_token: ${RACKWARD_UPDATES_GITHUB_TOKEN}   # a token with no scopes is enough
  # nvd_api_key: ${RACKWARD_UPDATES_NVD_API_KEY}     # free: nvd.nist.gov/developers/request-an-api-key
```
Not covered: SwitchOS, Synology DSM, Unraid and pfSense publish no feed Rackward can read (their version is
shown, the newest as *not known*); TrueNAS SCALE and UniFi firmware aren't in NVD's dictionary by a name Rackward
can match.

### Rackward's own version
- The sidebar shows the version; *About* (click it) shows the version, commit, build date and database schema,
  the release notes the binary carries, and *What's new* once after an upgrade.
- **New releases:** the app asks once whether to tell you about them (also the switch on About, or
  `updates.rackward_releases: true` in the config, which skips the question). With yes, GitHub is asked once an hour;
  nothing is sent but the request. An open page shows a new release by itself. Several releases behind? The banner and
  the *Update* button say so and list them; an update goes straight to the newest. A newer release shows as a **banner on every page** (with the command to install
  it; *Hide until the next release* closes it), a badge beside the version, and **one message to every alert target**
  (§12; untick it on About). No target yet: it's sent once you add one.
- **Updating:** run the installer again on the Rackward host, as root:
  `curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash`
  (the Proxmox container, a checkout and a particular release: README, *Updating*, also in the app under
  *About → How to update*). It keeps the version that runs as `/usr/local/bin/rackward.prev`. On its first start the
  new version copies the database (`rackward.db.pre-upgrade`, next to it) before it migrates it, and if a migration
  fails it puts the copy back and stops. If the new version doesn't come up within 30 seconds, the installer rolls
  back to the previous binary and database by itself.
- **Rolling back later:** `sudo rackward rollback -config /etc/rackward/config.yaml` stops the service, puts the
  previous binary back (the other one is kept as `rackward.failed`) and, if the previous version doesn't know the
  database's schema, the copy from before the upgrade. It says first which of the two it will do and asks. The database
  as it was stays next to it as `rackward.db.before-rollback`. (From v1.2.1 `sudo rackward rollback` is enough.)
  A version older than the database refuses to start instead of writing to it.

---

## 14f. Configs: every version, side by side

*Monitoring → Configs* keeps every version of every device configuration Rackward reads with the access it already
has, and shows what changed between two versions side by side. A device's page has a **Config** card with its
configs and their changes.

| Source | What is kept | Needs |
|---|---|---|
| SwitchOS (§5) | the backup file (`/backup.swb`), one setting per line | nothing new |
| RouterOS (§4) | the configuration, `/export`-like, from GETs of its menus | nothing new |
| UniFi (§3) | each device's settings; the site's networks, Wi-Fi, port profiles, forwards, firewall, routes, settings | nothing new |
| Proxmox (§2) | every guest's config | nothing new |
| OpenWrt (§5a) | system, network, wireless, dhcp, firewall, dropbear, uhttpd, upnpd, `uci export`-like | the four new packages in the ACL |
| OPNsense (§5b) | config.xml | *Diagnostics: Configuration History* (optional: it can also revert) |
| pfSense (§5c) | not kept: no read path | — |

- **When:** every collector cycle (`schedule.collectors`, 5 minutes by default). A setting changed by hand shows
  within one cycle as a **`config_changed`** event ("sw-core-01: SwitchOS backup changed (+1 −1 lines): link.b") in
  Logs (*config*) and on the device page. Its switch under *Updates and upkeep* is off unless you turn it on (§12).
- **Versions:** a new version is kept only when the text differs from the last one; the same text coming back is a
  new entry that shares the stored text. 500 versions per config are kept. A device that's gone keeps its last
  config: the one to set up a replacement from.
- **Secrets are masked before anything is stored:** passwords, keys, PSKs, tokens, SNMP communities, certificate
  private keys. A masked value reads `[masked 3fa1]`: the four characters are a fingerprint keyed from this install's
  secret key (`secret.key`), so a changed password shows as a changed line without being readable. Downloads are
  masked too: they document and compare, but put the secrets back before restoring one on a device.
- **Download** any version from the config's page (*Download this version*) or the list. The file is named after the
  device, the config and the version's time.
- **First read:** the first version is just kept (no event). Nothing to set up beyond the sources themselves.

## 14g. Power and UPS

*Monitoring → Power* shows what the lab draws and costs, every UPS with its battery, runtime and what it powers, and
what happens in a power cut. A device's page gets a **Power** card. Everything here is optional, and read-only like the
rest.

| Source | Gives | Needs |
|---|---|---|
| UPS or PDU with a network card, as an **SNMP device** (§9) | UPS: on mains / on battery, charge, runtime, load, watts (if it measures them), mains volts, self-test, outlet groups. PDU: total watts, energy, each outlet's state and watts | SNMP on the card, a read-only community or v3 user |
| **NUT** server (`nut`) | every UPS it watches (a UPS on USB to the NAS, the Proxmox host or a Pi), the same figures, and the machines set to shut down on it | upsd listening on the network (port 3493); no account |
| **Smart plug** (`smartplug`): Shelly Gen1/Gen2+, Tasmota | what the thing plugged into it draws, its energy counter, the relay | its local HTTP API on; its password if it has one |
| **HP iLO 3** (`ilo`): ProLiant G7 | the same, and its processors, memory and drives | an iLO account without privileges |
| **Server controller** (`redfish`): iDRAC, iLO, XClarity, Supermicro, ASRock Rack… | what the server draws, its temperatures, fans and power supplies (Health page, with alerts), on / off | a Read Only (iDRAC) / Login-only (iLO) account |

### UPS or PDU over SNMP
Add the card as an **SNMP device** (Sources → Network → SNMP device, or `collectors.snmp`), exactly like a switch.
Rackward asks it one GET for the APC PowerNet MIB (Smart-UPS, rack PDUs: `rPDU2`) and the standard UPS-MIB (RFC 1628:
Eaton Network-M2, CyberPower RMCARD, Tripp Lite, Vertiv); an agent that answers neither is read as before.

1. On the card's web page (APC: *Configuration → Network → SNMPv1 → Access Control*), set a **read-only** community and
   allow only the Rackward host, or set up an SNMPv3 user with read access. APC cards ship with v1 enabled and community
   `public`, which is a *write* community on many firmware versions: change it.
2. Check from the Rackward host:
   ```bash
   snmpget -v2c -c <community> <ups-ip> 1.3.6.1.4.1.318.1.1.1.4.1.1.0   # APC: 2 = on line, 3 = on battery
   snmpget -v2c -c <community> <ups-ip> 1.3.6.1.2.1.33.1.4.1.0         # UPS-MIB: 3 = normal, 5 = battery
   ```
3. Add it in Rackward (address, version, community) → **Test** → Save.

### NUT (Network UPS Tools)
TrueNAS (*System → Services → UPS*), Synology (*Control Panel → Hardware & Power → UPS → Enable network UPS server*),
Unraid (*Settings → UPS Settings*, NUT plugin) and OPNsense (*Services → UPS*) run NUT for a UPS on USB. On Debian or
Proxmox: `apt install nut`, then set the UPS up in `/etc/nut/ups.conf` as NUT's docs say.

On Debian and Proxmox, also set `MODE=netserver` in `/etc/nut/nut.conf` (without it the server doesn't start). A USB
UPS usually needs only this in `/etc/nut/ups.conf`: a `[ups]` section with `driver = usbhid-ups` and `port = auto`.

1. Let upsd answer on the network: in `/etc/nut/upsd.conf` `LISTEN 0.0.0.0 3493` (TrueNAS / Synology: the
   *network UPS server* switch, with the Rackward host allowed), then `systemctl restart nut-server`.
2. Check from the Rackward host: `upsc -l <nut-host>`, then `upsc <ups>@<nut-host>`.
3. Add a **UPS via NUT** source with the host's address → **Test** → Save.

Rackward sends only `LIST UPS`, `LIST VAR`, `LIST CLIENT`, `GET VAR` and `LOGOUT`. It never logs in, so it can't run
a UPS command (shut down, test, beeper) or set a variable: those need a NUT user with `actions` / `instcmds`.
`LIST CLIENT` shows which machines watch the UPS (upsmon) to shut down on low battery; an older NUT that refuses it
without a login only leaves that list empty.

### Smart plugs (Shelly, Tasmota)
One source per plug. Give the plug a fixed address (a DHCP reservation) and check it answers on its own web page
(not only in the vendor's app).

- Shelly: `curl http://<plug-ip>/shelly`. Gen1 is read with `/status` (basic auth), Gen2+ with `Shelly.GetDeviceInfo`
  and `Shelly.GetStatus` (digest auth, user `admin`).
- Tasmota: `curl 'http://<plug-ip>/cm?cmnd=Status%200'`. Rackward sends exactly this one command (read-only); its `/cm`
  endpoint runs commands, so the query is fixed in code. A web password goes in the query, as Tasmota wants.

Plugs have no read-only account and speak plain HTTP: keep them on a trusted network, and their password only in
Rackward's source. Rackward never switches the relay.

### Server controllers (Redfish)
1. Create a read-only account. iDRAC: *iDRAC Settings → Users → Local Users*, role **Read Only**; or with racadm:
   ```bash
   racadm set iDRAC.Users.<n>.UserName rackward
   racadm set iDRAC.Users.<n>.Password '<password>'
   racadm set iDRAC.Users.<n>.Privilege 0x1      # Login only
   racadm set iDRAC.Users.<n>.Enable 1
   ```
   iLO: *Administration → User Administration → New*, only **Login** ticked. Supermicro: a user with privilege *User*.
2. Check: `curl -skL -u rackward:'<password>' https://<controller-ip>/redfish/v1/Systems`.
3. Add a **Server controller (Redfish)** source → **Test** → Save. Rackward ticks *Don't verify the TLS certificate* for the
   controller's self-signed one.

Rackward reads `/redfish/v1` with GET and basic auth (no session): systems (power state, NICs), every chassis's
`Power` and `Thermal` (or `EnvironmentMetrics` on newer controllers). The server merges with what its OS's source
reports through its network cards' MACs. If the network can't identify the server, Rackward can also match
a unique system serial to the one the OS reports. A controller may give the board's serial instead, so a
different value leaves the network match alone. IPMI over LAN isn't read: Redfish replaced it on every controller sold in
the last decade (iDRAC 7+ with firmware 2.40+, iLO 4 2.30+, Supermicro X10+).

### HP iLO 3 (ProLiant G7)
An iLO 3 has no Redfish. Rackward reads its older XML interface instead.
1. In the iLO: *Administration → User Administration → New*. Login name `rackward`, a long password, **no privilege ticked**.
   Can't log in any more, or your browser refuses the page? Restart the server and press **F8** when it mentions iLO: users
   can be added there.
2. Update the iLO 3 to its newest firmware if you can: old versions leave out parts of the health data, and the oldest only
   speak SSL 3.0, which Rackward doesn't.
3. Add an **HP iLO 3 (ProLiant G7)** source → **Test** → Save.

Rackward sends two fixed questions to `/ribcl`, both with `MODE="read"`: the server's name, power state, watts and hardware
description every cycle, and `GET_EMBEDDED_HEALTH` every `schedule.health`. The same address can also power the server off, so any
other request is refused before it's sent. Each read shows up in the iLO's event log. Rackward accepts TLS 1.0 and 1.1 from this
source: that encryption is weak, so use a password you use nowhere else.

### The Power page
- **What's on each UPS, PDU and plug** is typed in on the page (*Say what's plugged in*): tick devices or rack items,
  and the outlet if you know it. Nothing can discover a power cable. A PDU or plug on a UPS brings what it powers along.
- **Watts**: each device draws its own reading (a server's controller), else the plug or PDU outlet that feeds only
  it. The lab and each rack count every watt once: a PDU on a UPS is inside the UPS's figure. A UPS that reports only
  its load (many APC cards) needs its **rated power** (on its label; e.g. 2700 W for a Smart-UPS X 3000), typed on its
  card; its watts are then shown with ≈.
- **Cost**: set the price per kWh and the currency at the top of the page (or `power.price_per_kwh` /
  `power.currency`). The month's cost is the last 30 days' average draw × 730.5 hours × the price. Only hourly averages
  are kept (a year), never raw readings.
- **In a power cut**, each UPS card lists: what goes off at once (network gear and servers on no UPS), what shuts down
  at low battery (the machines watching the UPS, their VMs and containers first), and what loses power when the battery
  is empty, with times at the current load.

### Alerts
- **`ups_on_battery`** when a UPS loses mains (with the runtime left), **`ups_low_battery`** when its battery is low
  (it'll shut down soon); each gets its recovery (`ups_on_mains`, `ups_battery_ok`). Their switches under
  *Power and hardware* are recommended ones (§12). A battery that needs replacing or failed its self-test is a health warning.
- **How fast:** every UPS source is asked every `power.watch` (30 s) whether its state changed; a change starts a scan
  at once. A power cut is recorded in about 30–60 seconds.
- Server temperatures over their warning threshold, a dead fan or a power supply without input are health items
  (`sensor`, `psu`): a warning, or `health_degraded` when critical.

### Config
```yaml
collectors:
  snmp:
    - { name: ups-rack, enabled: true, target: "10.0.0.60", version: v2c, community: "${RACKWARD_UPS_COMMUNITY}" }
  nut:
    - { name: nut-nas, enabled: true, target: "10.0.0.5" }
  smartplug:
    - { name: plug-desk, enabled: true, url: "http://10.0.0.40", type: auto }
  ilo:
    - { name: ilo-g7, enabled: true, url: "https://10.0.0.22", username: rackward, password: "${RACKWARD_ILO_PASSWORD}", insecure: true }
  redfish:
    - { name: idrac-nas, enabled: true, url: "https://10.0.0.21", username: rackward, password: "${RACKWARD_REDFISH_PASSWORD}", insecure: true }
power:
  price_per_kwh: 0.25
  currency: "€"
  # watch: 30s
```

---

## 14h. Actions (optional, off by default)

**Rackward is read-only unless you turn actions on.** Skip this section and nothing in Rackward can change
anything on your network.

Turned on, the device page (and the Media and About pages) shows an **Actions** card with only what you enabled
here. Every action asks first, says what happens and what goes down with it, and is written to **Logs** (category
*changes*) with who, from where, what and the outcome. Powering a guest off or rebooting it, rebooting an access
point and power-cycling a port also need the target's name typed. Nothing ever runs by itself.

| Kind | What it does | Needs |
|---|---|---|
| `wol` | Wake-on-LAN for a physical machine that isn't up | nothing but its MAC (from discovery) |
| `guest_power` | Start, shut down, reboot or power off a Proxmox VM or container | a second Proxmox token |
| `container_restart` | Restart a Docker container | a second socket proxy, or a second Portainer token |
| `service_restart` | `systemctl restart` of units you list, over SSH | an SSH key and a sudoers line |
| `ap_reboot`, `port_cycle` | Reboot a UniFi access point; power-cycle a PoE port | a second UniFi account |
| `download_pause` | Pause or resume every torrent in qBittorrent | qBittorrent's web login |
| `rackward_upgrade` | Install a newer Rackward release | only a root helper from the installer, nothing in `config.yaml` |

> ✅ `container_restart`, `service_restart` and `rackward_upgrade` are tried on real systems (2026-12-28). ⚠️ The other kinds are written from each
> API's documentation and tested against stand-ins.

### Rules
- Actions are set in **`config.yaml` only**, never in the app: a web login can't give itself write access.
- A **login is required** (`server.auth: password` or `proxy`; with `none` the config is refused).
- Every entry has **its own address and credential**. Nothing is taken from the source, and reusing a source's
  read token or account is refused.
- An entry is named after the **source** whose devices it acts on (`proxmox.pve` acts on what the source `pve`
  reports), and lists its kinds in `allow`.
- Secrets go in `/etc/rackward/rackward.env` as `RACKWARD_ACTION_*` variables.

```yaml
actions:
  enabled: true            # the master switch (default false)
  # timeout: 60s           # per action
  wol:
    enabled: true
    # broadcast: ["10.0.20.255"]   # more addresses to send to (see below)
  proxmox:
    pve:                   # the source's name
      allow: [guest_power]
      url: "https://10.0.0.10:8006"
      token_id: "rackward-actions@pve!power"
      token_secret: "${RACKWARD_ACTION_PVE_TOKEN_SECRET}"
      insecure: true       # self-signed certificate; or ca_file
  docker:
    docker-01:
      allow: [container_restart]
      url: "tcp://10.0.0.30:2376"    # a second proxy, not the one the source reads from
  portainer:
    portainer:
      allow: [container_restart]
      url: "https://10.0.0.31:9443"
      api_key: "${RACKWARD_ACTION_PORTAINER_KEY}"
  unifi:
    unifi:
      allow: [ap_reboot, port_cycle]
      url: "https://10.0.0.1"
      insecure: true
      username: rackward-actions
      password: "${RACKWARD_ACTION_UNIFI_PASSWORD}"
      # site: default      # flavor: controller for a self-hosted controller
  qbittorrent:
    qbittorrent:           # the media app's name (Media page)
      allow: [download_pause]
      url: "http://10.0.0.40:8080"
      username: admin
      password: "${RACKWARD_ACTION_QBIT_PASSWORD}"
  ssh:
    web:                   # any name
      allow: [service_restart]
      address: "10.0.0.50"           # host or host:port
      # device: web-01               # default: the device that has this address
      user: rackward-actions
      key_file: /etc/rackward/ssh/actions
      host_key: "ssh-ed25519 AAAA…"  # the host's own key, pinned
      units: [nginx.service]
```

### Wake-on-LAN
Turn Wake-on-LAN on in the machine's firmware (often *Wake on PCIe* or *Resume by LAN*) and, on Linux,
`ethtool -s <nic> wol g` (made permanent your distribution's way). **Wake** appears on a physical machine that
isn't up. Rackward sends the magic packet (UDP port 9) for each of its MAC addresses to the broadcast address of
every subnet it was seen in, of each network the Rackward host is on, and to `255.255.255.255`.

A packet for **another VLAN** only arrives if the router forwards directed broadcasts (usually off). The simplest
fix is to give the Rackward host an address in that VLAN; otherwise enable forwarding on the router for that one
subnet and, if its broadcast address isn't already sent to, list it in `wol.broadcast`.

### Proxmox: a token that can only switch guests on and off
```sh
pveum role add RackwardPower --privs "VM.PowerMgmt VM.Audit"
pveum user add rackward-actions@pve --comment "Rackward actions"
pveum acl modify /vms --users rackward-actions@pve --roles RackwardPower
pveum user token add rackward-actions@pve power --privsep 1
pveum acl modify /vms --tokens 'rackward-actions@pve!power' --roles RackwardPower
```
Grant `/vms/<vmid>` instead of `/vms` to allow only some guests. Before it writes, Rackward checks that the VMID
is still the guest you clicked (Proxmox reuses VMIDs).

### Docker: a second socket proxy that only restarts
```yaml
  docker-restart-proxy:
    image: tecnativa/docker-socket-proxy
    environment: { INFO: 1, POST: 1, ALLOW_RESTARTS: 1, CONTAINERS: 0 }
    volumes: ["/var/run/docker.sock:/var/run/docker.sock:ro"]
    ports: ["10.0.0.30:2376:2375"]
    restart: unless-stopped
```
Allow only the Rackward host to that port. `ALLOW_RESTARTS` also lets that address **stop and kill** containers
(Rackward only restarts). Leave `CONTAINERS: 0`: with `POST: 1` it would allow creating containers, which is control
of the whole host. Rackward checks the engine's own host name against the container's host before restarting.

**Portainer:** make a separate user with access to the environments, and an access token for it
(*My account → Access tokens*). Community Edition has no restart-only role.

### UniFi
Create a **local** account (Settings → Admins & Users, restrict to local access, no MFA) with the Network
application's **Site Admin** role and nothing else. UniFi has no narrower role that may reboot a device, so
this account can change the whole site: keep its password only in `rackward.env`. **Power-cycle** is offered on
ports that are supplying PoE.

### qBittorrent
Its web UI has one account, which can do everything. Rackward logs in, pauses or resumes all torrents, and logs
out. Failed logins can get Rackward's address banned: check the password before the first try.

### Restarting a service over SSH
On the Rackward host:
```sh
sudo install -d -m 0750 -o root -g rackward /etc/rackward/ssh
sudo ssh-keygen -t ed25519 -N '' -C rackward-actions -f /etc/rackward/ssh/actions
sudo chown root:rackward /etc/rackward/ssh/actions && sudo chmod 0640 /etc/rackward/ssh/actions
```
On the server, as root (one sudoers command per unit, so the key can restart those and nothing else):
```sh
useradd --create-home --shell /bin/bash rackward-actions
install -d -m 0700 -o rackward-actions -g rackward-actions /home/rackward-actions/.ssh
echo 'restrict <contents of actions.pub>' > /home/rackward-actions/.ssh/authorized_keys
chown rackward-actions: /home/rackward-actions/.ssh/authorized_keys
echo 'rackward-actions ALL=(root) NOPASSWD: /usr/bin/systemctl restart -- nginx.service' > /etc/sudoers.d/rackward-actions
chmod 0440 /etc/sudoers.d/rackward-actions && visudo -c
cat /etc/ssh/ssh_host_ed25519_key.pub        # → host_key: the first two words
```
Take `host_key` from the server's own console, as above (or compare `ssh-keyscan -t ed25519 <host>` with it).
Rackward refuses any other key. Write the unit in `units` exactly as in the sudoers line.

### Upgrading Rackward from the app
For an installation by the installer or the Proxmox script. Run the installer once with the helper, as root where Rackward runs:
```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash -s -- --allow-upgrades
```
Nothing in `config.yaml` is needed: the helper is the switch, and all other actions stay off. `--no-allow-upgrades` removes it again.
Also turn on the release check on **About**. When a newer release is known, the banner on every page and **About** have an
**Update** button, for any admin (not for view-only users, and never with `server.auth: none`). It asks first, says how it is going, and says what went
wrong if it didn't work. Rackward only writes the version it wants; a root service
(`rackward-upgrade.path` → `.service`) checks that it is a newer `vX.Y.Z`, downloads that release's installer,
checks it against `SHA256SUMS` and runs it, which keeps the old version and rolls back if the new one doesn't
start. The result is in **Logs** too; the helper's own log is `journalctl -u rackward-upgrade`.

**In Docker** the switch is `RACKWARD_CONTAINER_UPDATES: "true"` under `environment:` in your `compose.yaml` (or `-e RACKWARD_CONTAINER_UPDATES=true`). Rackward then
downloads the release into its volume, checks it against `SHA256SUMS` and restarts on it, in the same container. It gets no access to Docker. A version that doesn't start is
undone in the same way, and `docker logs rackward` says why. Another image takes over with its own version; `rackward container image` goes back to the one you have.

### Check
```sh
rackward check-config -config /etc/rackward/config.yaml   # one warning per enabled kind
systemctl restart rackward
```
Open a device the entry covers: its **Actions** card lists what you enabled, and nothing else. A refusal names
what's missing (a privilege, a changed VMID, a wrong host name). Logs → *changes* shows each attempt.

---

## 14i. Racks: the exact model of your hardware

Nothing to set up. On *Racks*, **Add hardware** lists exact models first: they draw the real front and back, with every port, power socket and
console where it is, and you say which network cards and power supplies are in it. "Layout not checked" means the number and type of the ports
are right, but not where each one sits. Hardware without an exact model has a simple look instead. For a device that isn't in the list, choose
**Describe your own device**, say which ports it has on the front and back, or start from a model like it. It then works like any other model, in
racks, on the map and on a device's page.

---

## 15. Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| Proxmox `401` | wrong token ID or secret; or `!` expanded by bash | single-quote anything with `!`; the secret is the UUID only |
| Proxmox `403` on one endpoint | token lacks that privilege | check `/access/permissions`; PVEAuditor on `/` |
| Proxmox guest-agent `500` | agent not running in that guest | install/enable qemu-guest-agent in the guest, or ignore (optional) |
| A guest has no services | no IP known, guest stopped, or none of its ports answer from the Rackward host | check the device page's Addresses; `nc -zv <ip> <port>` from the Rackward host; add the port with `services.extra_ports` |
| A service shows "cert not verified" | self-signed certificate, or one issued for a name, not the IP | expected in a lab; edit the check to use the name and turn verification on |
| ICMP check: "ICMP not permitted" | no unprivileged ping, no `CAP_NET_RAW` | `sysctl -w net.ipv4.ping_group_range="0 2147483647"` or grant `CAP_NET_RAW` |
| `rackward serve`: `alerts.targets.x: unknown notification service` | typo in the URL's scheme, or a service shoutrrr doesn't have | check the scheme against the shoutrrr docs (`ntfy://`, `telegram://`, `generic+https://`…) |
| Test message fails | wrong token/topic, or the Rackward host can't reach the service | read the error on the Alerts page; try the same URL with the `shoutrrr` CLI |
| No alert though a service is down | no rule matches its kind/device, or it's folded into an incident about its host | Alerts page → the open incident lists what joined it |
| Media page: an app "down" with `HTTP 401` | wrong or old API key / Plex token | Set up apps → Edit → paste the key again (config apps: the env file + restart) |
| Set up apps: "the stored key can't be read" | `secret.key` was lost or replaced (e.g. a restore without it) | enter the key again, and back up `secret.key` with the database |
| Sources page: a source "can't be read (the secret key changed?)" | `secret.key` lost or replaced | Edit → enter the password/token again; back up `secret.key` with the database |
| Startup warns `target "x" isn't in alerts.targets` | a rule names a target that's only added in the app (or not at all) | add it on the Alerts page, or fix the name |
| An app is suggested twice | a router's port forward makes it answer at a second address | set up its own address; the forward is learnt once Seerr's settings show it |
| Media: Seerr's Sonarr/Radarr not linked | Seerr uses a different key than `media.apps` (two instances?) | use the same instance's key; Rackward matches by key |
| Media: all requests "sending" | Seerr hasn't sent them, or its Sonarr/Radarr isn't in `media.apps` | add that app; the request's reason says which |
| UniFi login `200` but account can do everything | account is a super admin | Network role → **View Only**; re-check `is_super` |
| UniFi login fails with correct password | MFA enabled on the account | use a local-only account with MFA off |
| SwitchOS answers with an empty password | default blank admin password | set a password + Allow From (§5) |
| SwitchOS `303` | wrong data-file name | use `sys.b`, `link.b`, `!dhost.b`, `lacp.b`, `sfp.b` |
| TrueNAS `403` on REST with a valid key | REST no longer serves API keys (25.10) | use JSON-RPC (`api: jsonrpc`) |
| `lldpcli` shows the host itself as neighbor | lldpd running on virtual interfaces | add the interface pattern (§7) |
| No LLDP neighbors on an Intel 10G NIC | NIC firmware eats LLDP | disable firmware LLDP (§7) |
| Port label says one thing, cable goes elsewhere | labels are free text and go stale | trust LLDP/LACP/MAC tables, never labels |
| `rackward serve`: `invalid config … unset environment variables` | env file not loaded | `set -a; . ./rackward.env; set +a` |
| YAML parse error near `${VAR}` | `${VAR}` inside inline `{ … }` unquoted | write `"${VAR}"` |

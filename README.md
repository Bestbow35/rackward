# Rackward

[![ci](https://github.com/Bestbow35/rackward/actions/workflows/ci.yml/badge.svg)](https://github.com/Bestbow35/rackward/actions/workflows/ci.yml)
[![License: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

> Keeps watch over your rack, and charts every port in it.

<p>
  <a href="https://discord.gg/JwuEU7hmTB"><img width="285" alt="Join us on Discord" src="https://img.shields.io/badge/Join_us_on_Discord-5865f2?style=for-the-badge&logo=discord&logoColor=white"></a>
  &nbsp;
  <a href="https://t.me/+BjS_6yiBFb45Yjhh"><img width="267" alt="Chat on Telegram" src="https://img.shields.io/badge/Chat_on_Telegram-1c86c0?style=for-the-badge&logo=telegram&logoColor=white"></a>
</p>

**Come and say hi:** get help setting it up, show your rack, suggest what comes next, and hear about new versions.

Rackward finds what's in your homelab and draws how it's cabled, down to the port on the switch. You add your router, switches, access
points, servers and NAS with read-only accounts, and it does the rest: it records every change, checks every service it finds, watches disks,
backups and updates, and sends you one message per problem when something breaks. Its **Home** page is a start page for the whole lab, with
every web app it found and live numbers from 193 apps.

Every step is explained in the app, so you don't need to know APIs or config files to set it up. It's self-hosted, one program with its web
page built in, and it runs on Linux, in a Proxmox container or in [Docker](#with-docker).

[Try it](#try-it-first) · [Install](#install) · [What it does](#what-it-does) · [Sources](#sources) · [Updating](#updating) · [Join the chat](#join-the-chat)

![The map with zones for the equipment room, the lounge and the office: switches drawn with their real front and every cable in its port, the server with what runs on it, and the NAS with its pools](docs/screenshots/map.png)

## Try it first

The demo is a **made-up lab** inside Rackward: a gateway, switches, access points, a Proxmox host, a NAS, a UPS, cameras and clients. It needs no setup and no login, and it contacts nothing on your network. Something always happens: an app fails and comes back, a
VM starts, a NAS disk drops out of its pool.

On Linux, paste this in a terminal:

```sh
curl -fsSL -o rackward https://github.com/Bestbow35/rackward/releases/latest/download/rackward-linux-amd64
chmod +x rackward && ./rackward --demo
```

(On ARM, such as a Raspberry Pi with a 64-bit system, write `arm64` instead of `amd64`.) Or with Docker:

```sh
docker run --rm -p 8080:8080 ghcr.io/bestbow35/rackward:latest --demo -listen :8080
```

Then open <http://127.0.0.1:8080>. Ctrl+C stops it, and it forgets everything you did.

## Install

Pick one. The rest happens in your browser.

### On Proxmox
In the Proxmox host's shell. It makes a new container with Rackward in it:

```sh
bash -c "$(curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/proxmox-lxc.sh)"
```

### On a Linux machine
Any Linux with systemd (Debian, Ubuntu, …), as root:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
```

### With Docker
For linux/amd64 and linux/arm64, with the same binary as the release:

```sh
docker run -d --name rackward --restart unless-stopped --network host \
  -v rackward-data:/var/lib/rackward ghcr.io/bestbow35/rackward:latest
```

Or with Compose, in a `compose.yaml`, started with `docker compose up -d`:

```yaml
services:
  rackward:
    image: ghcr.io/bestbow35/rackward:latest
    container_name: rackward
    restart: unless-stopped
    network_mode: host
    volumes:
      - rackward-data:/var/lib/rackward
volumes:
  rackward-data:
    name: rackward-data
```

Then open port 8080 and create your admin account right away. `--network host` (Linux) gives Rackward the host's own
network: its default gateway and its network card. Without it, use `-p 8080:8080 -p 5514:5514/tcp -p 5514:5514/udp`.

Your data stays in the volume. Your own `config.yaml`, ping checks and commands: [More about Docker](docs/installing.md#docker).

### Then, in your browser
1. Open the printed address and create your admin account (the first visitor does, so do it right away).
2. On the **Sources** page, pick what you have and add it with a read-only account; each form has its steps beside it. Credentials are stored
   encrypted. [docs/setup-guide.md](docs/setup-guide.md) shows how to create the read-only access
   on each system and how to check that it can't change anything.
3. The map fills in on the next scan (every 5 minutes, or press **Scan now**).

What the installer puts where, its options, checking the download and running your own build: [docs/installing.md](docs/installing.md).
Everything can also be set in a file: [config.example.yaml](config.example.yaml) explains every setting.

## What it does

**Home, your start page**

| | |
|---|---|
| **Every app, found** | Each web app Rackward finds gets a card with its icon, status, response time and uptime, its full address and the VM or container it runs in. Groups, tabs, bookmarks and Favorites; typing anywhere searches. |
| **Widgets** | Live numbers on the cards from [193 apps](docs/widgets.md), most of them ported from Homepage: Pi-hole's blocked queries, Sonarr's queue, Proxmox's guests, qBittorrent's speeds… Set up in the browser, and they can reuse a source you already added. Every widget only reads. An info strip on top holds a greeting, the time, search, the host's resources and the weather. |
| **Problems at a glance** | A full disk, a failing container or Radarr's own warning shows on that app's card, with no alerts to set up, next to its disk space, last backup and waiting update. |
| **Cards of your own** | The weather, a calendar, a clock, a note, a feed, a camera or your network at a glance. |
| **Arrange it live** | Drag cards, groups, bookmarks and info items where you want them, with a mouse or a finger, and widen a card by its corner. Every change shows as you make it and saves by itself, with Undo; something new is added as soon as it's complete, even if you just click away. Cards can have their own colour, and a built-in wallpaper or an image of your own can sit behind the whole app. |
| **A layout per screen** | Named layouts for a wall tablet or a phone, a proposed arrangement you see before it is applied, the last 20 versions to go back to, and a file to share your layout that holds no addresses, names or keys. |
| **Coming from Homepage** | Import your Homepage `settings.yaml`, `services.yaml`, `bookmarks.yaml` and `widgets.yaml`, see the plan first, and export back. Docker containers' `homepage.*` labels are offered as suggestions on their cards. |

![Home with a wallpaper: what needs attention, the weather, a calendar, and apps with their live numbers](docs/screenshots/home.png)

**Find and map**

| | |
|---|---|
| **Topology** | Merges what every source sees (LLDP, LACP, MAC tables) into one device per real thing and one link per cable, each with its evidence and a confidence. Bonds, LAGs, guests on hosts, clients behind unmanaged switches. |
| **Map** | Drag devices and they snap into line (press **Select**, or Shift-drag a box, to move or line up several at once; an access point can keep its Wi-Fi devices as a Wi-Fi group, so devices that join or roam there fall into place); point at a cable to see both ports, or click it for its VLANs and how it was found. Step through what is down, see what would go down with a device, or follow a VLAN. Undo any move. Draw **zones** around a room or a rack, put them inside each other and fold them. More than 8 clients on one switch fold into one card. Routers and switches are drawn as their real front, with each cable plugged into its port; server cards list what runs on them (and can hold the server's iLO or iDRAC), NAS cards their pools and drives; fold the lists or drag a card to any size. |
| **Front panels** | Each switch and router drawn port by port, in its real colour and shape, with link, activity and PoE lights that blink (embedded NetBox device-type library plus verified layout hints). Click a port to see what's plugged into it. About 160 exact models of common gear are drawn front and back from photos and manuals, and you can describe your own. |
| **Kubernetes** | The Cluster page draws a Kubernetes or K3s cluster: each app with its state, the names that lead to it, and one cable to every database or service it shares. Every name that answers gets an uptime check, a Home card and its certificate's end date. |
| **Racks and floor plans** | Draw your 19″ or 10″ racks, the media box in your wall and DIN rails, mount hardware on both sides and on shelves, and patch cables through patch panels, to devices outside the rack too. Place access points and wall jacks on a floor plan, trace a jack to its switch port and estimate Wi-Fi coverage. |
| **Web apps and network** | Domains, reverse proxies and certificates, IP addresses (discovered and written down yourself) and VLANs, and what the internet can reach, where you accept what is meant to be open. The port map exports to PDF or CSV, the device list to CSV or Markdown. |
| **Hand edits** | Add a dumb switch, a cable or a Wi-Fi connection discovery can't see, and give any device your own name. Discovered data never overwrites what you entered. |

![The Cluster page: the names that lead to each app, the apps with their state, and the databases and services they share](docs/screenshots/cluster.png)

**Watch**

| | |
|---|---|
| **Changes** | Every scan is compared with the last one: devices new or gone, guests started or stopped, links up, down or moved, IPs changed. |
| **Service checks** | Finds HTTP(S) and TCP services on running VMs, containers and apps and checks them, with uptime and response times. One setting (`services.checks: false`) turns all of it off. |
| **Health, backups, power** | Disks, pools and storage, and when they will be full; what has no backup and what failed, also for your own backup scripts, and a reminder to try a restore; UPS state and power draw. Something that is meant to be so? Say *Fine as it is* or *Fine when it's off*, and it stops counting as a problem. |
| **Updates and configs** | What's outdated and known CVEs, also for the apps in your containers and VMs, each with the steps to update that very thing; every version of switch, router and guest configs, secrets masked, with side-by-side diffs. |
| **Alerts and logs** | One message per root cause through ntfy, Telegram, Discord, Slack, email, webhooks and others (shoutrrr), and WeCom, Feishu and DingTalk group robots. When a host goes down you get "pve-01 unreachable", not one message for each of its 30 services. A switch for everything it can tell you about, by category, says what you get and where. Acknowledge what you know about, or be reminded until it's solved. Logs from your sources and syslog in one place. |
| **Media stack** | Optional: the route from Seerr (or Tofa's own requests) through Sonarr/Radarr (or [HolyArrs](https://github.com/HolyArrs/HolyArrs), which is all three), the download client and FileFlows to Plex, Emby, Jellyfin or Tofa, music through Lidarr to Navidrome, and books through Chaptarr to Audiobookshelf, drawn live. Every request is followed through it and grouped by what it waits for, with the reason and a link to where you fix it. |

![The Media page: the route a request takes, app by app, and the requests that need a hand](docs/screenshots/media.png)

**Write it down**

| | |
|---|---|
| **Notes and recovery** | Notes and runbooks that link to each other, to devices and to services, with *linked from* lists, review dates that flag stale ones, and an export as plain Markdown files; what goes down with a device; a printable disaster-recovery document. |
| **Assets and labels** | Purchases, warranties and where credentials are kept; QR labels for devices, cables and ports. |
| **Showcase** | Pictures of any tab as it really looks, with names and addresses replaced, and public read-only links you can revoke. |

**Connect it**

| | |
|---|---|
| **API tokens** | Read-only keys for dashboards and scripts, each limited to what it's for, revocable. `/api/summary` gives the lab in a dozen counts, with a ready gethomepage widget. *Connect a program* gives you the finished configuration for Homepage, Prometheus, Home Assistant, Uptime Kuma, Telegraf or Zabbix. |
| **View-only users** | A login for family, a wall tablet or a colleague: every page about the lab, nothing to change, and notes, logs and config backups stay closed. Also by group behind Authelia or authentik. |
| **Sign in with another app** | Pocket ID, authentik, Authelia or anything with OpenID Connect, next to the name and password. New people only look until you say otherwise. |
| **Prometheus and Home Assistant** | `/metrics` for Prometheus (a Grafana dashboard is included), and a Home Assistant `rest:` configuration shown in Settings. |
| **AI assistants (MCP)** | A read-only MCP server: ask Claude or another assistant what changed this week, why a service is down or where a device is plugged in. It answers from the same data the pages show, and can't change anything. |

Every page also works on a phone.

## Sources

All read-only. **Rackward changes nothing unless you turn actions on**: Wake-on-LAN, guest power,
restarts and the like are off until `config.yaml` enables them, each with its own credential
([setup guide §14h](docs/setup-guide.md#14h-actions-optional-off-by-default)).

| | |
|---|---|
| **Tried on real ones** | **Network:** UniFi, EdgeRouter (EdgeOS 3), MikroTik RouterOS and SwitchOS, TP-Link Easy Smart (TL-SG108E and TL-SG108PE, hardware V3), Linksys Velop, OpenWrt, Centec, other devices over SNMP v1, v2c and v3 · **Servers:** Proxmox VE, VMware ESXi 6.7 and 8.0 over SNMP, Linux machines (node_exporter, `lldpd`) · **Containers:** Docker, Podman, Portainer, Komodo, Arcane, Dockhand, Kubernetes and K3s · **Storage:** TrueNAS, UniFi NAS · **Names and access:** Pi-hole, AdGuard Home, Technitium, Kea, TelltaleDNS, Nginx Proxy Manager, Traefik, Caddy, Cloudflare Tunnel, Pangolin, Headscale, NetBird (your own server), CrowdSec · **Backups:** Proxmox Backup Server, Duplicati, Kopia, Backrest, UrBackup, Zerobyte, Healthchecks (your own server), restic, Borg · **Power and logs:** APC UPS over SNMP, NUT, syslog |
| **Tried in part** | Synology and Redfish on HPE iLO 4 (people use them, and what they reported is fixed), QNAP (one TS-864eU), TP-Link Omada (a controller without devices), CUPS printers (one USB printer), FortiSwitch and Cisco switches, wireless controllers and access points (recordings of real ones) |
| **Not tried on a real one yet** | Unraid, HP iLO 3, HP P2000 / MSA disk arrays, IBM Storwize, OPNsense, pfSense, FRITZ!Box, smart plugs (Shelly, Tasmota), PDUs, Redfish on other servers, such as iDRAC. Written from the makers' documentation |

**Do you have something from the last two rows?** Tell us how it goes, in *#testers* on [Discord](https://discord.gg/JwuEU7hmTB) or in an issue. That helps more than
anything else.

Some features of a source are newer than its last try on a real one. What exactly was tried is in the [setup guide's verification table](docs/setup-guide.md).

## Screenshots

All from the built-in demo, but the Cluster page above: that is a made-up cluster.

| Home, editing | Device page |
|---|---|
| ![Home in edit mode: every card, group and info item can be dragged, changed or removed](docs/screenshots/home-edit.png) | ![A switch's front panel and every port's link](docs/screenshots/device.png) |
| **Services** | **Updates** |
| ![Discovered services, uptime and the last 24 hours](docs/screenshots/services.png) | ![What needs updating, with the steps to update the Proxmox host](docs/screenshots/updates.png) |
| **Alerts** | **Racks** |
| ![Incidents grouped by root cause](docs/screenshots/alerts.png) | ![A rack with a server selected, and its cables, power and what runs on it beside it](docs/screenshots/racks.png) |

## Updating

Rackward never updates by itself. It asks once, in the app, whether to tell you about new releases. Say yes, and a banner appears when there
is one. The steps for your installation are in the app too, under **About → How to update**. Your config, secrets and data are kept, and if a new
version doesn't start, the one before is put back by itself.

**Installed with the installer,** on that machine as root:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
```

**Installed with the Proxmox script:** in the Proxmox host's shell, find the container's number, go into it (100 here), and run the
installer there:

```sh
pct list
pct enter 100
apt-get update && apt-get install -y curl && curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
exit
```

**With Docker Compose,** in the folder of your `compose.yaml`:

```sh
docker compose pull && docker compose up -d
```

**With a button from now on:** *About → How to update* shows how to turn it on. After that, an admin can press **Update** in the banner.

Docker without Compose, going back to an older version, a particular version, and what happens when an update fails:
[docs/updating.md](docs/updating.md).

## Build from source

Needs Go (see `go.mod`) and Node 22 with npm.

```sh
make build        # web UI + one static binary: ./rackward
make test         # go test ./...
make lint         # golangci-lint
make demo         # build, then serve the fake lab
make dist         # release files in dist/: binaries for amd64 + arm64, scripts, SHA256SUMS
```

`./rackward help` lists the commands: `serve`, `probe` (one collector's view as JSON), `links`
(the cable table), `cycle`, `events`, `checks`, `alerts`, `media`, `dr` (the recovery document),
`check-config`, `hash-password`, `reset-login`, `rollback`, `container` (what the container image runs), `catalog`, `mcp` (connects an MCP client that speaks only
stdio), `version`, `licenses`.

## Join the chat

Ask questions, report a problem, and say what you'd like Rackward to do next, wherever you prefer:

- [**Rackward on Discord**](https://discord.gg/JwuEU7hmTB): a help forum, a place to show your setup, and a channel for trying new
  things on your own gear.
- [**Rackward on Telegram**](https://t.me/+BjS_6yiBFb45Yjhh): one group chat.

When you write, it helps to say:

1. **What you'd like it to do**, or what's missing or annoying today.
2. **What gear you run** (router, switches, hypervisor, NAS, UPS), so we know which sources matter most.
3. **Your version** (the *About* page) and what you expected to happen, if something went wrong.

## Documentation

| | |
|---|---|
| [docs/installing.md](docs/installing.md) | The installer's options, Docker in detail, checking a download, your own build |
| [docs/updating.md](docs/updating.md) | Every way to update, going back, when an update fails |
| [docs/setup-guide.md](docs/setup-guide.md) | Connecting each source: read-only access, verifying it, config, troubleshooting |
| [config.example.yaml](config.example.yaml) | Every setting, with defaults |
| [docs/widgets.md](docs/widgets.md) | Every Home widget: the apps, the sign-in each needs, its fields |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to work on Rackward, including how to add a collector |
| [RACKWARD_BUILD_PLAN.md](RACKWARD_BUILD_PLAN.md) | The design and the milestone plan |
| [docs/decisions/](docs/decisions/) | Decision records |
| [CHANGELOG.md](CHANGELOG.md) | What each release changes |
| [SECURITY.md](SECURITY.md) | Reporting a vulnerability, and what to protect |

## License

[GNU Affero General Public License v3.0](LICENSE). You can run, change and share Rackward freely;
if you offer a modified version to others over a network, you must offer them its source too.

The software built into Rackward keeps its own licenses: see
[THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt), or run `rackward licenses`.
Home's widgets are ported from [Homepage](https://github.com/gethomepage/homepage) (GPL-3.0) and its app icons
come from [dashboard-icons](https://github.com/homarr-labs/dashboard-icons) (Apache-2.0): see
[THIRD_PARTY.md](THIRD_PARTY.md).

# Rackward

[![ci](https://github.com/Bestbow35/rackward/actions/workflows/ci.yml/badge.svg)](https://github.com/Bestbow35/rackward/actions/workflows/ci.yml)
[![License: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

> Keeps watch over your rack, and charts every port in it.

[![Join the Rackward chat on Telegram](https://img.shields.io/badge/Telegram-join%20the%20chat-26a5e4?logo=telegram&logoColor=white)](https://t.me/+BjS_6yiBFb45Yjhh)
&nbsp;Questions, problems and ideas are welcome.

Self-hosted homelab discovery. Rackward reads your router, switches, access points, hypervisors and NAS
through their own read-only APIs, draws the physical topology down to the switch port, records
every change, checks every service it finds, watches disks, backups and updates, and sends one alert per
root cause when something breaks. Its **Home** page is a start page for the whole lab: every web app it found, with live
numbers from 193 apps' widgets, arranged by dragging and set up in the browser.

One Go binary with the web UI built in. It installs natively under systemd, on any Linux host or in a
Proxmox LXC, or runs as a [container](#with-docker).

[Download the latest release](https://github.com/Bestbow35/rackward/releases/latest), or see [Install](#install).

![The map with a switch open: its cables and its way to the router lit up, what runs on the server, the NAS's pools, and the switch's live front panel](docs/screenshots/map.png)

## Try it in one command

```sh
make build && ./rackward serve --demo        # or: ./rackward --demo
```

Then open <http://127.0.0.1:8080>. The demo runs a **built-in fake lab** (a gateway, four switches and a 10G
aggregation switch, three Wi-Fi access points, a Proxmox host with 23 guests running a typical self-hosted stack, a
12-disk NAS, a UPS, cameras and 25 clients) through the real pipeline. It needs no configuration and no login, and it contacts nothing on your network. A
15-minute script repeats so there's always something to watch: a web app fails and recovers, a VM
starts and stops, a NAS disk drops out of its pool, and a switch loses power. The database is a
temporary one, deleted on exit (`-data DIR` keeps it, `-listen ADDR` changes the address).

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

![Home with a background image, frosted cards, live widgets and the info strip](docs/screenshots/home.png)

**Find and map**

| | |
|---|---|
| **Topology** | Merges what every source sees (LLDP, LACP, MAC tables) into one device per real thing and one link per cable, each with its evidence and a confidence. Bonds, LAGs, guests on hosts, clients behind unmanaged switches. |
| **Map** | Drag devices and they snap into line (press **Select**, or Shift-drag a box, to move or line up several at once; an access point can keep its Wi-Fi devices as a Wi-Fi group, so devices that join or roam there fall into place); point at a cable to see both ports, or click it for its VLANs and how it was found. Step through what is down, see what would go down with a device, or follow a VLAN. Undo any move. More than 8 clients on one switch fold into one card. Routers and switches are drawn as their real front, with each cable plugged into its port; server cards list what runs on them, NAS cards their pools and drives; fold the lists or drag a card to any size. |
| **Front panels** | Each switch and router drawn port by port, in its real colour and shape, with link, activity and PoE lights that blink (embedded NetBox device-type library plus verified layout hints). Click a port to see what's plugged into it. About 160 exact models of common gear are drawn front and back from photos and manuals, and you can describe your own. |
| **Kubernetes** | The Cluster page draws a Kubernetes or K3s cluster: each app with its state, the names that lead to it, and one cable to every database or service it shares. Every name that answers gets an uptime check, a Home card and its certificate's end date. |
| **Racks and floor plans** | Draw your 19″ or 10″ racks, mount hardware on both sides and on shelves, and patch cables through patch panels, to devices outside the rack too. Place access points and wall jacks on a floor plan, trace a jack to its switch port and estimate Wi-Fi coverage. |
| **Web apps and network** | Domains, reverse proxies and certificates, IP addresses and VLANs, and what the internet can reach, where you accept what is meant to be open. The port map exports to PDF or CSV, the device list to CSV or Markdown. |
| **Hand edits** | Add a dumb switch, a cable or a Wi-Fi connection discovery can't see, and give any device your own name. Discovered data never overwrites what you entered. |

![The Cluster page: the names that lead to each app, the apps with their state, and the databases and services they share](docs/screenshots/cluster.png)

**Watch**

| | |
|---|---|
| **Changes** | Every scan is compared with the last one: devices new or gone, guests started or stopped, links up, down or moved, IPs changed. |
| **Service checks** | Finds HTTP(S) and TCP services on running VMs, containers and apps and checks them, with uptime and response times. One setting (`services.checks: false`) turns all of it off. |
| **Health, backups, power** | Disks, pools and storage, and when they will be full; what has no backup and what failed; UPS state and power draw. |
| **Updates and configs** | What's outdated and known CVEs, also for the apps in your containers and VMs; every version of switch, router and guest configs, secrets masked, with side-by-side diffs. |
| **Alerts and logs** | One message per root cause through ntfy, Telegram, Discord, Slack, email, webhooks and others (shoutrrr). When a host goes down you get "pve-01 unreachable", not one message for each of its 30 services. A switch for everything it can tell you about, by category, says what you get and where. Logs from your sources and syslog in one place. |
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
| **Run against real hardware** | UniFi Network, EdgeRouter (EdgeOS 3), MikroTik SwitchOS, MikroTik RouterOS, Linksys Velop, Proxmox VE, TrueNAS, UniFi NAS (UNAS), OpenWrt, SNMP v1/v2c, SNMP v3 (SHA1/AES128), VMware ESXi 6.7 and 8.0 over SNMP, Linux servers running `lldpd`, TelltaleDNS, an APC UPS over SNMP, NUT, Docker, Traefik, Proxmox Backup Server, Nginx Proxy Manager, Cloudflare Tunnel, Headscale, NetBird (your own server), syslog |
| **Written from the vendor's documentation, not yet run live** | SNMP v3's other protocols, Cisco switches, wireless controllers and access points (checked against recordings of real ones), TP-Link Omada, Unraid, Synology, QNAP, OPNsense, pfSense, FRITZ!Box, Portainer, Komodo, Arcane and Dockhand, Pangolin, Kubernetes, Pi-hole, AdGuard Home, Technitium, Kea, Caddy, plain Linux hosts (node_exporter: read on its makers' public demo), Duplicati, Kopia, Backrest, UrBackup, restic and Borg status files, smart plugs, Redfish |
| **Run against real hardware** | UniFi Network, EdgeRouter (EdgeOS 3), MikroTik SwitchOS, MikroTik RouterOS, TP-Link Easy Smart (TL-SG108E and TL-SG108PE, hardware V3), Linksys Velop, Proxmox VE, TrueNAS, UniFi NAS (UNAS), OpenWrt, SNMP v1/v2c, SNMP v3 (SHA1/AES128), VMware ESXi 6.7 and 8.0 over SNMP, Linux servers running `lldpd`, TelltaleDNS, an APC UPS over SNMP, NUT, Docker, Traefik, Proxmox Backup Server, Nginx Proxy Manager, Cloudflare Tunnel, Headscale, NetBird (your own server), syslog |
| **Written from the vendor's documentation, not yet run live** | SNMP v3's other protocols, Cisco switches, wireless controllers and access points (checked against recordings of real ones), TP-Link Omada, Unraid, Synology, OPNsense, pfSense, FRITZ!Box, Portainer, Komodo, Arcane and Dockhand, Pangolin, Kubernetes, Pi-hole, AdGuard Home, Technitium, Kea, Caddy, plain Linux hosts (node_exporter: read on its makers' public demo), Duplicati, Kopia, Backrest, UrBackup, restic and Borg status files, smart plugs, Redfish |

Some features of a tested source are newer than its last live run (TrueNAS apps, for one). The exact state of
each is in the [setup guide's verification table](docs/setup-guide.md).

## Screenshots

All from the built-in demo, but the Cluster page above: that is a made-up cluster.

| Home, editing | Device page |
|---|---|
| ![Home in edit mode: the page settings drawer, background and card settings applied as they change](docs/screenshots/home-edit.png) | ![A switch's front panel and every port's link](docs/screenshots/device.png) |
| **Services** | **Health** |
| ![Discovered services, uptime and the last 24 hours](docs/screenshots/services.png) | ![Pools, disks, storages and backups](docs/screenshots/health.png) |
| **Alerts** | **Racks** |
| ![Incidents grouped by root cause](docs/screenshots/alerts.png) | ![A rack with a server selected: its cables lit up, its health, power and guests beside it](docs/screenshots/racks.png) |

## Install

### From a release
On any systemd Linux host (Debian, Ubuntu, …), as root:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
```

On Proxmox VE, in the host's shell, to make a new container with Rackward in it:

```sh
bash -c "$(curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/proxmox-lxc.sh)"
```

Releases come with static binaries for linux/amd64 and linux/arm64 and a `SHA256SUMS` file, which
the installer checks, plus the license files. From v1.19.0 GitHub also signs who built them:
`gh attestation verify rackward-linux-amd64 --repo Bestbow35/rackward`.

The installer puts in `/usr/local/bin/rackward`, a `rackward` system user, `/etc/rackward/config.yaml`
(sources and settings), `/etc/rackward/rackward.env` (secrets) and the
[systemd unit](deploy/rackward.service), whose data lives in `/var/lib/rackward`. Running it again
upgrades the binary and keeps your config and data. `--uninstall` removes it.

The Proxmox script creates an unprivileged Debian container (1 core, 512 MB, 4 GB, DHCP on `vmbr0`, nesting on,
starts on boot). Options: `--id`, `--storage`, `--bridge`, `--vlan`,
`--ip 10.0.0.50/24 --gw 10.0.0.1`, `--memory`, `--config FILE --env FILE` (start with your own config and
secrets) and more; see `--help`.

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

- **Data** (database, `secret.key`) is in the volume. A folder of your own instead of a volume must belong to user 65532.
- **Your own `config.yaml`:** add `-v /path/to/config.yaml:/etc/rackward/config.yaml:ro`; user 65532 must be able to read it.
  Secrets it refers to go in with `--env-file`. `storage.path` in it is ignored: the database stays in the volume.
- **Ping checks** say "ICMP not permitted"? With `--network host` the host has to allow them, and `--cap-add NET_RAW` doesn't help. On the host,
  as root: `sysctl -w net.ipv4.ping_group_range="0 2147483647"` (in a file in `/etc/sysctl.d/` to keep it). Many distributions already do.
- **Commands** run as `docker exec rackward rackward check-config`.

### From a checkout
To run what you built yourself (see [Build from source](#build-from-source)):

```sh
make build && sudo bash deploy/install.sh --binary ./rackward   # this host
bash deploy/proxmox-lxc.sh --binary ./rackward                  # on a Proxmox host, with deploy/ copied there
```

### Then
1. Open the printed address and create your admin account (the first visitor does, so do it right away).
2. On the **Sources** page, pick what you have and add it with a read-only account; each form has its steps beside it. Credentials are stored
   encrypted. [docs/setup-guide.md](docs/setup-guide.md) shows how to create the read-only access
   on each system and how to check that it can't change anything.
3. The map fills in on the next scan (every 5 minutes, or press **Scan now**).

Sources and alert targets can also be written in `config.yaml`; [config.example.yaml](config.example.yaml)
documents every setting.

## Updating

Rackward never updates by itself. It asks once, in the app, whether to tell you about new releases; say yes and a
banner appears on every page when there is one, and your alert targets get a message. The same steps as below are
in the app, under **About → How to update**.

**With a button** (installed with the installer or the Proxmox script): run this once, as root on the machine or in
the container Rackward runs in. It updates Rackward, and from then on the banner has an **Update** button:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash -s -- --allow-upgrades
```

Any admin can then install a newer official release, and nothing else; view-only users can't. To turn it off, run it with
`--no-allow-upgrades` instead.

**Installed with the installer** (a Linux host or LXC): on the machine Rackward runs on, as root:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
```

`curl: command not found`? Run `apt-get update && apt-get install -y curl` first.

**Installed with the Proxmox script:** in the Proxmox host's shell, find the container's number and go into it
(100 here), then run the installer inside it:

```sh
pct list
pct enter 100
apt-get update && apt-get install -y curl && curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
exit
```

**Running in Docker:** with Compose, in the folder of your `compose.yaml`:

```sh
docker compose pull && docker compose up -d
```

Without it, get the new image, then make the container again with the options you made it with:

```sh
docker pull ghcr.io/bestbow35/rackward:latest
docker stop rackward && docker rm rackward
docker run -d --name rackward --restart unless-stopped --network host \
  -v rackward-data:/var/lib/rackward ghcr.io/bestbow35/rackward:latest
```

The volume keeps your data.

**With a button in Docker:** add this to `rackward` in your `compose.yaml` and run `docker compose up -d` (without Compose: `-e RACKWARD_CONTAINER_UPDATES=true`):

```yaml
    environment:
      RACKWARD_CONTAINER_UPDATES: "true"
```

From then on any admin can install a newer official release with the **Update** button; view-only users can't. Rackward downloads it into the volume, checks it and
restarts on it, in the same container and without access to Docker. Docker keeps showing the image's version; **About** shows both. When you get another
image, that image's version runs. It is still worth getting one now and then: it has newer certificates and time zones too.

**Built from source:** in your checkout:

```sh
git pull && make build && sudo bash deploy/install.sh --binary ./rackward
```

**What an update does.** Your config, secrets and data are kept. The version that ran is kept too, the database is
copied before the new version changes it, and if the new version doesn't start the previous one
is put back by itself.

In Docker that works the same way, with the last version that worked kept in the volume (about 40 MB) and 5 minutes to start. The
app then says on every page which version failed, and `docker logs rackward` says why. The next release is tried by itself; to try the
failed one again: `docker exec rackward rackward container retry && docker restart rackward`. Nothing is put back when the cause isn't the new
version: a port in use, or a config the version before refuses too. If the volume forbids running programs (`noexec`), no version can be kept: the About page says so.

**Check it worked:** the app's **About** page shows the new version, or `rackward version` on the host (`docker exec rackward rackward version`
says which image you have).

**Go back in Docker:** use the older version's number in place of `latest`, for example `ghcr.io/bestbow35/rackward:v1.25.0` (the first with an
image), and make the container again. If the newer version had changed the database, the older one stops and its log says so. Then stop
Rackward, put the copy from before the update back (anything recorded since is lost there), and start the older version again:

```sh
docker stop rackward
docker run --rm -v rackward-data:/var/lib/rackward ghcr.io/bestbow35/rackward:latest container restore -yes
```

Updated with the button? `docker exec rackward rackward container image && docker restart rackward` goes back to the image's own version. If that one says that it can't
read the database, do the two steps above and start it again.

**Go back** without Docker: as root on the host (it asks first; anything recorded since the update is lost):

```sh
rackward rollback -config /etc/rackward/config.yaml
```

On v1.2.0 and earlier, if your `config.yaml` uses `${RACKWARD_…}` secrets, load them first:
`set -a; . /etc/rackward/rackward.env; set +a`

**A particular release:** add `-s -- --version v1.2.0` after `bash` in the installer command; in Docker, use its number in place of `latest`.

On **v1.1.0 or earlier** the app doesn't ask about updates: tick *Tell me when a new Rackward is released* on its
About page, or on GitHub choose **Watch → Custom → Releases** for this repository.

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

[**Rackward on Telegram**](https://t.me/+BjS_6yiBFb45Yjhh) is where to ask questions, report a problem, and say what
you'd like Rackward to do next.

When you write, it helps to say:

1. **What you'd like it to do**, or what's missing or annoying today.
2. **What gear you run** (router, switches, hypervisor, NAS, UPS), so we know which sources matter most.
3. **Your version** (the *About* page) and what you expected to happen, if something went wrong.

## Documentation

| | |
|---|---|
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

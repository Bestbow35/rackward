# 0156: Plain Linux hosts, and what every machine uses now

**Status:** accepted, 2026-12-27 (owner)

## Context
A Linux machine that isn't a Proxmox host, a NAS or a Docker host was seen from the network only: no disks, no temperatures, no waiting updates. And Proxmox sends the processor, memory
and running time of every guest in an answer we already fetch, which we dropped (a wish in issue 1).

## Decision
- **A `node_exporter` source,** one entry per host. No agent of our own: Debian packages node_exporter, and its companion package adds SMART, waiting updates and "restart needed".
  It has no other call than `GET /metrics`.
- **The processor takes two readings** two seconds apart, because node_exporter counts since the start. The collector keeps no state between scans.
- **Usage is a reading of its own** (`model.Usage`): now only, no history and no graphs, no alerts on load. It comes from answers that are fetched anyway: Proxmox (nodes and guests),
  node_exporter, MikroTik, UniFi devices. TrueNAS gives its size and running time, not what is in use.
- **Its records yield.** node_exporter describes the operating system. Where a source that manages the device says something itself (a Proxmox host's disks, pools, updates, a guest's
  name and network card), that counts, also in the scans in which that source's health isn't due.
- **For a VM the system's own figures come first,** because its host counts the VM's cache as used. **For a container it is the other way round:** inside, it is told its host's
  processor, load and running time. A container's temperatures, disks, arrays and maker are its host's and are left out.
- **"Restart needed" is a health item** of its own kind, a warning. Its alert is a separate choice, off by default.
- **No serial number** is taken over: a container shows its host's, and two devices would become one.
- **Temperatures:** the processor and NVMe drives only. A board's other sensors are often not connected.
- **Shares and a pool's datasets:** a share belongs to the machine that shares it, and a pool counts once.

## Consequences
- Migration `00080_usage.sql`, no new dependency.
- Docker containers have no usage: it takes one slow call per container. OpenWrt and pfSense would need a new permission on the device, so they have none either.
- Beszel, Glances, Scrutiny and Netdata as a way in are for a later version.

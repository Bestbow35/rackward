# 0063 — The demo is shaped like a real homelab
Status: accepted
Date: 2026-12-06
Amends: 0018 (the demo lab)

## Context
The demo (`rackward serve --demo`, 0018) is how most people see Rackward before installing it. It started as a
small made-up lab: one AP, a desk switch, eight guests and a four-disk NAS. That shows every feature, but it looks
small next to what Rackward is built for and finds in a real lab: several switches and APs, a bonded 10G core, a
rack server with a dozen apps, a big NAS, cameras and a house full of clients. The owner asked for the demo to look
like a real lab, so that people get a true picture without running the app.

## Decision
**The demo has the shape of a real homelab, with every identifier invented.** The project's own lab is the model for
its shape: kinds and models of hardware, how it's cabled, the sort of apps it runs. Nothing that identifies anyone is
used, and nothing is read or copied from `lab/`.
- Network: a UDM-SE gateway; a 24-port PoE core switch with cameras and a door hub on PoE, the printer, a lounge port
  with an unmanaged switch behind it, a USW-Lite-16-PoE access switch in the living room (with a U6-Enterprise AP), a
  Flex Mini on the desk and two U7-Lite APs; a CRS317 10G aggregation switch with both servers bonded on it, a
  10G workstation and its uplink. Three APs with 2.4, 5 and 6 GHz radios, 13 Wi-Fi clients.
- Servers: an HPE ProLiant-class Proxmox host (bond on its 10G card) with 23 guests: DNS, reverse proxy, a media server with
  its request, indexer and download apps, monitoring, photos, budgeting, Home Assistant, a router VM, a transcoder
  and generic VMs (`web-01`, `bot-01`, `bot-02`) where a real lab has the owner's own projects. An R740xd2-class
  TrueNAS: two 6-disk RAID-Z2 vdevs of 16 TB disks, an apps mirror, a mirrored boot pool.
- The 10G workstation is only in the aggregation switch's MAC table, as in a real lab where the PC runs no LLDP.
- Names stay generic (`sw-core-01`, `pve-01`, `cam-door-01`); open-source app names are used as is (they identify
  nobody). Addresses stay in `10.10.0.0/16`, MACs `02:00:00:…`, serials `DEMO…`.
- The aggregation switch stays RouterOS-like (LLDP and a configuration file to diff), though a real one may run
  SwitchOS: the demo shows what Rackward does with the richer source.
- Every scripted problem stays (0018 and later): the same devices fail in the same order, so the event tour and the
  tests that walk it keep their meaning.

## Consequences
- Bigger numbers everywhere: 13 infrastructure devices, 25 clients, 30 guests, 21 links. The demo's metrics cap
  (M28) goes from 250 to 350 series.
- The README screenshots were taken of the old demo; retake them when convenient.
- Old demo databases (`testdata/store/synthetic-releases/`) still upgrade: they are history, not compared with
  today's demo.

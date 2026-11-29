# Lab prerequisites — preparing a real lab for development (plan §13)

This is for **developing and testing Rackward** against a real network: the M1 gate,
recording fixtures, checking each milestone's "Done when". End users only need
[`setup-guide.md`](setup-guide.md).

Everything lab-specific stays in local, gitignored files (see [§3](#3-local-files)).
Nothing real (addresses, names, MACs, serials) ever goes into a committed file.

---

## 1. Source access — per milestone

Set up each source with the [setup guide](setup-guide.md). Every source needs its
"read-only proof" step passing, not just a working login.

| Needed by | Source | Guide |
|---|---|---|
| M1 | Reachability from the dev box to every management IP | [§1](setup-guide.md#1-before-you-start) |
| M1 | Proxmox VE token | [§2](setup-guide.md#2-proxmox-ve) |
| M1 | UniFi view-only account | [§3](setup-guide.md#3-unifi-network) |
| M1 | MikroTik: RouterOS user **or** SwitchOS password + Allow From | [§4](setup-guide.md#4-mikrotik--routeros) / [§5](setup-guide.md#5-mikrotik--switchos) |
| M1 | `lldpd` on every physical server | [§7](setup-guide.md#7-linux-servers--lldpd) |
| M5 | Docker hosts (optional) | [§8](setup-guide.md#8-docker-hosts-optional) |
| M7 | TrueNAS API key | [§6](setup-guide.md#6-truenas) |
| M8 | SNMP on at least one switch | [§9](setup-guide.md#9-generic-snmp-devices) |

Checklist:
- [ ] Every M1 source passes its *Verify* and *read-only proof* steps
- [ ] `lldpd` running on every server; `lldpcli show neighbors` shows no self-neighbors
- [x] For a dual-boot MikroTik: decide which OS the gate runs on. Dev lab: **SwitchOS**
      (inferred links, bond-level LAGs). RouterOS is optional (decisions 0004, 0007)
- [ ] `make dev` starts with only expected warnings (`insecure`, SwitchOS plain HTTP)

## 2. The answer key — `lab/expected-topology.yaml`

The M1 gate grades `rackward links` against an independent list of every cable in the
lab. The app **never** reads this file at runtime. It is only the test's answer key.

1. Copy [`lab/expected-topology.example.yaml`](../lab/expected-topology.example.yaml) to
   `lab/expected-topology.yaml`.
2. List the infrastructure devices (switches, routers, APs, servers, NAS) and every cable
   between them, both ends, with port names **as each device reports them**. Ordinary
   wired clients are optional.
3. List the guests (VMs, LXCs) and their host. The hypervisor is authoritative for those.
4. For each cable, set `verified: true` and **how**, in `verified_by`:

| `verified_by` | Meaning | How to get it |
|---|---|---|
| `rack` | checked physically | follow the cable |
| `lldp-both` | both devices independently report each other via LLDP, ports matching | UniFi `stat/device` → `lldp_table` on both devices |
| `lacp` | a host's LACP partner data names the switch port | `awk` one-liner on the host ([guide §10](setup-guide.md#10-bonds-and-lags)) |
| `host-fdb` | the host's only active NIC is the **only** MAC learned on that switch port | host: `ip -br link`; switch: MAC table (SwitchOS `!dhost.b`, RouterOS `/interface/bridge/host`) |

**Not enough on their own:** one-sided LLDP, a MAC seen on a port that has other MACs, and
port labels. Labels go stale: in the dev lab, a switch port labelled as the gateway uplink
was actually cabled to a different switch.

A draft can be produced from the sources (and later from `rackward links` itself), but a
link only counts once it is verified by one of the methods above. Otherwise the app would
be grading itself.

- [ ] Every link `verified: true` with a `verified_by`
- [ ] Bonded links listed per member cable, with the bond names on both ends

## 3. Local files

All gitignored. Never copy them into committed files.

| File | Holds |
|---|---|
| `config.yaml` | the real config: real addresses, one entry per source |
| `lab/secrets.env` | `RACKWARD_*` secrets, mode 600. `make dev` loads it automatically |
| `lab/expected-topology.yaml` | the answer key (§2) |
| `lab/notes.md` | real lab facts: OS versions, serials, port maps, open questions |
| `testdata/<collector>/raw/` | unscrubbed API captures (recording fixtures) |

Before every commit:
```sh
git add -A --dry-run | sed 's/^add .\(.*\).$/\1/' | xargs grep -lE '<your real subnet, serials, names, MACs>' || echo clean
```

## 4. Recording fixtures

Each collector needs recorded API responses in `testdata/<collector>/`. Capture raw
responses into `testdata/<collector>/raw/` (gitignored), scrub them (M1 scrubber), and
review by eye. Some sources encode identifiers (SwitchOS hex strings and little-endian IPs),
so grep for real values in every encoding. Rules: [`testdata/README.md`](../testdata/README.md).

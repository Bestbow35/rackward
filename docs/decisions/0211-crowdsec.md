# 0211 — What CrowdSec blocks

Status: accepted
Date: 2027-01-01
Amends: 0032 (Exposure)

## Context
Exposure shows what the internet can reach, not who tried and is kept out. CrowdSec knows. The home card reads its
alert counts with a machine login, which may also write.

## Decision
- **A source of its own, `crowdsec`, with a bouncer's key.** It reads decisions and nothing else; CrowdSec refuses it every
  change. So it can't read alerts: which machine was attacked, and when, isn't shown.
- **Own decisions and blocks by hand are listed, blocklists are counted.** The lists hold tens of thousands of addresses
  and say nothing about this network. They are counted when health is due; the last count stays in between (`diff/blockers.go`).
- **The user's own come first.** A blocked address of a known device, of a private network, or the router's own WAN address
  is at the top of Exposure, with the commands to unblock and allow it. Rackward runs none of them.
- **Blocked addresses are not devices.** Strangers raise no events: on a server that is reachable they come and go all day.
- **An own address raises `own_blocked`, and `own_unblocked` once it is over** (notices, topic `own_blocked`). Also at the first
  read: it is a problem, not inventory. `diff` decides what is the user's (`BlockedOwner`) and keeps that while the block lasts, so a
  phone that leaves the Wi-Fi doesn't look let in. A longer block of the same address isn't told again.
- **The page says that CrowdSec only decides.** Whether a bouncer enforces it can't be read with this key, so it isn't claimed.
- At most 200 are kept of each source, private addresses first, then the newest.

## Consequences
- Migration 00099 (`blocker`). 00098 is promised to PR 149, which has to be released first or together with this.
- An own address that is only on a blocklist isn't noticed.

# 0096 — UniFi NAS as a source

Status: accepted
Date: 2026-12-20
Amends: 0046 (which NAS fill the Media page's storage)

## Context
A user asked for their UniFi NAS to be monitored like TrueNAS, the Media page included. Ubiquiti documents no API for
UniFi Drive. Its web app uses one, and several open-source projects read it and publish recorded answers. Nobody here has a
UniFi NAS.

## Decision
- **A source of its own, `unifi_drive`**, not part of `unifi`: the NAS is a separate UniFi OS console with its own
  accounts and no Network application.
- **Username and password only.** An API key reads pools and disks but not shared drives, which the Media page needs.
- **Shared drives are `StorageArea`s** under the path the NAS exports them at (`/var/nfs/shared/<name>`), so decision 0046's
  matching works unchanged.
- **Personal data is cut at fetch time:** the owner's account, public address and location in `/api/system`, and personal
  drives, named after people. A recording sent to us never holds them.
- **Nothing is assumed present**, since an update can change the API. Only `device-info` is required. Status words nobody
  has seen are a warning with the word itself, not an error and not "ok".
- **What isn't graded:** a target RAID level above the current one (a plan, not a fault), `healthScore` (only 5 = healthy is
  known), and a scrub's age without a schedule.

## Not done, and why
- **Backup tasks:** no full recorded answer to write a parser from.
- **Fans, throughput, CPU and memory:** other sources don't report them either.

## Consequences
- Not verified on real hardware. The first user with one: Test in the app, then `rackward probe unifi_drive -record <dir>`.
  The recording still holds serial numbers, MAC and IP addresses and shared drive names: it goes through the scrubber.
- The lowest role that can read shared drives is unknown; the guide says View Only and what to do if that isn't enough.

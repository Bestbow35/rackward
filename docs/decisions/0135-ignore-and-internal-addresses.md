# 0135 — Ignore, and no checks at a machine's internal addresses

Status: accepted
Date: 2026-12-26
Amends: 0011 (service discovery), 0033 (backups), 0034 (updates), 0035 (configs), 0129 (remove a card)

## Context
A new user reported four things on their first day: a high CVE on the newest Plex and a suggestion to leave Portainer's long-term line,
VMs without a backup on purpose shown as unprotected, SSH checks that failed at random and came back after being removed, and every app
of one Docker host listed again under each other one.

- Every Docker host has 172.17.0.1. Discovery tried it like any address, and from Rackward it leads to the machine Rackward runs on.
- NVD gives some CVEs a day as the fixed version ("before 2020-06-15"), which is higher than any 1.x.
- The newest image tag was the highest number, whatever line the maker recommends.

## Decision
- **No discovery at container and VM plumbing** (`checks.InternalIPs`, by `model.InternalInterface`). A container's own addresses are not judged
  by their network's name, which its owner chose. Services found there before are deleted after the next full pass; one that also answers on the network
  got its new address in that pass and keeps its history. A check edited by hand stays.
- **A removed service stays removed** (`service_removed`, by device and port). Discovery doesn't connect to that port any more. The Services page lists
  them with *Bring back*; checking the port by hand brings it back too. Removing the *card* of an app that is down keeps 0129's promise: it is found
  again when it answers (`?again=1`).
- **An image's newest version is what its `latest` tag is** (`latest-<variant>` or `<variant>` for a variant), found by digest. When what runs is
  `latest`, it is up to date. When `latest` isn't there, is older, or matches no version, the highest number counts, as before. At most 13 more requests per image and day,
  HEAD only.
- **A date is not a version**: such a CVE range counts only for versions that are dates themselves.
- **Plex's newest release** comes from the list behind its download page.
- **Ignore**, on Updates and Backups. An update is ignored until something newer (another version, a rebuilt image or another CVE) or always; a guest or dataset
  simply needs no backup. What is ignored counts nowhere, warns nowhere and raises no event; the pages list it under *Ignored* with *Show again*, and the recovery document says
  "not needed". Its status is still tracked, so showing it again is no news.
- **A config two sources read is kept once** (two nodes of one Proxmox cluster), from the first one for as long as that one sees the device.

## Consequences
- An app that only listens on Docker's internal bridge isn't found. Rackward couldn't tell whose it was.
- A Docker network with a name of its own (`com.docker.network.bridge.name`) isn't recognised as internal.
- *Always* also hides security holes. The button says so.
- A failed backup *job* still alerts when the guest in it is ignored: the job is what failed.

# 0140 — A VM that only its backup started, and a TLS port that wants a name

Status: accepted
Date: 2026-12-26
Amends: 0011 (service discovery), 0032 (exposure), 0065 (bundled icons)

## Context
A user who keeps test VMs switched off got "7 guests down" for exactly those VMs, and saw port 443 of their Nginx Proxy Manager called "plain HTTP: logins cross the
internet unencrypted".

- vzdump backs a switched-off VM up through QEMU: Proxmox starts it paused, copies its disks and stops it. Meanwhile `/cluster/resources` says `running`, so a scan
  during the backup raised `guest_started`, and the next one `guest_stopped`.
- Nginx Proxy Manager refuses a TLS handshake that names no site. Discovery then tried plain HTTP, got nginx's "400: the plain HTTP request was sent to HTTPS port",
  and took the port for HTTP.

## Decision
- **A VM in QEMU's `prelaunch` state is stopped**: its guest never ran. The Proxmox source reads each online node's own VM list (`/nodes/<node>/qemu`), and
  `/status/current` only for the VMs a backup holds. PVEAuditor may read both.
- **The node's list wins over the cluster's when it says "stopped".** The cluster's can be some seconds old, just long enough to show the VM running after its backup.
- Both reads are optional. Without them a VM is what the cluster says, as before.
- **A port that answers a handshake with a TLS alert is HTTPS**, whatever a source hinted. It keeps the check that works, the plain request it answers with 400.
- **Of an icon's two variants, the brighter one is for dark backgrounds.** The icon set has several the wrong way round; `make icons` compares them.

## Consequences
- A container that its backup stops (vzdump's *stop* mode) still counts as stopped: it really is down for that time.
- A port that wants a client certificate now also counts as HTTPS.

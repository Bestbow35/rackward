# 0099 — The folders a media app needs, with the commands

Status: accepted
Date: 2026-12-20
Amends: 0014 (media setup), 0097 (how to fix)

## Context
A new Lidarr container was set up by the guide and couldn't import anything: nothing said that its container also needs the
downloads folder. The guides covered keys only. The app itself says a folder is missing, never how to give it one.

## Decision
- **"Folders it needs"** is in an app's details on the Media page and in its setup form: what each kind of app has to read or write,
  whether it has it, and the steps.
- **The commands come from what is known:** the mount points in the container configs Rackward reads from Proxmox anyway (decision
  0035), and the folders the apps name. If another container has the folder, `pct set` is filled in with the same folder, the
  same path and the next free mount point. Media servers and Navidrome get it read-only.
- **Nothing is guessed.** A folder no app names yet gives steps with blanks. So does a VM or a machine outside Proxmox, because
  what is mounted inside isn't seen; a folder the app itself names counts as there.
- **It is opened by itself** when something is missing, read-only where the app has to write, at another path than the download
  client says, or when the app complains about a folder.
- **Never mounted over something else:** a path in use is said instead. A folder of another Proxmox host is checked first.
- **A library folder inside the downloads** isn't asked of the media servers when the library has a proper folder too.
- Rackward shows the commands and never runs them.

## Not done, and why
- **Alerts for a missing folder:** the app reports it in its own warnings already.
- **Mounts inside VMs:** they would need the guest agent to run commands.

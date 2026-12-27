# 0142 — Your own name for a device

Status: accepted
Date: 2026-12-26
Amends: 0017 (only devices added by hand could be edited), 0048 (how a reused guest ID is recognized)

## Context
A device is called what its source calls it. That name is often no use: a NUT server's UPS is "ups" on every system that names it so, a client has the
name its maker gave it, and two devices can have the same one. Renaming it at the source isn't always possible, or breaks what else reads it. The engine
could already lock a field against discovery (`manual_fields`, 0008), but nothing in the app used that for a discovered device.

## Decision
- **Any device can be renamed**: *Rename* on its page and in the map's side panel, `PUT /api/devices/{id}` `{"name": "…"}`. Up to 100 characters.
- **The name is an ordinary locked field**, so every page, alert, export and metric shows it without knowing about it.
- **The source's name is kept next to it** (`device.reported_name`), read again on every scan and shown on the device page.
- **An empty name goes back** to what the source says now, at once. So does typing the source's own name.
- **The old name still works** wherever something is found by name: search, `config.yaml` (services, alert rules, custom media apps, actions), a log's sender, a
  backup's host, MCP.
- **Where a name is a proof, only the source's counts.** Before a container or guest is restarted, the system that answers has to be the right one; the
  name you chose says nothing about that. A Proxmox guest that got a deleted one's ID is recognized by the source's names too.
- **Nothing is written to the device or its source.**
- A device added by hand can be renamed the same way; it has no other name to go back to.

## Not done, and why
- **Names in `config.yaml`**: a second place for the same thing, and it would need a rule for which one wins.
- **Other fields** (model, kind): the model has its own choice (0119); nobody asked for the rest.

## Consequences
- A metric's `device` label changes with the name, like it does when the source renames the device. The `id` label doesn't.
- Events already recorded keep the name they were written with.

**Added in v1.24.0:** the pull request's own build recorded the column as migration 72, which a release uses for the tables of 0141. An install that
ran it couldn't update (the column was there, the tables weren't). `adoptRenameBuild` in `internal/store/store.go` recognises that database (schema 72 with
`device.reported_name`), adds the tables and records 73 as done, after the usual copy. Test: `TestUpgradeFromTheRenameBuild`.

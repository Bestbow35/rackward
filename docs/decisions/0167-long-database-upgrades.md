# 0167 — Upgrades that take long, or are cut off
Status: accepted
Date: 2026-12-27
Amends: 0034 (safe upgrades: how long the installer waits, which copy is kept)

## Context
An update can skip any number of releases: the database is copied, then every migration it hasn't had runs in order. With the *Update* button (0164) more
people will make large jumps. Two things could go wrong:

- **The installer gave a new version a fixed number of tries (30)** and then put the old one back. A very large database on a slow disk can need longer, and
  then the update would fail every time with nothing wrong.
- **An update cut off between two migrations** (a power cut, a crash) goes on at the next start, but it first replaced the copy with the half-changed database.
  The version before can't use that one, so there was no way back. SQLite also doesn't force the copy onto the disk.

## Decision
- **The record of the copy says when the upgrade isn't finished** (`"unfinished": true` in `<db>.pre-upgrade.json`), from the copy until the last migration, or until
  the copy is put back. The old record is removed before a new copy is made, so a copy without a record is one still being made.
- **The installer doesn't count the time spent on the database**, up to 10 minutes and only while the same process is at it: one that ends and is started again
  counts as before. 10 minutes fits in the 15 the upgrade helper gets (0042).
- **An upgrade that goes on keeps the copy from before it**, when that copy has the schema the record says. Cut off before the first migration, the database is copied
  again: the version before may have used it since.
- The copy and its record are forced onto the disk before the first migration.

## Consequences
- An update that really hangs while changing the database is undone after 10 minutes instead of about 2.
- The container image (0150) still gives a new version 5 minutes for everything.

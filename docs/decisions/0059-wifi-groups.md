# 0059 — Wi-Fi groups on the map
Status: proposed (number reserved; the contributor's pull request replaces this file)
Date: 2026-12-05
Amends: 0045, 0053, 0054

## Context
A Wi-Fi device stands in a block under its access point (0045) and follows it when it roams (0054); Line up (0053) sets
picked devices out once, and the next device that joins, leaves or roams ignores that layout.

## Decision
Reserved for an external contribution: an access point can keep a *Wi-Fi group*, a saved grid its Wi-Fi devices are set
out in by name. Migration **`00042`** is reserved for its tables (`wifi_group`, `wifi_group_out`). The pull request
brings the full record.

## Consequences
- No other change takes migration `00042` or this number while the pull request is open.
- goose refuses a missing older migration once a newer one is applied, so if a release must ship another migration
  first, that one takes `00042` and Wi-Fi groups move to the next free number when the pull request goes up.

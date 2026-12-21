# internal/homeversion — what restoring a version of Home would change (decision 0105)

Home is saved as a version before each YAML apply, Homepage import, layout preset and "Arrange Home"; the store keeps
the last 20 (`store.SaveHomeVersion`, `RestoreHomeVersion`). This package is pure: `Changes(from, to, names)` compares
Home now (`from`) with a version (`to`), both `store.HomeSnapshot`, and says in words what a restore would change:
the page settings by key, then cards ("Link Wiki: comes back", "Sonarr: name, width"), uploaded icons, widgets ("The
Sonarr widget on Wiki: comes back, with its keys"), groups, bookmarks and the info strip, and each one's order.

It names things only: never an address, a widget's settings, a key or its sealed form (`TestChangesSayNoSecrets`).
`names` are the cards' names as Home shows them now, by key; a card Rackward found has no name stored unless the
user gave one. A card Rackward found without a stored row is as found, so its row and none compare by their columns.

Tests: `homeversion_test.go` (a table of snapshots and the words they give).

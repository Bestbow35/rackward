# Code and data from other projects

Rackward is licensed under the [GNU AGPL v3.0](LICENSE). Some of it comes from other projects, credited here. The
license texts of everything built into the binary are in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt)
(`make notices`, or `rackward licenses`).

## Homepage: the home widgets

- **Project:** [gethomepage/homepage](https://github.com/gethomepage/homepage), at `v2.9.1` (`HOMEPAGE_REF` in
  `internal/widgets/common.go` and `docs/dependencies.md`).
- **License:** GNU General Public License v3.0 (`internal/widgets/HOMEPAGE_LICENSE`). Section 13 of the GPL and
  the AGPL lets the two be used together; the whole is shipped under the AGPL (decision 0065).
- **What was taken:** each widget's knowledge (which endpoints to read, how to turn the answers into numbers, which
  fields it shows by default) from `src/widgets/<name>/`. No JavaScript is shipped: every widget is rewritten in Go,
  and only reads (each one's allow-list is tested).
- **Changed:** yes. Each ported file (`internal/widgets/w_*.go`) starts with a header naming the Homepage files it
  comes from, their license, and that it is a changed version.
- **Which widgets:** `testdata/widgets/upstream.txt` lists all 165 and the milestone each is ported in;
  [docs/widgets.md](docs/widgets.md) describes the ones ported so far.

## dashboard-icons: the app icons

- **Project:** [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons), at the commit in
  `ICONS_REF` (Makefile, `docs/dependencies.md`).
- **License:** Apache License 2.0 (`internal/icons/bundled/LICENSE`, embedded with the icons). The project has no
  NOTICE file.
- **What was taken:** one icon (and its variant for dark backgrounds, where there is one) for each app Rackward
  recognises, unchanged; `make icons` picks them. SVGs that fail Rackward's safety check or are over 256 KiB are
  bundled as the set's PNG instead.
- **Logos:** the logos belong to their owners and are used only to name their apps. Neither the set nor the owners
  endorse Rackward.

## NetBox devicetype-library: the port catalog

- **Project:** [netbox-community/devicetype-library](https://github.com/netbox-community/devicetype-library), at
  `CATALOG_REF`. **License:** CC0 1.0 (public domain). See decision 0003.

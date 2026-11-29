# faceplates — port-layout hints (plan §9, decisions 0003 + 0010)

Port counts/types come from the device (collector data), falling back to the
NetBox `devicetype-library` by model (embedded catalog). That library has no physical
**positions**, so these files add them: `faceplates/<vendor>/<model>.yaml`. They are
embedded in the binary (`embed.go`); the same format in `<data>/faceplates/` (or
`faceplates.dir`) overrides them without a rebuild (restart to load).

Fields: `model` (the catalog part number / SKU), `height_u`, `groups[]` with
- `type`: rj45 | sfp | sfp+ | sfp28 | qsfp | qsfp+ | qsfp28
- `count`, `rows` (default 1)
- `order`: `sequential` = 1..n left→right per row (default for 1 row); `odd-top` = 1,3,5… top row,
  2,4,6… below, column by column (default for 2+ rows)
- `start`: the printed number of the group's first port and the `{n}` in name patterns. Defaults to
  the port's **position**, which is its running place across all groups (1…N) and what collectors
  report as `port_index`. Set it when the device numbers a group separately (CRS317 `ether1` = position 17).
- `cluster`: ports per visual block (cages of 4; `cluster: 8` on 2 rows = blocks of 4 columns)
- `label`: shown instead of the number on a 1-port group (`ETH/BOOT`, `WAN`, `PoE IN`)
- `name_pattern` (how the device names the port, e.g. `ether{n}`); `name_pattern_<os>` overrides it
  per OS (`name_pattern_swos`). Ports are matched by name first, then by position. Where users can
  rename ports (SwOS), position decides.

No hint file → catalog ports + a vendor rule (`_rules.yaml`, each verified on ≥ 2 photos), else the
generic layout (2 rows if > 12 ports, odd on top). **These guesses are often wrong** and are shown as
*approximate* — ship a hint file for every model you can. A test checks every hint's port count
against the catalog.

## Sources
- NetBox `devicetype-library` (CC0, public): exact port **names, types, PoE, U height** per model.
- Its `elevation-images/*.front.png` show the physical layout — use them to *write and verify*
  hint files. Where NetBox has no image, the vendor's own product image works (Ubiquiti's public
  device catalog images and port diagrams were used for UDM-SE, Lite 16 PoE, Flex Mini). Never ship
  the images. Say in the file's header comment which picture you checked.
- "Export" on a device page produces a hint file from that device's current (or edited) layout.

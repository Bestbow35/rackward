# faceplates — port-layout hints (plan §9, decisions 0003 + 0010)

Port counts/types come from the device (collector data), falling back to the
NetBox `devicetype-library` by model (embedded catalog). That library has no physical
**positions**, so these files add them: `faceplates/<vendor>/<model>.yaml`. They are
embedded in the binary (`embed.go`); the same format in `<data>/faceplates/` (or
`faceplates.dir`) overrides them without a rebuild (restart to load).

Fields: `model` (the catalog part number / SKU), `height_u`, `groups[]` with
- `type`: rj45 | sfp | sfp+ | sfp28 | qsfp | qsfp+ | qsfp28 | console. A `console` group (decision 0083) is drawn
  like RJ45 but is for sockets that aren't network ports (serial console, USB): its positions aren't counted as
  ports, don't move the other groups' numbering or `port_index`, and get a port only by `ports[].interface` or name.
- `count`, `rows` (default 1)
- `order`: `sequential` = 1..n left→right per row (default for 1 row); `odd-top` = 1,3,5… top row,
  2,4,6… below, column by column (default for 2+ rows); `even-top` = 2,4,6… on top, 1,3,5… below (TP-Link)
- `start`: the printed number of the group's first port and the `{n}` in name patterns. Defaults to
  the port's **position**, which is its running place across all groups (1…N) and what collectors
  report as `port_index`. Set it when the device numbers a group separately (CRS317 `ether1` = position 17).
- `port_indices`: optional list of distinct positive collector indices in socket order, one per network
  socket in this group. Use it when the controller reserves indices for breakout lanes. For example, the
  EF-Core prints 15–18 on four cages that UniFi reports as 15, 19, 23 and 27. This leaves the printed numbers
  and subsequent groups' default positions unchanged. Pins and name matches still take precedence.
- `cluster`: ports per visual block (cages of 4; `cluster: 8` on 2 rows = blocks of 4 columns)
- `label`: shown instead of the number on a 1-port group (`ETH/BOOT`, `WAN`, `PoE IN`)
- `name_pattern` (how the device names the port, e.g. `ether{n}`); `name_pattern_<os>` overrides it
  per OS (`name_pattern_swos`). Ports are matched by name first, then by position. Where users can
  rename ports (SwOS), position decides. A group of more than one port needs `{n}` in it. In the editor this is
  *Port names*, and it also names the position (`1/1/12`) wherever the port is listed (decision 0083).
- `break: true` starts the group on a new line of the panel; `gap: n` leaves n port widths empty before it
  (decision 0083)
- `ports`: per position in the group, in order, `{interface: "<port name>", label: "<name>"}`, either or both
  (decision 0083). `interface` pins that port there: it's placed before anything else and the position is never
  filled automatically. `label` names the position (`Uplink`). Without one, a position is named by the group's
  `name_pattern` (`1/1/12`), else its `label` and number (`1gb 12`), or by its type when the group numbers from its own `start` (`SFP+ 1`). That
  name is shown with the port's own wherever a port is listed or picked (`Port7 (1gb 1)`), for layouts saved on a
  device page.

Port counts: a hint describes the catalog's ports, all of them or all but the management-only ones (which it may
draw in a `console` group). PoE and catalog names are taken group by group from the catalog's next ports of the same
kind (copper or cage), so groups can follow the panel's order. An expected name that starts with a digit (`1/1/{n}`)
also matches a port named with a word in front (`GigabitEthernet1/1/1`). Built-in and local hints are offered in the
editor's *Start from* list (decision 0083).

No hint file → the model's **panel** in `_panels.yaml` when it has one, else catalog ports + a vendor rule
(`_rules.yaml`, each verified on ≥ 2 photos; `cages_first`), else the generic layout: 2 rows if > 12 ports, odd on
top, and a copper block of 24/36/48 in blocks of 12, as most enterprise switches have it. Management-only ports get
a "Mgmt" group of their own at the right end (decision 0083). **All three are approximations** and are shown as
*approximate*: a hint file or a layout from the editor wins over them.

### `_panels.yaml`: one code per model

A panel is what one model's front photo shows, written as its blocks left to right. One line covers every model that
looks the same, so hundreds of models fit in one file. It was made on 2026-12-13 from the NetBox front photos; a
model is listed only when its photo differs from what the port list alone would draw.

```yaml
panels:
  - panel: "K c:2o12 p"      # console, RJ45 two rows in blocks of 12, then the SFP+
    models: [some-catalog-slug]
```

A block is `[cspxq][count][@first][:rows[order][cluster]]`: the kind (`c` RJ45, `s` SFP, `p` SFP+, `x` SFP28,
`q` QSFP); how many of the model's next ports of that kind (none = all that are left); `@first` to start at the
first-th of that kind (one port unless a count says more); rows; order (`o` odd on top, `e` even on top, `s`
sequential); ports per block. `m` puts the management ports there, `K` draws a console socket, `/` starts a new
line and `g8` leaves eight port widths empty before the next block (1 to 24). A block is numbered as its ports are named when the names count up (`sfp-sfpplus1…12`, `ethernet1/13…20`),
else by their place in the catalog's list; names counting from 0 use the place. Ports the panel doesn't mention are
added after it, so none is hidden. A test checks that every listed model exists and every block finds its ports.

### `_looks.yaml`: how the front looks

A finish colour (`black`, `graphite`, `steel`, `blue`, `teal`, `green`, `red`, `purple`, `beige`, `grey`, `silver`,
`white`), then any of `desk` (a desktop box, not a rack unit), `screen` (a display at the left), `center` or `right`
(where the ports sit). `vendors:` is the maker's usual finish for models that aren't listed (decision 0084). A hint
file can say it itself with `look: silver screen right`.

```yaml
vendors:
  "Ubiquiti": silver
looks:
  - look: "white desk center"
    models: [some-catalog-slug]
```

## Sources
- NetBox `devicetype-library` (CC0, public): exact port **names, types, PoE, U height** per model.
- Its `elevation-images/*.front.png` show the physical layout — use them to *write and verify*
  hint files. Where NetBox has no image, the vendor's own product image works (Ubiquiti's public
  device catalog images and port diagrams were used for UDM-SE, Lite 16 PoE, Flex Mini). Never ship
  the images. Say in the file's header comment which picture you checked.
- "Export" on a device page produces a hint file from that device's current (or edited) layout.

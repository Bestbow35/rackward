# Gear library files

One file per exact model, `gear/<brand>/<model>.yaml`, and one entry in `gear/specs.yaml`. The id is `<brand>-<model>`; it never changes
once released.

1. **Find the source**: the maker's spec page, data sheet or manual, or a review with photos. Never a shop's text or another model.
2. **Write the spec first**, in `specs.yaml`, from the source alone:
   - `front: 8 rj45/1G/poe+, 2 sfp+/10G`: count, socket, then speed, PoE and role. Socket types and roles: `Sockets` and `roles` in
     `internal/gear/gear.go`.
   - `front_panel: 1/2 3/4 .. 7/8 9 10`: the names printed on it, left to right as you look at that side. `/` = below, `|` = next line
     down, `..` = and so on, `[psu1]` = a slot. Leave it out unless you see every socket in a figure or photo.
   - `todo:` says what is still unknown. A model with a `todo` can't be added.
3. **Write the gear file**. `checked: true` only for a side with a panel in the spec. Labels: a number is the printed number; `label` or
   `labels` for a printed name; `titles` for what a port is for.
   For upright gear (`mount: din`): `below: true` puts a group under the one before it, `order: bottom-up` counts from the lowest row, and
   `names: "Gi1/{n}"` is how the device names the ports when their numbers alone aren't unique. A part with `mm` stands beside its device.
   A `panel` draws the front as it really looks (decision 0195), all in millimetres from the top left corner. Its fields are in
   `internal/gear/panel.go`; copy one from `gear/rockwell-automation/`. `sockets`: frames with `of: [p1-p4]`, where (`at`, `size`), `cols`,
   where the latches are (`turn`), and the middle of each number and lamp. `marks`: the terminals, covers, lamps and print around them.
   Measure in a straight photo or the dimension drawing. Every socket of `front` has to be on it once.
4. `go test ./internal/gear` compares the two and says what differs. If they differ, open the source again: don't copy one to the other.

Left out for now, because their spec still has a `todo`: see `todo:` in `specs.yaml`. `grep -B6 'todo:' gear/specs.yaml` lists them.

For a model without a NetBox slug, the optional `look` uses the same finish, display and
alignment words as `faceplates/_looks.yaml`. Leave it out to keep the default appearance.

No photos, logos or drawings from makers in the repository.

## One model, two levels of detail

- **Map.** Keep the chassis recognizable at card size. Leave out small details so port numbers are easy to read and cables are easy
  to follow to their sockets.
- **Rack, device page and sidebar.** Reuse the same detailed drawing for each documented face. Show the sockets in their physical
  positions as you look at that face.

Draw each socket once on its face. Use the same socket keys, labels and port assignments in both drawings. Keep released keys
stable because saved cables use them. Preserve hand-edited layouts and prefer the user's choice of model over automatic detection.
If you can't match the sockets reliably, keep the standard port view.

**Follow one cable through all four views.** Try a rack-mounted [USW Pro Max 16 PoE](ubiquiti/usw-pro-max-16-poe.yaml) with a
network link on port 3. Find the cable on the map. In the sidebar, select port 3 and choose **Open this port on the device page**.
Check that port 3 stays selected and that the cable lands on socket 3 in the rack.

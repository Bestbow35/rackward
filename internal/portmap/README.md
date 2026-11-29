# internal/portmap — decision 0044
The port map export. Pure: no I/O; `internal/api/portmap.go` gathers the facts into a `Map`.

- A **cable** (`Cable`, ref `C1`, `C2`…) is one wire: a cord or run drawn in a rack, or a discovered / hand-added link
  that no drawn cord accounts for. A **run** (`Run`) is a link that travels over cables already counted (a patch cord,
  a panel, a wall jack), so the cable count never counts one wire twice.
- `Device.Ports` are physical ports (a patch panel's: each number's front and back), each with the cables plugged into
  it and what is connected through them. `Summarize` counts ports, cables (by how they're known, speed, type, color),
  link groups and PoE.
- `PDF` draws A4 landscape: totals, every cable, then port by port with free ports listed (`internal/pdf`).
- `PortsCSV` (one row per port, free ones too) and `CablesCSV` (one row per wire): UTF-8 with a BOM and CRLF so Excel,
  LibreOffice and Numbers open them as written; cells that would run as formulas are prefixed with `'`.
- Nothing is guessed: an unknown port, speed or cable type stays empty or says "not recorded".

# internal/labels — M24 (decision 0039)
Printable labels. Pure: no I/O. One layout in millimetres, drawn twice: `PDF` here, SVG in `web/src/LabelsPage.tsx`.

- `Sizes`: Brother P-touch TZe tapes (12/18/24 mm), Brother QL DK rolls (11204, 11209, 11201, 22205 continuous), Dymo
  D1 tapes (12/19 mm) and LabelWriter labels (11355, 30336, 99010, 11354, 99012); `Custom(w, h)` 8–200 mm. W is the long
  side. A tape's (and a continuous roll's) length is fitted to its text, up to 120 mm.
- `Build(Request)`: device labels (name, model, management address, location), two labels per cable (this end, "to" the
  far end, a tag both ends share and the speed) and port labels (the port, "to" what's plugged in, the device). The
  first line is bold and larger; lines shrink to fit their width (≥ 1.6 mm), are cut with "…", and the last lines are
  dropped when the label is too short for them. Text is WinAnsi (`pdf.WinAnsi`), and `Line.Text` is what the PDF shows.
- QR codes (`internal/qr`, level M, 2-module quiet zone inside the box plus the label's margin): on device labels by
  default, on every label (`QRAll`, cables and ports link to their port) or none. The link is `DeviceLink(base, id,
  iface)` = `<base>/d/<id>[?p=<iface>]`, the API's short link. Modules under 0.33 mm add a warning.
- `PDF(labels, sheet, now)`: one page per label at its size (label printers), or tiled on `a4` / `letter` with 8 mm
  edges, 2 mm gaps and dashed cut lines. At most 500 labels per request.

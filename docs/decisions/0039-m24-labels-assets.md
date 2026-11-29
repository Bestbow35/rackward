# 0039 — M24: labels, assets and their lifecycle
Status: accepted
Date: 2026-11-26
Amends: 0037 (the PDF writer moves to `internal/pdf`), 0013 (`warranty_ending` is a notice kind); continues past
M13–M23 while their live checks wait (owner's call: build everything, then test)

## Context
M24: labels for a device, a cable (both ends) and a port, with a QR code to the device page, in Brother / Dymo sizes and
as a PDF; assets with purchase date, price, warranty, end of life, location and spare-parts bin, and the lab's total
cost; a `warranty_ending` event. Done-when: a printed QR opens the right device page; the lab's total cost and
warranties are listed.

Found while designing:
- No QR encoder in the dependency list. The common Go ones (`rsc.io/qr`, `skip2/go-qrcode`) are small, but byte mode
  at one error-correction level for versions 1–10 is a few hundred lines, and the repo already writes its own PDF (0037)
  rather than add a dependency for one feature.
- drdoc's PDF writer (0037) only makes A4 pages. Label printers print one PDF page per label at the label's size.
- Device IDs are `dev_<hash>`: short and stable, so a QR code can carry a short link rather than the UI's hash route.
- The UI's CSP allows images from `'self'` and `data:` only: a server-made PDF or SVG can't be previewed from a blob.
- Asset facts aren't discovered: vendor, model and serial are (often), purchase and warranty never are.

## Decision
- **Assets** (migration `00032`, store `assets.go`, written only by the API): one `asset` row per thing owned. A device
  (at most one record each, no foreign key: the record outlives the device, which matters for something sold or
  broken) or anything else by name (spare parts, a UPS that isn't read, a rack). Status `in_use | spare | retired`,
  vendor / model / serial (discovery's values are shown as hints, never copied), quantity (1 for a device), purchase
  date, price **per unit in cents**, seller, warranty until (**the last day covered**), end of life, location,
  spare-parts bin, a short note (long text belongs in Notes, M22).
- **One currency for the lab**: the Power page's `power.currency` setting (config `power.currency` by default), edited
  from either page. No exchange rates.
- **Judging** (`internal/assets`, pure): warranty state `ok | ending | ended | none` with a warning window
  (`assets.warranty_days`, 30 by default, 1–365, on the Assets page), end of life "soon" within 180 days; totals by
  status (owned = in use + spare; retired kept apart), by location (typed, else the device's rack position) and by bin;
  devices with no record (present, not guests, not clients). Days in the server's local time zone.
- **`warranty_ending`** (subject `asset:<id>`, the device's ID when it is one): raised **once per warranty date** by a
  watch (`assets.Watch`: at start, hourly, 2 s after an asset or the window is saved) for an asset that isn't retired
  whose warranty ends within the window, or ended within the last window's days after it was recorded (missed while the
  server was off). A warranty typed in after it ended raises nothing. The date announced is kept (`warned_for`) in the
  same transaction as the event; a new date re-arms it. A **notice kind** (one-off message), off in the alert presets
  by default; logged under health, notice severity. End of life raises no event (shown on the page).
- **QR codes** (`internal/qr`, no dependency): byte mode, level M, versions 1–10 (≤ 213 bytes), mask by the standard's
  penalty rules. Tested against the standard's worked Reed–Solomon example, the published format / version bit tables,
  and a full read-back of the matrix. A label's QR holds **`<base>/d/<device id>[?p=<interface>]`**: `GET /d/{id}`
  redirects to `/#/device/<id>[/<port>]` and needs no login (it only redirects; the page then asks to sign in). The
  base is `server.base_url`, else the browser's origin (editable on the page: the address a phone reaches).
- **Labels** (`internal/labels`, pure): one layout in millimetres from the server, drawn as PDF (server) and SVG
  (the page's preview, same Helvetica widths via `textLength`, so the preview is what prints). Device: name, model,
  address, location, QR. Cable: one label per end (this end, "to" the far end, a short tag both ends share, speed);
  cables are the discovered links (not bond-level ones) and rack cables that carry no link (patch cords, runs out of
  the rack). Port: the port, "to" what's plugged in, the device. Text shrinks to fit, then is cut with "…"; lines are
  dropped on small labels. Stocks: Brother P-touch TZe 12/18/24 mm, Brother QL DK-11204/11209/11201/22205, Dymo D1
  12/19 mm, Dymo LabelWriter 11355/30336/99010/11354/99012, or a custom size; tapes fit their length to the text.
  **PDF**: one page per label at its size (label printers), or tiled on A4 / Letter with cut lines.
- **PDF writer** moves from `internal/drdoc` to `internal/pdf` (pages of any size, outlines), shared by both.
- **API**: `GET /api/assets`, `POST /api/assets`, `PUT|DELETE /api/assets/{id}`, `PUT /api/assets/settings`,
  `GET /api/labels/options`, `POST /api/labels` (layout), `POST /api/labels.pdf`, `GET /d/{id}`. Asset writes are in
  the audit log; label requests aren't (nothing changes).
- **UI**: Docs → **Assets** (totals, warranties soonest first, everything with filters and search, bins, locations,
  not recorded yet, settings; a form per asset) and Docs → **Labels** (tick devices / cables / ports, size, QR mode,
  sheet, live preview, PDF). The device page gets an *Asset* card (purchase, price, warranty, end of life, where) with
  *Label* and *Port labels* links.
- **Demo**: assets seeded once on a fresh demo database, dates relative to the day (two warranties ending, one ended,
  one end of life soon, spares in bins, a retired router); the demo's currency is €.

## Consequences
- A QR code is only as good as its base address: labels printed while browsing on `localhost` link to localhost.
  The page shows the address and says to set `server.base_url`.
- A device whose ID changes (re-discovered as a new device) breaks its printed QR; the asset record can be moved to
  the new device in its form. Short IDs keep the QR small (version 3–4 for a typical address).
- QR modules under 0.33 mm (a QR on 12 mm tape) get a warning: they may not scan.
- Prices are per unit in one currency; totals are sums, with no depreciation.
- The PDF uses the standard fonts and WinAnsi: names outside it print with `?`.

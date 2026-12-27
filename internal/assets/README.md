# internal/assets — M24 (decision 0039)
What the lab owns, judged. Pure except `Watch`. Reads `store.Asset` rows (written only by the API).

- `Build(Input)` → `View`: each asset with its device's name / kind / rack position and discovered vendor, model and
  serial (a hint, never copied into the record), **warranty state** (`none | ok | ending | ended`, days left; ending =
  within the warning window, `assets.warranty_days`, 30 by default, 1–365), **end-of-life state** (ending = within 180
  days), total (price × quantity) and age; `Totals` by status (in use, spare, owned = both, retired, all: cents, records,
  units, unpriced); `Warranties` / `EndOfLife` (asset IDs, soonest first, retired left out); `Locations` (owned assets by
  the typed location, else the device's rack) and `Bins` (spares and anything with a bin); `Untracked` (present,
  non-guest, non-client devices with no record); `Devices` (every non-guest device, for the form).
- Dates are days (`YYYY-MM-DD`), compared in the server's local time zone; the warranty date is the last day covered.
- An **accepted end of life** (`Asset.EOLAccepted`, decision 0163) is counted as `eol_accepted`, not as soon or past, until its date changes or its review day comes (`eol_lapsed`).
- `Due(assets, now, window)` → `store.WarrantyMark`s: `warranty_ending` for an asset that isn't retired, whose warranty
  ends within the window, or ended within the last window's days after it was recorded (the server was off), and whose
  date wasn't announced (`warned_for`). Subject `asset:<id>`, the device's ID when it is one. Once per date: a new
  date re-arms it.
- `Watch` runs `Due` at start, every `Every` (1 h) and 2 s after `Trigger` (an asset or the window was saved), saves
  through `SaveWarrantyEvents` (one transaction) and publishes the stored events (stream, alerts, log), each call under
  a 30 s deadline.

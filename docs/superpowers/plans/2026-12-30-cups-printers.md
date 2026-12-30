# CUPS Printers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A CUPS server is a source: its USB printers are devices on the map, joined to their machine by a dashed "USB" line.

**Architecture:** A new collector `cups` sends one fixed IPP request and reports USB printers with the server's address (`AttachedIP`). `correlate` turns that address into a device (`AttachedID`), `diff` and the store keep it, and the API, alert graph and map show it. It is never a `link`.

**Tech Stack:** Go 1.27.5 (standard library only), SQLite/goose, React + TypeScript + Vitest.

**Spec:** `docs/superpowers/specs/2026-12-30-cups-printers-design.md`

## Global Constraints

- No new dependency, in Go or npm.
- `Fetch` does all I/O; `Parse` is pure (no I/O, no clock); `correlate` does no I/O.
- The only non-GET request is IPP `CUPS-Get-Printers` (0x4002), `POST /`, allowed byte for byte with `httpx.AllowBody`.
- USB is never in `link`, never counted as a cable, never exported as one.
- A network printer never becomes a device through CUPS: only a `model.NameHint` of rank `NameLease`.
- Print jobs are never read.
- New map, side panel and impact texts go through `t()` / `tr()`.
- Never commit a real serial, name or address. Fixtures use `X0X000000`, `10.0.0.x`, and say **SYNTHETIC**.
- The owner's private wrapper prefix is not named in code, tests or docs; use `wrap:/usb://…`.
- Commits end with the session's attribution lines. Push nothing unless asked.

**Running Go:** Go isn't installed on this Mac. From the worktree root, `GO` below means:

```bash
docker run --rm -v "$PWD":/src -w /src -v rackward-gomod:/go/pkg/mod -v rackward-gobuild:/root/.cache/go-build -e GOFLAGS=-buildvcs=false golang:1.27.5 go
```

**Before Task 1:** `cd web && npm ci`, then `GO test ./...` and `cd web && npm test`. Both must pass; note any failure as existing before changing anything.

## Review Focus

1. The answer has no `device-uri` (CUPS hides it from this address): a warning that says so, not an empty success. → Task 2
2. A CUPS server without any printer answers status 0x0406: an empty snapshot, not a failing source. → Task 1
3. Two printers of the same model without a serial: they become one device. The guide says so; no crash and no flapping between scans. → Task 2
4. The CUPS address belongs to a host and to containers on its network: still one physical machine. → Task 3
5. A printer with its own network cable *and* USB: a dead USB host doesn't mark it as down. → Task 6

## Files

| File | Does |
|---|---|
| `internal/collector/cups/ipp.go` | The request, and a bounded decoder of the answer |
| `internal/collector/cups/uri.go` | What a `device-uri` says: USB, network or neither |
| `internal/collector/cups/cups.go`, `wire.go`, `parse.go` | The collector; `printers.json`; snapshot |
| `internal/api/attached.go` | `AttachedDTO` and its list |
| `internal/store/migrations/00091_attached.sql` | The one column |
| `internal/demo/printer.go` | The demo's USB printer |
| `docs/decisions/0194-cups-usb.md` | The decision |

---

### Task 1: IPP request, decoder and addresses

**Files:** Create `internal/collector/cups/ipp.go`, `uri.go`, `ipp_test.go`, `uri_test.go`.

**Interfaces — produces:**
```go
var getPrinters []byte // the constant request
type attrs map[string][]value                // one printer's attributes
type value struct { Str string; Int int }    // Int for integer/enum tags
func decode(b []byte) ([]attrs, error)       // one entry per printer-attributes group
func (a attrs) str(name string) string       // first value, "" if absent
type conn struct { USB, Net bool; Serial, Vendor, Model, Host, Key string }
func parseURI(uri string) conn
```

- [ ] **Step 1: Write the failing decoder tests.** A test helper `answer(status uint16, groups ...[]byte) []byte` builds binary answers.
  - `TestRequest`: `getPrinters` starts with `01 01 40 02 00 00 00 01`, then `attributes-charset` `utf-8`, `attributes-natural-language` `en`, `requested-attributes` with exactly: `printer-name printer-info printer-location printer-make-and-model printer-type printer-state printer-state-reasons device-uri marker-names marker-types marker-levels marker-low-levels`, and ends with `03`.
  - `TestDecode`: two printer groups give two `attrs`; a value with name length 0 is added to the attribute before it; integer (0x21) and enum (0x23) fill `Int`, also `-3`; collection tags 0x34, 0x37 and 0x4a are skipped.
  - `TestDecodeEmpty`: status `0x0406` gives no printers and no error.
  - `TestDecodeRefused`: status `0x0403` gives an error that contains `0x0403`.
  - `TestDecodeCutOff`: every prefix of a valid answer returns without a panic, and each prefix shorter than the whole gives an error.
  - `TestDecodeLimits`: more than 1000 printers, or more than 1000 values in one attribute, is an error.
  - `FuzzDecode`: seeds from the above; must not panic.
- [ ] **Step 2: Write the failing address test** `TestParseURI`:

| Input | Want |
|---|---|
| `usb://Brother/HL-0000%20series?serial=X0X000000` | USB, serial `X0X000000`, vendor `Brother`, model `HL-0000 series`, key `usb/X0X000000` |
| `wrap:/usb://Brother/HL-0000%20series?serial=X0X000000` | the same |
| `beh:/1/0/60/usb://Brother/HL-0000%20series` | USB, no serial, key `usb://Brother/HL-0000%20series` |
| `ipp://Example%20(USB)._ipp._tcp.local/`, `dnssd://Example%20(USB)._ipp._tcp.local/?uuid=x` | USB, key = the address without its query |
| `ipp://localhost:60000/ipp/print`, `ipps://127.0.0.1:60000/x`, `ipp://[::1]:60000/x` | USB |
| `socket://10.0.0.9:9100`, `beh:/1/3/5/socket://10.0.0.9:9100`, `ipp://user:pw@10.0.0.9/x`, `lpd://10.0.0.9/q` | Net, host `10.0.0.9` |
| `http://10.0.0.9/?u=usb://a/b` | Net, host `10.0.0.9` |
| `cups-pdf:/`, `file:///dev/null`, `myusb://a/b`, `dnssd://Office._ipp._tcp.local/`, `""`, `%zz` | neither |

- [ ] **Step 3: Run:** `GO test ./internal/collector/cups/`. Expected: FAIL, undefined names.
- [ ] **Step 4: Implement.** Inner address: cut at `?`, then take the last known scheme (`usb ipp ipps http https socket lpd dnssd`) followed by `://` that is at the start or after `/` or `:`; put the query back. Names and values are read by their 2-byte lengths, each checked against what is left.
- [ ] **Step 5: Run the same tests, then** `GO test ./internal/collector/cups/ -run '^$' -fuzz FuzzDecode -fuzztime 20s`. Expected: PASS.
- [ ] **Step 6: Commit** `cups: read an IPP answer`.

### Task 2: The collector

**Files:**
- Create `internal/collector/cups/cups.go`, `wire.go`, `parse.go`, `cups_test.go`, `README.md`, `testdata/cups/synthetic-2.4/{printers.json,README.md}`
- Modify `internal/model/model.go` (beside `ParentID`; health kinds), `internal/config/config.go`, `internal/config/validate.go`, `internal/alert/topics.go`, `internal/home/live.go:84`, `internal/health/health.go` (`Label`), `internal/scrub/files.go`, `testdata/README.md`

**Interfaces:**
- Consumes: Task 1's `getPrinters`, `decode`, `parseURI`.
- Produces:
```go
// model.Device
AttachedIP string `json:"attached_ip,omitempty"` // address of the machine it is plugged into; correlation only, not stored
AttachedID string `json:"attached_id,omitempty"` // set by correlate: that machine
const HealthPrinter HealthKind = "printer"
// config
type CUPS struct { Common `yaml:",inline"`; Username, Password string }  // Collectors.CUPS `yaml:"cups"`
// cups
const Kind = "cups"
func New(c config.CUPS, log *slog.Logger) (*Collector, error)
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error)
func WireType(file string) any
```
`printers.json` is `{"server_ip","loopback","hidden","printers":[{"queue","info","location","make_model","type","state","reasons","usb","serial","vendor","model","key","host","ip","supplies":[{"name","type","level","low"}]}]}`. `hidden` counts queues without a `device-uri`. The raw `device-uri` is not kept. Scrub tags: `name` on queue, info and location; `serial` on serial and key; `host` on host; `ip` on both addresses.

- [ ] **Step 1: Write the fixture** with: a USB printer with a serial; a second queue (later in the alphabet) on the same serial; an `ipp-usb` one; a network printer at `10.0.0.9`; a PDF queue; a class (`type` 1); a remote queue (`type` 2); a discovered one (`type` 0x1000000).
- [ ] **Step 2: Write the failing tests.**
  - `TestParse`: exactly two devices, kind `other`, `AttachedIP` `10.0.0.5`. The first is named after `info` of the alphabetically first queue and has its serial, vendor and model. `Names` is exactly `{IP: "10.0.0.9", Name: <info>, Rank: model.NameLease, Source: <collector>}`. No device has a `MgmtIP`. `HealthRead` has both keys.
  - `TestStatus`: idle, printing and stopped give `StatusUnknown`; reason `offline-report` gives `StatusDown`.
  - `TestHealth`: idle → ok. State 5 → warning, reason `queue is stopped`. `media-jam-error` → warning, `media jam`. `toner-low-report`, `none`, `paused`, `connecting-to-device`, `cups-waiting-for-job-completed` → no reason. Toner at 5 with low 10 → warning, `<name> is low`. Levels -1, -2 and -3 → no warning. Type `waste-toner` at 0 with low 0 → no warning. `Detail` has `state` (`idle`/`printing`/`stopped`), `server` (the IP), `queues`, `supplies`.
  - `TestSameModelNoSerial`: two queues with the same serial-less address are one device, with the same key when the queues come in the other order.
  - `TestHidden`: `hidden` > 0 adds a warning that contains `doesn't say how its printers are connected`.
  - `TestLoopback`: `loopback` adds a warning that contains `LAN address`; devices then have no `AttachedIP`.
  - `TestFetch` (httptest): one request, `POST /`, `Content-Type: application/ipp`, body equal to `getPrinters`, basic auth when a username is set. Statuses 400, 401, 403 and 426 give errors that contain `ServerAlias`, `password`, `allow` and `https`.
  - `TestRefusesAnythingElse`: with the collector's client, a print job body (operation 0x0002) to `/`, and any POST to `/printers/x` or `/admin/`, give `httpx.ErrWriteRefused`.
  - In `internal/config`: `url` without a port becomes port 631; `ipp://` is refused with the field path `collectors.cups[0].url`.
- [ ] **Step 3: Run:** `GO test ./internal/collector/cups/ ./internal/config/ ./internal/alert/`. Expected: FAIL.
- [ ] **Step 4: Implement.** Vendor and model come from the `usb://` address, else `printer-make-and-model`. A reason counts when it isn't ignored above and doesn't end in `-report`; its text loses the suffix and hyphens. Host names are looked up in `Fetch` with `net.DefaultResolver.LookupNetIP`; one that isn't found gives no name hint. Topic: `{ID: "printer", Category: "devices", Level: LevelRecommended, Label: "A printer needs attention", Help: "Low toner or ink, a paper jam, or a stopped queue.", Kinds: kindsDegraded + kindsWarning, Health: items(model.HealthPrinter), Needs: "a CUPS source"}`. `healthCategory`: `ProblemHardware`. `Label`: `printer <name>`. Don't add the package to `all.go` yet (Task 7).
- [ ] **Step 5: Run** the same plus `GO test ./internal/scrub/ ./internal/health/ ./internal/home/ ./internal/model/`. Expected: PASS. If `TestOldPresetRulesBecomeChoices` names the new topic, add it to its list only if that rule really covered every warning.
- [ ] **Step 6: Commit** `cups: USB printers as devices, names for network ones`.

### Task 3: Finding the machine

**Files:** Modify `internal/correlate/correlate.go` (after `s.names()`), `internal/correlate/README.md`. Test: `internal/correlate/attached_test.go`.

**Interfaces — consumes:** `Device.AttachedIP`. **Produces:** `Result.Devices[i].AttachedID`, a correlate ID or "".

- [ ] **Step 1: Write the failing test** `TestAttached`, with subtests on `run(t, …)`:
  - a server with that address → `AttachedID` is the server;
  - the address is a VM's or container's → its physical host;
  - a host and a container on its network share the address → that host;
  - two separate physical devices have the address → "";
  - nobody has it → "", and the number of devices is unchanged;
  - the address is the printer's own → "";
  - no `link` appears in any of these.
- [ ] **Step 2: Run:** `GO test ./internal/correlate/ -run TestAttached`. Expected: FAIL.
- [ ] **Step 3: Implement** `func (s *state) attach()`: for each record with an `AttachedIP`, map `s.byIP[usableIP(ip)]` through `s.physical`, and set `AttachedID` when exactly one distinct device that isn't the printer remains.
- [ ] **Step 4: Run:** `GO test ./internal/correlate/`. Expected: PASS.
- [ ] **Step 5: Commit** `correlate: what a USB device is plugged into`.

### Task 4: Remembering it

**Files:** Create `internal/store/migrations/00091_attached.sql` (`ALTER TABLE device ADD COLUMN attached_id TEXT NOT NULL DEFAULT ''`, and its Down). Modify `internal/diff/diff.go` (`add`, `update`), `internal/store/inventory.go` (`LoadState`, `deviceCols`, `deviceContent`, `SaveCycle`'s upsert). Test: `internal/diff/attached_test.go`, `internal/store/inventory_test.go`.

**Interfaces — produces:** `diff.Device.AttachedID` as a **stable** device ID, saved and loaded.

- [ ] **Step 1: Write the failing tests.**
  - `TestAttachedStays`: scan 1 sets the host's stable ID, also when the printer sorts before the host. Scan 2 without the host's source, scan 3 with the `cups` source failed: ID, host and number of devices stay, and there are no events. Scan 4, the server's address now belongs to another machine: the host changes.
  - `TestAttachedStatusIsQuiet`: `unknown` in every scan gives no `device_down` or `device_up`.
  - In `TestSaveAndLoadRoundTrip`: a device with `AttachedID` comes back equal.
- [ ] **Step 2: Run:** `GO test ./internal/diff/ ./internal/store/`. Expected: FAIL.
- [ ] **Step 3: Implement.** Look up `d.mapping[c.AttachedID]`; in `add` it replaces the correlate ID, in `update` only a found one replaces the stored one. No event. Clear `AttachedIP`.
- [ ] **Step 4: Run the same.** Expected: PASS, including the upgrade tests on old databases.
- [ ] **Step 5: Commit** `store: keep what a USB device is plugged into`.

### Task 5: The API

**Files:** Create `internal/api/attached.go`, `internal/api/attached_test.go`. Modify `internal/api/inventory.go` (`Topology`, `DeviceDetail`, `mapDevices`, `buildTopology`, `device`).

**Interfaces — produces:**
```go
type AttachedDTO struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	HostID     string `json:"host_id"`
	HostName   string `json:"host_name"`
	Type       string `json:"type"` // usb
}
func (ix *index) attached(keep func(hostID, deviceID string) bool) []AttachedDTO // by device name, never nil
// Topology.Attached and DeviceDetail.Attached: `json:"attached"`
```

- [ ] **Step 1: Write the failing test** `TestAttached`: the topology has the pair and both nodes, also when the host is a `client` without a cable; `links` is empty; both devices' detail list the pair; a stored host that no longer exists gives no entry and no error; the port export and the metrics give the same output with and without the pair.
- [ ] **Step 2: Run:** `GO test ./internal/api/ -run TestAttached`. Expected: FAIL.
- [ ] **Step 3: Implement.** In `mapDevices`, mark both ends as linked while the printer is present, as `ManualWiFi` does.
- [ ] **Step 4: Run:** `GO test ./internal/api/`. Expected: PASS.
- [ ] **Step 5: Commit** `api: what is attached over USB`.

### Task 6: Outages

**Files:** Modify `internal/alert/graph.go` (`chain`, `GroupOf`, `related`), `internal/alert/impact.go`. Test: `internal/alert/attached_test.go`.

**Interfaces — produces:** `const ImpactAttached = "attached"`; `func (g *Graph) attachedTo(id string) string`: the host, or "" for a guest, an unknown host, or a device with a network path of its own (`len(g.parents[id]) > 0`).

- [ ] **Step 1: Write the failing tests.**
  - `TestImpactAttached`: a dead host takes its printer down with reason `attached` and `Via` the host; so does a dead switch above the host. A printer that also has a cable to a live switch is in neither list.
  - `TestAttachedOneMessage` (as `TestHostDownOneMessage`): host and printer both down → one message, about the host. Host up, printer down → one message, about the printer. A printer health warning while the host is down → none of its own.
- [ ] **Step 2: Run:** `GO test ./internal/alert/ -run Attached`. Expected: FAIL.
- [ ] **Step 3: Implement** through `attachedTo` everywhere: in `chain` follow it when the device isn't a guest; in `GroupOf` and `related` use it as a guest's `ParentID`; in `spread` check it before the parents.
- [ ] **Step 4: Run:** `GO test ./internal/alert/`. Expected: PASS.
- [ ] **Step 5: Commit** `alerts: a USB device goes down with its machine`.

### Task 7: Adding the source

**Files:** Modify `internal/collector/all/all.go`, `internal/sources/sources.go` (spec and `add("cups", cc.CUPS)`), `internal/sources/guides.go`, `internal/api/sources.go` (`"cups": "cups"`; the icon is bundled), `cmd/rackward/probe.go`, `config.example.yaml`, `internal/collector/README.md`, `docs/setup-guide.md` (new §2a "CUPS printers", with contents entry), `README.md`, `CHANGELOG.md` (under *Unreleased*). Create `docs/decisions/0194-cups-usb.md`.

**Interfaces — consumes:** `cups.Kind`, `config.CUPS`.

- [ ] **Step 1: Import the package in `all.go` and run** `GO test ./internal/sources/ ./internal/api/ ./cmd/...`. Expected: FAIL in `TestEveryKindHasAGuide`.
- [ ] **Step 2: Add the form:** `url` (required, placeholder `http://10.0.0.5:631`, help "The address of the machine the printer is plugged into, not localhost"), `username`, `password` (secret), `insecureField`. Category `servers`.
- [ ] **Step 3: Write the guide,** the same in the app and `docs/setup-guide.md`:
  - *Steps:* copy `cupsd.conf`; add `Port 631` or `Listen <LAN address>:631`; in `<Location />` add `Allow from <Rackward's address>` only; check with `cupsd -t`; restart CUPS; fill in the form; test. Undo: put the copy back and restart.
  - *Check, literally:* "CUPS has no list-only access by address: an address that may list printers may usually print too. Rackward itself refuses to send anything but the question for the list."
  - *Tips:* 400 → `ServerAlias`; "status unknown" is normal, because CUPS doesn't notice that an idle printer is off; no USB line → the machine must be known from another source, with this address; two printers of one model without a serial show as one; a printer on both USB and Wi-Fi can show twice.
- [ ] **Step 4: Write decision 0194:** approach B and why, no network printers as devices, status unknown, `AllowBody`, the host found by address, `marker-types` added so a waste box isn't "low".
- [ ] **Step 5: Run** the tests of step 1 plus `GO test ./internal/collector/... ./internal/scrub/ ./internal/config/`. Expected: PASS.
- [ ] **Step 6: Commit** `cups: set it up in the app`.

### Task 8: The map and the pages

**Files:** Modify `web/src/api.ts`, `edges.ts`, `LinkEdgeView.tsx`, `Topology.tsx`, `fold.ts`, `mapLens.ts`, `ImpactCard.tsx`, `SidePanel.tsx`, `DevicePage.tsx`, `HealthPage.tsx`, `fix.ts`, `styles.css`. Test: `edges.test.ts`, `fold.test.ts`, `mapLens.test.ts`, `fix.test.ts`.

**Interfaces — consumes** Task 5's JSON and reason `attached`. **Produces:**
```ts
export interface AttachedLink { device_id: string; device_name: string; host_id: string; host_name: string; type: "usb" }
// Topology.attached?: AttachedLink[]; DeviceDetail.attached?: AttachedLink[]; HealthKind + "printer"; Impact reason + "attached"
export type UsbEdge = Edge<UsbEdgeData, "usb">;
export function usbEdges(attached: AttachedLink[]): UsbEdge[]; // id `u:${device_id}`, source host, target device
export function UsbEdgeView(p: EdgeProps<UsbEdge>): JSX.Element | null;
```

- [ ] **Step 1: Write the failing tests.** `usbEdges` gives type `usb`, that id, source and target, not selectable. `foldClients` leaves out a client that has a USB device. `impactView` notes `goes with it` for reason `attached`. `fix.test.ts`'s list of kinds gets `printer`.
- [ ] **Step 2: Run:** `cd web && npm test`. Expected: FAIL.
- [ ] **Step 3: Implement the map.** `joins` adds host and device, so layout and "path to router" follow. Draw a straight dashed line in `var(--ink-3)` (or the neutral line colour `MgmtEdgeView` uses) with a "USB" label. Handle `usb` wherever `Topology.tsx` handles edge type `wifi` for highlight, pointing and fading, and give it the aria-label `USB between {a} and {b}`. Add "USB" to the legend. Leave `linkStats` alone: it counts cables.
- [ ] **Step 4: Implement the pages.** Side panel and device page: a printer shows "USB, on {name}" with a link to the host; a host lists "USB devices". With a `printer` health item and no host: "On USB, but its machine isn't known yet ({address})", from `detail.server`. The connection count in the side panel includes the printer's USB, and "No connection known" doesn't show. `ImpactCard`: `attached: t("attached to {name}")`. `HealthPage`: queue state and supply levels ≥ 0 as "Black toner 60%". `fix.ts`: stopped queue → `cupsenable <queue>` after fixing the cause; low supply → replace it; else look at the printer.
- [ ] **Step 5: Run:** `cd web && npm test && npm run build && npm run i18n`. Expected: PASS; new texts are listed as missing in the languages, which is allowed.
- [ ] **Step 6: Commit** `map: USB printers beside their machine`.

### Task 9: Demo and the whole thing

**Files:** Create `internal/demo/printer.go`. Modify `internal/demo/lab.go` (`Collectors`), `internal/demo/README.md`, `internal/demo/lab_test.go`.

- [ ] **Step 1: Write the failing test** `TestUSBPrinter`: after correlation "Label printer" is attached to pve-01 (`10.10.0.10`), and `TestTopology`'s links are unchanged.
- [ ] **Step 2: Implement** source `demo-cups`: `Label printer`, vendor Brother, model `QL-800`, serial `DEMO00000040`, status unknown, one ok `printer` health item with one supply at 60. Fix only test counts that change because of this one device.
- [ ] **Step 3: Run everything:** `GO vet ./...`, `GO test ./...`, `cd web && npm test`, and lint: `docker run --rm -v "$PWD":/src -w /src -v rackward-gomod:/go/pkg/mod -e GOFLAGS=-buildvcs=false golangci/golangci-lint:v2.15-alpine golangci-lint run ./...`. Then the race tests of `make test-race` in the `golang:1.27.5` container. Expected: all pass.
- [ ] **Step 4: Look at it.** Run the demo in Docker on a free port and check in the browser, light and dark, desktop and phone width: the dashed line and its label, the printer near pve-01 after *Arrange*, both side panels, both device pages, "what if this goes down" on pve-01, the health page, the source form and guide. Stop the container afterwards.
- [ ] **Step 5: Commit** `demo: a USB printer`.

### Task 10: The real CUPS (with the owner)

Needs the owner's machine and their go-ahead; nothing is recorded into git.

- [ ] **Step 1:** Give the owner a block for a fresh terminal that runs `rackward probe` against their CUPS and shows only the snapshot.
- [ ] **Step 2:** Compare with the spec's "To check on a real CUPS": serial, a request by IP without `ServerAlias`, the reasons while the printer is off, and after a failed print job.
- [ ] **Step 3:** Put what was learned in the collector's README, decision 0194 and the guide's "verified" table, without names, serials or addresses. If it contradicts the spec, change the spec first and ask the owner.

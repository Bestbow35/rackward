# Contributing to Rackward

Thanks for helping. This file covers the rules every change follows, how to build and test, and
step by step how to add a collector for a new kind of device.

By contributing you agree that your contribution is licensed under the
[AGPL-3.0](LICENSE), like the rest of the project. Everyone taking part follows the
[code of conduct](CODE_OF_CONDUCT.md).

## Ground rules

These come from the [build plan](RACKWARD_BUILD_PLAN.md) (§1, §14). A pull request that breaks
one won't be merged.

- **Read-only integrations.** Collectors only read: they never start, stop or reconfigure
  anything, and the shared HTTP client refuses non-GET requests unless a collector allow-lists
  one (a login, or a JSON-RPC read). The one exception is the opt-in actions in `internal/actions`,
  off by default, with credentials of their own
  ([decision 0042](docs/decisions/0042-m26-opt-in-actions.md)); collectors never import them.
- **Collectors report; they never decide.** A collector returns what its source sees and
  nothing else: no store writes, no merging, no guessing. Merging happens in `internal/correlate`,
  storing in `internal/store`, diffing in `internal/diff`.
- **Discovered data never overwrites manual data**, and every field and link records its `source`.
- **Every network call has a timeout** (a context deadline), so one slow device can't stall a cycle.
- **TLS verification is on by default.** `insecure: true` is per source and logs a warning.
- **No secrets, real addresses, MACs, hostnames, serials or domains** in git, fixtures,
  screenshots or demo data. Use `10.0.0.0/8`, locally administered MACs (`02:00:00:xx:xx:xx`)
  and names like `sw-core-01`. Real captures stay in the gitignored `testdata/**/raw/` until
  they are scrubbed.
- **Discovery is automatic.** The only input is one config entry per source. Never special-case
  a particular network.
- **Prefer the standard library.** Check [docs/dependencies.md](docs/dependencies.md) before adding
  a dependency, and add one only when it clearly saves work. After adding, updating or removing one,
  run `make notices` and commit `THIRD_PARTY_NOTICES.txt` with it (CI checks).
- A change that deviates from the plan gets a decision record in [docs/decisions/](docs/decisions/).

Each `internal/*` package has a `README.md` describing its contract. Read it before you change
the package, and update it when the contract changes.

## Anyone can set it up

Rackward is for people who have never used an API as much as for those who write them. Every feature that needs setting up
walks its user through it **inside the app**, from start to finish. A change that needs the setup guide, a terminal or a
config file to work, when the app could have asked, isn't finished.

- **Start from nothing.** Say what to have ready, then one action per step: where to click on the device, by the names its
  own pages use, what to type, and which value goes in which field. Commands can be copied as they are.
- **Fill in what Rackward knows.** Use good defaults (port, user name, address of a device it already found) and offer a list
  or a button instead of asking people to type or look something up. Ask only for what can't be found out.
- **Explain each field** in plain words where it is filled in, with an example. Explain a technical word the first time, or
  leave it out.
- **Test before saving.** Show what was found. When something fails, say what is wrong and what to do about it, not only the
  error the device gave.
- **Ask for the least access that works,** show how to give only that, and how to check that it can't change anything.
- **Never leave an empty page.** If a page or card needs something set up first, it says what, with a link to it.
- **Try it as a newcomer.** Go through it in `make demo` or on your own device, following only what the app says, also on a
  phone.

For a good example, open Sources in `make demo` and add Proxmox VE or UniFi Network. The reasons are in
[decision 0027](docs/decisions/0027-first-run-onboarding.md).

## Build and test

You need Go (the version in `go.mod`), Node 22 with npm, and
[golangci-lint](https://golangci-lint.run) 2.15 for `make lint`.

```sh
make build                              # web UI + static binary ./rackward
make test                               # go test ./...
make test-race                          # what CI runs on a pull request (needs a C compiler)
make lint
make notices                            # after a dependency change (needs web/node_modules)
make vuln                               # known-vulnerability scan; CI also runs it weekly
make demo                               # the fake lab on http://127.0.0.1:8080
make dev                                # serve config.yaml; with `make web-dev` for UI hot reload on :5173
```

Before you open a pull request, `make lint` and the race tests must both pass, and
`make check-fixtures` must be clean if you touched `testdata/`.

The UI lives in `web/` (React, TypeScript, Vite, `@xyflow/react`). API response shapes are the DTOs
in `internal/api`, so change them together with `web/src/api.ts`.

## Adding a collector

A collector reads one kind of source (a controller, a switch OS, a hypervisor) and returns a
`collector.Snapshot`: devices, interfaces, LLDP neighbours, MAC-table entries, addresses, guests,
service hints and health items. Read [internal/collector/README.md](internal/collector/README.md)
for the full contract and [internal/model/README.md](internal/model/README.md) for the structs.
The existing collectors are working examples: `swos` is the smallest, `unifi` and `proxmox` the
most complete.

### 1. Config
In `internal/config`:
- add a struct for the source's settings and a field for it in `Collectors` (`config.go`). Every
  source has `name`, `enabled`, its address, read-only credentials and `insecure`;
- set its defaults (`applyDefaults`) and validate it (`validateCollectors`): errors name the
  field path, e.g. `collectors.example[0].url: must be https`;
- document it in `config.example.yaml`, with secrets as `${RACKWARD_…}` references.

### 2. The package
Create `internal/collector/<kind>/`:
- `const Kind = "<kind>"`, a `New(cfg, log)` constructor, and an `init()` that calls
  `collector.Register(Kind, …)` (build one collector per enabled config entry) and
  `collector.RegisterParser(Kind, Parse)`;
- implement `collector.Fetcher`:
  - `Fetch(ctx) (collector.Raw, error)` does **all** the I/O. Use `collector/httpx` for HTTP (it
    gives a per-request timeout, TLS verification, the insecure warning and the GET-only
    guard). Honour `ctx` everywhere. Name each response by a relative path
    (`api/devices.json`), which is also its fixture file name;
  - `Parse(raw) (*collector.Snapshot, error)` is **pure**: no I/O and no clock, so tests can
    run it on fixtures;
- for a JSON source, export `WireType(file string) any` with structs for only the fields you
  read, and tag identifying strings (`scrub:"name"`, `scrub:"host"`, `scrub:"serial"`, …). The
  fixture scrubber re-encodes every capture through these types, so fields you don't read
  never reach git;
- read health (disks, pools, storage, backups) only when `collector.HealthDue(ctx, name)` says
  so, and list the devices you read it for in `Snapshot.HealthRead`;
- add a blank import to `internal/collector/all/all.go`;
- write a `README.md`: what it reads, which endpoints, and any quirks of the source.

What to report, and what not to:
- `Device.Key` only needs to be unique within your snapshot; `correlate` assigns real IDs.
- Report MACs normalised (`model.NormalizeMAC`); `Interface.Name` is what links refer to
  (`Label` is for display only and never used as evidence); put other names a port goes by in
  `Aliases`.
- Records about *other* devices (a controller's client list) are `Observed: true`.
- Don't infer links, merge devices or guess models. Report the evidence (LLDP, LACP partner,
  MAC table) and let `correlate` decide.

### 3. In the app
People add your source on the Sources page, with the steps beside the form (see
[Anyone can set it up](#anyone-can-set-it-up)):
- **the form**, in `internal/sources/sources.go`: its fields with a label, a help line and a default where there is one, which
  ones are secret, and the matching case where `sources.go` maps config entries;
- **the guide**, in `internal/sources/guides.go`: its category, what it adds, what to have ready (`Needs`), the steps on the
  device and then in Rackward (`Steps`, with commands to copy), how to tell that the access is read-only (`Check`) and what the
  common errors mean (`Tips`).

`TestEveryKindHasAGuide` fails without them.

### 4. Fixtures and tests
Every collector ships with fixtures in `testdata/<kind>/<variant>/` and a parser test.
1. Record a real device: `rackward probe <name> -record testdata/<kind>/raw/<variant>`. The
   `raw/` directory is gitignored.
2. Teach the scrubber your wire types (`internal/scrub/files.go`), then scrub:
   `go run ./tools/scrub -kind <kind> -in testdata/<kind>/raw/<variant> -out testdata/<kind>/<variant>`.
   It replaces identifiers consistently across sources and refuses to write anything a real
   value survives in.
3. The scrubber also refuses anything nobody has approved
   ([decision 0043](docs/decisions/0043-fixtures-refuse-by-default.md)): it lists the lines. Read each one, replace
   what identifies anything with a `scrub:` tag, and add only the rest to `internal/scrub/approved/<kind>.txt`
   (a new kind also needs its directory in `internal/scrub/approve_test.go`).
4. Run `make check-fixtures` and read the diff yourself before committing.
5. Write `<kind>_test.go` that replays the fixtures through `Parse` and checks the devices,
   ports, neighbours and MAC table you expect. `rackward probe <kind> -replay <dir>` shows the
   same snapshot by hand.

No device to record? A hand-written fixture is acceptable if it is marked **SYNTHETIC** in its
directory's README and in `testdata/README.md`, built from the vendor's documentation, and
replaced by a real recording later.

### 5. Documentation
Add a section to [docs/setup-guide.md](docs/setup-guide.md): how to create a read-only identity on
the source, a command that proves it works, one that proves it **can't** change anything, the
config entry, and known quirks. Add a row to the guide's "verified" table only for steps you ran
against a real device.

## Translating

Adding a language, or finishing one, takes one file and no Go: see [docs/translating.md](docs/translating.md). New texts in the
web app go through `t("…")`; you never have to translate them yourself.

## Pull requests

- Keep each pull request to one change, with tests.
- Explain *why* in the description; the diff shows *what*.
- Screenshots of UI changes come from `rackward serve --demo`, never from a real network.

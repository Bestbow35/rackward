# Dependencies

Survey taken **2026-11-21** (plan §2 says "verify before pinning"). Re-check at M0
when running `go get`. Policy: prefer a release that has been out ≥ 14 days unless
a newer one fixes a bug we actually hit. Pins live in `go.mod` / `web/package-lock.json`;
this file records *why* each one is there.

## Toolchain

| Tool | Version at survey | Status on dev box | Notes |
|---|---|---|---|
| Go | 1.27.5 | ✅ installed in `~/.local/go` (2026-11-21; 1.27.5 on 2026-12-12), on PATH via `~/.bashrc` | |
| Node.js | 22.x | installed (v22.22.1) | Fine for the Vite build. |
| golangci-lint | 2.15.0 | ✅ installed in `~/go/bin` | For `make lint` / CI. |
| sqlite3 CLI | 3.46.1 | ✅ installed (apt) | Optional, handy for inspecting `rackward.db`. |
| snmpwalk (net-snmp) | 5.9.4 | ✅ installed (apt) | Needed in M8 to record SNMP fixtures. |

Install Go (no sudo, user-local):
```sh
curl -fsSLo /tmp/go.tgz https://go.dev/dl/go1.27.5.linux-amd64.tar.gz
rm -rf ~/.local/go && tar -C ~/.local -xzf /tmp/go.tgz
echo 'export PATH="$HOME/.local/go/bin:$HOME/go/bin:$PATH"' >> ~/.bashrc
go version
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
```
Optional CLI tools (Debian/Ubuntu): `sudo apt install sqlite3 snmp`.

## Go modules

| Module | Latest at survey | Use | Decision |
|---|---|---|---|
| `modernc.org/sqlite` | v1.62.0 | SQLite driver, pure Go | **Use.** Open with `_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)`. |
| `github.com/pressly/goose/v3` | v3.30.1 | Migrations | **Use** with `goose.NewProvider` + `embed.FS`. |
| `go.yaml.in/yaml/v3` | v3.0.6 | Config parsing | **Use.** `gopkg.in/yaml.v3` is archived/unmaintained; `go.yaml.in/yaml/v3` is the maintained drop-in from the YAML org. v4 just released — skip until it settles. |
| `github.com/gosnmp/gosnmp` | v1.47.0 | SNMP v1/v2c/v3 (M8) | **Used** v1.47.0 (2026-10-23). Only Walk/BulkWalk are called (GETNEXT/GETBULK, never Set): decision 0017. |
| `github.com/nicholas-fedor/shoutrrr` | v0.25.0 | Notifications (M6) | **Used** v0.23.0 (2026-11-03; v0.25.0 of 11-17 and v0.24.0 of 11-11 were < 14 days old). `containrrr/shoutrrr` last released 2023-08 — confirmed stale. Compiles in every service (MQTT, XMPP, OAuth2 deps): binary 15.5 → 20.9 MB. Only `SendContext` and the router's scheme lookup are used (decision 0013). |
| `github.com/gorilla/websocket` | v1.5.3 | WebSocket client for the TrueNAS JSON-RPC API (M7) | **Used** `v1.5.4-0.20240701034025-d67f41855da4`: v1.5.3, the latest tag, makes masking keys with `math/rand` ([GO-2026-6278](https://pkg.go.dev/vuln/GO-2026-6278)) and the fix is only on the default branch; move to the next tag when there is one. Already in the binary through shoutrrr (MQTT), so no new module. Chosen over `coder/websocket`, decision 0005's candidate (decision 0016). Dial with our TLS config, read limit 64 MB, deadlines from ctx. |
| `github.com/prometheus-community/pro-bing` | v0.9.1 | ICMP checks (M5) | **Used** (M5, v0.9.1 of 2026-06-29; pulls `golang.org/x/net`, at v0.64.0 since 2026-12-12: see its row). Tries unprivileged ICMP first, then a raw socket (`CAP_NET_RAW`); handle both in deploy. |
| `golang.org/x/crypto` | v0.59.0 | bcrypt for the admin password (M3, decision 0009) | **Use** v0.60.0 (was v0.58.0; v0.59.0 was 10 days old). `bcrypt`, and since M26 `ssh` (restarting a listed unit, decision 0042). Raised by `x/net` v0.64.0 (2026-12-12). |
| `golang.org/x/term` | v0.48.0 | No-echo password prompt in `rackward hash-password` | **Use** v0.48.0 (was v0.47.0, same reason; raised by `x/net` v0.64.0 on 2026-12-12). |
| `golang.org/x/net` | v0.64.0 | `html` for reading pages (Home); also pulled by `pro-bing` | **Use** v0.64.0 (2026-12-08, was v0.62.0). Taken at 4 days old, against the usual wait: it fixes GO-2026-7051 (excessive CPU in IDNA processing), which govulncheck found reachable from `internal/media`. From the Go team, like the toolchain. |
| `github.com/coreos/go-oidc/v3` | v3.22.0 | Signing in with another app (decision 0146) | **Use** v3.22.0 (2026-12-03, 24 days old). Checks the ID token's signature, issuer, audience and expiry; the nonce is ours (`internal/oidc`). Pulls `github.com/go-jose/go-jose/v4` v4.1.8. |
| `golang.org/x/oauth2` | v0.38.0 | The code exchange with PKCE (decision 0146) | **Use** v0.37.0: it was in the build already, through `shoutrrr`. |
| `github.com/modelcontextprotocol/go-sdk` | — | MCP server (M31) | **Not used** (decision 0071). A tools-only, read-only server over Streamable HTTP with JSON answers is one JSON-RPC handler: `internal/mcp` writes it by hand on the stdlib, so the package imports nothing that could write. |
| `github.com/luthermonson/go-proxmox` | v0.10.0 | Proxmox client | **Don't start with it.** API is simple; call REST directly (plan §2). Revisit if auth/pagination gets painful. |
| `github.com/unpoller/unifi/v5` | v5.31.0 | UniFi client | **Don't start with it.** Same reasoning; useful as a reference for endpoint shapes. |

Stdlib covers: HTTP routing (`net/http` method+wildcard patterns), logging (`log/slog`),
CLI (`flag`), SSE (plain `http.Flusher`), embedding (`embed`).

## Data

| Source | Version | Use | Notes |
|---|---|---|---|
| Ubiquiti public device catalog (`static.ui.com/fingerprint/ui/public.json`) | `8f35c6d9…` (M4, 2026-11-21) → 538 codes | UniFi model code → SKU + product name (decision 0003) | 701 devices / ~830 KB at survey. Reuse terms unstated → ship only a derived code→SKU table. |
| NetBox `devicetype-library` | `87aa4703…` (2026-11-21, `CATALOG_REF` in the Makefile) → 14,701 types, 383 KB | Embedded port catalog (decision 0003) | **CC0.** 15,641 device types / 474 vendors / 15.8 MB raw YAML at survey. Use `device-types/` only; never ship `elevation-images/` (1.08 GB, vendor renders). |
| homarr-labs `dashboard-icons` | `a3b1928c…` (2026-12-08, `ICONS_REF` in the Makefile) → 370 app icons, 5.5 MB | Bundled app icons on Home (M32, decision 0065) | **Apache-2.0** (notice in `THIRD_PARTY.md`). Only the apps Rackward recognises seven for custom media apps and what runs in a Kubernetes cluster, and the sources' logos (`make icons`), never the whole set; never fetched at run time. |
| gethomepage `homepage` | `v2.9.1` (`HOMEPAGE_REF`, `internal/widgets/common.go`) | The home widgets are ported from it (M32–M35, decision 0065) | **GPL-3.0.** Not a Go/npm dependency: its widget logic is rewritten in Go; each ported file says so in its header (`THIRD_PARTY.md`). |

## Protocols written by hand

| Protocol | Revision | Where | Notes |
|---|---|---|---|
| MCP (Model Context Protocol) | **2026-07-28** (current at build, 2026-12-09); also answers 2025-11-25, 2025-06-18, 2025-03-26 | `internal/mcp` (M31, decision 0071) | Streamable HTTP, JSON answers only. Modern: stateless, `_meta` version + capabilities, `MCP-Protocol-Version` / `Mcp-Method` / `Mcp-Name` headers checked, `server/discover`, `resultType`, `ttlMs` + `cacheScope` on lists. Legacy: `initialize`, `ping`, no session ID. Re-check on the next spec release: <https://modelcontextprotocol.io/specification/versioning>. |
| Prometheus text exposition | 0.0.4 | `internal/metrics` (M28, decision 0056) | |

## Web

Pinned in M3 (2026-11-21) with exact versions in `web/package.json`, each ≥ 14 days old:
`react`/`react-dom` 19.3.1, `@xyflow/react` **12.12.1** (13.0.x was 4 days old and a new major),
`vite` **8.3.7** (8.3.6 until 2026-12-20, then GHSA-p4f5-76q4-ffq7: dev server only), `@vitejs/plugin-react` **6.2.1**, `typescript` 7.0.2 (the
native compiler: `tsc --noEmit` works with our strict config), `@types/react`/`@types/react-dom` 19.3.0.
Added 2026-12-04 (dev only, `make web-test`): `vitest` **5.1.1** (5.1.2 was 9 days old; peer range covers Vite 8), for the
map's layout maths. Installed with `--legacy-peer-deps`: npm 9.2's resolver fails on it, and all of vitest's peers are optional.

| Package | Latest at survey | Notes |
|---|---|---|
| `react`, `react-dom` | 19.3.1 | |
| `@xyflow/react` | 13.0.2 | Major bumped recently — read the migration notes before copying older examples. |
| `vite` | 8.3.8 | Rolldown-based. |
| `@vitejs/plugin-react` | 6.3.0 | Confirm peer range matches Vite 8. |
| `typescript` | 7.0.2 | Published today — 7.x is the native (Go) compiler. If tooling breaks, pin the last 6.x / 5.x and note it here. |

## Vendor API notes to verify against the lab

- **TrueNAS:** use **JSON-RPC over WebSocket** — on 25.10.3, REST v2.0 returns 403 for API keys
  (decision 0005). M7 uses `github.com/gorilla/websocket` (decision 0016).
- **UniFi:** the classic controller endpoints (`/api/s/<site>/stat/device`, `/stat/sta`)
  carry port tables + LLDP; UniFi OS consoles prefix them with `/proxy/network`.
  M1 (2026-11-21): the classic endpoints with a View Only session give everything M1 needs
  (`stat/device` port + LLDP tables, `stat/sta` client ports, `v2/api/site/<site>/device`
  for Protect/Access). The Integration API isn't used; it answers 401 to a session login.
- **MikroTik:** RouterOS v7 REST maps CLI paths to `/rest/...`; `ethernet/monitor`
  is a POST command (`/rest/interface/ethernet/monitor` with `{"numbers":"sfp1","once":""}`).
- **MikroTik SwitchOS:** no official API. Web UI data files fetched with HTTP digest auth;
  values are often hex-encoded in a loose JSON-like syntax. References: `lanrat/python-mikrotik-swos`,
  `python-switchos` (PyPI). Read them for endpoint shapes; check licenses before porting code.
  Go stdlib has no digest auth client — implement RFC 7616 (MD5) in the collector (small).
  Verified against SwOS 2.18 (`/link.b`, `/sys.b`); format notes in `internal/collector/swos/README.md`.
- **Proxmox:** guest MACs come from VM/LXC config (`net0: virtio=02:..,bridge=vmbr0`),
  which `VM.Audit` covers. Guest-agent IPs: covered by PVEAuditor on PVE 9, not PVE 8
  (setup guide §2). Verified against PVE 9.2.

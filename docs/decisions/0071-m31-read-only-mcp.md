# 0071 — M31: the read-only MCP server
Status: accepted
Date: 2026-12-09
Builds on: 0022 (it dropped the MCP server; 0050 reopened it read-only), 0050 (the rules for M27–M31), 0055 (tokens), 0057
(notes)
Amends: the M31 checklist in five places (below): the protocol's methods, how tools reach the data, notes and the
recovery plan under the mcp scope, who may call `/mcp`, the device page's place

## Context
M31 lets an AI assistant ask Rackward about the lab through MCP, read-only by construction. The plan asked for "MCP's
Streamable HTTP transport with JSON responses (JSON-RPC 2.0: `initialize`, `ping`, `tools/list`, `tools/call`)" at "the
current revision at build time". On 2026-12-09 that revision is **2026-07-28** (stable since 2026-07-28). It made MCP
stateless: `initialize`, `notifications/initialized`, `Mcp-Session-Id`, the GET stream and `ping` are gone. Each request
carries its version and client capabilities in `_meta`, the HTTP headers repeat the method and tool name, and
`server/discover` replaces the handshake. Clients still on 2025-11-25 (most desktop clients at the time) open with
`initialize`.

## Decision
**Both eras, modern first.** `internal/mcp` speaks 2026-07-28 and, for clients that send no `_meta` version, 2025-11-25,
2025-06-18 and 2025-03-26. The revision allows a server to do both and pick per request. Modern: `server/discover`,
`tools/list`, `tools/call`. The headers are checked against the body (400 `-32020`), an unsupported version gets 400
`-32022` with the supported list, and the cacheable results say `cacheScope: "private"` (answers depend on the token)
and `ttlMs` one hour. Legacy: `initialize` and `ping` as the plan listed them, with no session ID (nothing is kept, so
none is needed). GET and DELETE answer 405 for both. The revisions are recorded in `docs/dependencies.md`.

**Hand-written, no SDK.** A tools-only server answering JSON is one JSON-RPC handler. Written on the standard library,
`internal/mcp` imports **no other Rackward package**: stronger than the plan's "may not import `internal/actions`", and
tested (`go list -deps`).

**Tools read the API's own read routes, in-process, not the store.** The plan says "answering from the store with the data
the UI shows". The tools ask a `Reader` for paths like `/api/devices/{id}`. `internal/api` serves those from its mux
without a network hop, after the token was checked once on `POST /mcp`. Only patterns in `mcpRoutes` are served (17
GETs; anything else is refused before it runs). So "read-only by construction" holds three ways: the package has only a
GET, the reader only serves allow-listed GET patterns, and none of those writes. Answers are what the pages show,
blast radius and root causes included, with no second copy of the logic to drift.

**The 14 tools** are the plan's: search, device, what_changed, impact, why_down, alerts, find, exposure, backups,
updates, certificates, ipam, notes, dr_document. All `readOnlyHint: true, destructiveHint: false, idempotentHint: true,
openWorldHint: false`. Choices inside them:
- A device is named by its ID, name, hostname, management address or a MAC, else the only name containing the text.
  Several matches are listed for the model to choose.
- Answers are ordered objects, names before IDs, with empty fields left out. Each answer is returned as
  `structuredContent` and as its JSON text, for clients that read only text; no `outputSchema`. Lists page by
  `limit` (≤ 100) and `cursor`. One device's sections list 40 items and say how many more.
- `what_changed` reads events newest first until `since` (default 7 days), at most 2,000, and says when it stopped
  short. Events have no time filter in the API, so the tool pages with `before`.
- `find` gives the cable path as the switch port plus the wall jacks wired to it (M23). Patch-panel hops inside a rack
  aren't listed: the jack trace already ends at the switch port.
- `why_down` without arguments is "what is down now": devices, services and open incidents.
- `dr_document` is the Markdown in parts of about 16,000 characters, cut at line breaks.
- Mistakes (unknown device, a bad `since`, an argument the tool doesn't take) are the tool's answer with `isError: true`,
  so the model can fix them. Only an unknown tool is a protocol error (`-32602`).

**Notes and the recovery plan open to the mcp scope.** M27 kept notes and the DR document away from `read` tokens (they
hold what people typed). M31's checklist names `notes` and `dr_document` tools, and the `mcp` scope is its own explicit
opt-in, shown with a warning on the token page. One guard is added: a note the app flags `secret_warning` (it looks like
it holds a password or key) has its text **withheld**, and the answer says to read it in Rackward. The DR document
already holds no secret (M22's check). The M27 secret scan now also runs over every tool's answer.

*Corrected 2027-01-01 (GHSA-hcqj-52x5-c5ch, GHSA-rqxx-8cc7-8m5r):* only a note opened by its ID was withheld. Searches, lists
and the DR document, which holds notes in full, gave the flagged text. Now `internal/api/withhold.go` takes it out of whatever
an MCP tool reads, before a snippet or the document is made, flagged titles too; a search finds such a note only by what is
still shown of it. What the owner reads or downloads is unchanged.

**Who may call `/mcp`.** With a login (`password`, `proxy`): a token with the `mcp` scope, as a Bearer header, and nothing
else. `POST /mcp` is the one route a token may POST to; an `mcp` token reads no `/api` route and no other token opens
`/mcp`. A browser session is refused: an assistant should have a key of its own, revocable on its own. With
`auth: none`, `/mcp` is open like the rest of the API. Cross-origin posts are refused by the existing CSRF guard (the
revision's Origin check).

**The device page gains `place`** (rack and units, floor) in `GET /api/devices/{id}`: the device tool needs it, and the
floors route computes Wi-Fi coverage on every call. It uses M30's export lookup.

**`rackward mcp -url … -token-file …`** is the stdio bridge for clients that only start local commands. It relays one
message per line, adds the headers the revision wants (and the version a legacy `initialize` agreed on), turns an HTTP
refusal into a JSON-RPC error with the request's ID, and logs only to stderr. It warns when the token file can be read by
others.

**The token page** offers the **MCP (AI assistants)** scope and shows the setup to copy: Claude Code over HTTP, Claude
Desktop or any local-command client through the bridge, and the URL and header for any client. A warning says that
what the assistant reads goes to its AI provider. The shown-once token for an `mcp` scope comes with the Claude Code
command filled in. `docs/integrations.md` documents the same snippets (a test keeps them equal).

## Consequences
- No dependency added. When MCP's next revision lands, `modernVersions` and the checks in `dispatch` are the places to
  change. The legacy path can be dropped once clients have moved.
- The tools follow the pages: a field renamed in an API DTO breaks a tool quietly. `TestMCPToolsOnDemo` runs every tool
  on the demo lab and checks the answers that matter (the Done-when questions, the device fields, find, paging).
- Whatever a client reads leaves the lab for its provider. That is the owner's choice per token, said where the token is
  made.

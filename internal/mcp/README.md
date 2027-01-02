# internal/mcp — M31 (decision 0071)
Rackward's read-only MCP server and the stdio bridge. Standard library only: the package imports **no other Rackward
package** (`TestImportsNothingOfRackward`), so it can't reach `internal/actions`, the store or a write route.

- `Server` (an `http.Handler`, mounted at `/mcp` by `internal/api`): Streamable HTTP, one JSON-RPC message per POST, JSON
  answers only (no SSE). `GET`/`DELETE`/others → 405 `Allow: POST`; not `application/json` → 415; over `MaxBody` (1 MiB)
  → 413; a batch → 400; a notification or a client's answer → 202, no body.
- Revisions (`SupportedVersions`): **modern** `2026-07-28` (stateless): a request whose `_meta` names
  `io.modelcontextprotocol/protocolVersion`. Checked: a supported version (else 400 `-32022` with `{supported,
  requested}`), `MCP-Protocol-Version` header equal to it, `Mcp-Method` = method, `Mcp-Name` = tool name on `tools/call`
  (else 400 `-32020`; `=?base64?…?=` values decoded first), `clientCapabilities` present (else 400 `-32602`). Methods:
  `server/discover`, `tools/list`, `tools/call`; anything else 404 `-32601` (`initialize` and `ping` too). Results carry
  `resultType: "complete"` and `_meta["io.modelcontextprotocol/serverInfo"]`; discover and tools/list add
  `ttlMs` (1 h) and `cacheScope: "private"`. **Legacy** `2025-11-25`, `2025-06-18`, `2025-03-26`: no `_meta` version;
  `initialize` (echoes a supported version, else 2025-11-25), `ping`, the tools; errors answer 200. No session ID is ever
  given out; an unknown version header is 400 `-32022`.
- Tools (`tools`, filled by `tool_lab.go` and `tool_pages.go`): search, device, what_changed, impact, why_down, alerts,
  find, exposure, backups, updates, certificates, ipam, notes, dr_document. Each is `readOnlyHint`, takes a JSON Schema
  object with `additionalProperties: false`, and reads only through `Reader.Get(ctx, path)`. Answers are `O` (ordered,
  names before IDs, empty fields left out), returned both as `structuredContent` and as JSON text. Lists page with
  `limit` (default 20, ≤ 100) and `cursor`/`next_cursor` (an offset); single-object sections list ≤ 40 then "N more".
  A bad argument, an unknown device or a refused read is the tool's answer (`isError: true`), not a protocol error; an
  unknown tool is `-32602`. Notes flagged `secret_warning` are withheld by the API before a
  tool reads them (`internal/api/withhold.go`): text, snippet, a flagged title, the recovery document. `find` and `ipam` give an address'
  `written_down`: its name and status (decision 0199). `ipam` finds a renamed subnet by either name, and gives its `reported_name` (0200).
- `Bridge` (`rackward mcp`): stdio ↔ POST, one message per line. Sets `Authorization`, `Accept`, `MCP-Protocol-Version`
  (from `_meta`, or the version a legacy `initialize` agreed on), `Mcp-Method`, `Mcp-Name`. An HTTP refusal without a
  JSON-RPC body becomes a `-32603` error with the request's ID; notifications get no line. Logs to stderr only.

The routes a tool may read are `internal/api`'s `mcpRoutes` (GETs only); `TestMCPReadOnly` and
`TestNoSecretsThroughTokens` (every tool's answer scanned for planted secrets) hold the rest.

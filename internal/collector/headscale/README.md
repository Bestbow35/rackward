# collector/headscale — decision 0178
The machines of a Headscale server. Setup guide §11c.

| Call | Raw file | Gives |
|---|---|---|
| `GET /api/v1/node` | `nodes.json` | machines: names, owner, addresses there, connected, key's end, routes (needed) |
| `GET /api/v1/apikey` | `apikeys.json` | when Rackward's own key ends; the other keys are dropped at once |
| `GET /version` | `version.json` | the server's version |
| — | `_server.json` | the address read, and when |

- **API keys can't be limited.** Nothing but GET is sent; `httpx` refuses the rest.
- Machine keys, node keys and the key a machine signed in with aren't kept, not even in a recording.
- Tried on 0.29.9. `approvedRoutes` is there since 0.26; without it the routes are listed as not read.
- A route counts as open when it is offered **and** approved. `0.0.0.0/0` and `::/0` together are an exit node.
- "Never expires" is `null`; older versions send the year 1.
- The machines are `Snapshot.PrivateNets`, never devices: `internal/diff/privatenet.go` notes which device each is.
- Keys are health items (`vpn_key`) of the server. None for ephemeral machines, nor 30 days after a key ended.

# collector/proxy — M11 (decision 0025), Pangolin (decision 0158)
Reverse proxies and tunnels: `caddy`, `npm` (Nginx Proxy Manager), `traefik`, `cloudflare` (Tunnel), `pangolin`. Five kinds,
one package. Each reports `Snapshot.Routes` (name → backend, TLS, enabled); the proxies on the network also report
their own **observed** device (by the address in their URL; correlate merges it with the guest that has it) and,
when health is due, one `model.Health` of kind `cert` per TLS name.

- Read-only. Caddy: GET `/config/apps/http` through the read-only window (setup guide §11b), never the admin API itself, and never
  the whole config: `apps.tls` holds DNS providers' API keys in plain text.
  NPM (and NPMplus, whose token is a cookie): one allow-listed `POST /api/tokens`, then GET `/api/nginx/proxy-hosts?expand=certificate`. Traefik: GET
  `/api/http/routers` and `/services`. Cloudflare: GET `/accounts`, `/accounts/<id>/cfd_tunnel`,
  `/cfd_tunnel/<id>/configurations`, with a token that can only read tunnels.
- Fetch records `_proxy.json` (where the proxy is) and `certs.json` (`ReadCerts`: one TLS handshake per name on
  `tls_port`, SNI = the name, 5 s each, 4 at a time; the certificate is inspected, nothing is sent). Parse is pure
  over those files, so fixtures cover certificates too.
- Caddy: every `reverse_proxy` under a `host` matcher, walking subroutes; TLS = the server listens on 443 or has
  TLS connection policies. NPM: a route per domain and per custom location; TLS = a certificate is set; NPM's
  `expires_on` fills in when the handshake fails. Traefik: `Host(...)` hosts × the router's service's servers.
  Cloudflare: ingress rules with a hostname; `http_status:` and catch-alls skipped; a tunnel with no remote config
  (run from a local file) is a warning.
- Pangolin (`pangolin.go`): GET `/v1/org/<org>/resources`, page by page; a route per enabled target. `Route.Login` says what a visitor
  must get past first (`model.LoginNone` = nothing); a `tcp` / `udp` resource is a route with `Port` + `Protocol` and no `Host`. The
  list doesn't say what a target speaks, so `Backend` has no scheme (`model.ParseBackend`). A site that is offline changes nothing:
  its names are still public.
- Fixtures: `testdata/{caddy,npm,traefik,cloudflare,pangolin}/` (synthetic, from each vendor's API docs); tests in
  `proxy_test.go` (parsers, a TLS handshake against a test server, Caddy and NPM end to end over httptest).

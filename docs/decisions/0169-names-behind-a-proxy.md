# 0169 — Names behind a reverse proxy are checked too

Status: accepted
Date: 2026-12-28

## Context
On many Docker hosts only the reverse proxy publishes a port; it reaches the apps over a Docker network. Domains showed their names and mostly the right container, but those apps had no
check and no card on Home: the port checks can't reach them. A cluster's apps had the same problem, and 0143 solved it by checking their names.

## Decision
- **A proxy's name is checked as a cluster app's name is** (0143, `service.source = 'name'`), with the same rules: only when it resolves to addresses of one's own, only once it has answered,
  no wildcards or paths that are patterns, and one removed by hand stays away. It has a card on Home that opens it.
- **Only when nothing behind it is checked yet.** An app with a published port keeps its one check and one card. When a port is found later, the name's check goes. A proxy names a container's
  own port and Rackward checks the published one, so a port hint keeps both (`service_hint.inner_port`).
- **It belongs to the container or device the route leads to**, and to the proxy when that isn't known. Then the proxy's own name says nothing about the app, and isn't used to recognise it.
- **A site is one name.** Paths beside the whole host (`/api`, a login's `/outpost…`) are part of it. A host that only has paths gets its shortest one per device.
- **Not for tunnels:** Cloudflare's and Pangolin's names are answered on the internet. A cluster's name stays the cluster's, also when a proxy has it too.
- **One problem, not seventy:** a proxied name depends on the check at its proxy's port 443, then on the proxy's machine, then on its own app. Names that fail together are grouped under the proxy.
- **One place says what is behind a route** (`internal/backend`), for Domains, Exposure and the check loop.

## Consequences
- One small migration (00083) and no new permission. New connections: a GET per name from the check loop, to the proxy.
- After the update, apps behind a proxy that had no check get one, and a card. There is no switch per source: `services.discover: false` stops it with all other discovery, and a card can be
  hidden or its service removed.
- With a login in front (`forward_auth`), an answer may only prove that the login works. The card doesn't say so yet: most proxies don't tell Rackward.
- A name is asked on 443, or 80 without TLS. The sources don't report other ports, so a name served only on one of those gets no check, or that of what the proxy answers for it on the usual port.

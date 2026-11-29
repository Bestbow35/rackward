# 0025 — M11: domains, reverse proxies and certificates
Status: accepted
Date: 2026-11-23
Amends: 0022 (M11's checklist named `cert_expiring` / `cert_expired` events), 0016 (a fifth health kind)

## Context
M11 asks for the names reverse proxies and tunnels serve, the chain from a name to the switch port behind it,
each name's certificate with alerts before it expires, and start page links on the domain. The lab had no proxy:
the owner added a Caddy LXC and a Nginx Proxy Manager LXC (both native installs) and has a domain with a
Cloudflare Tunnel. Traefik is built from its API docs.

Found while designing:
- **Caddy's admin API has no authentication** and can rewrite the whole config (`POST /load`); it listens on
  `localhost:2019` for that reason. Exposing it to read it would hand anyone a write API.
- **None of the proxies' APIs say when a certificate expires** except NPM's certificate list. Caddy and Traefik
  only say *that* a name uses TLS.
- Caddy's local CA issues **12-hour** certificates that renew with 4 hours left. A fixed "14 days" threshold would
  report them as expiring all the time.
- A proxy's own address is all its API gives about where it runs. Proxmox reports that address on the guest.

## Decision
- **Four read-only sources** in one package (`internal/collector/proxy`), each a normal source (config or Sources
  page, fixtures + parser tests): `caddy` (GET `/config/` through a **read-only window**: a Caddy site on another
  port that only passes `GET /config*` to `localhost:2019`, behind basic auth, setup guide §11b), `npm` (one login
  POST `/api/tokens`, allow-listed, then GETs as a user with **View Only** permissions), `traefik` (its API is
  read-only by design; optional basic auth), `cloudflare` (an API token with only **Account › Cloudflare Tunnel ›
  Read**; tunnels and their ingress rules; a tunnel run from a local config file is listed with a warning).
- **Routes** (`model.Route`: host, path, backend URL, TLS, enabled, source) travel with the cycle like service
  hints: snapshot → correlate (DeviceID of the proxy) → diff (a source that answered replaces its routes, a failed
  one keeps them, a removed one loses them) → the `route` table (migration `00019`), rewritten each cycle.
  **Routes raise no events** in v1: a proxy config change isn't something to be paged about.
- **The proxy's device** is an **observed** record with the address from the source's URL. It merges with the
  guest that has that address (correlate's management-IP rule; an observed record never vetoes a guest), so the
  routes and certificates land on the LXC/VM. Nothing is guessed when no device has the address: it shows as its own
  device of kind *other*.
- **Certificates are read with a TLS handshake** to the proxy's HTTPS port (default 443), SNI = each TLS name, when
  health is due (`schedule.health`), 5 s each, 4 at a time. The certificate is inspected (`InsecureSkipVerify` on
  that connection only; nothing is sent over it) and whether it verifies for the name against the system roots is
  recorded as *trusted*. NPM's own expiry is used when the handshake fails. Cloudflare's edge certificates are
  Cloudflare's to renew and aren't read (no extra call to the internet).
- **Certificates are health items** (kind `cert`, on the proxy's device), not new event kinds: they get the Health
  page, badges, alert rules, dependency suppression and recovery messages that M7 built. `internal/health.Grade`
  raises a certificate to **warning** with `health.cert_warn` (14 days) left and **degraded** with
  `health.cert_degraded` (3 days) left or when expired, **or a fifth / a twelfth of the certificate's own lifetime if
  that is less**, so short-lived certificates warn only when their renewal failed. Degraded → `health_degraded` →
  one alert; renewed → `health_ok` → one recovery.
- **The chain** is built by the API from stored data (`/api/routes`): domain → proxy (or tunnel) → the service whose
  device and port match the backend (or a check aimed at that address) → the guest → its host → the switch ports it
  is cabled to (a bond's members in one step). Backend hosts resolve by address, by device name, and `localhost` to
  the proxy itself. An unknown backend ends the chain with its address.
- **UI**: a *Domains* page (Network), a *Reached through* / *Names it serves* card on device and service pages,
  certificates on the Health page, and start page tiles that open on their proxied name (HTTPS first, no path), with
  the direct address under *also*.

## Consequences
- A proxy's routes update every cycle; its certificates every `schedule.health` (15 min by default).
- Traefik's reader and the parts of NPM/Caddy the lab doesn't use (path routes, TLS upstreams, wildcards) are tested
  on synthetic fixtures only.
- Certificates served for a name the proxy doesn't route (a default certificate) aren't read.

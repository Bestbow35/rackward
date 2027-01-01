// Domains (M11, decision 0025): every name a reverse proxy or tunnel answers
// for, its certificate, and the chain from the name to the switch port:
// domain → proxy → service → guest → host → port. RouteChain and RoutesCard
// are also used on the device and service pages.
import { healthText } from "./healthText";
import { t, tn } from "./i18n";
import { rich } from "./rich";
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type RouteCert, type RouteDTO, type RouteStep } from "./api";
import { Icon } from "./Icons";
import { PageBar, PageHeader } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { AdminLink } from "./role";

function stepHref(s: RouteStep): string | undefined {
  if (s.kind === "service" && s.service_id) return href({ page: "services", id: s.service_id });
  if (s.kind === "port" && s.device_id) return href({ page: "device", id: s.device_id, port: s.port });
  if (s.device_id) return href({ page: "device", id: s.device_id });
  return undefined;
}

const stepWord: Record<RouteStep["kind"], string> = {
  domain: t("Domain"),
  proxy: t("Proxy"),
  tunnel: t("Tunnel"),
  service: t("Service"),
  backend: t("Backend"),
  guest: t("Runs on"),
  host: t("Host"),
  device: t("Device"),
  port: t("Cabled to"),
  forward: t("Port forward"),
  upnp: "UPnP",
  vpn: "VPN",
};

/** Its public side isn't on this network (model.Route.Tunnel). */
const tunnel = (r: { proxy: string }) => r.proxy === "cloudflare" || r.proxy === "pangolin";

function dotFor(status?: string): string {
  if (status === "up") return "up";
  if (status === "down") return "down";
  if (status === "gone") return "gone";
  return "";
}

/** A route's chain as a row of linked hops. */
export function RouteChain({ chain, compact }: { chain: RouteStep[]; compact?: boolean }) {
  return (
    <ol className={`chain ${compact ? "chain-compact" : ""}`}>
      {chain.map((s, i) => {
        const to = stepHref(s);
        const dot = dotFor(s.status);
        const body = (
          <>
            {!compact && <span className="chain-kind">{stepWord[s.kind]}</span>}
            <span className="chain-label">
              {dot && <span className={`dot dot-${dot}`} />}
              {s.label}
            </span>
            {!compact && s.detail && s.kind !== "domain" && <span className="chain-detail">{s.detail}</span>}
          </>
        );
        return (
          <li key={i} className={`chain-step chain-${s.kind}`} title={s.detail}>
            {to ? <a href={to}>{body}</a> : <span>{body}</span>}
          </li>
        );
      })}
    </ol>
  );
}

export function certClass(c?: RouteCert): string {
  if (!c) return "";
  return c.status === "degraded" ? "bad" : c.status === "warning" ? "warn" : c.status === "ok" ? "good" : "muted";
}

export function CertBadge({ c }: { c?: RouteCert }) {
  if (!c) return <span className="muted small">—</span>;
  const when =
    c.days_left === undefined
      ? healthText(c.summary)
      : c.days_left < 0
        ? t("expired")
        : c.days_left < 2
          ? t("{n} h left", { n: Math.max(0, Math.round(c.days_left * 24)) })
          : tn(Math.floor(c.days_left), "{n} day left", "{n} days left");
  const title = [healthText(c.summary), c.issuer, c.trusted ? t("publicly trusted") : t("not publicly trusted"), c.read_at ? t("checked {when}", { when: timeAgo(c.read_at) }) : ""]
    .filter(Boolean)
    .join("\n");
  return (
    <span className={`cert-badge cert-${c.status}`} title={title}>
      <Icon name="lock" size={13} /> {when}
    </span>
  );
}

/** Routes reaching a device or a service, for its page. Draws nothing when none do. */
export function RoutesCard({ deviceId, serviceId }: { deviceId?: string; serviceId?: number }) {
  const [routes, setRoutes] = useState<RouteDTO[]>([]);
  useEffect(() => {
    api
      .routes()
      .then(setRoutes)
      .catch(() => setRoutes([]));
  }, [deviceId, serviceId]);
  const mine = routes.filter((r) =>
    serviceId
      ? r.service_id === serviceId
      : r.proxy_id === deviceId || r.chain.some((s) => s.device_id === deviceId && s.kind !== "port"),
  );
  if (mine.length === 0) return null;
  const asProxy = deviceId && mine.every((r) => r.proxy_id === deviceId);
  return (
    <section className="card routes-card">
      <h3>{asProxy ? t("Names it serves") : t("Reached through")}</h3>
      <ul className="routes-list">
        {mine.map((r) => (
          <li key={r.source + r.host + (r.path ?? "") + r.backend}>
            <div className="routes-head">
              <a href={r.url} target="_blank" rel="noopener noreferrer" className="route-host">
                {r.host}
                {r.path}
              </a>
              <CertBadge c={r.cert} />
              {!r.enabled && <span className="badge">{t("off")}</span>}
            </div>
            <RouteChain chain={r.chain.slice(1)} compact />
          </li>
        ))}
      </ul>
    </section>
  );
}

export function DomainsPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [routes, setRoutes] = useState<RouteDTO[] | null>(null);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [open, setOpen] = useState<string | null>(null);

  const reload = useCallback(() => {
    api
      .routes()
      .then((r) => (setRoutes(r), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : t("Could not load the domains."));
      });
  }, [onLoggedOut]);
  useEffect(reload, [reload]);
  const stream = useStream({ onEvents: () => undefined, onCycle: reload, onChecks: reload, onError: () => undefined });

  const shown = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return (routes ?? []).filter((r) => {
      const hay = [r.host, r.path, r.proxy_label, r.source, r.backend, ...r.chain.map((s) => s.label)].join(" ").toLowerCase();
      return words.every((w) => hay.includes(w));
    });
  }, [routes, q]);

  const expiring = (routes ?? []).filter((r) => r.cert && (r.cert.status === "warning" || r.cert.status === "degraded")).length;
  const proxies = new Set((routes ?? []).map((r) => r.source)).size;

  return (
    <div className="page">
      <PageBar stream={stream} current="domains" />
      <main className="page-body">
        <PageHeader
          title={t("Domains")}
          sub={
            routes && (
              <>
                {t("{names} on {proxies}", { names: tn(routes.length, "{n} name", "{n} names"), proxies: tn(proxies, "{n} proxy", "{n} proxies") })}
                {expiring > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {tn(expiring, "{n} certificate needs a look", "{n} certificates need a look")}
                    </span>
                  </>
                )}
              </>
            )
          }
        >
          <label className="home-search">
            <Icon name="search" size={16} />
            <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("Search names, apps, hosts")} aria-label={t("Search")} />
          </label>
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {routes && routes.length === 0 && (
          <section className="card">
            <h3>{t("No proxies or tunnels yet")}</h3>
            <p className="muted">
              {rich("Add your reverse proxy (Caddy, Nginx Proxy Manager, Traefik), Cloudflare Tunnel or Pangolin on the {sources} page. Rackward then shows every name it serves, the certificate behind it, and the path from the name to the switch port.", {
                sources: <AdminLink to={{ page: "sources" }}>{t("Sources")}</AdminLink>,
              })}
            </p>
          </section>
        )}

        {shown.length > 0 && (
          <section className="card dom-card">
            <table className="tbl dom-tbl no-stack">
              <thead>
                <tr>
                  <th>{t("Name")}</th>
                  <th>{t("Proxy")}</th>
                  <th>{t("Goes to")}</th>
                  <th>{t("Certificate")}</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((r) => {
                  const k = r.source + "|" + r.host + (r.path ?? "") + "|" + r.backend;
                  const target = r.chain.find((s) => s.kind === "service" || s.kind === "backend");
                  const where = r.chain.find((s) => s.kind === "guest" || s.kind === "device");
                  return (
                    <Fragment key={k}>
                      <tr className={`dom-row ${r.enabled ? "" : "dom-off"}`} onClick={() => setOpen(open === k ? null : k)} aria-expanded={open === k}>
                        <td>
                          <a href={r.url} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()} className="route-host">
                            {r.host}
                            {r.path}
                          </a>
                          {!r.enabled && <span className="badge">{t("off")}</span>}
                          {r.enabled && r.login && (
                            <div className={`small ${r.login === "none" ? "warn-text" : "muted"}`}>
                              {r.login === "none" ? t("open to everyone: no sign-in in front") : t("asks for {login} first", { login: r.login })}
                            </div>
                          )}
                          {r.cert && r.tls && (
                            <div className="dom-cert-inline">
                              <CertBadge c={r.cert} />
                            </div>
                          )}
                        </td>
                        <td>
                          {r.proxy_label}
                          <div className="muted small">{(tunnel(r) && r.name) || r.source}</div>
                        </td>
                        <td>
                          {target && (
                            <span>
                              {dotFor(target.status) && <span className={`dot dot-${dotFor(target.status)}`} />} {target.label}
                            </span>
                          )}
                          <div className="muted small">
                            {where
                              ? where.label
                              : r.resolved
                                ? ""
                                : !target
                                  ? t("no target yet")
                                  : target.detail?.startsWith("on the ")
                                    ? target.detail
                                    : t("not a device Rackward knows")}
                          </div>
                        </td>
                        <td>
                          {r.tls ? (
                            tunnel(r) ? (
                              <span className="muted small">{r.proxy === "cloudflare" ? t("Cloudflare's edge") : t("looked after by Pangolin")}</span>
                            ) : (
                              <CertBadge c={r.cert} />
                            )
                          ) : (
                            <span className="muted small">{t("plain HTTP")}</span>
                          )}
                        </td>
                      </tr>
                      {open === k && (
                        <tr className="dom-chain-row">
                          <td colSpan={4}>
                            <RouteChain chain={r.chain} />
                            {r.cert?.summary && r.cert.status !== "ok" && <p className={`small ${certClass(r.cert)}`}>{healthText(r.cert.summary)}</p>}
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </section>
        )}
        {routes && routes.length > 0 && shown.length === 0 && <p className="muted">{t("Nothing matches “{query}”.", { query: q })}</p>}
      </main>
    </div>
  );
}

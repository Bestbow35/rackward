// Router card (M13, decision 0028): what a router reports about the networks
// it runs — WAN and gateways, networks and VLANs, port forwards, DHCP leases,
// VPN peers — on its device page. Draws nothing for a device that isn't a
// router source. Refetches after every cycle.
import { dateLocale, t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useState } from "react";
import { api, type RouterDTO, type RouterNetwork } from "./api";
import { HealthDot } from "./HealthPage";
import { href } from "./route";
import { timeAgo } from "./time";
import { dateTime } from "./timeFormat";

const addressWord: Record<string, string> = {
  public: t("public address"),
  private: t("private address: behind another router (double NAT)"),
  cgnat: t("carrier-grade NAT: the ISP shares this address"),
};

function bytes(n?: number): string {
  if (!n || n <= 0) return "";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1000 && i < u.length - 1) (v /= 1000), i++;
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
}

function DevLink({ id, name, fallback }: { id?: string; name?: string; fallback: string }) {
  if (!id) return <span className="mono">{fallback}</span>;
  return <a href={href({ page: "device", id })}>{name || fallback}</a>;
}

function NetRow({ n }: { n: RouterNetwork }) {
  return (
    <tr className={n.up ? "" : "row-off"}>
      <td>
        <span className={`dot dot-${n.up ? "up" : "down"}`} /> <strong>{n.name}</strong>
        {n.interface && n.interface !== n.name && <span className="muted mono small"> {n.interface}</span>}
      </td>
      <td className="muted">{n.role === "wan" ? "WAN" : n.role === "vpn" ? "VPN" : n.role === "lan" ? "LAN" : t("other")}</td>
      <td className="num">{n.vlan ? n.vlan : "—"}</td>
      <td className="mono small">{n.cidr ?? "—"}</td>
      <td className="mono small">{n.address ?? ""}</td>
      <td className="mono small">{n.dhcp_start ? `${n.dhcp_start} – ${n.dhcp_end}` : ""}</td>
      <td className="num">{n.leases || ""}</td>
      <td className="num">{n.hosts || ""}</td>
    </tr>
  );
}

function One({ r }: { r: RouterDTO }) {
  const [allLeases, setAllLeases] = useState(false);
  const wans = r.networks.filter((n) => n.role === "wan");
  const leases = allLeases ? r.leases : r.leases.slice(0, 12);
  return (
    <section className="card router-card">
      <h3>
        {t("Router")} <span className="muted small">· {r.kind_label} · {t("source {name}", { name: r.source })}</span>
      </h3>

      {(wans.length > 0 || r.gateways.length > 0) && (
        <div className="router-wan">
          {wans.map((n) => (
            <div key={n.name + (n.interface ?? "")} className="router-wan-row">
              <span className={`dot dot-${n.up ? "up" : "down"}`} /> <strong>{n.name}</strong>{" "}
              {n.address ? <span className="mono">{n.address}</span> : <span className="muted">{t("no address")}</span>}
              {n.address_kind && <span className="muted small"> · {addressWord[n.address_kind] ?? n.address_kind}</span>}
              {n.gateway && <span className="muted small"> · {rich("gateway {name}", { name: <span className="mono">{n.gateway}</span> })}</span>}
            </div>
          ))}
          {r.gateways.map((g) => (
            <div key={g.name} className="router-wan-row small">
              <HealthDot s={g.status} /> {t("gateway")} <strong className="mono">{g.name}</strong>{" "}
              <span className={g.status === "degraded" ? "bad" : g.status === "warning" ? "warn-text" : "muted"}>{g.summary}</span>
              <span className="muted"> · {tc("health reading", "since {when}", { when: timeAgo(g.since) })}</span>
            </div>
          ))}
        </div>
      )}

      {r.networks.length > 0 && (
        <>
          <h4>{t("Networks and VLANs")}</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>{t("Network")}</th>
                <th>{tc("network", "Role")}</th>
                <th className="num">VLAN</th>
                <th>{t("Subnet")}</th>
                <th>{t("Router")}</th>
                <th>{t("DHCP pool")}</th>
                <th className="num">{t("Leases")}</th>
                <th className="num">{t("Hosts")}</th>
              </tr>
            </thead>
            <tbody>
              {r.networks.map((n) => (
                <NetRow key={n.name + (n.interface ?? "")} n={n} />
              ))}
            </tbody>
          </table>
        </>
      )}

      <h4>{t("Port forwards")}</h4>
      {r.forwards.length === 0 ? (
        <p className="muted small">{r.missing.some((m) => m.startsWith("forwards")) ? t("Not read (see below).") : tc("port forwards", "None.")}</p>
      ) : (
        <table className="tbl">
          <thead>
            <tr>
              <th>{tc("port forward", "Rule")}</th>
              <th>{t("Listens on")}</th>
              <th>{t("Goes to")}</th>
              <th>{t("Service")}</th>
            </tr>
          </thead>
          <tbody>
            {r.forwards.map((f, i) => (
              <tr key={i} className={f.enabled ? "" : "row-off"}>
                <td>
                  {f.name || <span className="muted">{t("unnamed")}</span>}
                  {!f.enabled && <span className="badge"> {tc("port forward", "off")}</span>}
                </td>
                <td className="mono small">
                  {f.protocol} {f.ext_port || t("any port")}
                  {f.interface && <span className="muted"> {t("on {interface}", { interface: f.interface })}</span>}
                  {f.ext_ip && <span className="muted"> {t("to {address}", { address: f.ext_ip })}</span>}
                  {f.from_net && <span className="muted"> {t("from {network}", { network: f.from_net })}</span>}
                </td>
                <td className="small">
                  <DevLink id={f.device_id} name={f.device_name} fallback={f.int_ip || t("the router")} />
                  <span className="mono">:{f.int_port || f.ext_port}</span>
                  {f.device_id && f.int_ip && <span className="muted mono"> ({f.int_ip})</span>}
                </td>
                <td className="small">
                  {f.service_id ? <a href={href({ page: "services", id: f.service_id })}>{f.service_name}</a> : <span className="muted">—</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {r.peers.length > 0 && (
        <>
          <h4>{t("VPN peers")}</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>{tc("VPN", "Peer")}</th>
                <th>{t("Tunnel")}</th>
                <th>{t("Addresses")}</th>
                <th>{tc("VPN", "From")}</th>
                <th>{t("State")}</th>
              </tr>
            </thead>
            <tbody>
              {r.peers.map((p) => (
                <tr key={p.kind + p.tunnel + p.id} className={p.status_known && !p.connected ? "row-off" : ""}>
                  <td>{p.name || <span className="mono small">{p.id.slice(0, 12)}…</span>}</td>
                  <td className="small">
                    {p.kind} <span className="mono">{p.tunnel}</span>
                  </td>
                  <td className="mono small">{(p.addresses ?? []).join(", ")}</td>
                  <td className="mono small">{p.endpoint ?? ""}</td>
                  <td className="small">
                    {!p.status_known ? (
                      <span className="muted">{t("configured (state not reported)")}</span>
                    ) : p.connected ? (
                      <>
                        <span className="dot dot-up" /> {tc("VPN", "connected")}
                        {bytes(p.rx_bytes) && <span className="muted"> · ↓{bytes(p.rx_bytes)} ↑{bytes(p.tx_bytes)}</span>}
                      </>
                    ) : (
                      <span className="muted">{p.last_seen ? t("last seen {when}", { when: timeAgo(p.last_seen) }) : t("never connected")}</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}

      {r.leases.length > 0 && (
        <>
          <h4>{t("DHCP leases ({n})", { n: r.leases.length })}</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>{t("Address")}</th>
                <th>{t("Device")}</th>
                <th>MAC</th>
                <th>{t("Network")}</th>
                <th>{t("Expires")}</th>
              </tr>
            </thead>
            <tbody>
              {leases.map((l) => (
                <tr key={l.ip + (l.mac ?? "")} className={l.expired ? "row-off" : ""}>
                  <td className="mono small">{l.ip}</td>
                  <td>
                    <DevLink id={l.device_id} name={l.device_name || l.hostname} fallback={l.hostname || "—"} />
                    {l.static && <span className="badge"> {tc("DHCP", "reserved")}</span>}
                  </td>
                  <td className="mono small">{l.mac ?? ""}</td>
                  <td className="small">{l.network ?? ""}</td>
                  <td className="small muted">
                    {l.expired ? tc("DHCP", "expired") : l.expires ? dateTime(new Date(l.expires), { dateStyle: "short", timeStyle: "short" }, dateLocale) : t("never")}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {r.leases.length > 12 && (
            <button className="link-btn small" onClick={() => setAllLeases(!allLeases)}>
              {allLeases ? t("Show fewer") : t("Show all {n}", { n: r.leases.length })}
            </button>
          )}
        </>
      )}

      {r.missing.length > 0 && (
        <details className="small router-missing">
          <summary className="muted">{tn(r.missing.length, "Not read: {n} part", "Not read: {n} parts")}</summary>
          <ul className="plain">
            {r.missing.map((m) => (
              <li key={m} className="muted">
                {m}
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  );
}

/** The routers whose device this is (normally one). Draws nothing for other devices. */
export function RouterCard({ deviceId, refresh }: { deviceId: string; refresh: string }) {
  const [list, setList] = useState<RouterDTO[]>([]);
  const load = useCallback(() => {
    api
      .routers(deviceId)
      .then(setList)
      .catch(() => setList([]));
  }, [deviceId]);
  useEffect(load, [load, refresh]);
  return (
    <>
      {list.map((r) => (
        <One key={r.source} r={r} />
      ))}
    </>
  );
}

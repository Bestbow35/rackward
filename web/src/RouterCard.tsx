// Router card (M13, decision 0028): what a router reports about the networks
// it runs — WAN and gateways, networks and VLANs, port forwards, DHCP leases,
// VPN peers — on its device page. Draws nothing for a device that isn't a
// router source. Refetches after every cycle.
import { useCallback, useEffect, useState } from "react";
import { api, type RouterDTO, type RouterNetwork } from "./api";
import { HealthDot } from "./HealthPage";
import { href } from "./route";
import { timeAgo } from "./time";
import { dateTime } from "./timeFormat";

const addressWord: Record<string, string> = {
  public: "public address",
  private: "private address: behind another router (double NAT)",
  cgnat: "carrier-grade NAT: the ISP shares this address",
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
      <td className="muted">{n.role === "wan" ? "WAN" : n.role === "vpn" ? "VPN" : n.role === "lan" ? "LAN" : "other"}</td>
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
        Router <span className="muted small">· {r.kind_label} · source {r.source}</span>
      </h3>

      {(wans.length > 0 || r.gateways.length > 0) && (
        <div className="router-wan">
          {wans.map((n) => (
            <div key={n.name + (n.interface ?? "")} className="router-wan-row">
              <span className={`dot dot-${n.up ? "up" : "down"}`} /> <strong>{n.name}</strong>{" "}
              {n.address ? <span className="mono">{n.address}</span> : <span className="muted">no address</span>}
              {n.address_kind && <span className="muted small"> · {addressWord[n.address_kind] ?? n.address_kind}</span>}
              {n.gateway && <span className="muted small"> · gateway <span className="mono">{n.gateway}</span></span>}
            </div>
          ))}
          {r.gateways.map((g) => (
            <div key={g.name} className="router-wan-row small">
              <HealthDot s={g.status} /> gateway <strong className="mono">{g.name}</strong>{" "}
              <span className={g.status === "degraded" ? "bad" : g.status === "warning" ? "warn-text" : "muted"}>{g.summary}</span>
              <span className="muted"> · since {timeAgo(g.since)}</span>
            </div>
          ))}
        </div>
      )}

      {r.networks.length > 0 && (
        <>
          <h4>Networks and VLANs</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>Network</th>
                <th>Role</th>
                <th className="num">VLAN</th>
                <th>Subnet</th>
                <th>Router</th>
                <th>DHCP pool</th>
                <th className="num">Leases</th>
                <th className="num">Hosts</th>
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

      <h4>Port forwards</h4>
      {r.forwards.length === 0 ? (
        <p className="muted small">{r.missing.some((m) => m.startsWith("forwards")) ? "Not read (see below)." : "None."}</p>
      ) : (
        <table className="tbl">
          <thead>
            <tr>
              <th>Rule</th>
              <th>Listens on</th>
              <th>Goes to</th>
              <th>Service</th>
            </tr>
          </thead>
          <tbody>
            {r.forwards.map((f, i) => (
              <tr key={i} className={f.enabled ? "" : "row-off"}>
                <td>
                  {f.name || <span className="muted">unnamed</span>}
                  {!f.enabled && <span className="badge"> off</span>}
                </td>
                <td className="mono small">
                  {f.protocol} {f.ext_port || "any port"}
                  {f.interface && <span className="muted"> on {f.interface}</span>}
                  {f.ext_ip && <span className="muted"> to {f.ext_ip}</span>}
                  {f.from_net && <span className="muted"> from {f.from_net}</span>}
                </td>
                <td className="small">
                  <DevLink id={f.device_id} name={f.device_name} fallback={f.int_ip || "the router"} />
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
          <h4>VPN peers</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>Peer</th>
                <th>Tunnel</th>
                <th>Addresses</th>
                <th>From</th>
                <th>State</th>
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
                      <span className="muted">configured (state not reported)</span>
                    ) : p.connected ? (
                      <>
                        <span className="dot dot-up" /> connected
                        {bytes(p.rx_bytes) && <span className="muted"> · ↓{bytes(p.rx_bytes)} ↑{bytes(p.tx_bytes)}</span>}
                      </>
                    ) : (
                      <span className="muted">{p.last_seen ? `last seen ${timeAgo(p.last_seen)}` : "never connected"}</span>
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
          <h4>DHCP leases ({r.leases.length})</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>Address</th>
                <th>Device</th>
                <th>MAC</th>
                <th>Network</th>
                <th>Expires</th>
              </tr>
            </thead>
            <tbody>
              {leases.map((l) => (
                <tr key={l.ip + (l.mac ?? "")} className={l.expired ? "row-off" : ""}>
                  <td className="mono small">{l.ip}</td>
                  <td>
                    <DevLink id={l.device_id} name={l.device_name || l.hostname} fallback={l.hostname || "—"} />
                    {l.static && <span className="badge"> reserved</span>}
                  </td>
                  <td className="mono small">{l.mac ?? ""}</td>
                  <td className="small">{l.network ?? ""}</td>
                  <td className="small muted">
                    {l.expired ? "expired" : l.expires ? dateTime(new Date(l.expires), { dateStyle: "short", timeStyle: "short" }) : "never"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {r.leases.length > 12 && (
            <button className="link-btn small" onClick={() => setAllLeases(!allLeases)}>
              {allLeases ? "Show fewer" : `Show all ${r.leases.length}`}
            </button>
          )}
        </>
      )}

      {r.missing.length > 0 && (
        <details className="small router-missing">
          <summary className="muted">Not read: {r.missing.length} part{r.missing.length === 1 ? "" : "s"}</summary>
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

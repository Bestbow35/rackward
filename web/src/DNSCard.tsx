// DNS / DHCP card (M15, decision 0030): what a DNS or DHCP server reports —
// blocking, upstreams, local records, DHCP pools, leases and reservations —
// on its device page. Draws nothing for a device that isn't one. Refetches
// after every cycle.
import { useCallback, useEffect, useState } from "react";
import { api, type DNSServerDTO } from "./api";
import { HealthDot } from "./HealthPage";
import { href } from "./route";
import { timeAgo } from "./time";
import { clockTime, dateTime } from "./timeFormat";

function DevLink({ id, name, fallback }: { id?: string; name?: string; fallback: string }) {
  if (!id) return <span className="mono">{fallback}</span>;
  return <a href={href({ page: "device", id })}>{name || fallback}</a>;
}

function Blocking({ s }: { s: DNSServerDTO }) {
  if (!s.blocking) return null;
  const on = s.blocking === "on";
  return (
    <div>
      <span className={`dot dot-${on ? "up" : "warn"}`} /> <strong>Blocking {on ? "on" : "off"}</strong>
      {!on && s.blocking_until && (
        <span className="muted small"> · back on {clockTime(new Date(s.blocking_until), { timeStyle: "short" })}</span>
      )}
    </div>
  );
}

function One({ s }: { s: DNSServerDTO }) {
  const [allLeases, setAllLeases] = useState(false);
  const [allRecords, setAllRecords] = useState(false);
  const leases = allLeases ? s.leases : s.leases.slice(0, 12);
  const records = allRecords ? s.records : s.records.slice(0, 12);
  const what = [s.dns && "DNS", s.dhcp && "DHCP"].filter(Boolean).join(" + ");
  return (
    <section className="card router-card">
      <h3>
        {what || "DNS"} server{" "}
        <span className="muted small">
          · {s.kind_label}
          {s.version ? ` ${s.version}` : ""} · source {s.source}
        </span>
      </h3>

      <div className="router-wan">
        <Blocking s={s} />
        {s.health
          .filter((h) => h.name !== "blocking")
          .map((h) => (
            <div key={h.name}>
              <HealthDot s={h.status} /> {h.name} <span className="muted small">{h.summary} · since {timeAgo(h.since)}</span>
            </div>
          ))}
        {s.upstreams.length > 0 && (
          <div className="small">
            <span className="muted">Upstreams </span>
            <span className="mono">{s.upstreams.join(", ")}</span>
          </div>
        )}
      </div>

      {s.records.length > 0 && (
        <>
          <h4>Local records ({s.records.length})</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>Name</th>
                <th>Type</th>
                <th>Points to</th>
              </tr>
            </thead>
            <tbody>
              {records.map((r) => (
                <tr key={r.type + r.name + r.value} className={r.enabled ? "" : "row-off"}>
                  <td className="mono small">
                    {r.name}
                    {!r.enabled && <span className="badge"> off</span>}
                  </td>
                  <td className="small muted">{r.type}</td>
                  <td className="small">
                    {r.device_id ? (
                      <>
                        <DevLink id={r.device_id} name={r.device_name} fallback={r.value} /> <span className="mono muted">{r.value}</span>
                      </>
                    ) : (
                      <span className="mono">{r.value}</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {s.records.length > 12 && (
            <button className="link-btn small" onClick={() => setAllRecords(!allRecords)}>
              {allRecords ? "Show fewer" : `Show all ${s.records.length}`}
            </button>
          )}
        </>
      )}

      {s.pools.length > 0 && (
        <>
          <h4>DHCP pools</h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>Pool</th>
                <th>Subnet</th>
                <th>Range</th>
                <th>Gateway</th>
                <th className="num">In use</th>
              </tr>
            </thead>
            <tbody>
              {s.pools.map((p) => (
                <tr key={p.start + p.end}>
                  <td className="small">{p.name ?? ""}</td>
                  <td className="mono small">{p.subnet ?? ""}</td>
                  <td className="mono small">
                    {p.start} – {p.end}
                  </td>
                  <td className="mono small">{p.gateway ?? ""}</td>
                  <td className="num small">{p.size > 0 ? `${p.leased} / ${p.size}` : p.leased}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}

      {s.leases.length > 0 && (
        <>
          <h4>
            Leases and reservations ({s.leases.length})
          </h4>
          <table className="tbl">
            <thead>
              <tr>
                <th>Address</th>
                <th>Device</th>
                <th>MAC</th>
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
                  <td className="small muted">
                    {l.expired ? "expired" : l.expires ? dateTime(new Date(l.expires), { dateStyle: "short", timeStyle: "short" }) : "never"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {s.leases.length > 12 && (
            <button className="link-btn small" onClick={() => setAllLeases(!allLeases)}>
              {allLeases ? "Show fewer" : `Show all ${s.leases.length}`}
            </button>
          )}
        </>
      )}

      {s.missing.length > 0 && (
        <details className="small router-missing">
          <summary className="muted">
            Not read: {s.missing.length} part{s.missing.length === 1 ? "" : "s"}
          </summary>
          <ul className="plain">
            {s.missing.map((m) => (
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

/** The DNS / DHCP servers whose device this is. Draws nothing for other devices. */
export function DNSCard({ deviceId, refresh }: { deviceId: string; refresh: string }) {
  const [list, setList] = useState<DNSServerDTO[]>([]);
  const load = useCallback(() => {
    api
      .dnsServers(deviceId)
      .then(setList)
      .catch(() => setList([]));
  }, [deviceId]);
  useEffect(load, [load, refresh]);
  return (
    <>
      {list.map((s) => (
        <One key={s.source} s={s} />
      ))}
    </>
  );
}

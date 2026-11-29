// IP addresses (M16, decision 0031): every subnet with its addresses, what
// holds each one (static, reserved, dynamic), free ranges and the next free
// address outside the DHCP pool; IP conflicts and addresses outside every
// subnet; the VLAN matrix (switch ports × VLANs) with each VLAN's devices.
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type IPAMReport, type IPDeviceRef, type IPRow, type IPUse, type SubnetDTO, type VLANPort } from "./api";
import { Icon } from "./Icons";
import { PageBar } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

const useText: Record<IPUse, string> = {
  gateway: "gateway",
  reserved: "reserved",
  dynamic: "dynamic",
  pool: "in pool",
  static: "static",
};
const useHelp: Record<IPUse, string> = {
  gateway: "The router's own address in this subnet",
  reserved: "A DHCP reservation: the server always hands this address to the same device",
  dynamic: "A DHCP lease",
  pool: "Inside the DHCP pool, with no lease Rackward can see: most likely DHCP (a static address here can clash)",
  static: "Outside every DHCP pool and no lease: set on the device itself",
};
const roleText: Record<string, string> = { lan: "LAN", wan: "WAN", vpn: "VPN", other: "other", "": "" };

function DeviceLink({ d }: { d: IPDeviceRef }) {
  return (
    <a href={href({ page: "device", id: d.id })} className={d.present ? "" : "muted"} title={d.present ? "" : `not seen since ${timeAgo(d.last_seen)}`}>
      {d.name}
    </a>
  );
}

function Devices({ list }: { list: IPDeviceRef[] }) {
  if (list.length === 0) return <span className="muted">—</span>;
  return (
    <>
      {list.map((d, i) => (
        <Fragment key={d.id}>
          {i > 0 && ", "}
          <DeviceLink d={d} />
          {d.interface && <span className="muted small"> {d.interface}</span>}
          {d.from_lease && <span className="muted small"> (by its lease)</span>}
        </Fragment>
      ))}
    </>
  );
}

function Copy({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      className="icon-btn ip-copy"
      title={`Copy ${text}`}
      aria-label={`Copy ${text}`}
      onClick={(e) => {
        e.stopPropagation();
        navigator.clipboard?.writeText(text).then(
          () => (setDone(true), setTimeout(() => setDone(false), 1200)),
          () => undefined,
        );
      }}
    >
      <Icon name={done ? "check" : "copy"} size={14} />
    </button>
  );
}

function Usage({ s }: { s: SubnetDTO }) {
  if (s.role === "wan") return <span className="muted small">{s.self ? `router: ${s.self}` : "the ISP's network"}</span>;
  if (!s.size) return <span className="small">{s.used} in use</span>;
  const pct = Math.min(100, (s.used / s.size) * 100);
  const cls = pct >= 90 ? "bad" : pct >= 75 ? "warn" : "";
  return (
    <div className="ip-usage" title={`${s.used} of ${s.size} addresses in use`}>
      <div className={`ip-bar ${cls}`}>
        <span style={{ width: `${pct}%` }} />
      </div>
      <span className="small num">
        {s.used} / {s.size}
      </span>
    </div>
  );
}

function countsText(s: SubnetDTO): string {
  return (["static", "reserved", "dynamic", "pool"] as IPUse[])
    .filter((u) => s.counts[u] > 0)
    .map((u) => `${s.counts[u]} ${useText[u]}`)
    .join(" · ");
}

function SubnetDetail({ s }: { s: SubnetDTO }) {
  const [all, setAll] = useState(false);
  const rows = all ? s.ips : s.ips.filter((r) => r.active || r.devices.length > 0);
  const outside = s.free.filter((f) => !f.in_pool);
  const inPool = s.free.filter((f) => f.in_pool).reduce((n, f) => n + f.count, 0);
  return (
    <div className="ip-detail">
      <div className="ip-detail-head">
        {s.gateway && (
          <span>
            Gateway <span className="mono">{s.gateway}</span>
          </span>
        )}
        {(s.pools ?? []).map((p) => (
          <span key={p.start + p.end}>
            DHCP pool <span className="mono">{p.start} – {p.end}</span>
            {p.source && <span className="muted small"> ({p.source})</span>}
          </span>
        ))}
        {s.next_free && (
          <span>
            Next free outside the pool <span className="mono">{s.next_free}</span> <Copy text={s.next_free} />
          </span>
        )}
        <span className="muted small">From: {s.sources.join(", ")}</span>
        {s.also && s.also.length > 0 && <span className="muted small">Also called: {s.also.join(", ")}</span>}
      </div>
      <div className="ip-detail-grid">
        <div>
          <table className="tbl ip-tbl">
            <thead>
              <tr>
                <th>Address</th>
                <th>Use</th>
                <th>Device</th>
                <th>DHCP</th>
                <th>Last seen</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <IPLine key={r.ip} r={r} />
              ))}
              {rows.length === 0 && (
                <tr>
                  <td colSpan={5} className="muted">
                    No address in use that Rackward can see.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
          {s.ips.length > rows.length && (
            <button className="link-btn small" onClick={() => setAll(true)}>
              Show {s.ips.length - rows.length} expired lease{s.ips.length - rows.length === 1 ? "" : "s"}
            </button>
          )}
        </div>
        {s.scanned && (
          <div className="ip-free">
            <h4>
              Free <span className="muted small">{s.free_all} addresses</span>
            </h4>
            <ul>
              {outside.slice(0, 30).map((f) => (
                <li key={f.start}>
                  <span className="mono">{rangeText(f.start, f.end)}</span> {f.count > 1 && <span className="small muted">{f.count}</span>}
                </li>
              ))}
              {outside.length > 30 && <li className="muted small">… {outside.length - 30} more ranges</li>}
              {outside.length === 0 && <li className="muted small">None outside the DHCP pool</li>}
              {inPool > 0 && (
                <li className="muted small" title="The DHCP server hands these out">
                  + {inPool} free inside the DHCP pool
                </li>
              )}
              {s.free.length === 0 && <li className="bad">None left</li>}
            </ul>
          </div>
        )}
      </div>
    </div>
  );
}

/** "10.0.0.4 – .9" for a range inside one /24, else both ends in full. */
function rangeText(a: string, b: string): string {
  if (a === b) return a;
  const pa = a.split("."), pb = b.split(".");
  if (pa.length === 4 && pb.length === 4 && pa.slice(0, 3).join(".") === pb.slice(0, 3).join(".")) return `${a} – .${pb[3]}`;
  return `${a} – ${b}`;
}

function IPLine({ r }: { r: IPRow }) {
  return (
    <tr className={r.conflict ? "row-down" : r.active ? "" : "row-off"}>
      <td className="mono">
        {r.ip}
        {r.conflict && <span className="badge badge-bad">conflict</span>}
      </td>
      <td>
        <span className={`ip-use ip-use-${r.use}`} title={useHelp[r.use]}>
          {useText[r.use]}
        </span>
      </td>
      <td>
        <Devices list={r.devices} />
      </td>
      <td className="small">
        {r.lease ? (
          <>
            {r.lease.hostname || r.lease.mac}
            <span className="muted">
              {" "}
              {r.lease.static ? "reservation" : r.lease.expired ? "expired" : r.lease.expires ? `until ${new Date(r.lease.expires).toLocaleString()}` : "lease"} · {r.lease.source}
            </span>
          </>
        ) : (
          <span className="muted">—</span>
        )}
      </td>
      <td className="small muted">{r.last_seen ? timeAgo(r.last_seen) : ""}</td>
    </tr>
  );
}

function Subnets({ rep, q }: { rep: IPAMReport; q: string }) {
  const [open, setOpen] = useState<string | null>(null);
  const shown = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    if (words.length === 0) return rep.subnets;
    return rep.subnets.filter((s) => {
      const hay = [s.cidr, s.name, s.vlan ? `vlan ${s.vlan}` : "", ...s.ips.flatMap((r) => [r.ip, r.lease?.hostname ?? "", ...r.devices.map((d) => d.name)])]
        .join(" ")
        .toLowerCase();
      return words.every((w) => hay.includes(w));
    });
  }, [rep, q]);
  return (
    <section className="card ip-card">
      <table className="tbl ip-subnets">
        <thead>
          <tr>
            <th>Subnet</th>
            <th>VLAN</th>
            <th>In use</th>
            <th>How</th>
            <th>Next free</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((s) => (
            <Fragment key={s.cidr}>
              <tr className={`clickable ${open === s.cidr ? "row-sel" : ""}`} onClick={() => setOpen(open === s.cidr ? null : s.cidr)} aria-expanded={open === s.cidr}>
                <td>
                  <span className="mono">{s.cidr}</span>
                  {s.ips.some((r) => r.conflict) && <span className="badge badge-bad">conflict</span>}
                  <div className="small">
                    {s.name || <span className="muted">no name</span>}
                    {s.role && <span className="muted"> · {roleText[s.role]}</span>}
                  </div>
                </td>
                <td>{s.vlan ? s.vlan : <span className="muted">—</span>}</td>
                <td>
                  <Usage s={s} />
                </td>
                <td className="small muted">{countsText(s)}</td>
                <td>
                  {s.next_free ? (
                    <span className="nowrap">
                      <span className="mono">{s.next_free}</span> <Copy text={s.next_free} />
                    </span>
                  ) : (
                    <span className="muted">—</span>
                  )}
                </td>
              </tr>
              {open === s.cidr && (
                <tr className="row-detail">
                  <td colSpan={5}>
                    <SubnetDetail s={s} />
                  </td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
      {shown.length === 0 && <p className="muted">Nothing matches “{q}”.</p>}
    </section>
  );
}

function cell(p: VLANPort, vid: number): { t: string; cls: string; title: string } {
  if (p.native === vid) return { t: "U", cls: "vm-u", title: `VLAN ${vid} untagged (PVID)` };
  if (p.tagged?.includes(vid)) return { t: "T", cls: "vm-t", title: `VLAN ${vid} tagged` };
  if (p.all) return { t: "·", cls: "vm-a", title: "passes every VLAN tag (no VLAN filtering)" };
  return { t: "", cls: "", title: "" };
}

function VLANs({ rep }: { rep: IPAMReport }) {
  const [open, setOpen] = useState<number | null>(null);
  const vids = rep.vlans.map((v) => v.id);
  const name = (id: number) => rep.vlans.find((v) => v.id === id)?.name;
  return (
    <>
      <section className="card ip-card">
        <h3>VLANs</h3>
        <table className="tbl">
          <thead>
            <tr>
              <th>VLAN</th>
              <th>Name</th>
              <th>Subnet</th>
              <th className="num">Ports</th>
              <th className="num">Devices</th>
            </tr>
          </thead>
          <tbody>
            {rep.vlans.map((v) => (
              <Fragment key={v.id}>
                <tr className={`clickable ${open === v.id ? "row-sel" : ""}`} onClick={() => setOpen(open === v.id ? null : v.id)} aria-expanded={open === v.id}>
                  <td className="mono">{v.id}</td>
                  <td>{v.name || <span className="muted">—</span>}</td>
                  <td className="mono small">{(v.subnets ?? []).join(", ") || <span className="muted">—</span>}</td>
                  <td className="num">{v.ports}</td>
                  <td className="num">{v.devices.length}</td>
                </tr>
                {open === v.id && (
                  <tr className="row-detail">
                    <td colSpan={5}>
                      {v.devices.length === 0 ? (
                        <span className="muted">No device Rackward knows is on this VLAN.</span>
                      ) : (
                        <ul className="vm-devs">
                          {v.devices.map((d) => (
                            <li key={d.id}>
                              <DeviceLink d={d} />
                              <span className="muted small"> {d.kind}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </td>
                  </tr>
                )}
              </Fragment>
            ))}
          </tbody>
        </table>
      </section>
      {rep.switches.map((sw) => (
        <section className="card ip-card" key={sw.id}>
          <h3>
            <a href={href({ page: "device", id: sw.id })}>{sw.name}</a> <span className="muted small">{sw.ports.length} ports</span>
          </h3>
          <div className="vm-scroll">
            <table className="tbl vm-tbl no-stack">
              <thead>
                <tr>
                  <th>Port</th>
                  {vids.map((id) => (
                    <th key={id} className="vm-col" title={name(id) ? `${id} · ${name(id)}` : `VLAN ${id}`}>
                      {id}
                      {name(id) && <div className="vm-col-name">{name(id)}</div>}
                    </th>
                  ))}
                  <th>Connected to</th>
                </tr>
              </thead>
              <tbody>
                {sw.ports.map((p) => (
                  <tr key={p.name} className={p.up ? "" : "row-off"}>
                    <td className="nowrap">
                      <a href={href({ page: "device", id: sw.id, port: p.name })}>{p.label && p.label !== p.name ? `${p.name} (${p.label})` : p.name}</a>
                      {p.bond && <span className="muted small"> in {p.bond}</span>}
                    </td>
                    {vids.map((id) => {
                      const c = cell(p, id);
                      return (
                        <td key={id} className={`vm-cell ${c.cls}`} title={c.title}>
                          {c.t}
                        </td>
                      );
                    })}
                    <td className="small">
                      {p.peer_id ? (
                        <a href={href({ page: "device", id: p.peer_id })}>
                          {p.peer_name}
                          {p.peer_port ? ` ${p.peer_port}` : ""}
                        </a>
                      ) : (
                        ""
                      )}
                      {p.all && <span className="muted"> all VLANs pass</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      ))}
      <p className="muted small">U untagged (the port's PVID) · T tagged · · passes every tag (the switch doesn't filter VLANs on that port)</p>
    </>
  );
}

export function IPAMPage({ tab, onLoggedOut }: { tab?: "vlans"; onLoggedOut: () => void }) {
  const [rep, setRep] = useState<IPAMReport | null>(null);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const load = useCallback(() => {
    api
      .ipam()
      .then((r) => (setRep(r), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : "Could not load the IP addresses.");
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: load, onCycle: load, onError: () => undefined });
  const go = (t?: "vlans") => (window.location.hash = href({ page: "ipam", tab: t }));

  const used = rep?.subnets.reduce((n, s) => n + s.used, 0) ?? 0;
  return (
    <div className="page">
      <PageBar stream={stream} current="ipam" />
      <main className="page-body">
        <header className="dev-head">
          <div className="dev-head-text">
            <h1>IP addresses</h1>
            {rep && (
              <div className="muted dev-head-sub">
                {rep.subnets.length} subnet{rep.subnets.length === 1 ? "" : "s"} · {used} addresses in use · {rep.vlans.length} VLAN
                {rep.vlans.length === 1 ? "" : "s"}
                {rep.conflicts.length > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {rep.conflicts.length} IP conflict{rep.conflicts.length === 1 ? "" : "s"}
                    </span>
                  </>
                )}
              </div>
            )}
          </div>
          <div className="dev-head-actions">
            <span className="seg" role="group" aria-label="Show">
              <button aria-pressed={tab !== "vlans"} onClick={() => go()}>
                Subnets
              </button>
              <button aria-pressed={tab === "vlans"} onClick={() => go("vlans")}>
                VLANs
              </button>
            </span>
            {tab !== "vlans" && (
              <label className="home-search">
                <Icon name="search" size={16} />
                <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search addresses, names" aria-label="Search" />
              </label>
            )}
          </div>
        </header>
        {err && <p className="error">{err}</p>}

        {rep && rep.conflicts.length > 0 && (
          <section className="card ip-conflicts">
            <h3 className="bad">IP conflicts</h3>
            <ul>
              {rep.conflicts.map((c) => (
                <li key={c.ip}>
                  <span className="mono">{c.ip}</span> is used by <Devices list={c.devices} />{" "}
                  <span className="muted small">
                    since {timeAgo(c.since)}
                    {c.fading ? " · not seen in the last cycle" : ""}
                  </span>
                </li>
              ))}
            </ul>
            <p className="muted small">Usually a static address inside the DHCP pool, or a device cloned from another. Give one of them another address.</p>
          </section>
        )}

        {rep && tab !== "vlans" && rep.have.routers === 0 && rep.have.dhcp === 0 && (
          <section className="card">
            <p className="muted">
              These subnets come from devices' own addresses only. Add your router (UniFi, OpenWrt, OPNsense, pfSense) or DHCP
              server (Pi-hole, AdGuard Home, Technitium, Kea) on the <a href={href({ page: "sources" })}>Sources</a> page for
              named subnets, VLANs, DHCP pools, leases and reservations.
            </p>
          </section>
        )}
        {rep && tab === "vlans" && rep.have.port_vlans === 0 && (
          <section className="card">
            <h3>No switch reports its port VLANs yet</h3>
            <p className="muted">
              UniFi, MikroTik (SwitchOS and RouterOS) and SNMP switches (Q-BRIDGE-MIB) do. Add one on the{" "}
              <a href={href({ page: "sources" })}>Sources</a> page to see which port carries which VLAN.
            </p>
          </section>
        )}

        {rep && tab !== "vlans" && <Subnets rep={rep} q={q} />}
        {rep && tab !== "vlans" && rep.outside.length > 0 && (
          <section className="card ip-card">
            <h3>Outside every known subnet</h3>
            <p className="muted small">Addresses devices carry that no router, DHCP server or interface prefix explains: a wrong mask, a leftover static address, or a network Rackward doesn't read.</p>
            <table className="tbl ip-tbl">
              <tbody>
                {rep.outside.map((r) => (
                  <tr key={r.ip}>
                    <td className="mono">{r.ip}</td>
                    <td>
                      <Devices list={r.devices} />
                    </td>
                    <td className="small muted">{r.sources.join(", ")}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
        {rep && tab === "vlans" && (rep.vlans.length > 0 || rep.switches.length > 0) && <VLANs rep={rep} />}
      </main>
    </div>
  );
}

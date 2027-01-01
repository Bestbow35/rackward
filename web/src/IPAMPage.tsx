// IP addresses (M16, decision 0031): every subnet with its addresses, what
// holds each one (static, reserved, dynamic), free ranges and the next free
// address outside the DHCP pool; IP conflicts and addresses outside every
// subnet; the VLAN matrix (switch ports × VLANs) with each VLAN's devices; and
// one list of every address with what is written down about it (decision 0199).
// A subnet can be given a name of its own (decision 0200).
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type AssetsReport, type DeviceDTO, type IPAMReport, type IPRow, type SubnetDTO, type VLANDTO, type VLANPort } from "./api";
import { errText } from "./autosave";
import { CopyButton } from "./CopyButton";
import { Icon } from "./Icons";
import { AddressDescription, AddressForm, AddressName, AddressUse, AllAddresses, DeviceLink, Devices, useText, WrittenFor } from "./IPRecords";
import { allRows, hay, isToCheck, rowAt, startAt, startNew, wordsOf, worthShowing, type Filter, type FormStart } from "./ipRows";
import { t, tn } from "./i18n";
import { rich } from "./rich";
import { PageBar, PageHeader } from "./Shell";
import { SubnetName } from "./SubnetName";
import { href, type Route } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { AdminLink, useCanEdit } from "./role";

const roleText: Record<string, string> = { lan: "LAN", wan: "WAN", vpn: "VPN", other: "other", "": "" };

/** What someone who may change things can do with an address or a subnet; nothing for a view-only user. */
interface Edit {
  about: (r: IPRow, s?: SubnetDTO) => void;
  add: (s: SubnetDTO) => void;
  inUse: (r: IPRow) => void;
  name: (s: SubnetDTO, name: string) => Promise<void>;
  vlan: (s: SubnetDTO, vlan: number) => void;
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
  const n = { ...s.counts, planned: s.planned ?? 0 };
  return (["static", "reserved", "dynamic", "pool", "planned"] as const)
    .filter((u) => n[u] > 0)
    .map((u) => `${n[u]} ${useText[u]}`)
    .join(" · ");
}

/** The VLAN a subnet is on (decision 0208): one the sources report, picked from a list, or any number typed in. */
function SubnetVLAN({ s, vlans, save }: { s: SubnetDTO; vlans: VLANDTO[]; save: (vlan: number) => void }) {
  const found = vlans.filter((x) => x.found);
  const known = (id: number) => found.find((x) => x.id === id);
  const label = (x: VLANDTO) => (x.name ? `${x.id} · ${x.name}` : String(x.id));
  const [v, setV] = useState(String(s.vlan ?? ""));
  const [typing, setTyping] = useState(!!s.vlan && !known(s.vlan));
  useEffect(() => {
    setV(String(s.vlan ?? ""));
    setTyping(!!s.vlan && !known(s.vlan));
    // Only another VLAN on the subnet resets the field: a reload must not undo what is being typed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [s.vlan]);
  const n = Number(v);
  const valid = Number.isInteger(n) && n >= 1 && n <= 4094;
  const input = typing || found.length === 0;
  const match = input && valid ? known(n) : undefined;
  return (
    <form
      className="ip-vlan"
      onSubmit={(e) => {
        e.preventDefault();
        if (valid) save(n);
      }}
    >
      {found.length > 0 && (
        <label>
          VLAN{" "}
          <select
            value={typing ? "other" : v}
            onChange={(e) => {
              const other = e.target.value === "other";
              setTyping(other);
              setV(other ? "" : e.target.value);
            }}
          >
            <option value="">{t("Choose a VLAN")}</option>
            {found.map((x) => (
              <option key={x.id} value={x.id}>
                {label(x)}
              </option>
            ))}
            <option value="other">{t("Another number…")}</option>
          </select>
        </label>
      )}
      {input && (
        <label>
          {found.length === 0 && "VLAN "}
          <input type="number" min={1} max={4094} value={v} onChange={(e) => setV(e.target.value)} placeholder="20" aria-label={t("VLAN number")} />
        </label>
      )}
      {match && <span className="muted small">{t("Discovered: VLAN {id}", { id: label(match) })}</span>}
      <button type="submit" disabled={!valid || (n === s.vlan && !!s.vlan_by_hand)}>
        {t("Assign")}
      </button>
      {s.vlan_by_hand && (
        <>
          <button type="button" className="linklike small" onClick={() => save(0)}>
            {t("Remove assignment")}
          </button>
          {!!s.vlan_found && <span className="muted small">{t("Discovered: VLAN {id}", { id: s.vlan_found })}</span>}
        </>
      )}
    </form>
  );
}

function SubnetDetail({ s, vlans, edit }: { s: SubnetDTO; vlans: VLANDTO[]; edit?: Edit }) {
  const [all, setAll] = useState(false);
  const rows = all ? s.ips : s.ips.filter(worthShowing);
  const outside = s.free.filter((f) => !f.in_pool);
  const inPool = s.free.filter((f) => f.in_pool).reduce((n, f) => n + f.count, 0);
  return (
    <div className="ip-detail">
      <div className="ip-detail-head">
        {edit && <SubnetVLAN s={s} vlans={vlans} save={(v) => edit.vlan(s, v)} />}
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
            Next free outside the pool <span className="mono">{s.next_free}</span> <CopyButton text={s.next_free} title={`Copy ${s.next_free}`} className="ip-copy" iconOnly />{" "}
            {edit && (
              <button type="button" className="linklike small" onClick={() => edit.add(s)}>
                {t("Add it")}
              </button>
            )}
          </span>
        )}
        <span className="muted small">From: {s.sources.join(", ")}</span>
        {s.named && s.reported && s.reported !== s.name && <span className="muted small">{t("Its source calls it “{name}”.", { name: s.reported })}</span>}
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
                <th>{t("Description")}</th>
                <th>DHCP</th>
                <th>Last seen</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <IPLine key={r.ip} r={r} edit={edit} onAbout={() => edit?.about(r, s)} />
              ))}
              {rows.length === 0 && (
                <tr>
                  <td colSpan={6} className="muted">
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

function IPLine({ r, edit, onAbout }: { r: IPRow; edit?: Edit; onAbout: () => void }) {
  return (
    <tr className={r.conflict ? "row-down" : r.active || r.record ? "" : "row-off"}>
      <td className="mono">
        {r.ip}
        {r.conflict && <span className="badge badge-bad">conflict</span>}
      </td>
      <td>
        <AddressUse r={r} />
      </td>
      <td>
        <AddressName r={r} onEdit={edit && onAbout} onInUse={edit?.inUse} />
      </td>
      <td>
        <AddressDescription r={r} onEdit={edit && onAbout} />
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

function Subnets({ rep, q, edit, onVLAN }: { rep: IPAMReport; q: string; edit?: Edit; onVLAN: (id: number) => void }) {
  const [open, setOpen] = useState<string | null>(null);
  const shown = useMemo(() => {
    const words = wordsOf(q);
    if (words.length === 0) return rep.subnets;
    return rep.subnets.filter((s) => {
      const all = [`${s.cidr} ${s.name ?? ""} ${s.reported ?? ""} ${s.vlan ? `vlan ${s.vlan}` : ""}`.toLowerCase(), ...s.ips.map(hay)].join(" ");
      return words.every((w) => all.includes(w));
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
                    <SubnetName s={s} onSave={edit && ((name) => edit.name(s, name))} />
                    {s.role && <span className="muted"> · {roleText[s.role]}</span>}
                  </div>
                </td>
                <td>
                  {s.vlan ? (
                    <button
                      type="button"
                      className="linklike"
                      onClick={(e) => {
                        e.stopPropagation(); // the row opens the subnet
                        onVLAN(s.vlan!);
                      }}
                    >
                      {[s.vlan, rep.vlans.find((v) => v.id === s.vlan && v.found)?.name].filter(Boolean).join(" · ")}
                    </button>
                  ) : (
                    <span className="muted">—</span>
                  )}
                  {s.vlan_by_hand && <div className="small muted">{t("by hand")}</div>}
                </td>
                <td>
                  <Usage s={s} />
                </td>
                <td className="small muted">{countsText(s)}</td>
                <td>
                  {s.next_free ? (
                    <span className="nowrap">
                      <span className="mono">{s.next_free}</span> <CopyButton text={s.next_free} title={`Copy ${s.next_free}`} className="ip-copy" iconOnly />
                    </span>
                  ) : (
                    <span className="muted">—</span>
                  )}
                </td>
              </tr>
              {open === s.cidr && (
                <tr className="row-detail">
                  <td colSpan={5}>
                    <SubnetDetail s={s} vlans={rep.vlans} edit={edit} />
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

function VLANs({ rep, start }: { rep: IPAMReport; start: number | null }) {
  const [open, setOpen] = useState(start);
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
                  <td className="mono">
                    {v.id}
                    {!v.found && <div className="small muted">{t("by hand")}</div>}
                  </td>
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

type Tab = Extract<Route, { page: "ipam" }>["tab"];

export function IPAMPage({ tab, onLoggedOut }: { tab?: Tab; onLoggedOut: () => void }) {
  const edits = useCanEdit();
  const [rep, setRep] = useState<IPAMReport | null>(null);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [cidr, setCidr] = useState(""); // the subnet the list of every address shows
  const [filter, setFilter] = useState<Filter>("all"); // and which of them
  const [form, setForm] = useState<{ start: FormStart; row?: IPRow } | null>(null);
  const [assets, setAssets] = useState<AssetsReport | null>(null);
  const [devices, setDevices] = useState<DeviceDTO[] | null>(null);
  const load = useCallback(
    () =>
      api
        .ipam()
        .then((r) => (setRep(r), setErr("")))
        .catch((x) => {
          if (x instanceof HttpError && x.status === 401) onLoggedOut();
          else setErr(x instanceof HttpError ? x.message : "Could not load the IP addresses.");
        }),
    [onLoggedOut],
  );
  useEffect(() => void load(), [load]);
  const stream = useStream({ onEvents: load, onCycle: load, onError: () => undefined });
  const go = (tab?: Tab) => (window.location.hash = href({ page: "ipam", tab }));
  const [vlan, setVLAN] = useState<number | null>(null); // the VLAN the VLAN tab opens with
  const showVLAN = (id: number) => (setVLAN(id), go("vlans"));

  // The list also says what kind of device it is and where its asset record puts it; the form lets one be chosen.
  const more = tab === "all";
  const choosing = !!form;
  useEffect(() => {
    if (more) api.assets().then(setAssets, () => undefined); // without them the list has no such column
  }, [more]);
  useEffect(() => {
    if (more || choosing) api.deviceList().then(setDevices, () => undefined);
  }, [more, choosing]);

  const about = (row: IPRow, subnet?: SubnetDTO) => setForm({ start: startAt({ subnet, ...row }), row });
  const edit: Edit | undefined = edits
    ? {
        about,
        add: (s) => rep && setForm({ start: startNew(rep, s.cidr) }),
        inUse: (r) => {
          const { id, input } = startAt(r);
          if (id) api.saveIPRecord(id, { ...input, status: "in_use" }).then(load, (x: unknown) => setErr(errText(x, t("Could not save."))));
        },
        name: (s, name) => api.nameSubnet(s.cidr, name).then(load),
        vlan: (s, vlan) => api.setSubnetVLAN(s.cidr, vlan).then(load, (x: unknown) => setErr(errText(x, t("Could not save.")))),
      }
    : undefined;

  const markVirtual = (ip: string) => {
    const row = rep && rowAt(rep, ip);
    if (!row) return;
    const { id, input } = startAt(row);
    const next = { ...input, virtual: true };
    (id ? api.saveIPRecord(id, next) : api.addIPRecord(next)).then(load, (x: unknown) => setErr(errText(x, t("Could not save."))));
  };

  const used = rep?.subnets.reduce((n, s) => n + s.used, 0) ?? 0;
  const planned = rep?.subnets.reduce((n, s) => n + (s.planned ?? 0), 0) ?? 0;
  const toCheck = useMemo(() => (rep ? allRows(rep).filter(isToCheck).length : 0), [rep]);
  const showToCheck = () => {
    setQ("");
    setCidr("");
    setFilter("check");
    go("all");
  };
  return (
    <div className="page">
      <PageBar stream={stream} current="ipam" />
      <main className="page-body">
        <PageHeader
          title="IP addresses"
          sub={
            rep && (
              <>
                {rep.subnets.length} subnet{rep.subnets.length === 1 ? "" : "s"} · {used} addresses in use{planned > 0 && ` · ${tn(planned, "{n} planned", "{n} planned")}`} · {rep.vlans.length} VLAN
                {rep.vlans.length === 1 ? "" : "s"}
                {rep.conflicts.length > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {rep.conflicts.length} IP conflict{rep.conflicts.length === 1 ? "" : "s"}
                    </span>
                  </>
                )}
                {toCheck > 0 && (
                  <>
                    {" · "}
                    <button type="button" className="linklike warn-text" onClick={showToCheck} title={t("Addresses where what is written down and the network disagree")}>
                      {tn(toCheck, "{n} to check", "{n} to check")}
                    </button>
                  </>
                )}
              </>
            )
          }
        >
          <span className="seg" role="group" aria-label="Show">
            <button aria-pressed={tab === "all"} onClick={() => go("all")}>
              {t("All addresses")}
            </button>
            <button aria-pressed={!tab} onClick={() => go()}>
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
          {edits && rep && tab !== "vlans" && (
            <button className="primary" onClick={() => setForm({ start: startNew(rep, tab === "all" ? cidr : undefined) })}>
              <Icon name="plus" size={16} /> {t("Add address")}
            </button>
          )}
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {rep && rep.conflicts.length > 0 && (
          <section className="card ip-conflicts">
            <h3 className="bad">IP conflicts</h3>
            <ul>
              {rep.conflicts.map((c) => {
                const row = rowAt(rep, c.ip);
                return (
                  <li key={c.ip}>
                    <span className="mono">{c.ip}</span> is used by <Devices list={c.devices} />{" "}
                    <span className="muted small">
                      since {timeAgo(c.since)}
                      {c.fading ? " · not seen in the last cycle" : ""}
                    </span>
                    {row?.record?.device_id && <span className="small"> · {rich("written down for {device}", { device: <WrittenFor r={row} /> })}</span>}
                    {edits && (
                      <>
                        {" · "}
                        <button type="button" className="linklike small" onClick={() => markVirtual(c.ip)}>
                          {t("It's a virtual IP")}
                        </button>
                      </>
                    )}
                  </li>
                );
              })}
            </ul>
            <p className="muted small">Usually a static address inside the DHCP pool, or a device cloned from another. Give one of them another address. {t("An address that is meant to move between devices (keepalived, VRRP, a cluster) can be marked as a virtual IP.")}</p>
          </section>
        )}

        {rep && tab !== "vlans" && rep.have.routers === 0 && rep.have.dhcp === 0 && (
          <section className="card">
            <p className="muted">
              These subnets come from devices' own addresses only. Add your router (UniFi, OpenWrt, OPNsense, pfSense) or DHCP
              server (Pi-hole, AdGuard Home, Technitium, Kea) on the <AdminLink to={{ page: "sources" }}>Sources</AdminLink> page for
              named subnets, VLANs, DHCP pools, leases and reservations.
            </p>
          </section>
        )}
        {rep && tab === "vlans" && rep.have.port_vlans === 0 && (
          <section className="card">
            <h3>No switch reports its port VLANs yet</h3>
            <p className="muted">
              UniFi, MikroTik (SwitchOS and RouterOS) and SNMP switches (Q-BRIDGE-MIB) do. Add one on the{" "}
              <AdminLink to={{ page: "sources" }}>Sources</AdminLink> page to see which port carries which VLAN.
            </p>
          </section>
        )}

        {rep && tab === "all" && (
          <AllAddresses rep={rep} q={q} filter={filter} onFilter={setFilter} cidr={cidr} onSubnet={setCidr} assets={assets} devices={devices} onEdit={edit?.about} onInUse={edit?.inUse} />
        )}
        {rep && !tab && <Subnets rep={rep} q={q} edit={edit} onVLAN={showVLAN} />}
        {rep && !tab && rep.outside.length > 0 && (
          <section className="card ip-card">
            <h3>Outside every known subnet</h3>
            <p className="muted small">Addresses devices carry, or that are written down, that no router, DHCP server or interface prefix explains: a wrong mask, a leftover static address, or a network Rackward doesn't read.</p>
            <table className="tbl ip-tbl">
              <tbody>
                {rep.outside.map((r) => (
                  <tr key={r.ip}>
                    <td className="mono">{r.ip}</td>
                    <td>
                      <AddressName r={r} onEdit={edit?.about} onInUse={edit?.inUse} />
                    </td>
                    <td>
                      <AddressDescription r={r} onEdit={edit?.about} />
                    </td>
                    <td className="small muted">{[...r.sources, ...(r.record ? [t("by hand")] : [])].join(", ")}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
        {rep && tab === "vlans" && (rep.vlans.length > 0 || rep.switches.length > 0) && <VLANs rep={rep} start={vlan} />}
        {rep && form && (
          <AddressForm
            key={form.start.id ?? `${form.start.cidr} ${form.start.input.ip}`}
            rep={rep}
            start={form.start}
            row={form.row}
            devices={devices}
            onOpen={(r) => about(r)}
            onDone={(changed) => {
              setForm(null);
              if (changed) load();
            }}
          />
        )}
      </main>
    </div>
  );
}

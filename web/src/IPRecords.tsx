// Every address in one list, and the form for what someone writes down about one (decision 0199): a name, what it is for,
// who to ask, or that it is planned. Scans never read or change that. How an address is shown is here too, so the list and
// the subnets say it the same way.
import { Fragment, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { api, type Asset, type AssetsReport, type DeviceDTO, type InterfaceDTO, type IPAMReport, type IPDeviceRef, type IPRecordInput, type IPRow, type IPUse } from "./api";
import { DraftNote, errText, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { daysText } from "./AssetsPage";
import { kindLabel } from "./DeviceNodeView";
import { t, tc, tn } from "./i18n";
import { Icon } from "./Icons";
import { allRows, fixFor, handedOut, isByHand, isFound, isPlanned, isToCheck, keeps, missing, noteOn, parseIP, search, subnetAt, thereNow, type AddressNote, type Filter, type FormStart } from "./ipRows";
import { rich } from "./rich";
import { useCanEdit } from "./role";
import { href } from "./route";
import { timeAgo } from "./time";

export const useText: Record<IPUse, string> = {
  gateway: t("gateway"),
  reserved: t("reserved"),
  dynamic: t("dynamic"),
  pool: t("in pool"),
  static: t("static"),
  planned: t("planned"),
};
const useHelp: Record<IPUse, string> = {
  gateway: t("The router's own address in this subnet"),
  reserved: t("A DHCP reservation: the server always hands this address to the same device"),
  dynamic: t("A DHCP lease"),
  pool: t("Inside the DHCP pool, with no lease Rackward can see: most likely DHCP (a static address here can clash)"),
  static: t("Outside every DHCP pool and no lease: set on the device itself"),
  planned: t("Written down for later: never offered as free, and nothing is on it yet"),
};

export function DeviceLink({ d }: { d: IPDeviceRef }) {
  return (
    <a href={href({ page: "device", id: d.id })} className={d.present ? "" : "muted"} title={d.present ? "" : t("not seen since {when}", { when: timeAgo(d.last_seen) })}>
      {d.name}
    </a>
  );
}

export function Devices({ list }: { list: IPDeviceRef[] }) {
  if (list.length === 0) return <span className="muted">—</span>;
  return (
    <>
      {list.map((d, i) => (
        <Fragment key={d.id}>
          {i > 0 && ", "}
          <DeviceLink d={d} />
          {d.interface && <span className="muted small"> {d.interface}</span>}
          {d.from_lease && <span className="muted small"> {t("(by its lease)")}</span>}
        </Fragment>
      ))}
    </>
  );
}

/** The device a record names, as a link while it is in the inventory. */
export function WrittenFor({ r }: { r: IPRow }) {
  const x = r.record;
  if (!x?.device_id) return null;
  return x.device_gone ? <>{x.device_name}</> : <a href={href({ page: "device", id: x.device_id })}>{x.device_name}</a>;
}

const daysSince = (iso = "") => Math.floor((Date.now() - new Date(iso).getTime()) / 864e5);

/** Where what was written down and the network disagree, and the way to settle it (decision 0206). `below` = the device that is there is named just above. */
function AddressCheck({ r, below, onEdit, onInUse }: { r: IPRow; below: boolean; onEdit?: (r: IPRow) => void; onInUse?: (r: IPRow) => void }) {
  const x = r.record;
  const c = x?.check;
  if (!x || !c) return null;
  const there = thereNow(r);
  const now = there.length > 0 ? <Devices list={there} /> : r.lease?.hostname || r.lease?.mac || t("another device");
  const device = <WrittenFor r={r} />;
  const text = {
    different: () => {
      if (x.device_id) return below ? rich("Written down for {device}, not for this device.", { device }) : rich("Used by {now}. It's written down for {device}.", { now, device });
      const mac = x.mac ?? "";
      return below ? rich("Written down with another MAC address: {mac}.", { mac }) : rich("Used by {now}. It's written down with MAC {mac}.", { now, mac });
    },
    planned: () => (x.match === "expected" ? rich("{now} is here now, as planned.", { now }) : rich("Planned, but in use by {now}.", { now })),
    moved: () => rich("{device} moved to {ip} ({when}).", { device, ip: <span className="mono">{c.ip}</span>, when: timeAgo(c.since ?? "") }),
    deleted: () => rich("{device} isn't in the inventory any more. Is this address still in use?", { device }),
    unseen: () => rich("{device} hasn't been seen for {n} days. Is this address still in use?", { device, n: daysSince(c.since) }),
  }[c.kind];
  const planned = c.kind === "planned";
  const act = planned ? onInUse : onEdit;
  return (
    <div className="small ip-check">
      {text()}
      {act && (
        <>
          {" "}
          <button type="button" className="linklike small" onClick={() => act(r)} aria-label={planned ? t("Mark {ip} as in use", { ip: r.ip }) : t("Edit what is written down about {ip}", { ip: r.ip })}>
            {planned ? t("Mark as in use") : t("Change the record")}
          </button>
        </>
      )}
    </div>
  );
}

/** What an address is called: the name written down, else the device on it. Below it: that device, and where the record and the network disagree. */
export function AddressName({ r, what, onEdit, onInUse }: { r: IPRow; what?: string; onEdit?: (r: IPRow) => void; onInUse?: (r: IPRow) => void }) {
  const x = r.record;
  const check = x?.check?.kind;
  const own = x?.name && !r.devices.some((d) => d.name === x.name) ? x.name : "";
  const recorded = x?.device_id ? <WrittenFor r={r} /> : null;
  const sub: ReactNode[] = [];
  let name: ReactNode;
  if (r.devices.length > 0) {
    name = own ? <strong>{own}</strong> : <Devices list={r.devices} />;
    if (own && check !== "different" && check !== "planned") sub.push(<Devices list={r.devices} />);
    else if (!own && what) sub.push(what);
    if (x?.match === "different" && !check) sub.push(recorded ? rich("written down for {device}", { device: recorded }) : t("written down with MAC {mac}", { mac: x.mac ?? "" }));
  } else {
    name = own ? <strong>{own}</strong> : (recorded ?? <span className="muted">{r.lease?.hostname || r.lease?.mac || "—"}</span>);
    if (own && recorded && !check) sub.push(recorded);
    if (x?.device_gone && !check) sub.push(t("not in the inventory any more"));
    if (recorded && x?.interface) sub.push(x.interface);
    if ((own || recorded) && r.lease && !r.lease.expired) sub.push(t("DHCP: {name}", { name: r.lease.hostname || r.lease.mac || r.lease.source }));
  }
  return (
    <>
      {name}
      {sub.length > 0 && (
        <div className="small muted">
          {sub.map((s, i) => (
            <Fragment key={i}>
              {i > 0 && " · "}
              {s}
            </Fragment>
          ))}
        </div>
      )}
      <AddressCheck r={r} below={!own && r.devices.length > 0} onEdit={onEdit} onInUse={onInUse} />
    </>
  );
}

/** How an address is used, and whether it was only planned. */
export function AddressUse({ r }: { r: IPRow }) {
  return (
    <span className="ip-uses">
      <span className={`ip-use ip-use-${r.use}`} title={useHelp[r.use]}>
        {useText[r.use]}
      </span>
      {r.record?.virtual && (
        <span className="ip-use" title={t("Moves between devices: never reported as a conflict")}>
          {t("virtual")}
        </span>
      )}
      {isPlanned(r) && r.use !== "planned" && (
        <span className="ip-use ip-use-planned" title={t("Written down as planned")}>
          {useText.planned}
        </span>
      )}
    </span>
  );
}

/** What is written down about an address, with a way to change it. */
export function AddressDescription({ r, onEdit }: { r: IPRow; onEdit?: (r: IPRow) => void }) {
  const x = r.record;
  if (!x) {
    if (!onEdit) return "—";
    return (
      <button type="button" className="linklike small ip-add" onClick={() => onEdit(r)} aria-label={t("Add a description of {ip}", { ip: r.ip })}>
        {t("Add a description")}
      </button>
    );
  }
  return (
    <div className="ip-said">
      <div>
        {x.description ? <span className="ip-text">{x.description}</span> : !x.contact && <span className="muted">—</span>}
        {x.contact && <div className="small muted">{t("Ask: {who}", { who: x.contact })}</div>}
      </div>
      {onEdit && (
        <button type="button" className="ip-edit" onClick={() => onEdit(r)} title={t("Edit")} aria-label={t("Edit what is written down about {ip}", { ip: r.ip })}>
          <Icon name="edit" size={14} />
        </button>
      )}
    </div>
  );
}

function KnownFrom({ r }: { r: IPRow }) {
  return (
    <span className="ip-uses">
      {isFound(r) && (
        <span className="badge" title={r.sources.filter((s) => s !== "manual").join(", ")}>
          {t("discovered")}
        </span>
      )}
      {isByHand(r) && (
        <span className="badge ip-hand" title={r.record?.updated_by ? t("Last changed by {who}, {when}", { who: r.record.updated_by, when: timeAgo(r.record.updated_at ?? "") }) : t("Typed in")}>
          {t("by hand")}
        </span>
      )}
    </span>
  );
}

function AssetCell({ a }: { a: Asset | undefined }) {
  const edits = useCanEdit();
  if (!a) return "—"; // plain, so a phone leaves the line out
  const where = a.location || a.rack || t("recorded");
  return (
    <>
      {edits ? <a href={href({ page: "assets", id: a.id })}>{where}</a> : where}
      {(a.warranty === "ending" || a.warranty === "ended") && (
        <div className={a.warranty === "ended" ? "bad" : "warn-text"} title={a.warranty_until}>
          {a.warranty === "ended" ? t("warranty ended {when}", { when: daysText(a.warranty_days) }) : t("warranty ends {when}", { when: daysText(a.warranty_days) })}
        </div>
      )}
    </>
  );
}

const filters: [Filter, string][] = [
  ["all", tc("IP addresses", "All")],
  ["found", t("Discovered")],
  ["hand", t("By hand")],
  ["planned", t("Planned")],
  ["unwritten", t("Not written down")],
  ["check", t("To check")],
];
const nothing: Record<Filter, string> = {
  all: t("No address yet. They appear once a source is read, or when you add one."),
  found: t("No source has reported an address yet."),
  hand: t("Nothing is written down yet. Describe an address in the list, or add one that Rackward can't see: a virtual IP, a panel without an API, something you haven't bought yet."),
  planned: t("No address is planned. A planned one is never offered as free."),
  unwritten: t("Something is written down about every address."),
  check: t("Nothing to check: what is written down agrees with what Rackward sees."),
};
const PAGE = 300; // rows drawn at first: a large network has thousands

/** One list of every address: what was found and what was typed in. */
export function AllAddresses({ rep, q, filter, onFilter, cidr, onSubnet, assets, devices, onEdit, onInUse }: {
  rep: IPAMReport;
  q: string;
  filter: Filter;
  onFilter: (f: Filter) => void;
  cidr: string; // "" = every subnet, "-" = in none
  onSubnet: (cidr: string) => void;
  assets: AssetsReport | null;
  devices: DeviceDTO[] | null;
  onEdit?: (r: IPRow) => void;
  onInUse?: (r: IPRow) => void;
}) {
  const [whole, setWhole] = useState(false);
  const every = useMemo(() => allRows(rep), [rep]);
  const rows = useMemo(() => search(every, q, cidr), [every, q, cidr]);
  const shown = rows.filter(keeps[filter]);
  const drawn = whole ? shown : shown.slice(0, PAGE);
  const assetOf = useMemo(() => new Map((assets?.items ?? []).filter((a) => a.device_id && a.status !== "retired").map((a) => [a.device_id, a])), [assets]);
  const deviceOf = useMemo(() => new Map((devices ?? []).map((d) => [d.id, d])), [devices]);
  const what = (r: IPRow) => {
    const [d, more] = r.devices;
    if (!d || more) return undefined;
    const x = deviceOf.get(d.id);
    return [kindLabel[d.kind] ?? d.kind, x?.model_name || x?.model].filter(Boolean).join(" · ");
  };
  return (
    <section className="card ip-card">
      <div className="as-tools">
        <span className="seg ip-filter" role="group" aria-label={t("Show")}>
          {filters.map(([k, label]) => (k !== "check" || filter === k || every.some(isToCheck)) && (
            <button key={k} aria-pressed={filter === k} onClick={() => onFilter(k)}>
              {label} <span className="num">{rows.filter(keeps[k]).length}</span>
            </button>
          ))}
        </span>
        <select value={cidr} onChange={(e) => onSubnet(e.target.value)} aria-label={t("Subnet")}>
          <option value="">{t("Every subnet")}</option>
          {rep.subnets.map((s) => (
            <option key={s.cidr} value={s.cidr}>
              {s.name ? `${s.name} · ${s.cidr}` : s.cidr}
            </option>
          ))}
          {(rep.outside.length > 0 || cidr === "-") && <option value="-">{t("In no known subnet")}</option>}
        </select>
        <a className="button ip-csv" href={api.addressesURL} download title={t("Every address with what is written down about it, for a spreadsheet")}>
          <Icon name="download" size={15} /> CSV
        </a>
      </div>
      {filter === "check" && (
        <p className="muted small">
          {rich("A device that is switched off shows up here after 30 days, unless it's marked {fine} on its page.", { fine: <strong>{t("Fine when it's off")}</strong> })}
        </p>
      )}
      {shown.length === 0 ? (
        <p className="muted small as-none">{rows.length < every.length ? t("Nothing matches.") : nothing[filter]}</p>
      ) : (
        <div className="as-scroll">
          <table className="tbl ip-all">
            <thead>
              <tr>
                <th>{t("Address")}</th>
                <th>{t("Name")}</th>
                <th>{t("Description")}</th>
                <th>{tc("IP address", "Use")}</th>
                <th>{t("Subnet")}</th>
                {assets && <th>{t("Asset record")}</th>}
                <th>{t("Known from")}</th>
                <th>{t("Last seen")}</th>
              </tr>
            </thead>
            <tbody>
              {drawn.map((r) => (
                <tr key={r.ip} className={r.conflict ? "row-down" : ""}>
                  <td className="mono nowrap">
                    {r.ip}
                    {r.conflict && <span className="badge badge-bad">{t("conflict")}</span>}
                  </td>
                  <td>
                    <AddressName r={r} what={what(r)} onEdit={onEdit} onInUse={onInUse} />
                  </td>
                  <td>
                    <AddressDescription r={r} onEdit={onEdit} />
                  </td>
                  <td>
                    <AddressUse r={r} />
                  </td>
                  <td className="small" title={r.subnet?.cidr ?? t("In none of the subnets Rackward knows")}>
                    {r.subnet ? r.subnet.name || r.subnet.cidr : "—"}
                  </td>
                  {assets && (
                    <td className="small">
                      <AssetCell a={assetOf.get(r.devices[0]?.id ?? r.record?.device_id)} />
                    </td>
                  )}
                  <td>
                    <KnownFrom r={r} />
                  </td>
                  <td className="small muted nowrap">{r.last_seen ? timeAgo(r.last_seen) : isPlanned(r) && !r.record?.seen ? t("not yet") : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {drawn.length < shown.length && (
        <p className="ip-more">
          <button type="button" className="link-btn small" onClick={() => setWhole(true)}>
            {tn(shown.length, "Show all {n} address", "Show all {n} addresses")}
          </button>
        </p>
      )}
    </section>
  );
}

function Note({ note, onOpen }: { note: AddressNote; onOpen: (r: IPRow) => void }) {
  switch (note.kind) {
    case "next":
      return <span className="muted">{t("The next free one outside the DHCP pool")}</span>;
    case "invalid":
      return <span className="warn-text">{t("Not an IP address yet, like 10.0.0.20")}</span>;
    case "unknown":
      return <span className="muted">{t("In none of the subnets Rackward knows. It's kept all the same.")}</span>;
    case "pool":
      return <span className="warn-text">{t("Inside the DHCP pool ({start} – {end}): the server can give it to another device.", { start: note.start, end: note.end })}</span>;
    case "handed-out":
      return <span className="muted">{t("DHCP hands this address out: what you write stays with the address, not with the device that has it now.")}</span>;
    case "used":
      return <span className="warn-text">{t("Used by {names} now.", { names: note.row.devices.map((d) => d.name).join(", ") })}</span>;
    case "recorded": {
      const x = note.row.record;
      const name = x?.name || x?.device_name;
      return (
        <span className="warn-text">
          {name ? t("Already written down ({name}).", { name }) : t("Already written down.")}{" "}
          <button type="button" className="linklike" onClick={() => onOpen(note.row)}>
            {t("Open it")}
          </button>
        </span>
      );
    }
    default:
      return null;
  }
}

function DeviceSelect({ value, gone, devices, onChange }: { value: string; gone: string; devices: DeviceDTO[] | null; onChange: (id: string) => void }) {
  const names = useMemo(() => new Map((devices ?? []).map((d) => [d.id, d.name])), [devices]);
  const list = useMemo(() => [...(devices ?? [])].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true })), [devices]);
  const option = (d: DeviceDTO) => {
    const host = d.parent_id ? names.get(d.parent_id) : undefined;
    const name = host ? t("{name} (on {host})", { name: d.name, host }) : d.name;
    return (
      <option key={d.id} value={d.id}>
        {d.present ? name : t("{name} (gone)", { name })}
      </option>
    );
  };
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">{t("Not in the inventory (a virtual IP, something not bought yet…)")}</option>
      {value && !names.has(value) && <option value={value}>{devices ? t("{name} (gone)", { name: gone || value }) : gone || value}</option>}
      <optgroup label={t("Devices")}>{list.filter((d) => !d.guest_kind).map(option)}</optgroup>
      {list.some((d) => d.guest_kind) && <optgroup label={t("Virtual machines, containers and apps")}>{list.filter((d) => d.guest_kind).map(option)}</optgroup>}
    </select>
  );
}

/** Writes down an address, or changes what is written down. Saves by itself, like an asset record (decision 0075). */
export function AddressForm({ rep, start, row, devices, onOpen, onDone }: {
  rep: IPAMReport;
  start: FormStart;
  row?: IPRow; // what is known about the address it opened with
  devices: DeviceDTO[] | null;
  onOpen: (r: IPRow) => void; // another address' record instead
  onDone: (changed: boolean) => void;
}) {
  const [f, setF] = useState<IPRecordInput>(start.input);
  const [ip, setIP] = useState(start.input.ip); // as typed: it counts once the field is left, so 10.0.0.2 isn't saved on the way to 10.0.0.25
  const [net, setNet] = useState(start.cidr); // chosen while no address says which one
  const [err, setErr] = useState("");
  const [ports, setPorts] = useState<InterfaceDTO[]>([]);
  const set = <K extends keyof IPRecordInput>(k: K, v: IPRecordInput[K]) => setF((x) => ({ ...x, [k]: v }));
  const idRef = useRef(start.id ?? 0);
  const [createdId, setCreatedId] = useState(0);
  const isNew = !start.id;
  const id = start.id ?? createdId;

  useEffect(() => {
    let on = true;
    setPorts([]);
    if (f.device_id) api.device(f.device_id).then((d) => on && setPorts(d.interfaces), () => undefined); // its name can still be typed
    return () => void (on = false);
  }, [f.device_id]);

  // A new one is added once there is something to keep; until then what was typed is a draft in this browser.
  const draft = useDraft(isNew && !createdId ? `ip-new:${start.found ? start.input.ip : start.cidr}` : null, f, (d) => {
    setF(d);
    setIP(d.ip);
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;
  const changed = useRef(false);
  const failed = useRef("");
  const note = noteOn(rep, ip, id, f.device_id);
  const taken = (x: IPRecordInput) => noteOn(rep, x.ip, id).kind === "recorded";
  const saver = useSavedValue(
    f,
    async (body) => {
      try {
        if (idRef.current) await api.saveIPRecord(idRef.current, body);
        else {
          const r = await api.addIPRecord(body);
          idRef.current = r.id;
          draftClear.current();
          setCreatedId(r.id);
        }
        changed.current = true;
        failed.current = "";
      } catch (x) {
        failed.current = errText(x, t("Could not save."));
        throw x;
      }
    },
    { delay: 800, valid: (x) => missing(x) === "" && !taken(x) },
  );
  const now = useRef(saver);
  now.current = saver;

  const commit = () => setF((x) => (x.ip === ip.trim() ? x : { ...x, ip: ip.trim() }));
  const close = async () => {
    flushSync(commit);
    const held = now.current.invalid && now.current.changed && idRef.current !== 0;
    await saver.flush();
    if (failed.current && !window.confirm(t("The last change wasn't saved ({why}). Close anyway?", { why: failed.current }))) return;
    if (held && !window.confirm(t("The last change can't be saved like this. Close anyway?"))) return;
    onDone(changed.current);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void close();
  };
  const drop = async (sure: string) => {
    if (sure && !window.confirm(sure)) return;
    draft.clear();
    await saver.drop();
    try {
      if (idRef.current) await api.removeIPRecord(idRef.current);
      onDone(changed.current || idRef.current !== 0);
    } catch (x) {
      saver.queue(); // it stays, so what was changed in it does too
      setErr(errText(x, t("Could not remove it.")));
    }
  };

  const typed = parseIP(ip) ? (subnetAt(rep, ip)?.cidr ?? "") : net;
  const pickNet = (cidr: string) => {
    const next = rep.subnets.find((s) => s.cidr === cidr)?.next_free ?? "";
    setNet(cidr);
    setIP(next);
    set("ip", next);
  };
  const device = devices?.find((d) => d.id === f.device_id);
  const lacks = missing({ ...f, ip });
  const fix = fixFor(rep, row);
  const other = fix && "device" in fix && fix.device.id !== f.device_id ? fix.device : undefined;
  const moved = fix && "ip" in fix && fix.ip !== f.ip ? fix.ip : "";
  const title = start.found && !id ? t("Describe {ip}", { ip: f.ip }) : id ? t("Edit {name}", { name: f.name || f.ip }) : t("Add an address");

  return (
    <div className="modal-back" onClick={() => void close()}>
      <section className="card modal as-modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label={title}>
        <h3>{title}</h3>
        {draft.restored && (
          <DraftNote
            onDiscard={() => {
              draft.clear();
              setF(start.input);
              setIP(start.input.ip);
              setNet(start.cidr);
            }}
          />
        )}
        <form className="form-grid" onSubmit={submit}>
          {other && (
            <p className="wide ip-fix small">
              {rich("Used by {now} now.", { now: <DeviceLink d={other} /> })}{" "}
              <button type="button" className="linklike" onClick={() => setF((x) => ({ ...x, device_id: other.id, interface: other.interface ?? "", mac: "" }))}>
                {t("Write down {name} instead", { name: other.name })}
              </button>
            </p>
          )}
          {moved && (
            <p className="wide ip-fix small">
              {rich("{device} is at {ip} now.", { device: row?.record?.device_name ?? "", ip: <span className="mono">{moved}</span> })}{" "}
              <button
                type="button"
                className="linklike"
                onClick={() => {
                  setIP(moved);
                  set("ip", moved);
                }}
              >
                {t("Change the address to that")}
              </button>
            </p>
          )}
          {start.found ? (
            <p className="wide ip-about small">
              {row && row.devices.length > 0 && <Devices list={row.devices} />}
              {row && (
                <span className={`ip-use ip-use-${row.use}`} title={useHelp[row.use]}>
                  {useText[row.use]}
                </span>
              )}
              {row && handedOut(row) && <Note note={{ kind: "handed-out", row }} onOpen={onOpen} />}
              {note.kind === "recorded" && <Note note={note} onOpen={onOpen} />}
            </p>
          ) : (
            <>
              <label>
                {t("Subnet")}
                <select value={typed} onChange={(e) => pickNet(e.target.value)}>
                  {rep.subnets.map((s) => (
                    <option key={s.cidr} value={s.cidr}>
                      {s.name ? `${s.name} · ${s.cidr}` : s.cidr}
                    </option>
                  ))}
                  <option value="">{t("Another network")}</option>
                </select>
              </label>
              <label>
                {t("Address")}
                <input
                  className="mono"
                  value={ip}
                  onChange={(e) => setIP(e.target.value)}
                  onBlur={commit}
                  placeholder="10.0.0.20"
                  maxLength={60}
                  required
                  autoCapitalize="off"
                  autoCorrect="off"
                  spellCheck={false}
                />
                <span className="ip-note small" role="status">
                  {!(other && note.kind === "used") && <Note note={note} onOpen={onOpen} />}
                </span>
              </label>
            </>
          )}
          <label className={start.found ? "wide" : ""}>
            {t("Name")}
            <input value={f.name} onChange={(e) => set("name", e.target.value)} maxLength={200} placeholder={device?.name} autoFocus={isNew && !start.found} />
          </label>
          {!start.found && (
            <label>
              {t("Status")}
              <span className="seg" role="group" aria-label={t("Status")}>
                {(["in_use", "planned"] as const).map((s) => (
                  <button key={s} type="button" aria-pressed={f.status === s} onClick={() => set("status", s)}>
                    {s === "in_use" ? t("In use") : tc("IP address status", "Planned")}
                  </button>
                ))}
              </span>
            </label>
          )}
          <label className="wide">
            {t("Description")}
            <textarea value={f.description} onChange={(e) => set("description", e.target.value)} maxLength={2000} rows={2} placeholder={t("What it's for, where its address is set…")} autoFocus={start.found} />
          </label>
          <label className={f.device_id ? "" : "wide"}>
            {t("Device")}
            <DeviceSelect value={f.device_id} gone={row?.record?.device_name ?? ""} devices={devices} onChange={(v) => setF((x) => ({ ...x, device_id: v, interface: "" }))} />
          </label>
          {f.device_id && (
            <label>
              <span>
                {t("Interface")} <span className="muted">{t("(optional)")}</span>
              </span>
              <input value={f.interface} onChange={(e) => set("interface", e.target.value)} maxLength={200} list="ip-interfaces" placeholder="eth0" autoCapitalize="off" spellCheck={false} />
              <datalist id="ip-interfaces">
                {ports.map((p) => (
                  <option key={p.name} value={p.name}>
                    {p.display !== p.name ? p.display : undefined}
                  </option>
                ))}
              </datalist>
            </label>
          )}
          <label>
            <span>
              {t("Who to ask")} <span className="muted">{t("(optional)")}</span>
            </span>
            <input value={f.contact} onChange={(e) => set("contact", e.target.value)} maxLength={200} placeholder={t("A person, a team, a company")} />
          </label>
          <label>
            <span>
              {t("MAC address")} <span className="muted">{t("(optional)")}</span>
            </span>
            <input className="mono" value={f.mac} onChange={(e) => set("mac", e.target.value)} maxLength={40} placeholder="02:00:00:00:00:01" autoCapitalize="off" spellCheck={false} />
            {lacks === "mac" && <span className="warn-text small">{t("Not a MAC address yet; not saved until it is.")}</span>}
          </label>
          <label className="wide check">
            <input type="checkbox" checked={f.virtual} onChange={(e) => set("virtual", e.target.checked)} />
            <span>
              {t("Virtual IP")}
              <span className="muted small"> {t("Moves between devices (keepalived, VRRP, a cluster): no conflict and no warning when its MAC address changes.")}</span>
            </span>
          </label>
          <div className="callout wide ip-only">
            <Icon name="info" />
            <p>
              {t("Kept in Rackward only: your router and DHCP server aren't changed.")}
              {!start.found && ` ${t("If the device uses DHCP, add a reservation there too.")}`}
            </p>
          </div>
          {err && <p className="error wide">{err}</p>}
          <div className="form-actions wide">
            <button className="primary" type="submit">
              {t("Done")}
            </button>
            {isNew && (
              <button type="button" onClick={() => void drop("")} title={t("Close without keeping it, and forget what was typed")}>
                {t("Discard")}
              </button>
            )}
            <SaveStatus state={saver.state} error={saver.error} />
            {lacks === "name" && <span className="muted small">{id ? t("Not saved until it has a name, a description or a device.") : t("Added by itself once it has a name or a description.")}</span>}
            <span className="spacer" />
            {!isNew && (
              <button
                type="button"
                className="danger"
                onClick={() =>
                  void drop(
                    row && isFound(row) && f.ip === start.input.ip
                      ? t("Remove what is written down about {ip}? The address stays in the list as long as Rackward sees it.", { ip: f.ip })
                      : t("Remove {ip}? Rackward doesn't see this address, so it counts as free again.", { ip: f.ip }),
                  )
                }
              >
                <Icon name="trash" size={15} /> {t("Remove")}
              </button>
            )}
          </div>
        </form>
      </section>
    </div>
  );
}

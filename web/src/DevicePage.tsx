// Device page (plan §11 screens 2 + 3): facts, the faceplate, what is plugged
// into each port, the port table (VLANs, PoE, DOM), guests and recent changes.
// Switches and routers get the full faceplate; servers list their NICs.
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import {
  api,
  HttpError,
  type CatalogEntry,
  type DeviceDetail,
  type DeviceLink,
  type FaceplateGroup,
  type Layout,
  type PortDTO,
  type Ports,
  guestIdShown,
  guestWord,
} from "./api";
import { FaceplateView, portState } from "./Faceplate";
import { BmcCard } from "./BmcCard";
import { RoutesCard } from "./DomainsPage";
import { RouterCard } from "./RouterCard";
import { DNSCard } from "./DNSCard";
import { VersionsCard } from "./VersionsCard";
import { ConfigsCard } from "./ConfigsCard";
import { PowerCard } from "./PowerCard";
import { ActionsCard } from "./ActionsCard";
import { ImpactCard } from "./ImpactCard";
import { DeviceNotesCard } from "./DeviceNotesCard";
import { DeviceAssetCard } from "./DeviceAssetCard";
import { formatSpeed } from "./edges";
import { groupTypes, newGroup, previewBlocks } from "./layoutPreview";
import { href, navigate } from "./route";
import { timeAgo } from "./time";
import { DeviceActivity } from "./LogsPage";
import { useStream } from "./useStream";
import { SaveStatus, useSavedValue } from "./autosave";
import { ChecksOffNote, fmtPct, StatusDot, statusText, UptimeBars } from "./ServicesPage";
import { HealthSummary, HealthTable } from "./HealthPage";
import { PortMapMenu } from "./PortMapExport";
import { PageBar, PageHeader } from "./Shell";
import { WirelessCard } from "./WirelessCard";

const sourceName: Record<string, string> = { lldp: "LLDP", lacp: "LACP", fdb: "MAC table", manual: "manual" };

const layoutSource: Record<string, string> = {
  override: "your saved layout",
  "local-hint": "local hint file",
  hint: "built-in hint file (verified)",
  rule: "vendor layout rule",
  catalog: "catalog ports, generic layout",
  generic: "the device's own ports, generic layout",
};

function fmtVLAN(p: PortDTO): string {
  const parts: string[] = [];
  if (p.native_vlan) parts.push(String(p.native_vlan));
  if (p.tagged_vlans?.length) parts.push(`+${p.tagged_vlans.join(",")}`);
  if (p.vlan_all) parts.push("+all");
  return parts.join(" ");
}

function fmtDOM(p: PortDTO): string {
  const d = p.dom;
  if (!d) return "";
  const parts: string[] = [];
  if (d.tx_dbm !== undefined) parts.push(`TX ${d.tx_dbm.toFixed(1)}`);
  if (d.rx_dbm !== undefined) parts.push(`RX ${d.rx_dbm.toFixed(1)} dBm`);
  if (d.temp_c !== undefined) parts.push(`${d.temp_c.toFixed(0)} °C`);
  return parts.join(" · ");
}

function DeviceLinkTo({ id, children }: { id: string; children: ReactNode }) {
  return (
    <a className="linklike" href={href({ page: "device", id })} onClick={(e) => e.stopPropagation()}>
      {children}
    </a>
  );
}

function LinkLine({ l, port }: { l: DeviceLink; port: string }) {
  const viaBond = l.local.interface !== port;
  return (
    <li className={l.status === "down" ? "row-down" : ""}>
      <DeviceLinkTo id={l.remote.device_id}>{l.remote_name}</DeviceLinkTo>
      {l.remote.interface && <span className="mono"> {l.remote.label}</span>}
      {viaBond && <span className="muted"> (via {l.local.interface})</span>}
      <span className={`src src-${l.source}`} title={(l.evidence ?? []).join("\n")}>
        {sourceName[l.source] ?? l.source} · {l.confidence}
      </span>
      {l.status === "down" ? <span className="bad"> down</span> : l.speed_mbps ? <span className="mono"> {formatSpeed(l.speed_mbps)}</span> : null}
      {l.evidence && l.evidence.length > 0 && <div className="muted small">{l.evidence.join(" · ")}</div>}
    </li>
  );
}

function PortCard({ p, onClose }: { p: PortDTO; onClose: () => void }) {
  const st = portState(p);
  const facts: [string, string | undefined][] = [
    ["State", p.oper_up ? `up${p.speed_mbps ? " · " + formatSpeed(p.speed_mbps) : ""}` : "no link"],
    ["Type", p.kind],
    ["Label", p.label && p.label !== p.name ? p.label : undefined],
    ["PoE", p.poe_watts ? `${p.poe_watts.toFixed(1)} W` : undefined],
    ["VLAN", fmtVLAN(p) || undefined],
    ["Bond / LAG", p.bond_parent],
    ["MAC", p.mac],
    ["Optic", [p.dom?.vendor, p.dom?.part, p.dom?.type].filter(Boolean).join(" ") || undefined],
    ["DOM", fmtDOM(p) || undefined],
  ];
  return (
    <section className="card port-card" aria-live="polite">
      <button className="close" onClick={onClose} aria-label="Close port details">×</button>
      <h3>
        <span className={`dot dot-${st === "linked" || st === "up" ? "up" : "gone"}`} /> {p.display}
      </h3>
      <div className="port-card-body">
        <div>
          <h4>Connected to</h4>
          {p.links.length === 0 ? (
            <p className="muted">
              {p.oper_up
                ? "Link is up, but no single known device was identified on it (unknown or several MAC addresses)."
                : "Nothing — the port has no link."}
            </p>
          ) : (
            <ul className="plain">
              {p.links.map((l) => (
                <LinkLine key={l.id} l={l} port={p.name} />
              ))}
            </ul>
          )}
        </div>
        <dl className="facts">
          {facts
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k}>
                <dt>{k}</dt>
                <dd className={k === "MAC" ? "mono" : ""}>{v}</dd>
              </div>
            ))}
        </dl>
      </div>
    </section>
  );
}

function ModelPicker({ vendor, current, onPick, onCancel }: {
  vendor: string;
  current?: string;
  onPick: (slug: string) => void;
  onCancel: () => void;
}) {
  const [q, setQ] = useState("");
  const [any, setAny] = useState(false);
  const [res, setRes] = useState<CatalogEntry[]>([]);
  const [err, setErr] = useState("");
  useEffect(() => {
    if (q.trim().length < 2) {
      setRes([]);
      return;
    }
    const t = window.setTimeout(() => {
      api
        .catalogSearch(q.trim(), any ? "" : vendor)
        .then((r) => (setRes(r.types), setErr("")))
        .catch((e: Error) => setErr(e.message));
    }, 250);
    return () => window.clearTimeout(t);
  }, [q, any, vendor]);
  return (
    <div className="card picker">
      <h4>Choose this device's model</h4>
      <p className="muted small">From the built-in NetBox device-type library. The choice is saved for this device only.</p>
      <div className="row">
        <input autoFocus placeholder="Model or part number, e.g. CRS326" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search models" />
        {vendor && (
          <label className="small">
            <input type="checkbox" checked={any} onChange={(e) => setAny(e.target.checked)} /> all vendors
          </label>
        )}
        <button onClick={onCancel}>Cancel</button>
      </div>
      {err && <p className="error">{err}</p>}
      {res.length > 0 && (
        <table className="tbl">
          <tbody>
            {res.map((t) => (
              <tr key={t.slug} className={t.slug === current ? "row-sel" : ""}>
                <td>{t.manufacturer}</td>
                <td>{t.part_number || t.model}</td>
                <td className="muted">{t.model}</td>
                <td className="muted">{t.ports} ports</td>
                <td>
                  <button onClick={() => onPick(t.slug)}>Use</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {q.trim().length >= 2 && res.length === 0 && !err && <p className="muted">No match.</p>}
    </div>
  );
}

/** The faceplate layout; it saves by itself a moment after each change (decision 0075). */
function LayoutEditor({ initial, ports, onSave, onClose }: {
  initial: Layout;
  ports: Map<string, PortDTO>;
  onSave: (l: Layout) => Promise<void>;
  onClose: () => void;
}) {
  const [l, setL] = useState<Layout>(() => JSON.parse(JSON.stringify(initial)) as Layout);
  const saver = useSavedValue(l, onSave, { delay: 900, valid: (x) => x.groups.length > 0 && x.groups.every((g) => g.count > 0) });
  const blocks = useMemo(() => previewBlocks(l), [l]);
  const total = l.groups.reduce((n, g) => n + (g.count || 0), 0);
  const live = [...ports.values()].filter((p) => p.physical).length;

  const setG = (i: number, patch: Partial<FaceplateGroup>) =>
    setL((x) => ({ ...x, groups: x.groups.map((g, j) => (j === i ? { ...g, ...patch } : g)) }));
  const move = (i: number, d: number) =>
    setL((x) => {
      const gs = [...x.groups];
      const j = i + d;
      if (j < 0 || j >= gs.length) return x;
      [gs[i], gs[j]] = [gs[j]!, gs[i]!];
      return { ...x, groups: gs };
    });
  const num = (v: string) => (v === "" ? undefined : Math.max(0, Math.floor(Number(v))));

  const done = async (e?: FormEvent) => {
    e?.preventDefault();
    await saver.flush();
    if (!saver.invalid) onClose();
  };

  return (
    <form className="card editor" onSubmit={(e) => void done(e)}>
      <h4>Edit the faceplate layout</h4>
      <p className="muted small">
        Port positions are counted left to right across groups; the device's port number <em>n</em> goes in position <em>n</em>.
        The device reports {live} physical ports; this layout has {total}.
      </p>
      <div className="row">
        <label>
          Model <input value={l.model} onChange={(e) => setL({ ...l, model: e.target.value })} />
        </label>
        <label>
          Height (U){" "}
          <input type="number" min={0} max={50} step={0.5} value={l.height_u} onChange={(e) => setL({ ...l, height_u: Number(e.target.value) || 0 })} className="num" />
        </label>
      </div>
      <table className="tbl editor-tbl">
        <thead>
          <tr>
            <th>Type</th>
            <th>Ports</th>
            <th>Rows</th>
            <th>Order</th>
            <th title="Number of the first port (default: its position)">First #</th>
            <th title="Ports per visual block">Block</th>
            <th>Label</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {l.groups.map((g, i) => (
            <tr key={i}>
              <td>
                <select value={g.type} onChange={(e) => setG(i, { type: e.target.value })} aria-label="Type">
                  {groupTypes.map((t) => (
                    <option key={t}>{t}</option>
                  ))}
                </select>
              </td>
              <td>
                <input className="num" type="number" min={1} max={512} value={g.count} onChange={(e) => setG(i, { count: num(e.target.value) ?? 1 })} aria-label="Ports" />
              </td>
              <td>
                <input className="num" type="number" min={1} max={8} value={g.rows ?? 1} onChange={(e) => setG(i, { rows: num(e.target.value) ?? 1 })} aria-label="Rows" />
              </td>
              <td>
                <select value={g.order ?? ((g.rows ?? 1) > 1 ? "odd-top" : "sequential")} onChange={(e) => setG(i, { order: e.target.value as FaceplateGroup["order"] })} aria-label="Order">
                  <option value="sequential">1 2 3 … per row</option>
                  <option value="odd-top">odd on top</option>
                </select>
              </td>
              <td>
                <input className="num" type="number" min={0} value={g.start ?? ""} placeholder="auto" onChange={(e) => setG(i, { start: num(e.target.value) })} aria-label="First port number" />
              </td>
              <td>
                <input className="num" type="number" min={0} value={g.cluster ?? ""} placeholder="—" onChange={(e) => setG(i, { cluster: num(e.target.value) })} aria-label="Ports per block" />
              </td>
              <td>
                <input value={g.label ?? ""} onChange={(e) => setG(i, { label: e.target.value || undefined })} aria-label="Label" />
              </td>
              <td className="nowrap">
                <button type="button" onClick={() => move(i, -1)} disabled={i === 0} aria-label="Move up">↑</button>
                <button type="button" onClick={() => move(i, 1)} disabled={i === l.groups.length - 1} aria-label="Move down">↓</button>
                <button type="button" onClick={() => setL({ ...l, groups: l.groups.filter((_, j) => j !== i) })} disabled={l.groups.length === 1} aria-label="Remove group">×</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="row">
        <button type="button" onClick={() => setL({ ...l, groups: [...l.groups, newGroup(l.groups[l.groups.length - 1])] })}>Add group</button>
      </div>
      <h4>Preview</h4>
      <FaceplateView blocks={blocks} compact />
      <div className="row">
        <button type="submit" className="primary">
          Done
        </button>
        <SaveStatus state={saver.state} error={saver.error} />
        {saver.invalid && <span className="warn-text small">Not saved until every group has at least one port.</span>}
        <span className="muted small">Changes save by themselves.</span>
      </div>
    </form>
  );
}

function PortTable({ ports, selected, onSelect, showSwitchCols }: {
  ports: PortDTO[];
  selected: string | null;
  onSelect: (n: string) => void;
  showSwitchCols: boolean;
}) {
  const rows = ports.filter((p) => p.physical || p.kind === "bond");
  const hasPoE = rows.some((p) => p.poe_watts);
  const hasVLAN = rows.some((p) => fmtVLAN(p));
  const hasDOM = rows.some((p) => fmtDOM(p));
  return (
    <table className="tbl ports-tbl">
      <thead>
        <tr>
          <th>Port</th>
          <th>State</th>
          <th>Speed</th>
          {showSwitchCols && hasPoE && <th>PoE</th>}
          {showSwitchCols && hasVLAN && <th>VLAN</th>}
          <th>Connected to</th>
          {hasDOM && <th>DOM</th>}
        </tr>
      </thead>
      <tbody>
        {rows.map((p) => (
          <tr key={p.name} className={`clickable ${p.name === selected ? "row-sel" : ""} ${p.oper_up ? "" : "row-off"}`} onClick={() => onSelect(p.name)}>
            <td className="mono">
              <button className="linklike" onClick={() => onSelect(p.name)}>{p.display}</button>
              {p.bond_parent && <span className="muted"> ∈ {p.bond_parent}</span>}
            </td>
            <td>
              <span className={`dot dot-${p.oper_up ? "up" : "gone"}`} /> {p.oper_up ? "up" : "down"}
            </td>
            <td className="mono">{p.oper_up ? formatSpeed(p.speed_mbps ?? 0) : ""}</td>
            {showSwitchCols && hasPoE && <td className="mono">{p.poe_watts ? `${p.poe_watts.toFixed(1)} W` : ""}</td>}
            {showSwitchCols && hasVLAN && <td className="mono">{fmtVLAN(p)}</td>}
            <td>
              {p.links.map((l, i) => (
                <span key={l.id}>
                  {i > 0 && ", "}
                  <DeviceLinkTo id={l.remote.device_id}>{l.remote_name}</DeviceLinkTo>
                  {l.remote.interface && <span className="muted mono"> {l.remote.label}</span>}
                  <span className={`src src-${l.source}`}>{sourceName[l.source] ?? l.source}</span>
                </span>
              ))}
            </td>
            {hasDOM && <td className="mono small">{fmtDOM(p)}</td>}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

// shortDigest: "sha256:0123456789ab…" (the full digest is in the tooltip / API).
function shortDigest(d: string): string {
  const i = d.indexOf(":");
  const hex = d.slice(i + 1);
  return d.slice(0, i + 1) + hex.slice(0, 12) + (hex.length > 12 ? "…" : "");
}

export function DevicePage({ id, port, onLoggedOut }: { id: string; port?: string; onLoggedOut: () => void }) {
  const [d, setD] = useState<DeviceDetail | null>(null);
  const [p, setP] = useState<Ports | null>(null);
  const [err, setErr] = useState("");
  const [mode, setMode] = useState<"" | "pick" | "edit">("");
  const [msg, setMsg] = useState("");
  const [where, setWhere] = useState<{ rack: string; position: number; height: number } | null>(null);
  const selected = port ?? null;
  const fpRef = useRef<HTMLDivElement>(null);

  const load = useCallback(() => {
    Promise.all([api.device(id), api.ports(id)])
      .then(([dd, pp]) => {
        setD(dd);
        setP(pp);
        setErr("");
      })
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof Error ? e.message : String(e));
      });
  }, [id, onLoggedOut]);
  useEffect(() => {
    setD(null);
    setP(null);
    setMode("");
    load();
  }, [load]);
  // Where it's mounted, if anywhere (decision 0019).
  useEffect(() => {
    let live = true;
    api
      .racks()
      .then((r) => {
        if (!live) return;
        for (const rack of r.racks) {
          const it = rack.items.find((x) => x.device_id === id);
          if (it) return setWhere({ rack: rack.name, position: it.position, height: it.height });
        }
        setWhere(null);
      })
      .catch(() => live && setWhere(null));
    return () => {
      live = false;
    };
  }, [id]);

  const pending = useRef<number | undefined>(undefined);
  const reload = useCallback(() => {
    window.clearTimeout(pending.current);
    pending.current = window.setTimeout(load, 300);
  }, [load]);
  // Check rounds only matter here when this device (or its guests) has services.
  const hasServices = (d?.services.length ?? 0) > 0;
  const onChecks = useCallback(() => hasServices && reload(), [hasServices, reload]);
  const stream = useStream({ onEvents: reload, onCycle: reload, onChecks, onError: () => undefined });

  const byName = useMemo(() => new Map((p?.ports ?? []).map((x) => [x.name, x])), [p]);
  const select = (name: string | null) => navigate({ page: "device", id, port: name ?? undefined }, true);

  if (err) {
    return (
      <div className="page">
        <PageBar stream={stream} />
        <main className="page-body">
          <p className="error">{err}</p>
          <a href={href({ page: "map" })}>Back to the map</a>
        </main>
      </div>
    );
  }
  if (!d || !p) {
    return (
      <div className="page">
        <PageBar stream={stream} />
        <main className="page-body">
          <p className="muted">Loading…</p>
        </main>
      </div>
    );
  }

  const fp = p.faceplate;
  const isSwitch = d.kind === "switch" || d.kind === "router" || d.kind === "unmanaged";
  const phys = p.ports.filter((x) => x.physical);
  const sel = selected ? byName.get(selected) : undefined;
  const ov = fp?.override;

  const save = async (body: { model?: string; layout?: Layout | null } | null, what: string) => {
    await api.saveFaceplate(id, body);
    setMode("");
    setMsg(what);
    window.setTimeout(() => setMsg(""), 6000);
    load();
  };

  const facts: [string, string | undefined][] = [
    ["Kind", d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : d.kind],
    ["Model", d.model_name || [d.vendor, d.model || d.model_code].filter(Boolean).join(" ") || undefined],
    ["Reported as", [d.vendor, d.model, d.model_code].filter(Boolean).join(" ") || undefined],
    ["Management IP", d.mgmt_ip],
    ["Hostname", d.hostname],
    [d.guest_kind === "app" ? "App" : "OS", [d.os, d.os_version].filter(Boolean).join(" ") || undefined],
    ["Image", d.image],
    ["Image digest", d.image_digest ? shortDigest(d.image_digest) : undefined],
    ["Serial", d.serial],
    ["MAC", d.macs?.[0]],
    ["Runs on", d.parent_name],
    ["Seen by", d.sources.join(", ")],
    ["First seen", new Date(d.first_seen).toLocaleString()],
    ["Last seen", timeAgo(d.last_seen)],
  ];
  const linked = phys.filter((x) => x.links.length > 0).length;
  const up = phys.filter((x) => x.oper_up).length;

  return (
    <div className="page">
      <PageBar stream={stream} />
      <main className="page-body">
        <a className="crumb" href={href({ page: "map" })}>
          ← Network map
        </a>
        <PageHeader
          title={
            <>
              <span className={`dot dot-${d.present ? d.status : "gone"}`} /> {d.name}
            </>
          }
          sub={
            <>
              {d.model_name || d.model || (d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : d.kind)}
              {phys.length > 0 && ` · ${phys.length} ports, ${up} up, ${linked} with a known device`}
            </>
          }
        >
          {phys.length > 0 && <PortMapMenu device={id} />}
        </PageHeader>

        {fp && fp.groups.length + fp.extra.length > 0 && (
          <section className="card" ref={fpRef}>
            <div className="fp-head">
              <h3>{isSwitch ? "Front panel" : "Network ports"}</h3>
              <span className={`badge ${fp.approximate ? "badge-warn" : ""}`} title={fp.hint_file || fp.rule || ""}>
                {fp.approximate ? "approximate · " : ""}
                {layoutSource[fp.source] ?? fp.source}
              </span>
              <span className="spacer" />
              <button onClick={() => setMode(mode === "pick" ? "" : "pick")}>{fp.match ? "Change model" : "Choose model"}</button>
              <button onClick={() => setMode(mode === "edit" ? "" : "edit")} disabled={!fp.layout || fp.layout.groups.length === 0}>
                Edit layout
              </button>
              <a className="button" href={api.exportURL(id)} download title="This faceplate layout as a hint file (YAML)">
                Export layout
              </a>
              {ov && (
                <button onClick={() => window.confirm("Remove your saved model choice and layout for this device?") && void save(null, "Override removed.")}>
                  Reset
                </button>
              )}
            </div>
            <p className="muted small">
              {fp.match ? (
                <>
                  Model: <strong>{fp.match.name || fp.match.model}</strong>
                  {fp.match.part_number && ` (${fp.match.part_number})`} — matched by {fp.match.by.replace("_", " ")}
                  {fp.match.input && fp.match.by !== "override" ? ` from “${fp.match.input}”` : ""}.
                </>
              ) : (
                <>Model “{d.model || d.model_code || "unknown"}” isn't in the catalog: the ports come from the device itself. Choose the model to get its real layout.</>
              )}
              {" "}Click a port to see what is plugged into it.
            </p>
            {msg && <p className="ok small">{msg}</p>}
            {mode === "pick" && (
              <ModelPicker
                vendor={d.vendor ?? ""}
                current={fp.match?.slug}
                onCancel={() => setMode("")}
                onPick={(slug) => void save({ model: slug, layout: ov?.layout ?? null }, "Model saved.").catch((e: Error) => setMsg(e.message))}
              />
            )}
            {mode === "edit" && fp.layout && (
              <LayoutEditor
                initial={fp.layout}
                ports={byName}
                onClose={() => setMode("")}
                onSave={async (l) => {
                  await api.saveFaceplate(id, { model: ov?.model ?? "", layout: l });
                  load();
                }}
              />
            )}
            <FaceplateView blocks={fp.groups} extra={fp.extra} ports={byName} selected={selected} onSelect={(n) => select(n === selected ? null : n)} />
            <div className="fp-legend small muted">
              <span><i className="sw st-linked" /> device known</span>
              <span><i className="sw st-up" /> up, nothing identified</span>
              <span><i className="sw st-down" /> no link</span>
              <span><i className="sw fast" /> 10G+</span>
              <span>ϟ PoE port</span>
            </div>
          </section>
        )}

        <div className="dev-cols">
          <div className="dev-main">
            {sel && <PortCard p={sel} onClose={() => select(null)} />}
            <WirelessCard id={d.id} links={d.wireless} />
            <RouterCard deviceId={d.id} refresh={d.last_seen} />
            <DNSCard deviceId={d.id} refresh={d.last_seen} />

            {p.ports.some((x) => x.physical || x.kind === "bond") && (
              <section className="card">
                <h3>{isSwitch ? "Ports" : "Cabling per NIC"}</h3>
                <PortTable ports={p.ports} selected={selected} onSelect={(n) => select(n)} showSwitchCols={isSwitch} />
              </section>
            )}

            {p.unattached.length > 0 && (
              <section className="card">
                <h3>Cables on an unknown port</h3>
                <ul className="plain">
                  {p.unattached.map((l) => (
                    <LinkLine key={l.id} l={l} port="" />
                  ))}
                </ul>
              </section>
            )}

            {d.guests.length > 0 && (
              <section className="card">
                <h3>
                  {d.guests.some((g) => g.guest_kind === "app") ? "Guests and apps" : "Guests"} ({d.guests.filter((g) => g.present && g.status === "up").length}/{d.guests.length} running)
                </h3>
                <table className="tbl">
                  <tbody>
                    {d.guests.map((g) => (
                      <tr key={g.id} className={g.status === "up" ? "" : "row-off"}>
                        <td className="mono">{guestIdShown(g)}</td>
                        <td>{g.name}</td>
                        <td className="muted">{guestWord[g.guest_kind ?? ""] ?? g.guest_kind}</td>
                        {d.guests.some((x) => x.image) && (
                          <td className="mono small muted" title={g.image_digest ?? ""}>
                            {g.image ?? ""}
                          </td>
                        )}
                        <td>
                          <span className={`dot dot-${g.present ? g.status : "gone"}`} /> {g.present ? (g.status === "up" ? "running" : "stopped") : "gone"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </section>
            )}
            <ImpactCard deviceId={d.id} refresh={d.last_seen} />
            <VersionsCard deviceId={d.id} refresh={d.last_seen} />
            <ConfigsCard deviceId={d.id} refresh={d.last_seen} />
            <PowerCard deviceId={d.id} refresh={d.last_seen} />
            {d.health.length > 0 && (
              <section className="card">
                <h3>
                  Health {d.health_badge && <HealthSummary b={d.health_badge} />}
                </h3>
                <HealthTable items={d.health} />
              </section>
            )}
            {d.checks_off && d.services.length === 0 && (
              <section className="card">
                <h3>Services</h3>
                <ChecksOffNote />
              </section>
            )}
            {d.services.length > 0 && (
              <section className="card">
                <h3>Services</h3>
                {d.checks_off && <ChecksOffNote />}
                <table className="tbl">
                  <thead>
                    <tr>
                      <th>Status</th>
                      {d.services.some((v) => v.device_id !== d.id) && <th>Guest</th>}
                      <th>Service</th>
                      <th>Check</th>
                      <th className="num">Uptime 24h</th>
                      <th>Last 24 hours</th>
                    </tr>
                  </thead>
                  <tbody>
                    {d.services.map((v) => (
                      <tr key={v.id} className="clickable" onClick={() => navigate({ page: "services", id: v.id })}>
                        <td>
                          <StatusDot c={v.check} /> {statusText(v.check, v.device_present)}
                        </td>
                        {d.services.some((x) => x.device_id !== d.id) && <td>{v.device_id === d.id ? "—" : v.device_name}</td>}
                        <td>{v.name}</td>
                        <td className="mono small">{v.check.target}</td>
                        <td className="num">{fmtPct(v.uptime["24h"])}</td>
                        <td>
                          <UptimeBars bars={v.bars} window="24h" />
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </section>
            )}
          </div>

          <aside className="dev-side">
            <ActionsCard subject={`device:${d.id}`} refresh={`${d.status} ${d.present} ${d.last_seen}`} />
            {!d.guest_kind && (
              <div className="card bmc-card">
                <BmcCard d={d} onChanged={load} />
              </div>
            )}
            <DeviceNotesCard deviceId={d.id} />
            {!d.guest_kind && <DeviceAssetCard deviceId={d.id} />}
            <RoutesCard deviceId={d.id} />
            <section className="card">
              <h3>Details</h3>
              <dl className="facts">
                <div>
                  <dt>Rack</dt>
                  <dd>
                    <a href={href({ page: "racks" })}>
                      {where
                        ? `${where.rack} · ${where.height === 1 ? `U${where.position}` : `U${where.position}–U${where.position + where.height - 1}`}`
                        : "Not in a rack — mount it"}
                    </a>
                  </dd>
                </div>
                {facts
                  .filter(([, v]) => v)
                  .map(([k, v]) => (
                    <div key={k}>
                      <dt>{k}</dt>
                      <dd className={k === "MAC" || k === "Management IP" || k === "Serial" ? "mono" : ""}>{v}</dd>
                    </div>
                  ))}
              </dl>
            </section>
            {d.addresses.length > 0 && (
              <section className="card">
                <h3>Addresses</h3>
                <ul className="plain mono">
                  {d.addresses.map((a) => (
                    <li key={a.ip + (a.interface ?? "")}>
                      {a.ip}
                      {a.prefix_len ? `/${a.prefix_len}` : ""}
                      {a.interface && <span className="muted"> on {a.interface}</span>}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            <DeviceActivity id={d.id} />
          </aside>
        </div>
      </main>
    </div>
  );
}

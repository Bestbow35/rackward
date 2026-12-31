// Device page (plan §11 screens 2 + 3): facts, the faceplate, what is plugged
// into each port, the port table (VLANs, PoE, DOM), guests and recent changes.
// Switches and routers get the full faceplate; servers list their NICs.
import { hypervisorRole } from "./hostRoles";
import { RackPlacement } from "./RackPlacement";
import { t } from "./i18n";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  api,
  HttpError,
  type DeviceDetail,
  type DeviceLink,
  type Layout,
  type PortDTO,
  type Ports,
  guestIdShown,
  guestWord,
} from "./api";
import { ExtraPorts, FaceplateView, portState } from "./Faceplate";
import { gearName, gearUnits, useGear, withParts, type Gear, type Parts } from "./gear";
import { GearFace, sideRows } from "./GearFace";
import { GearPanel } from "./GearPanel";
import { GearParts } from "./GearParts";
import { isDevice, PickStep } from "./GearPicker";
import { BmcCard } from "./BmcCard";
import { NASPortsButton } from "./NASPorts";
import { RoutesCard } from "./DomainsPage";
import { PrivateNetCard } from "./PrivateNetCard";
import { RouterCard } from "./RouterCard";
import { DNSCard } from "./DNSCard";
import { VersionsCard } from "./VersionsCard";
import { ConfigsCard } from "./ConfigsCard";
import { PowerCard } from "./PowerCard";
import { ActionsCard } from "./ActionsCard";
import { ImpactCard } from "./ImpactCard";
import { DeviceNotesCard } from "./DeviceNotesCard";
import { AddedPorts, CheckPort, useLooking } from "./UncheckedList";
import { canCheckPort, uncheckedDetail, whyUnchecked } from "./unchecked";
import { DeviceAssetCard } from "./DeviceAssetCard";
import { formatSpeed } from "./edges";
import { FaceplateEditor } from "./FaceplateEditor";
import { FineOffSwitch } from "./FineOff";
import { RemoveGone } from "./Gone";
import { closeTo, href, navigate } from "./route";
import { timeAgo } from "./time";
import { DeviceActivity } from "./LogsPage";
import { useStream } from "./useStream";
import { ChecksOffNote, fmtPct, StatusDot, statusText, UptimeBars } from "./ServicesPage";
import { HealthSummary, HealthTable } from "./HealthPage";
import { Usb, usbKnown, usbPrinter } from "./Usb";
import { SharesCard } from "./SharesCard";
import { UsageCard } from "./UsageCard";
import { cpuText, memText, upText } from "./usage";
import { isRenamed, RenameButton } from "./ManualTools";
import { PortMapMenu } from "./PortMapExport";
import { PageBar, PageHeader } from "./Shell";
import { sourceName } from "./linkText";
import { WirelessCard } from "./WirelessCard";
import { useCanEdit } from "./role";
import { spot } from "./boxView";

const layoutSource: Record<string, string> = {
  override: "your saved layout",
  "local-hint": "local hint file",
  gear: "exact model",
  photo: "layout from a product photo",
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
  const edits = useCanEdit();
  const { lib } = useGear();
  const [where, setWhere] = useState<string | null>(null);
  const selected = port ?? null;
  const fpRef = useRef<HTMLDivElement>(null);

  const shown = useRef(id);
  shown.current = id;
  const load = useCallback(() => {
    Promise.all([api.device(id), api.ports(id)])
      .then(([dd, pp]) => {
        if (shown.current !== id) return; // a late answer for the device before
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
    setWhere(null);
    api
      .racks()
      .then((r) => {
        if (!live) return;
        for (const rack of r.racks) {
          const it = rack.items.find((x) => x.device_id === id);
          if (it) return setWhere(`${rack.name} · ${spot(rack, it.position, it.height, it)}`);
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

  useLooking(!!d?.added_ports?.some((x) => x.looking), load);

  const byName = useMemo(() => new Map((p?.ports ?? []).map((x) => [x.name, x])), [p]);
  const select = (name: string | null) => (name ? navigate({ page: "device", id, port: name }) : closeTo({ page: "device", id }));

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

  const canAdd = edits && d.can_add_port && (!d.unchecked || canCheckPort(d.unchecked));
  const portLine = (canAdd || d.added_ports) && (
    <p className="svc-ports">
      <AddedPorts deviceId={d.id} ports={d.added_ports ?? []} onChanged={load} />
      {canAdd && <CheckPort deviceId={d.id} name={d.name} label="Check a port…" onChanged={load} />}
    </p>
  );

  const fp = p.faceplate;
  const isSwitch = d.kind === "switch" || d.kind === "router" || d.kind === "unmanaged";
  const phys = p.ports.filter((x) => x.physical);
  const sel = selected ? byName.get(selected) : undefined;
  const ov = fp?.override;

  const exact = fp?.gear ? lib.byId.get(fp.gear) : undefined;
  const back = exact && withParts(exact, ov?.parts, lib).rear;
  // A device added by hand gets the model's ports; for the others the model only says where theirs are.
  const pickModel = async (g: Gear) => {
    if (d.source === "manual") {
      await api.editDevice(id, { name: d.name, kind: d.kind, vendor: d.vendor ?? "", model: d.model ?? "", mgmt_ip: d.mgmt_ip ?? "", ports: 0, gear: g.id });
      setMode("");
      return load();
    }
    await save({ model: g.id, layout: ov?.layout ?? null }, ov?.layout ? "Model saved. Your own layout is still shown: Reset removes it." : "Model saved.");
  };

  const save = async (body: { model?: string; parts?: Parts; layout?: Layout | null } | null, what: string) => {
    await api.saveFaceplate(id, body);
    setMode("");
    setMsg(what);
    window.setTimeout(() => setMsg(""), 6000);
    load();
  };

  const role = hypervisorRole(d, d.guests);
  const facts: [string, string | undefined][] = [
    ["Name at its source", isRenamed(d) ? d.reported_name || "none" : undefined],
    ["Kind", d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : d.kind],
    ["Model", d.model_name || [d.vendor, d.model || d.model_code].filter(Boolean).join(" ") || undefined],
    ["Reported as", [d.vendor, d.model, d.model_code].filter(Boolean).join(" ") || undefined],
    ["Management IP", d.mgmt_ip],
    ["Hostname", d.hostname],
    [d.guest_kind === "app" ? t("App") : role?.platform ? t("Hypervisor") : t("OS"), [d.os, d.os_version].filter(Boolean).join(" ") || undefined],
    ["Image", d.image],
    ["Image digest", d.image_digest ? shortDigest(d.image_digest) : undefined],
    ["Serial", d.serial],
    ["MAC", d.macs?.[0]],
    [t("Runs on"), d.guest_kind && !where ? undefined : d.parent_name],
    ["Seen by", d.sources.join(", ")],
    ["First seen", new Date(d.first_seen).toLocaleString()],
    ["Last seen", timeAgo(d.last_seen)],
  ];
  const linked = phys.filter((x) => x.links.length > 0).length;
  // A device added by hand has Port1..PortN (decision 0083: the editor can add more).
  const manualPorts = d.interfaces.filter((i) => i.source === "manual" && /^Port\d+$/.test(i.name)).length;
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
              <span className={`dot dot-${d.present && !(d.fine_off && d.status === "down") ? d.status : "gone"}`} /> {d.name}
            </>
          }
          sub={
            <>
              {d.model_name || d.model || (d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : d.kind)}
              {phys.length > 0 && ` · ${phys.length} ports, ${up} up, ${linked} with a known device`}
            </>
          }
        >
          <a className="button" href={href({ page: "map", device: id })}>
            Show on the map
          </a>
          <RenameButton d={d} onDone={load} />
          <NASPortsButton key={d.id} device={d} onChanged={load} />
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
              {edits && <>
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
              </>}
            </div>
            <p className="muted small">
              {fp.match ? (
                <>
                  Model: <strong>{fp.match.name || fp.match.model}</strong>
                  {fp.match.part_number && ` (${fp.match.part_number})`} — matched by {fp.match.by.replace("_", " ")}
                  {fp.match.input && fp.match.by !== "override" ? ` from “${fp.match.input}”` : ""}.
                </>
              ) : fp.source === "gear" ? (
                <>
                  Model: <strong>{exact ? gearName(exact) : d.model}</strong>.{fp.approximate && " The number and type of its ports are right, but where they sit isn't certain."}
                </>
              ) : (
                <>Model “{d.model || d.model_code || "unknown"}” isn't in the catalog: the ports come from the device itself.{edits && " Choose the model to get its real layout."}</>
              )}
              {" "}Click a port to see what is plugged into it.
            </p>
            {msg && <p className="ok small">{msg}</p>}
            {mode === "pick" && (
              <PickStep only={isDevice} initial={d.model ?? ""} onBack={() => setMode("")} onPick={(g) => void pickModel(g).catch((e: Error) => setMsg(e.message))} />
            )}
            {mode === "edit" && fp.layout && (
              <FaceplateEditor
                deviceID={id}
                initial={fp.layout}
                ports={byName}
                resolved={fp.groups}
                manual={
                  d.source === "manual"
                    ? {
                        ports: manualPorts,
                        grow: async (n) => {
                          await api.editDevice(id, { name: d.name, kind: d.kind, vendor: d.vendor ?? "", model: d.model ?? "", mgmt_ip: d.mgmt_ip ?? "", ports: n });
                          load();
                        },
                      }
                    : undefined
                }
                onClose={() => setMode("")}
                onSave={async (l) => {
                  await api.saveFaceplate(id, { model: ov?.model ?? "", layout: l });
                  load();
                }}
              />
            )}
            {exact?.panel && !ov?.layout ? (
              <div className="fp gp-front" role="group" aria-label="Front panel">
                <GearPanel gear={exact} lib={lib} parts={ov?.parts} live={p} itemId={0} w={Math.min(720, window.innerWidth - 64)} h={480} selected={selected ?? undefined} onPort={(_, n) => n && select(n === selected ? null : n)} keys />
                <ExtraPorts extra={fp.extra ?? []} ports={byName} selected={selected} onSelect={(n) => select(n === selected ? null : n)} />
              </div>
            ) : (
              <FaceplateView blocks={fp.groups} look={fp.look} heightU={fp.height_u} extra={fp.extra} ports={byName} selected={selected} onSelect={(n) => select(n === selected ? null : n)} />
            )}
            <div className="fp-legend small muted">
              <span><i className="sw st-linked" /> device known</span>
              <span><i className="sw st-up" /> up, nothing identified</span>
              <span><i className="sw st-down" /> no link</span>
              <span><i className="sw fast" /> 10G+</span>
              <span>ϟ PoE port</span>
            </div>
            {exact && mode === "" && (
              <>
                {back && (
                  <div className="gear-back">
                    <h4>
                      Back{!back.checked && <span className="muted small"> · places not checked</span>}
                    </h4>
                    <span className="hw t-switch s-generic">
                      <GearFace gear={exact} side={back} lib={lib} parts={ov?.parts} live={p} itemId={0} w={Math.min(640, window.innerWidth - 80)} h={Math.max(1, gearUnits(exact), sideRows(back)) * 34} />
                    </span>
                  </div>
                )}
                {edits && <GearParts gear={exact} parts={ov?.parts} onChange={(parts) => void save({ model: exact.id, parts, layout: ov?.layout ?? null }, "Saved.").catch((e: Error) => setMsg(e.message))} />}
              </>
            )}
          </section>
        )}

        <div className="dev-cols">
          <div className="dev-main">
            {sel && <PortCard p={sel} onClose={() => select(null)} />}
            <WirelessCard
              id={d.id}
              name={d.name}
              links={d.wireless}
              offer={(d.kind === "client" || d.kind === "other") && !d.guest_kind && !d.bmc_of && d.links.length === 0 && !usbPrinter(d.id, d.attached, d.health)}
              onChanged={reload}
            />
            {usbKnown(d.id, d.attached, d.health) && (
              <section className="card">
                <h3>{t("USB")}</h3>
                <Usb id={d.id} attached={d.attached} health={d.health} />
              </section>
            )}
            <RouterCard deviceId={d.id} refresh={d.last_seen} />
            <PrivateNetCard deviceId={d.id} refresh={d.last_seen} />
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
                  {role && role.guests.length === d.guests.length && <>{role.platform || t("Hypervisor")} · </>}
                  {d.guests.some((g) => g.guest_kind === "app") ? t("Guests and apps") : t("Guests")} ({t("{n}/{all} running", { n: d.guests.filter((g) => g.present && g.status === "up").length, all: d.guests.length })})
                </h3>
                <table className={`tbl ${d.guests.some((x) => x.usage) ? "guest-tbl no-stack" : ""}`}>
                  {d.guests.some((x) => x.usage) && (
                    <thead>
                      <tr>
                        <th>ID</th>
                        <th>Name</th>
                        <th>Kind</th>
                        {d.guests.some((x) => x.image) && <th>Image</th>}
                        <th>State</th>
                        <th>Processor</th>
                        <th>Memory</th>
                      </tr>
                    </thead>
                  )}
                  <tbody>
                    {d.guests.map((g) => (
                      <tr key={g.id} className={g.status === "up" ? "" : "row-off"}>
                        <td className="mono">{guestIdShown(g)}</td>
                        <td>{g.name}</td>
                        <td className="muted">{guestWord[g.guest_kind ?? ""] ?? g.guest_kind}</td>
                        {d.guests.some((x) => x.image) && (
                          <td className="guest-image mono small muted" title={g.image_digest ?? ""}>
                            {g.image ?? ""}
                          </td>
                        )}
                        <td className="nowrap" title={g.usage?.started && `Running since ${new Date(g.usage.started).toLocaleString()}`}>
                          <span className={`dot dot-${g.present ? g.status : "gone"}`} /> {g.present ? (g.status === "up" ? "running" : "stopped") : "gone"}
                          {g.present && g.usage?.started && <span className="small muted"> {upText(g.usage.started)}</span>}
                        </td>
                        {d.guests.some((x) => x.usage) && (
                          <>
                            <td className="small nowrap">{cpuText(g.usage)}</td>
                            <td className="small nowrap">{memText(g.usage)}</td>
                          </>
                        )}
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
            <SharesCard shares={d.shares} volumes={d.volumes} health={d.health} />
            {d.health.length > 0 && (
              <section className="card">
                <h3>
                  Health {d.health_badge && <HealthSummary b={d.health_badge} />}
                </h3>
                <HealthTable items={d.health} onChanged={load} />
              </section>
            )}
            {d.checks_off && d.services.length === 0 && (
              <section className="card">
                <h3>Services</h3>
                <ChecksOffNote />
              </section>
            )}
            {!d.checks_off && d.services.length === 0 && (d.unchecked || portLine) && (
              <section className="card">
                <h3>Services</h3>
                {d.unchecked ? (
                  <p className="muted">
                    Not checked. {whyUnchecked(d.unchecked)}
                    {uncheckedDetail(d.unchecked) && ` (${uncheckedDetail(d.unchecked)})`}
                  </p>
                ) : (
                  <p className="muted">None found.</p>
                )}
                {portLine}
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
                {portLine}
              </section>
            )}
          </div>

          <aside className="dev-side">
            <ActionsCard subject={`device:${d.id}`} refresh={`${d.status} ${d.present} ${d.last_seen}`} />
            {!d.guest_kind && (
              (edits || d.bmc || d.bmc_of) && <div className="card bmc-card">
                <BmcCard d={d} onChanged={load} />
              </div>
            )}
            <UsageCard u={d.usage} guest={d.guest_kind} />
            <DeviceNotesCard deviceId={d.id} />
            {!d.guest_kind && <DeviceAssetCard deviceId={d.id} />}
            <RoutesCard deviceId={d.id} />
            <section className="card">
              <h3>{t("Details")}</h3>
              <dl className="facts">
                <div>
                  <dt>{!where && d.bmc_of ? t("Server") : !where && d.guest_kind ? t("Runs on") : t("Rack")}</dt>
                  <dd>
                    <RackPlacement device={d} where={where} edits={edits} />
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
              <FineOffSwitch d={d} onChanged={load} />
              <RemoveGone d={d} onRemoved={() => closeTo({ page: "map" })} />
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

// Device page (plan §11 screens 2 + 3): facts, the faceplate, what is plugged
// into each port, the port table (VLANs, PoE, DOM), guests and recent changes.
// Switches and routers get the full faceplate; servers list their NICs.
import { dateLocale, t, tn } from "./i18n";
import { rich } from "./rich";
import { matchedBy } from "./ModelsPage";
import { hypervisorRole } from "./hostRoles";
import { RackPlacement } from "./RackPlacement";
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
import { gearName, useGear, type Gear, type Parts } from "./gear";
import { DeviceHardware, usePlacement } from "./HardwareViews";
import { GearPanel } from "./GearPanel";
import { GearParts } from "./GearParts";
import { isDevice, PickStep } from "./GearPicker";
import { BmcCard } from "./BmcCard";
import { chassisPorts } from "./PortPanel";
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
import { kindLabel } from "./DeviceNodeView";
import { isRenamed, isRetyped, RenameButton, TypeButton } from "./ManualTools";
import { PortMapMenu } from "./PortMapExport";
import { PageBar, PageHeader } from "./Shell";
import { sourceName } from "./linkText";
import { WirelessCard } from "./WirelessCard";
import { useCanEdit } from "./role";
import { dateTime } from "./timeFormat";

const layoutSource: Record<string, string> = {
  override: t("your saved layout"),
  "local-hint": t("local hint file"),
  gear: t("exact model"),
  photo: t("layout from a product photo"),
  hint: t("built-in hint file (verified)"),
  rule: t("vendor layout rule"),
  catalog: t("catalog ports, generic layout"),
  generic: t("the device's own ports, generic layout"),
};

function fmtVLAN(p: PortDTO): string {
  const parts: string[] = [];
  if (p.native_vlan) parts.push(String(p.native_vlan));
  if (p.tagged_vlans?.length) parts.push(`+${p.tagged_vlans.join(",")}`);
  if (p.vlan_all) parts.push(t("+all"));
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
  const viaBond = l.local.interface && l.local.interface !== port;
  return (
    <li className={l.status === "down" ? "row-down" : ""}>
      {!port && l.local.label && <span className="mono">{l.local.label} → </span>}
      <DeviceLinkTo id={l.remote.device_id}>{l.remote_name}</DeviceLinkTo>
      {l.remote.label && <span className="mono"> {l.remote.label}</span>}
      {viaBond && <span className="muted"> ({t("via {interface}", { interface: l.local.interface })})</span>}
      <span className={`src src-${l.source}`} title={(l.evidence ?? []).join("\n")}>
        {sourceName[l.source] ?? l.source} · {l.confidence}
      </span>
      {l.status === "down" ? <span className="bad"> {t("down")}</span> : l.speed_mbps ? <span className="mono"> {formatSpeed(l.speed_mbps)}</span> : null}
      {l.evidence && l.evidence.length > 0 && <div className="muted small">{l.evidence.join(" · ")}</div>}
    </li>
  );
}

function PortCard({ p, onClose }: { p: PortDTO; onClose: () => void }) {
  const st = portState(p);
  const facts: [string, string | undefined][] = [
    [t("State"), st === "absent" ? t("Unknown") : p.oper_up ? t("up") + (p.speed_mbps ? " · " + formatSpeed(p.speed_mbps) : "") : t("no link")],
    [t("Type"), p.kind],
    [t("Label"), p.label && p.label !== p.name ? p.label : undefined],
    ["PoE", p.poe_watts ? `${p.poe_watts.toFixed(1)} W` : undefined],
    ["VLAN", fmtVLAN(p) || undefined],
    [t("Bond / LAG"), p.bond_parent],
    ["MAC", p.mac],
    [t("Optic"), [p.dom?.vendor, p.dom?.part, p.dom?.type].filter(Boolean).join(" ") || undefined],
    ["DOM", fmtDOM(p) || undefined],
  ];
  return (
    <section className="card port-card" aria-live="polite">
      <button className="close" onClick={onClose} aria-label={t("Close port details")}>×</button>
      <h3>
        <span className={`dot dot-${st === "absent" ? "unknown" : p.oper_up ? "up" : "gone"}`} /> {p.display}
        {p.controller_id && <> · <DeviceLinkTo id={p.controller_id}>{t("Management port")}</DeviceLinkTo></>}
      </h3>
      <div className="port-card-body">
        <div>
          <h4>{t("Connected to")}</h4>
          {p.links.length === 0 ? (
            <p className="muted">
              {p.controller_id ? t("No connection known.") : p.oper_up
                ? t("Link is up, but no single known device was identified on it (unknown or several MAC addresses).")
                : t("Nothing — the port has no link.")}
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
          <th>{t("Port")}</th>
          <th>{t("State")}</th>
          <th>{t("Speed")}</th>
          {showSwitchCols && hasPoE && <th>PoE</th>}
          {showSwitchCols && hasVLAN && <th>VLAN</th>}
          <th>{t("Connected to")}</th>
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
              {portState(p) === "absent" ? <><span className="dot dot-unknown" /> {t("Unknown")}</> :
                <><span className={`dot dot-${p.oper_up ? "up" : "gone"}`} /> {p.oper_up ? t("up") : t("down")}</>}
            </td>
            <td className="mono">{p.oper_up ? formatSpeed(p.speed_mbps ?? 0) : ""}</td>
            {showSwitchCols && hasPoE && <td className="mono">{p.poe_watts ? `${p.poe_watts.toFixed(1)} W` : ""}</td>}
            {showSwitchCols && hasVLAN && <td className="mono">{fmtVLAN(p)}</td>}
            <td>
              {p.links.map((l, i) => (
                <span key={l.id}>
                  {i > 0 && ", "}
                  <DeviceLinkTo id={l.remote.device_id}>{l.remote_name}</DeviceLinkTo>
                  {l.remote.label && <span className="muted mono"> {l.remote.label}</span>}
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
  const [inventory, setInventory] = useState<Ports | null>(null);
  const [err, setErr] = useState("");
  const [mode, setMode] = useState<"" | "pick" | "edit">("");
  const [msg, setMsg] = useState("");
  const edits = useCanEdit();
  const { lib } = useGear();
  const placement = usePlacement(id);
  const where = placement?.where ?? null;
  const selected = port ?? null;
  const fpRef = useRef<HTMLDivElement>(null);

  const shown = useRef(id);
  shown.current = id;
  const load = useCallback(() => {
    Promise.all([api.device(id), api.ports(id)])
      .then(([dd, pp]) => {
        if (shown.current !== id) return; // a late answer for the device before
        setD(dd);
        setInventory(pp);
        setErr("");
      })
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof Error ? e.message : String(e));
      });
  }, [id, onLoggedOut]);
  useEffect(() => {
    setD(null);
    setInventory(null);
    setMode("");
    load();
  }, [load]);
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

  const p = useMemo(() => d && inventory && chassisPorts(inventory, d), [d, inventory]);
  const byName = useMemo(() => new Map((p?.ports ?? []).map((x) => [x.name, x])), [p]);
  const select = (name: string | null) => (name ? navigate({ page: "device", id, port: name }) : closeTo({ page: "device", id }));

  if (err) {
    return (
      <div className="page">
        <PageBar stream={stream} />
        <main className="page-body">
          <p className="error">{err}</p>
          <a href={href({ page: "map" })}>{t("Back to the map")}</a>
        </main>
      </div>
    );
  }
  if (!d || !p || !inventory) {
    return (
      <div className="page">
        <PageBar stream={stream} />
        <main className="page-body">
          <p className="muted">{t("Loading…")}</p>
        </main>
      </div>
    );
  }

  const canAdd = edits && d.can_add_port && (!d.unchecked || canCheckPort(d.unchecked));
  const portLine = (canAdd || d.added_ports) && (
    <p className="svc-ports">
      <AddedPorts deviceId={d.id} ports={d.added_ports ?? []} onChanged={load} />
      {canAdd && <CheckPort deviceId={d.id} name={d.name} label={t("Check a port…")} onChanged={load} />}
    </p>
  );

  const fp = p.faceplate;
  const isSwitch = d.kind === "switch" || d.kind === "router" || d.kind === "unmanaged";
  const phys = p.ports.filter((x) => x.physical);
  const sel = selected ? byName.get(selected) : undefined;
  const ov = fp?.override;

  const exact = fp?.gear ? lib.byId.get(fp.gear) : undefined;
  const togglePort = (name: string) => select(name === selected ? null : name);
  const network = fp && fp.groups.length + fp.extra.length > 0;
  const panel = network ? <FaceplateView blocks={fp.groups} look={fp.look} heightU={fp.height_u} extra={fp.extra} ports={byName} selected={selected} onSelect={togglePort} /> : null;
  const hardware = <DeviceHardware device={d} mount={placement?.item} live={inventory} selected={selected} onSelect={togglePort}>{panel}</DeviceHardware>;
  // A device added by hand gets the model's ports; for the others the model only says where theirs are.
  const pickModel = async (g: Gear) => {
    if (d.source === "manual") {
      await api.editDevice(id, { name: d.name, kind: d.kind, vendor: d.vendor ?? "", model: d.model ?? "", mgmt_ip: d.mgmt_ip ?? "", ports: 0, gear: g.id });
      setMode("");
      return load();
    }
    await save({ model: g.id, layout: ov?.layout ?? null }, ov?.layout ? t("Model saved. Your own layout is still shown: Reset removes it.") : t("Model saved."));
  };

  const save = async (body: { model?: string; parts?: Parts; layout?: Layout | null } | null, what: string) => {
    await api.saveFaceplate(id, body);
    setMode("");
    setMsg(what);
    window.setTimeout(() => setMsg(""), 6000);
    load();
  };

  const role = hypervisorRole(d, d.guests);
  const facts: [string, string | undefined, boolean?][] = [
    [t("Name at its source"), isRenamed(d) ? d.reported_name || t("none") : undefined],
    [t("Type"), d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : (kindLabel[d.kind] ?? d.kind)],
    [t("Type at its source"), isRetyped(d) && d.reported_kind ? (kindLabel[d.reported_kind] ?? d.reported_kind) : undefined],
    [t("Model"), d.model_name || [d.vendor, d.model || d.model_code].filter(Boolean).join(" ") || undefined],
    [t("Reported as"), [d.vendor, d.model, d.model_code].filter(Boolean).join(" ") || undefined],
    [t("Management IP"), d.mgmt_ip, true],
    [t("Hostname"), d.hostname],
    [d.guest_kind === "app" ? t("App") : role?.platform ? t("Hypervisor") : t("OS"), [d.os, d.os_version].filter(Boolean).join(" ") || undefined],
    [t("Image"), d.image],
    [t("Image digest"), d.image_digest ? shortDigest(d.image_digest) : undefined],
    [t("Serial"), d.serial, true],
    ["MAC", d.macs?.[0], true],
    [t("Runs on"), d.guest_kind && !where ? undefined : d.parent_name],
    [t("Seen by"), d.sources.join(", ")],
    [t("First seen"), dateTime(new Date(d.first_seen), undefined, dateLocale)],
    [t("Last seen"), timeAgo(d.last_seen)],
  ];
  const method = fp?.match && (matchedBy[fp.match.by] ?? fp.match.by.replace("_", " "));
  const linked = phys.filter((x) => x.links.length > 0).length;
  // A device added by hand has Port1..PortN (decision 0083: the editor can add more).
  const manualPorts = d.interfaces.filter((i) => i.source === "manual" && /^Port\d+$/.test(i.name)).length;
  const up = phys.filter((x) => x.oper_up).length;

  return (
    <div className="page">
      <PageBar stream={stream} />
      <main className="page-body">
        <a className="crumb" href={href({ page: "map" })}>
          {t("← Network map")}
        </a>
        <PageHeader
          title={
            <>
              <span className={`dot dot-${d.present && !(d.fine_off && d.status === "down") ? d.status : "gone"}`} /> {d.name}
            </>
          }
          sub={
            <>
              {d.model_name || d.model || (d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : (kindLabel[d.kind] ?? d.kind))}
              {phys.length > 0 && " · " + t("{ports}, {up} up, {linked} with a known device", { ports: tn(phys.length, "{n} port", "{n} ports"), up, linked })}
            </>
          }
        >
          <a className="button" href={href({ page: "map", device: id })}>
            {t("Show on the map")}
          </a>
          <RenameButton d={d} onDone={load} />
          <TypeButton d={d} onDone={load} />
          <NASPortsButton key={d.id} device={d} onChanged={load} />
          {phys.length > 0 && <PortMapMenu device={id} />}
        </PageHeader>

        {!network && hardware}
        {fp && network && (
          <section className="card" ref={fpRef}>
            <div className="fp-head">
              <h3>{isSwitch ? t("Front panel") : t("Network ports")}</h3>
              <span className={`badge ${fp.approximate ? "badge-warn" : ""}`} title={fp.hint_file || fp.rule || ""}>
                {fp.approximate ? t("approximate ·") + " " : ""}
                {layoutSource[fp.source] ?? fp.source}
              </span>
              <span className="spacer" />
              {edits && <>
              <button onClick={() => setMode(mode === "pick" ? "" : "pick")}>{fp.match ? t("Change model") : t("Choose model")}</button>
              <button onClick={() => setMode(mode === "edit" ? "" : "edit")} disabled={!fp.layout || fp.layout.groups.length === 0}>
                {t("Edit layout")}
              </button>
              <a className="button" href={api.exportURL(id)} download title={t("This faceplate layout as a hint file (YAML)")}>
                {t("Export layout")}
              </a>
              {ov && (
                <button onClick={() => window.confirm(t("Remove your saved model choice and layout for this device?")) && void save(null, t("Override removed."))}>
                  {t("Reset")}
                </button>
              )}
              </>}
            </div>
            <p className="muted small">
              {fp.match ? (
                <>
                  {rich("Model: {model} — matched by {method}.", {
                    model: <><strong>{fp.match.name || fp.match.model}</strong>{fp.match.part_number && ` (${fp.match.part_number})`}</>,
                    method: fp.match.input && fp.match.by !== "override"
                      ? t("{method} from “{input}”", { method: method ?? "", input: fp.match.input })
                      : method,
                  })}
                </>
              ) : fp.source === "gear" ? (
                <>
                  {rich("Model: {model}.", { model: <strong>{exact ? gearName(exact) : d.model}</strong> })}
                  {fp.approximate && <> {t("The number and type of its ports are right, but where they sit isn't certain.")}</>}
                </>
              ) : (
                <>{t("Model “{model}” isn't in the catalog: the ports come from the device itself.", { model: d.model || d.model_code || t("unknown") })}{edits && <> {t("Choose the model to get its real layout.")}</>}</>
              )}
              {" "}{t("Click a port to see what is plugged into it.")}
            </p>
            {msg && <p className="ok small">{msg}</p>}
            {mode === "pick" && (
              <PickStep only={isDevice} initial={d.model ?? ""} onBack={() => setMode("")} onPick={(g) => void pickModel(g).catch((e: Error) => setMsg(e.message))} />
            )}
            {mode === "edit" && fp.layout && (
              <FaceplateEditor
                deviceID={id}
                initial={fp.layout}
                ports={new Map(inventory.ports.map(x => [x.name, x]))}
                resolved={inventory.faceplate!.groups}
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
                  await api.saveFaceplate(id, { model: ov?.model ?? "", parts: ov?.parts, layout: l });
                  load();
                }}
              />
            )}
            {exact?.panel && !ov?.layout ? (
              <div className="fp gp-front" role="group" aria-label={t("Front panel")}>
                <GearPanel gear={exact} lib={lib} parts={ov?.parts} live={inventory} itemId={0} w={Math.min(720, window.innerWidth - 64)} h={480} selected={selected ?? undefined} onPort={(_, n) => n && select(n === selected ? null : n)} keys />
                <ExtraPorts extra={fp.extra ?? []} ports={byName} selected={selected} onSelect={(n) => select(n === selected ? null : n)} />
              </div>
            ) : mode === "" ? hardware : panel}
            <div className="fp-legend small muted">
              <span><i className="sw st-linked" /> {t("device known")}</span>
              <span><i className="sw st-up" /> {t("up, nothing identified")}</span>
              <span><i className="sw st-down" /> {t("no link")}</span>
              <span><i className="sw fast" /> 10G+</span>
              <span>{t("ϟ PoE port")}</span>
            </div>
            {exact && edits && mode === "" && (
              <GearParts gear={exact} parts={ov?.parts} onChange={(parts) => void save({ model: exact.id, parts, layout: ov?.layout ?? null }, t("Saved.")).catch((e: Error) => setMsg(e.message))} />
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
                <h3>{isSwitch || p.management_port ? t("Ports") : t("Cabling per NIC")}</h3>
                <PortTable ports={p.ports} selected={selected} onSelect={(n) => select(n)} showSwitchCols={isSwitch} />
              </section>
            )}

            {p.unattached.length > 0 && (
              <section className="card">
                <h3>{p.unattached.some(l => l.local.label) ? t("Connections") : t("Cables on an unknown port")}</h3>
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
                        <th>{t("Name")}</th>
                        <th>{t("Kind")}</th>
                        {d.guests.some((x) => x.image) && <th>{t("Image")}</th>}
                        <th>{t("State")}</th>
                        <th>{t("Processor")}</th>
                        <th>{t("Memory")}</th>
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
                        <td className="nowrap" title={g.usage?.started && t("Running since {when}", { when: dateTime(new Date(g.usage.started), undefined, dateLocale) })}>
                          <span className={`dot dot-${g.present ? g.status : "gone"}`} /> {g.present ? (g.status === "up" ? t("running") : t("stopped")) : t("gone")}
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
                  {t("Health")} {d.health_badge && <HealthSummary b={d.health_badge} />}
                </h3>
                <HealthTable items={d.health} onChanged={load} />
              </section>
            )}
            {d.checks_off && d.services.length === 0 && (
              <section className="card">
                <h3>{t("Services")}</h3>
                <ChecksOffNote />
              </section>
            )}
            {!d.checks_off && d.services.length === 0 && (d.unchecked || portLine) && (
              <section className="card">
                <h3>{t("Services")}</h3>
                {d.unchecked ? (
                  <p className="muted">
                    {t("Not checked.")} {whyUnchecked(d.unchecked)}
                    {uncheckedDetail(d.unchecked) && ` (${uncheckedDetail(d.unchecked)})`}
                  </p>
                ) : (
                  <p className="muted">{t("None found.")}</p>
                )}
                {portLine}
              </section>
            )}
            {d.services.length > 0 && (
              <section className="card">
                <h3>{t("Services")}</h3>
                {d.checks_off && <ChecksOffNote />}
                <table className="tbl">
                  <thead>
                    <tr>
                      <th>{t("Status")}</th>
                      {d.services.some((v) => v.device_id !== d.id) && <th>{t("Guest")}</th>}
                      <th>{t("Service")}</th>
                      <th>{t("Check")}</th>
                      <th className="num">{t("Uptime 24h")}</th>
                      <th>{t("Last 24 hours")}</th>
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
                  <dt>{!where && d.bmc_of ? t("Server") : !where && d.guest_kind ? t("Runs on") : placement?.room ? t("Room") : t("Rack")}</dt>
                  <dd>
                    <RackPlacement device={d} where={where} edits={edits} />
                  </dd>
                </div>
                {facts
                  .filter(([, v]) => v)
                  .map(([k, v, mono]) => (
                    <div key={k}>
                      <dt>{k}</dt>
                      <dd className={mono ? "mono" : ""}>{v}</dd>
                    </div>
                  ))}
              </dl>
              <FineOffSwitch d={d} onChanged={load} />
              <RemoveGone d={d} onRemoved={() => closeTo({ page: "map" })} />
            </section>
            {d.addresses.length > 0 && (
              <section className="card">
                <h3>{t("Addresses")}</h3>
                <ul className="plain mono">
                  {d.addresses.map((a) => (
                    <li key={a.ip + (a.interface ?? "")}>
                      {a.ip}
                      {a.prefix_len ? `/${a.prefix_len}` : ""}
                      {a.interface && <span className="muted"> {t("on {interface}", { interface: a.interface })}</span>}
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

// A device's front panel, live, small enough for the map's side panel: the
// faceplate layout (rows, clusters, odd ports on top) with the same jacks the
// rack view draws. A port that is up has a plug in its speed color. Clicking a
// port shows what it is and what is plugged into it.
import { useLayoutEffect, useRef, useState } from "react";
import type { Block, DeviceDetail, PortDTO, Ports, RackItem, Slot, SuggestionDTO } from "./api";
import { cage, describe, drawsPoE, ExtraPorts, flipped, ledOffset, panelRows, portState } from "./Faceplate";
import { t, tc, tn } from "./i18n";
import { frontLook } from "./looks";
import { partIn, useGear } from "./gear";
import { GearPanel } from "./GearPanel";
import { faceOf, plugColors } from "./panelFront";
import { sourceName } from "./linkText";
import { formatSpeed } from "./edges";
import { speedColor } from "./cables";
import { rich } from "./rich";
import { DeviceHardware } from "./HardwareViews";
import { href } from "./route";

/** Ports with no place on a layout, in one row, labelled by name. */
function portBlock(ports: PortDTO[], label?: string): Block {
  const rows = ports.length > 12 ? 2 : 1;
  const cols = Math.ceil(ports.length / rows);
  return {
    type: ports.some((p) => cage(p.kind ?? "rj45")) ? "sfp+" : "rj45",
    label,
    rows,
    cols,
    ports: ports.map((p, i): Slot => ({
      slot: 1000 + i,
      number: i + 1,
      row: rows === 2 ? i % 2 : 0,
      col: rows === 2 ? Math.floor(i / 2) : i,
      label: (p.display || p.name).replace(/ \(.*\)$/, ""), // without its description, which would run into the next one
      kind: p.kind ?? "rj45",
      interface: p.name,
    })),
  };
}

// The device and its ports are read separately. Never show a controller's
// cable on a different host while a new association is loading.
export function managementPort(data: Ports | null, device: Pick<DeviceDetail, "id" | "bmc">) {
  const jack = data?.management_port;
  if (data?.device_id === device.id && jack?.controller_id && jack.controller_id === device.bmc?.device_id &&
      !data.ports.some(p => p.name === jack.name)) return jack;
}

/** Include a dedicated controller jack in the chassis display only. Keep the
 * original NICs for hardware matching, layout edits and cable pickers. */
export function chassisPorts(data: Ports, device: Pick<DeviceDetail, "id" | "bmc">): Ports {
  const jack = managementPort(data, device);
  const fp = data.faceplate;
  if (!jack || !fp) return data;
  const ports = [...data.ports, jack];
  // The catalog can call the four NICs "Gig-E 1" etc. while the host
  // reports eno1…eno4. Show one row by name rather than both sets of ports.
  if (fp.extra.length && !fp.groups.some(g => g.ports.some(s => s.interface))) {
    return { ...data, ports, faceplate: { ...fp, groups: [portBlock(ports.filter(p => p.physical))], extra: [] } };
  }
  const groups = fp.groups.map(g => {
    if (!g.ports.some(s => s.slot === jack.slot)) return g;
    return { ...g, label: g.ports.length === 1 ? jack.display : g.label,
      ports: g.ports.map(s => s.slot === jack.slot ? { ...s, interface: jack.name, label: jack.display } : s) };
  });
  return { ...data, ports, faceplate: { ...fp, groups } };
}

/** The faceplate when its slots match the device's ports (plus any port it
 * has no slot for); else the device's own physical ports. */
export function panelBlocks(data: Ports, byName: Map<string, PortDTO>): Block[] {
  const fp = data.faceplate;
  const matched = !!fp && fp.groups.some((g) => g.ports.some((s) => s.interface && byName.has(s.interface)));
  if (fp && matched) {
    const extra = (fp.extra ?? []).map((n) => byName.get(n)).filter((p): p is PortDTO => !!p && p.physical);
    return extra.length ? [...fp.groups, portBlock(extra, "other")] : fp.groups;
  }
  const phys = data.ports.filter((p) => p.physical);
  return phys.length ? [portBlock(phys)] : [];
}

/** What is behind a port with no cable known, when it looks like an unmanaged switch. */
function unseen(s: SuggestionDTO | undefined): string | undefined {
  if (!s) return undefined;
  const more = s.unknown > 0 ? [tn(s.unknown, "{n} unknown device", "{n} unknown devices")] : [];
  return t("Probably an unmanaged switch, with {what} behind it.", { what: [...s.devices.map((d) => d.name), ...more].join(", ") });
}

const DRAWN_H = 330; // px, the most a drawn front takes

export function PortPanel({ data, device, mount, behind, onDevice }: {
  device: DeviceDetail;
  mount?: RackItem;
  data: Ports;
  behind?: Map<string, SuggestionDTO>; // by port: what probably is behind an unmanaged switch there
  onDevice: (id: string) => void;
}) {
  const display = chassisPorts(data, device);
  const byName = new Map(display.ports.map((p) => [p.name, p]));
  const blocks = panelBlocks(display, byName);
  const { lib, ready, error } = useGear(!!data.faceplate?.drawn);
  const [sel, setSel] = useState<string | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(380);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    setWidth(el.clientWidth);
    return () => ro.disconnect();
  }, []);
  if (blocks.length === 0) return <DeviceHardware device={device} mount={mount} live={data} />;

  // The lines of the real panel (decision 0083), and one cell size for every port: as large as the widest line allows
  // (cages are a bit wider).
  const lines = panelRows(blocks);
  const sum = (line: Block[], f: (b: Block) => number) => line.reduce((n, b) => n + f(b), 0);
  const fits = lines.map((line) => {
    const units = sum(line, (b) => (b.gap ?? 0) + b.cols * (cage(b.type) ? 1.3 : 1));
    const px = sum(line, (b) => b.cols * 2 + (b.cluster_cols ? Math.floor((b.cols - 1) / b.cluster_cols) * 5 : 0)) + (line.length - 1) * 10;
    return (width - 20 - px) / units;
  });
  const cell = Math.max(11, Math.min(26, Math.floor(Math.min(...fits))));
  const front = frontLook(data.faceplate?.look);
  const pick = (name?: string) => name && setSel(sel === name ? null : name);
  // The model's real front (decision 0195), on its rail as on the map.
  const drawn = !!data.faceplate?.drawn;
  const face = faceOf(data, lib);
  const extra = (data.faceplate?.extra ?? []).filter((n) => byName.get(n)?.physical);
  const empty = face && extra.length > 0 ? face.gear.slots?.find((s) => !partIn(face.gear, s.id, face.parts)) : undefined;
  const high = face ? Math.min(DRAWN_H, ((width - 24) * face.size[1]) / face.size[0]) : 0;

  const phys = display.ports.filter((p) => p.physical);
  const up = phys.filter((p) => p.oper_up).length;
  const known = phys.filter((p) => p.links.length > 0).length;
  const poe = phys.reduce((w, p) => w + (p.poe_watts ?? 0), 0);
  const selected = sel ? byName.get(sel) : undefined;

  return (
    <div className="pp" ref={box}>
      {face ? (
        <>
          <div className="pp-drawn" role="group" aria-label={t("Front panel, live")}>
            <i className="np-rail" style={{ top: "50%", height: (35 * high) / face.size[1] }} />
            <GearPanel gear={face.gear} lib={lib} parts={face.parts} live={data} plugs={plugColors(data)} itemId={0} w={width - 24} h={high} selected={sel ?? undefined} onPort={(_, name) => pick(name)} keys />
          </div>
          <ExtraPorts extra={extra} ports={byName} selected={sel} onSelect={pick} />
          {empty && (
            <p className="muted small">
              {t("These ports are on a module nobody chose yet.")} <a href={href({ page: "device", id: data.device_id })}>{t("Choose it on the device page →")}</a>
            </p>
          )}
        </>
      ) : drawn && !ready && !error ? (
        <div className="pp-drawn" style={{ height: DRAWN_H }} />
      ) : (
      <DeviceHardware device={device} mount={mount} live={data} selected={sel} onSelect={pick}>
      <div className={`pp-chassis ${front ? `fin fin-${front.finish} ${front.light ? "" : "dark"}` : ""}`} role="group" aria-label={t("Front panel, live")}>
        {lines.map((line, li) => (
          <div key={li} className="pp-line">
            {line.map((b, bi) => (
              <div key={bi} className="pp-block" style={b.gap ? { marginLeft: Math.round(b.gap * cell) } : undefined}>
                <div
                  className="pp-grid"
                  style={{
                    gridTemplateRows: `repeat(${b.rows}, auto)`,
                    gridTemplateColumns: Array.from({ length: b.cols }, (_, c) =>
                      b.cluster_cols && c > 0 && c % b.cluster_cols === 0 ? `3px auto` : "auto",
                    ).join(" "),
                  }}
                >
                  {b.ports.map((s) => {
                    const p = s.interface ? byName.get(s.interface) : undefined;
                    const kind = s.kind || b.type;
                    const sfp = cage(kind);
                    const st = portState(p);
                    const speed = p?.oper_up ? (p.speed_mbps ?? 0) : 0;
                    const bottom = flipped(b, s);
                    const col = s.col + 1 + (b.cluster_cols ? Math.floor(s.col / b.cluster_cols) : 0);
                    const label = b.label && b.ports.length === 1 && s.slot < 1000 ? b.label : s.label;
                    return (
                      <button
                        key={s.slot}
                        type="button"
                        className={`pp-port ${bottom ? "bottom" : ""} ${sel && sel === s.interface ? "sel" : ""}`}
                        style={{ gridRow: s.row + 1, gridColumn: col }}
                        title={describe(s, p)}
                        aria-label={describe(s, p)}
                        aria-pressed={!!sel && sel === s.interface}
                        disabled={!s.interface}
                        onClick={() => s.interface && setSel(sel === s.interface ? null : s.interface)}
                      >
                        <small>{label}</small>
                        <i
                          className={`pt ${sfp ? "sfp" : "rj"} ${bottom ? "flip" : ""} st-${st} ${speed >= 10000 ? "fast" : ""} ${p?.oper_up ? "plugged" : ""} ${drawsPoE(p) ? "poe" : ""}`}
                          style={{
                            ...ledOffset(s.interface ?? s.slot),
                            ["--ptw" as string]: `${Math.round(cell * (sfp ? 1.3 : 1))}px`,
                            ["--pt" as string]: `${Math.round(cell * 0.78)}px`,
                            ...(p?.oper_up ? { ["--cc" as string]: speedColor(speed) } : {}),
                          }}
                        >
                          <b className="lk" />
                          {!sfp && <b className="ac" />}
                          {!sfp && drawsPoE(p) && <b className="pw" />}
                          {p?.oper_up && <u />}
                        </i>
                      </button>
                    );
                  })}
                </div>
                {b.label && b.ports.length > 1 && <span className="pp-label">{b.label}</span>}
              </div>
            ))}
          </div>
        ))}
      </div>
      </DeviceHardware>
      )}
      <div className="pp-sum">
        <span>
          {rich("{n} of {all} ports up", { n: <strong>{up}</strong>, all: phys.length })}
        </span>
        <span>
          {rich("{n} with a known device", { n: <strong>{known}</strong> })}
        </span>
        {poe > 0 && (
          <span>
            PoE <strong>{poe.toFixed(0)} W</strong>
          </span>
        )}
        {data.unattached.length > 0 && (
          <span title={t("Cables whose port on this device isn't known: see Connections")}>
            {rich("{n} on an unknown port", { n: <strong>{data.unattached.length}</strong> })}
          </span>
        )}
        {!sel && <span className="muted">{t("Click a port for details")}</span>}
      </div>
      {selected && (
        <div className="pp-detail">
          <div className="pp-detail-head">
            <strong>{selected.display || selected.name}</strong>
            {portState(selected) === "absent" ? <span className="pill">{t("Unknown")}</span> :
              <span className={`pill s-${selected.oper_up ? "up" : "down"}`}>{selected.oper_up ? tc("port", "up") : t("no link")}</span>}
            {selected.oper_up && selected.speed_mbps ? <span className="pill">{formatSpeed(selected.speed_mbps)}</span> : null}
            {selected.poe_watts ? <span className="pill warn">PoE {selected.poe_watts.toFixed(1)} W</span> : null}
            <button type="button" className="icon-close" onClick={() => setSel(null)} aria-label={t("Close port details")}>
              ×
            </button>
          </div>
          <dl className="pp-facts">
            {selected.native_vlan !== undefined && (
              <div>
                <dt>VLAN</dt>
                <dd>
                  {selected.native_vlan}
                  {selected.tagged_vlans?.length ? ` + ${t("tagged {vlans}", { vlans: selected.tagged_vlans.join(", ") })}` : ""}
                  {selected.vlan_all ? ` · ${t("passes every tag")}` : ""}{" "}
                  <a className="small" href={href({ page: "ipam", tab: "vlans" })}>
                    VLANs
                  </a>
                </dd>
              </div>
            )}
            {selected.bond_parent && (
              <div>
                <dt>{t("Bond")}</dt>
                <dd>{selected.bond_parent}</dd>
              </div>
            )}
            {selected.mac && (
              <div>
                <dt>MAC</dt>
                <dd className="mono">{selected.mac}</dd>
              </div>
            )}
          </dl>
          {selected.links.length > 0 ? (
            <ul className="pp-links">
              {selected.links.map((l) => (
                <li key={l.id}>
                  <span className="arrow">→</span>
                  <button className="linklike" onClick={() => onDevice(l.remote.device_id)}>
                    {l.remote_name}
                  </button>
                  {l.remote.label && <span className="mono muted"> {l.remote.label}</span>}
                  <span className={`src src-${l.source}`}>{sourceName[l.source] ?? l.source}</span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted small">{selected.controller_id ? t("No connection known.") : selected.oper_up ? (unseen(behind?.get(selected.name)) ?? t("Up, but nothing identified on it.")) : t("Nothing plugged in.")}</p>
          )}
          {(selected.jacks ?? []).map((j) => (
            <p key={`${j.jack_id}/${j.port}`} className="small">
              {t("Wall jack")}{" "}
              <a href={href({ page: "floors", id: j.floor_id, item: j.jack_id })}>
                {j.jack}
              </a>{" "}
              <span className="muted">({j.floor})</span>
            </p>
          ))}
          <a className="small" href={href({ page: "device", id: data.device_id, port: selected.name })}>
            {t("Open this port on the device page →")}
          </a>
        </div>
      )}
    </div>
  );
}

// Draws the front of one rack item (decision 0019): drive bays, switch
// ports, keystones, outlets… from its hardware preset. Ports are sized to the
// space they get, drawn as RJ45 jacks (keyed, pins, link/activity LEDs) or
// SFP cages (a module when in use), and carry a key (data-pk) so the rack can
// route cables to them. A switch or router linked to a device with a
// faceplate draws that faceplate with live port states; a linked server
// shows its NICs live.
import { Fragment, type CSSProperties, type ReactNode } from "react";
import type { PortDTO, Ports, PowerMeter, RackItem, TopoNode } from "./api";
import { cage, describe, drawsPoE, flipped, ledOffset, panelRows, portState, type PortState } from "./Faceplate";
import { tc, tr } from "./i18n";
import { frontLook } from "./looks";
import { formatSpeed } from "./edges";
import type { Look, Preset } from "./hardware";
import { kindNames } from "./hardware";
import { detailButton } from "./detailButton";
import { planFor, rackDrawing } from "./faces/catalogue";
import { detailedChassis } from "./DetailedChassis";
import { GearFace } from "./GearFace";
import { GearPanel } from "./GearPanel";
import { baysOf, gearLibrary, isGear, isNetwork, socketFor, socketMap, sockets, type GearSide } from "./gear";
import { statusOf } from "./DeviceNodeView";
import { bmcKind } from "./bmc";
import { lampOf, modelText, upsScreen, type Lamp } from "./rackView";
import { edgeOf } from "./boxView";

export interface FaceProps {
  item: RackItem;
  preset: Preset;
  node?: TopoNode;
  live?: Ports;
  narrow: boolean; // a 10" rack
  widthPx: number; // the item's drawn width
  heightPx: number; // the item's drawn height
  /** Port key → cable color: draws a plug in it. */
  plugs?: Map<string, string>;
  selected?: string; // a port key picked while patching
  onPort?: (key: string, iface?: string) => void;
  thumb?: boolean; // a small library preview: no name plate
  /** A server's management controller (iLO / iDRAC): its name for the port, whether it's up. */
  mgmt?: { kind: string; on: boolean; name?: string };
  ups?: PowerMeter; // what a linked UPS reports about itself
  slim?: boolean; // a shelf with things on it: only a strip of its name shows
  ears?: boolean; // false: it isn't screwed to a rack's rails (a media box, a thing on a shelf)
}

const quiet = new Set(["blank", "brush", "dring", "fan", "shelf", "drawer", "pi"]);
const DEFAULT_PLUG = "#5d6b80";

/** How wide the mounting ears are drawn, by the width of the face. */
export const earWidth = (f: Pick<FaceProps, "narrow" | "thumb" | "ears">, panelID?: string) =>
  f.ears === false ? 0 : f.thumb ? 5 : panelID ? 20 : f.narrow ? 8 : 11;

function range(n: number) {
  return Array.from({ length: Math.max(0, n) }, (_, i) => i);
}

function clamp(v: number, lo: number, hi: number) {
  return Math.max(lo, Math.min(hi, v));
}

function Led({ lamp }: { lamp: Lamp }) {
  return <span className={`hw-led ${{ up: "on", warn: "warn", down: "bad", off: "" }[lamp]}`} />;
}

interface PortCtx {
  itemId: number;
  plugs?: Map<string, string>;
  selected?: string;
  onPort?: (key: string, iface?: string) => void;
}

/** One jack or cage. */
export function Jack({ ctx, k, kind, flip, p, title, keystone, at, lit, num }: {
  ctx: PortCtx;
  k: string;
  kind: string;
  flip?: boolean;
  p?: PortDTO;
  title: string;
  keystone?: boolean;
  at?: { row: number; col: number }; // 1-based grid cell
  lit?: boolean; // no port data, but the device is up: show a link
  num?: string; // printed next to it: above, or below a flipped (bottom-row) port
}) {
  const st: PortState | "" = p ? portState(p) : lit ? "linked" : "";
  const sfp = cage(kind);
  const cable = ctx.plugs?.get(k) ?? (p?.oper_up ? DEFAULT_PLUG : undefined);
  const fast = !!p?.oper_up && (p.speed_mbps ?? 0) >= 10000;
  const cls = `pt ${sfp ? "sfp" : "rj"} ${flip ? "flip" : ""} ${st ? `st-${st}` : ""} ${fast ? "fast" : ""} ${drawsPoE(p) ? "poe" : ""} ${cable ? "plugged" : ""} ${
    ctx.selected === k ? "sel" : ""
  } ${ctx.onPort ? "click" : ""} ${keystone ? "key" : ""}`;
  const place = at ? { gridRow: at.row, gridColumn: at.col } : {};
  const jack = (
    <i
      className={cls}
      data-pk={ctx.itemId ? `${ctx.itemId}:${k}` : undefined}
      {...(!ctx.itemId && p && ctx.onPort ? detailButton(title, ctx.selected === k) : {})}
      title={title}
      style={{ ...(cable ? ({ "--cc": cable } as CSSProperties) : {}), ...(num === undefined ? place : {}), ...ledOffset(k) }}
      onClick={
        ctx.onPort
          ? (e) => {
              e.stopPropagation();
              ctx.onPort!(k, p?.name);
            }
          : undefined
      }
    >
      {!keystone && <b className="lk" />}
      {!keystone && !sfp && <b className="ac" />}
      {!keystone && !sfp && drawsPoE(p) && <b className="pw" />}
      {cable && <u />}
    </i>
  );
  if (num === undefined) return jack;
  return (
    <span className={`pn ${flip ? "below" : ""}`} style={place}>
      <small>{num}</small>
      {jack}
    </span>
  );
}

/** A port's printed name, short: "eno5" → "5", "ens2f0" → "2f0", "Port 12" → "12". */
function shortName(name: string): string {
  const t = name.replace(/^(port|ether|eth|eno|ens|enp|em|nic|sfp-sfpplus|sfpplus|sfp|lan|ge-0\/0\/|xe-0\/0\/)\s*/i, "");
  return (t || name).slice(0, 5);
}

/** Port size from the space, in a jack's real proportions (an RJ45 opening is
 * a little wider than tall), leaving a line per row for the printed numbers. */
function sizeVars(mainW: number, mainH: number, cols: number, rows: number, extraGaps: number): { vars: CSSProperties; tiny: boolean } {
  const label = clamp(Math.round(mainH / rows / 4.2), 4, 8); // number line height
  const fitW = Math.floor((mainW - extraGaps - cols * 2) / Math.max(cols, 1));
  const fitH = Math.floor((mainH - 2 - (rows - 1) * 2 - rows * (label + 1)) / Math.max(rows, 1));
  const ptw = clamp(Math.min(fitW, Math.round(fitH * 1.3)), 4, 30);
  const pt = clamp(Math.min(fitH, Math.round(ptw * 0.82)), 3, 24);
  return {
    vars: { ["--ptw" as string]: `${ptw}px`, ["--pt" as string]: `${pt}px`, ["--pnf" as string]: `${label}px` },
    tiny: ptw < 9 || pt < 7,
  };
}

/** The device's own faceplate, live. */
function LivePorts({ live, ctx, mainW, mainH }: { live: Ports; ctx: PortCtx; mainW: number; mainH: number }) {
  const byName = new Map(live.ports.map((p) => [p.name, p]));
  const blocks = live.faceplate!.groups;
  // A panel with more than one line of blocks keeps them (decision 0083).
  const lines = panelRows(blocks);
  const width = (line: typeof blocks) => line.reduce((n, b) => n + (b.gap ?? 0) + b.cols * (cage(b.type) ? 1.3 : 1), 0);
  const gapsOf = (line: typeof blocks) =>
    line.reduce((n, b) => n + (b.cluster_cols ? Math.floor((b.cols - 1) / b.cluster_cols) * 4 : 0), 0) + (line.length - 1) * 8;
  const cols = Math.max(...lines.map(width));
  const rows = lines.reduce((n, line) => n + Math.max(...line.map((b) => b.rows)), 0);
  const { vars, tiny } = sizeVars(mainW, mainH, Math.ceil(cols), rows, Math.max(...lines.map(gapsOf)));
  const grid = (b: (typeof blocks)[number], bi: number) => (
    <Fragment key={bi}>
      {b.gap ? <span className="hw-gap" style={{ width: `calc(${b.gap} * var(--ptw))` }} aria-hidden="true" /> : null}
    <span
      className="hw-grid"
      style={{
        gridTemplateRows: `repeat(${b.rows}, auto)`,
        gridTemplateColumns: range(b.cols)
          .map((c) => {
            const w = cage(b.type) ? "calc(var(--ptw) * 1.3)" : "var(--ptw)";
            return b.cluster_cols && c > 0 && c % b.cluster_cols === 0 ? `3px ${w}` : w;
          })
          .join(" "),
      }}
    >
      {b.ports.map((s) => {
        const col = s.col + 1 + (b.cluster_cols ? Math.floor(s.col / b.cluster_cols) : 0);
        const p = s.interface ? byName.get(s.interface) : undefined;
        const k = s.interface || `slot${s.slot}`;
        const title = p
          ? describe({ slot: 0, number: 0, row: 0, col: 0, label: s.label, kind: s.kind || b.type, name: p.name, interface: p.name }, p)
            : tr("{port} · not reported", { port: s.label });
        const num = b.label && b.ports.length === 1 ? b.label.split("/")[0]!.slice(0, 5) : s.label;
        return <Jack key={s.slot} ctx={ctx} k={k} kind={s.kind || b.type} flip={flipped(b, s)} p={p} title={title} at={{ row: s.row + 1, col }} num={num} />;
      })}
    </span>
    </Fragment>
  );
  return (
    <span className={`hw-ports ${tiny ? "tiny" : ""} ${lines.length > 1 ? "lines" : ""}`} style={vars}>
      {lines.length > 1
        ? lines.map((line, li) => (
            <span key={li} className="hw-line">
              {line.map(grid)}
            </span>
          ))
        : lines[0]?.map(grid)}
    </span>
  );
}

/** Ports of gear with no live data: odd on top, in groups of six. */
function SyntheticPorts({ rj, sfp, ctx, mainW, mainH }: { rj: number; sfp: number; ctx: PortCtx; mainW: number; mainH: number }) {
  const rows = rj > 12 || mainH > 40 ? 2 : 1;
  const rjCols = Math.ceil(rj / rows);
  const sfpRows = sfp > 4 ? 2 : 1;
  const sfpCols = Math.ceil(sfp / sfpRows);
  const groups = rjCols > 8 ? Math.floor((rjCols - 1) / 6) : 0;
  const { vars, tiny } = sizeVars(mainW, mainH, Math.ceil(rjCols + sfpCols * 1.3), Math.max(rows, sfpRows), groups * 4 + (sfp && rj ? 8 : 0));
  const colsTemplate = range(rjCols)
    .map((c) => (c > 0 && rjCols > 8 && c % 6 === 0 ? "3px var(--ptw)" : "var(--ptw)"))
    .join(" ");
  return (
    <span className={`hw-ports ${tiny ? "tiny" : ""}`} style={vars}>
      {rj > 0 && (
        <span className="hw-grid" style={{ gridTemplateRows: `repeat(${rows}, auto)`, gridTemplateColumns: colsTemplate }}>
          {range(rj).map((i) => {
            const n = i + 1;
            const row = rows === 2 ? i % 2 : 0;
            const col = rows === 2 ? Math.floor(i / 2) : i;
            const gc = col + 1 + (rjCols > 8 ? Math.floor(col / 6) : 0);
            return <Jack key={i} ctx={ctx} k={`p${n}`} kind="rj45" flip={row === 1} title={tr("Port {n}", { n })} at={{ row: row + 1, col: gc }} num={String(n)} />;
          })}
        </span>
      )}
      {sfp > 0 && (
        <span className="hw-grid" style={{ gridTemplateRows: `repeat(${sfpRows}, auto)`, gridTemplateColumns: `repeat(${sfpCols}, calc(var(--ptw) * 1.3))` }}>
          {range(sfp).map((i) => {
            const row = sfpRows === 2 ? i % 2 : 0;
            const col = sfpRows === 2 ? Math.floor(i / 2) : i;
            return (
              <Jack key={i} ctx={ctx} k={`s${i + 1}`} kind="sfp+" flip={row === 1} title={tr("SFP {n} (port {port})", { n: i + 1, port: rj + i + 1 })} at={{ row: row + 1, col: col + 1 }} num={String(rj + i + 1)} />
            );
          })}
        </span>
      )}
    </span>
  );
}

function PanelBadge({ item }: { item: RackItem }) {
  return item.kind === "patch" && item.panel_id ? <b className="hw-panel-id">{item.panel_id}</b> : null;
}

/** Mirror the jacks at the back. Both faces print the same ID, but cables still use "7" and "r7". */
function PatchPorts({ panelID = "", n, rows, fiber, rear, ctx, mainW, mainH }: {
  panelID?: string;
  n: number;
  rows: number;
  fiber?: boolean;
  rear?: boolean;
  ctx: PortCtx;
  mainW: number;
  mainH: number;
}) {
  const cols = Math.ceil(n / rows);
  const groups = Math.floor((cols - 1) / 6);
  const { vars, tiny } = sizeVars(mainW, mainH, cols, rows, groups * 4);
  return (
    <span className={`hw-patch ${fiber ? "fiber" : ""} ${tiny ? "tiny" : ""}`} data-id-length={panelID.length || undefined} style={vars}>
      {range(rows).map((r) => (
        <span key={r} className="row">
          {range(cols).map((at) => {
            const c = rear ? cols - 1 - at : at;
            const num = r * cols + c + 1;
            if (num > n) return rear ? <span key={c} className="kp" /> : null;
            const label = panelID + num;
            return (
              <span key={c} className={`kp ${at > 0 && (rear ? (c + 1) % 6 === 0 : c % 6 === 0) ? "gap" : ""}`}>
                <small>{label}</small>
                <Jack ctx={ctx} k={rear ? `r${num}` : String(num)} kind={fiber ? "lc" : "rj45"} title={rear ? tr("Back of port {n}", { n: label }) : tr("Port {n}", { n: label })} keystone />
              </span>
            );
          })}
        </span>
      ))}
    </span>
  );
}

/** The device's own network port ("nic"): where a cable whose port isn't
 * known plugs in (a UPS's network card). Lit only when that's the device's one
 * port; a server has real NICs, so there it's never lit. */
function NetJack({ ctx, on, num }: { ctx: PortCtx; on: boolean; num?: string }) {
  return <Jack ctx={ctx} k="nic" kind="rj45" lit={on} num={num} title={`${tr("Network port (which one isn't known)")}${on ? ` · ${tr("device up")}` : ""}`} />;
}

/** A server's management port (iLO / iDRAC / IPMI): "bmc". */
function BmcJack({ ctx, mgmt, num }: { ctx: PortCtx; mgmt: { kind: string; on: boolean; name?: string }; num?: string }) {
  return (
    <Jack
      ctx={ctx}
      k="bmc"
      kind="rj45"
      lit={mgmt.on}
      num={num}
      title={`${tr("{kind} (management port)", { kind: mgmt.kind })} · ${mgmt.name ?? tr("not set: say which device it is on the map or in this item")}${mgmt.on ? ` · ${tc("port", "up")}` : ""}`}
    />
  );
}

/** Keys already drawn by GearFace, including saved cable aliases. The same
 * interface on the name plate would capture clicks and cable ends twice. */
function faceKeys(side: GearSide, live?: Ports, plugs?: Map<string, string>) {
  const faces = { front: side };
  const ports = sockets(faces);
  const names = socketMap(live).port;
  const keys = new Set(ports.map((s) => live?.ports.find((p) => p.name === names.get(s.key))?.name ?? s.key));
  for (const key of plugs?.keys() ?? []) {
    const at = socketFor(key, faces, live);
    if (ports.some((s) => s.key === at)) keys.add(key);
  }
  return keys;
}

/** A server's NICs, live, as small jacks, after its management port. */
function Nics({ live, ctx, mgmt, drawn }: { live: Ports; ctx: PortCtx; mgmt: { kind: string; on: boolean; name?: string }; drawn?: Set<string> }) {
  const phys = live.ports.filter((p) => p.physical && !drawn?.has(p.name)).slice(0, 12);
  return (
    <span className="hw-nics" title={tr("Network ports (live)")} style={{ ["--ptw" as string]: "9px", ["--pt" as string]: "7px", ["--pnf" as string]: "5px" }}>
      {!drawn?.has("bmc") && (ctx.itemId !== 0 || mgmt.kind !== "BMC" || mgmt.name) && (
        <span className="mgmt-port">
          <BmcJack ctx={ctx} mgmt={mgmt} num={mgmt.kind} />
        </span>
      )}
      {!drawn?.has("bmc") && phys.length > 0 && <i className="nic-sep" />}
      {phys.map((p) => (
        <Jack
          key={p.name}
          ctx={ctx}
          k={p.name}
          kind={p.kind ?? "rj45"}
          p={p}
          num={shortName(p.display || p.name)}
          title={describe({ slot: 0, number: 0, row: 0, col: 0, label: p.display || p.name, kind: p.kind ?? "rj45", name: p.name, interface: p.name }, p)}
        />
      ))}
      {ctx.plugs?.has("nic") && !drawn?.has("nic") && <NetJack ctx={ctx} on={false} num="net" />}
    </span>
  );
}

function bayGrid(look: Extract<Look, { t: "server" }>, height: number): { rows: number; cols: number } {
  if (look.bay === "sff") {
    const rows = height >= 4 ? 2 : 1;
    return { rows, cols: Math.ceil(look.bays / rows) };
  }
  const rows = height === 1 ? 1 : height === 2 ? (look.bays > 8 ? 3 : 2) : Math.max(2, Math.ceil(look.bays / 6));
  return { rows, cols: Math.ceil(look.bays / rows) };
}

function Main({ look, item, preset, node, live, on, ups, ctx, narrow, mainW, mainH }: {
  look: Look;
  item: RackItem;
  preset: Preset;
  node?: TopoNode;
  live?: Ports;
  on: boolean;
  ups?: PowerMeter;
  ctx: PortCtx;
  narrow: boolean;
  mainW: number;
  mainH: number;
}): ReactNode {
  const ports = item.ports || preset.ports || 0;
  // A drive cage and a socket bank can share a face. Keep the model's
  // socket keys, including front USB, video and network ports.
  const exact = isGear(preset) ? preset : undefined;
  const face = (width: number) => exact?.faces.front && (
    <GearFace gear={exact.gear} side={exact.faces.front} lib={gearLibrary()} parts={exact.parts} live={live} {...ctx} w={width} h={mainH} />
  );
  if (exact && !["server", "patch", "shelf"].includes(look.t)) return face(mainW) ?? <span className="gf-none">{tr("ports on the back")}</span>;
  switch (look.t) {
    case "server": {
      if (!look.bays) return face(mainW) ?? <span className="hw-generic" />;
      const specified = exact && baysOf(exact.gear, exact.parts)?.sets.find((s) => s.side === "front")?.rows;
      const { rows, cols } = specified ? { rows: specified, cols: Math.ceil(look.bays / specified) } : bayGrid(look, item.height);
      const bays = (
        <span className={`hw-bays ${look.bay}`} style={{ gridTemplateRows: `repeat(${rows}, 1fr)`, gridTemplateColumns: `repeat(${cols}, 1fr)` }}>
          {range(look.bays).map((i) => (
            <i key={i} className="bay">
              <b className={on ? "on" : ""} />
            </i>
          ))}
        </span>
      );
      if (!exact?.faces.front) return bays;
      const width = Math.min(mainW * 0.4, 20 * sockets({ front: exact.faces.front }).length + 10);
      return (
        <>
          {bays}
          <span style={{ flex: `0 0 ${width}px`, height: "100%" }}>{face(width)}</span>
        </>
      );
    }
    case "blade":
      return (
        <span className="hw-sleds" style={{ gridTemplateColumns: look.sleds >= 4 ? "1fr 1fr" : "1fr", gridTemplateRows: `repeat(2, 1fr)` }}>
          {range(look.sleds).map((i) => (
            <i key={i} className="sled">
              <b className={on ? "on" : ""} />
              <u />
              <u />
            </i>
          ))}
        </span>
      );
    case "pc":
      return (
        <span className="hw-pc">
          {range(Math.min(3, item.height)).map((i) => (
            <i key={i} className="fanc" />
          ))}
          <span className="drives">
            {range(Math.max(1, item.height - 1)).map((i) => (
              <i key={i} />
            ))}
          </span>
        </span>
      );
    case "switch": {
      const hasLive = !!live?.faceplate && live.faceplate.groups.length > 0;
      const sys = mainW > 150 && mainH >= 18;
      const front = frontLook(live?.faceplate?.look);
      const screen = front ? front.screen : look.screen;
      const portW = mainW - (sys ? 14 : 0) - (screen ? 30 : 0);
      return (
        <span className="hw-switch">
          {screen && <span className="hw-screen">{on ? "●" : ""}</span>}
          {sys && (
            <span className="hw-sys" aria-hidden="true">
              <span className="sysled">
                <b className={node ? (on ? "on" : "bad") : "on"} />
                <b className={on ? "on" : ""} />
              </span>
            </span>
          )}
          {hasLive ? (
            <LivePorts live={live!} ctx={ctx} mainW={portW} mainH={mainH} />
          ) : (
            <SyntheticPorts rj={ports} sfp={look.sfp} ctx={ctx} mainW={portW} mainH={mainH} />
          )}
        </span>
      );
    }
    case "patch": {
      const n = ports || 24;
      const rows = Math.max(item.height === 1 && n > 24 ? 2 : 1, Math.ceil(n / (narrow ? 12 : 24)));
      return <PatchPorts panelID={item.panel_id} n={n} rows={rows} fiber={look.fiber} ctx={ctx} mainW={mainW} mainH={mainH} />;
    }
    case "ups":
      return (
        <span className="hw-ups">
          <span className={`lcd ${ups?.state === "on_battery" ? "batt" : ""}`}>{upsScreen(!!item.device_id, on, ups)}</span>
          <span className="btns">
            <i />
            <i />
            <i />
          </span>
          <span className="vents" />
        </span>
      );
    case "battery":
      return (
        <span className="hw-battery">
          <span className="vents" />
          <span className="tag">{tr("battery pack")}</span>
        </span>
      );
    case "pdu":
      return (
        <span className="hw-pdu">
          <i className="brk" />
          {range(ports || 8).map((i) => (
            <span key={i} className="pn" style={{ ["--pnf" as string]: "5px" }}>
              <small>{i + 1}</small>
              <i className="out" />
            </span>
          ))}
        </span>
      );
    case "kvm":
      return (
        <span className="hw-kvm">
          {range(ports || 8).map((i) => (
            <i key={i} title={tr("Port {n}", { n: i + 1 })}>
              <b />
              <small>{i + 1}</small>
            </i>
          ))}
        </span>
      );
    case "console":
      return (
        <span className="hw-console">
          <i className="handle" />
          {ports > 0 && <small>{tr("{n}-port KVM", { n: ports })}</small>}
        </span>
      );
    case "monitor":
      return <span className="hw-monitor" />;
    case "shelf":
      return (
        <span className={`hw-shelf ${look.holds ?? ""}`}>
          {look.holds === "minipc" && range(narrow ? 1 : 3).map((i) => <i key={i} className="box" />)}
          {look.holds === "desktop" && <i className="box big" />}
          <span className="lip" />
        </span>
      );
    case "pi":
      return (
        <span className="hw-pi">
          {range(ports || 4).map((i) => (
            <i key={i}>
              <b />
            </i>
          ))}
        </span>
      );
    case "brush":
      return <span className="hw-brush" />;
    case "dring":
      return (
        <span className="hw-dring">
          {range(narrow ? 3 : 5).map((i) => (
            <i key={i} />
          ))}
        </span>
      );
    case "blank":
      return <span className={`hw-blank ${look.vented ? "vented" : ""}`} />;
    case "fan":
      return (
        <span className="hw-fans">
          {range(look.fans).map((i) => (
            <i key={i} />
          ))}
        </span>
      );
    case "drawer":
      return (
        <span className="hw-drawer">
          <i className="handle" />
        </span>
      );
    case "minipc":
      return (
        <span className="hw-minipc">
          <i />
        </span>
      );
    default:
      return <span className="hw-generic" />;
  }
}

/** How much of a shelf its own name keeps when things stand on it. */
export const SHELF_PLATE = 0.15;

type ShelfProps = Omit<FaceProps, "narrow" | "thumb" | "slim"> & { rear?: boolean; rows?: number; finish?: string };

/** Turn the whole face, including its live jacks, inside the existing slot.
 * The same physical turn looks clockwise on one side and counterclockwise on the other. */
export function ShelfThing(props: ShelfProps) {
  const { item, preset, rear, widthPx, heightPx } = props;
  if (!item.shelf_id || !item.orientation) return <ShelfContent {...props} />;

  const gear = isGear(preset) ? preset : undefined;
  const plan = gear && !props.live?.faceplate?.override?.layout ? planFor(gear, rear ? "rear" : "front") : undefined;
  // A generic shelf face normally stretches to fill the slot. Give it a
  // landscape canvas before turning it, with room for its labels and ports.
  const w = plan?.w ?? gear?.gear.mm?.[0] ?? Math.max(160, widthPx);
  const h = plan?.h ?? gear?.gear.mm?.[2] ?? Math.min(100, heightPx);
  const portrait = h > w;
  const turn = portrait !== (item.orientation === "vertical");
  if (!turn && plan) return <ShelfContent {...props} />;
  const angle = turn ? (portrait ? 90 : -90) * (rear ? -1 : 1) : 0;
  const scale = Math.min(widthPx / (turn ? h : w), heightPx / (turn ? w : h));
  return (
    <span style={{ position: "absolute", left: "50%", top: "50%", width: w, height: h,
      transform: `translate(-50%, -50%) rotate(${angle}deg) scale(${scale})` }}>
      <ShelfContent {...props} widthPx={w} heightPx={h} />
    </span>
  );
}

/** One thing on a shelf: a box with its name, light and jacks. */
function ShelfContent({ rear = false, rows = 1, finish = "", ...props }: ShelfProps) {
  const detail = detailedChassis({ ...props, narrow: false }, rear) ?? rackDrawing({ ...props, narrow: false }, rear ? "rear" : "front");
  if (detail) return detail;
  const { item, preset, node, live, widthPx, heightPx, plugs, selected, onPort, mgmt, ups } = props;
  const ctx: PortCtx = { itemId: item.id, plugs, selected, onPort };
  const name = item.label || node?.name || item.model || kindNames[item.kind];
  const room = Math.max(1, Math.floor((widthPx - 14) / 12)) * rows;
  const phys = (live?.ports ?? []).filter((p) => p.physical);
  const drawn = phys.length ? 0 : item.kind === "switch" || item.kind === "router" ? item.ports || preset.ports || 0 : 0;
  // Every port with a cable is drawn, then as many others as there is room for.
  const shown = phys.length > room ? [...phys].sort((a, b) => Number(!!plugs?.has(b.name)) - Number(!!plugs?.has(a.name))).slice(0, Math.max(room, phys.filter((p) => plugs?.has(p.name)).length)) : phys;
  // A shelf can face either way. Keep its old row for live jacks and cables
  // with no place on this side and for boxes too small to show both rows.
  const side = isGear(preset) ? (rear ? preset.faces.rear : preset.faces.front) : undefined;
  const keys = side ? faceKeys(side, live, plugs) : new Set<string>();
  const network = (node && !phys.length) || plugs?.has("nic");
  const management = mgmt?.name || plugs?.has("bmc");
  const extra = shown.some((p) => !keys.has(p.name)) || (network && !keys.has("nic")) || (management && !keys.has("bmc"));
  const synthetic = range(Math.min(drawn, room));
  const bays = !rear && preset.look.t === "server" && preset.look.bays > 0;
  const h = heightPx - 17 - (heightPx > 44 ? 14 : 0) - (extra ? 15 : 0);
  const w = widthPx - 14;
  // A previous switch port numbered pN need not correspond to SFP socket sN.
  // Never repoint a saved cable on the strength of the number alone.
  const fits = h >= 10 && w >= 22 && synthetic.every((i) => keys.has(`p${i + 1}`));
  const exact = isGear(preset) && fits && (side || bays) && !live?.faceplate?.override?.layout;
  return (
    <span className={`hw thing s-${"style" in preset.look ? preset.look.style : "generic"} ${finish}`}>
      <span className="hw-name">
        {node && <Led lamp={lampOf(node, ups)} />}
        <span>{name}</span>
      </span>
      {heightPx > 44 && <span className="hw-sub">{modelText(item, preset, node)}</span>}
      {exact && (
        <span style={{ display: "flex", alignItems: "center", height: h }}>
          {bays ? (
            <Main look={preset.look} item={item} preset={preset} live={live} on={!!node && statusOf(node) === "up"} ctx={ctx} narrow={false} mainW={w} mainH={h} />
          ) : side && (
            <GearFace gear={preset.gear} side={side} lib={gearLibrary()} parts={preset.parts} live={live} {...ctx} w={w} h={h} />
          )}
        </span>
      )}
      <span className="hw-nics" style={{ ["--ptw" as string]: "9px", ["--pt" as string]: "7px", ["--pnf" as string]: "5px" }}>
        {management && (!exact || !keys.has("bmc")) && <BmcJack ctx={ctx} mgmt={mgmt ?? { kind: "BMC", on: false }} num={mgmt?.kind ?? "BMC"} />}
        {shown.filter((p) => !exact || !keys.has(p.name)).map((p) => (
          <Jack
            key={p.name}
            ctx={ctx}
            k={p.name}
            kind={p.kind ?? "rj45"}
            p={p}
            num={shortName(p.display || p.name)}
            title={describe({ slot: 0, number: 0, row: 0, col: 0, label: p.display || p.name, kind: p.kind ?? "rj45", name: p.name, interface: p.name }, p)}
          />
        ))}
        {!exact && synthetic.map((i) => (
          <Jack key={i} ctx={ctx} k={`p${i + 1}`} kind="rj45" title={tr("Port {n}", { n: i + 1 })} num={String(i + 1)} />
        ))}
        {network && (!exact || !keys.has("nic")) && <NetJack ctx={ctx} on={!!node && !phys.length && statusOf(node) === "up"} num="net" />}
      </span>
    </span>
  );
}

/** Something clipped on a DIN rail (decision 0195): its front, upright and to scale. An exact model has every port in its
 * place; for anything else its jacks are listed. */
export function DinFace(props: Omit<FaceProps, "narrow" | "thumb" | "slim">) {
  const { item, preset, node, live, widthPx, heightPx, plugs, selected, onPort, ups } = props;
  const side = isGear(preset) ? preset.faces.front : undefined;
  const front = frontLook(live?.faceplate?.look || (isGear(preset) ? preset.gear.look : ""));
  const finish = `din-face ${front ? `f-${front.finish} ${front.light ? "f-light" : "f-dark"}` : ""}`;
  if (!isGear(preset) || !side) return <ShelfThing {...props} finish={finish} rows={Math.max(1, Math.floor((heightPx - 60) / 18))} />;
  const name = item.label || node?.name || item.model || preset.name;
  if (preset.gear.panel) {
    // The front as it really looks; its name is on a tag above it.
    return (
      <span className="hw din-real">
        <span className="din-tag" title={name}>
          {node && <Led lamp={lampOf(node, ups)} />}
          <span>{name}</span>
        </span>
        <GearPanel gear={preset.gear} lib={gearLibrary()} parts={preset.parts} live={live} itemId={item.id} plugs={plugs ?? new Map()} selected={selected} onPort={onPort} w={widthPx} h={heightPx} />
      </span>
    );
  }
  const lines = widthPx < 110 ? 2 : 1;
  return (
    <span className={`hw s-${"style" in preset.look ? preset.look.style : "generic"} ${finish}`}>
      <span className="hw-name" style={{ height: lines * 12 + 2 }}>
        {node && <Led lamp={lampOf(node, ups)} />}
        <span>{name}</span>
      </span>
      <span className="din-ports">
        <GearFace gear={preset.gear} side={side} lib={gearLibrary()} parts={preset.parts} live={live} itemId={item.id} plugs={plugs} selected={selected} onPort={onPort} w={Math.max(20, widthPx - 10)} h={Math.max(20, heightPx - lines * 12 - 26)} />
      </span>
      <span className="hw-sub">{modelText(item, preset, node)}</span>
    </span>
  );
}

/** How deep the row of ports of a thing in a media box is drawn. */
const STRIP = 40;

/** Something mounted on a media box's backboard (decision 0154): its footprint, to scale, with its ports along the
 * side they face. Upright gear has the same row of ports, turned. */
export function BoxFace({ item, preset, node, live, widthPx, heightPx, plugs, selected, onPort, mgmt, ups }: Omit<FaceProps, "narrow" | "thumb" | "slim">) {
  const ctx: PortCtx = { itemId: item.id, plugs, selected, onPort };
  const look = preset.look;
  const edge = edgeOf(item);
  const turned = edge === "left" || edge === "right";
  const length = turned ? heightPx : widthPx;
  const strip = Math.min(STRIP, Math.floor((turned ? widthPx : heightPx) * 0.6));
  const name = item.label || node?.name || item.model || kindNames[item.kind];
  const on = !!node && statusOf(node) === "up";
  // A switch, a panel and an exact model draw the ports they have; anything else its network jacks.
  const own = look.t === "switch" || look.t === "patch" || (isGear(preset) && !["server", "shelf"].includes(look.t) && !!preset.faces.front);
  const small = { ["--ptw" as string]: "11px", ["--pt" as string]: "9px", ["--pnf" as string]: "6px" };
  const ports = own ? (
    <Main look={look} item={item} preset={preset} node={node} live={live} on={on} ups={ups} ctx={ctx} narrow mainW={Math.max(20, length - 10)} mainH={Math.max(8, strip - 4)} />
  ) : live?.ports.some((p) => p.physical) ? (
    <Nics live={live} ctx={ctx} mgmt={mgmt ?? { kind: "BMC", on: false }} />
  ) : (
    <span className="hw-net" style={small}>
      {(mgmt?.name || plugs?.has("bmc")) && <BmcJack ctx={ctx} mgmt={mgmt ?? { kind: "BMC", on: false }} num={mgmt?.kind ?? "BMC"} />}
      {(node || plugs?.has("nic")) && <NetJack ctx={ctx} on={on} num="net" />}
    </span>
  );
  // Turned a quarter, the row is as long as the item is high.
  const across = turned ? { width: length, height: strip, top: (heightPx - strip) / 2, left: (edge === "left" ? strip / 2 : widthPx - strip / 2) - length / 2 } : { height: strip };
  const room = turned ? { [edge === "left" ? "paddingLeft" : "paddingRight"]: strip + 4 } : { [edge === "top" ? "paddingTop" : "paddingBottom"]: strip };
  const style = "style" in look ? look.style : "generic";
  return (
    <span className={`hw box-face s-${style} e-${edge} ${turned ? "turned" : ""}`} style={room}>
      <span className="box-strip" style={across}>
        {ports}
      </span>
      <span className="box-text">
        <span className="hw-name">
          <PanelBadge item={item} />
          {node && <Led lamp={lampOf(node, ups)} />}
          <span>{name}</span>
        </span>
        {(turned ? widthPx : heightPx) - strip > 34 && <span className="hw-sub">{modelText(item, preset, node)}</span>}
      </span>
    </span>
  );
}

/** Gear seen from its other side (decision 0111): a patch panel's back, a server's power supplies and network ports. */
export function RackBack(props: FaceProps) {
  const detail = detailedChassis(props, true) ?? rackDrawing(props, "rear");
  if (detail) return detail;
  const { item, preset, node, live, narrow, widthPx, heightPx, plugs, selected, onPort, mgmt, ups } = props;
  const ear = earWidth({ narrow }, item.panel_id);
  const look = preset.look;
  const ctx: PortCtx = { itemId: item.id, plugs, selected, onPort };
  const name = item.label || node?.name || item.model || preset.name;
  const plate = narrow ? 0.4 : 0.25;
  const server = look.t === "server" || look.t === "blade" || look.t === "pc";
  const small = { ["--ptw" as string]: "11px", ["--pt" as string]: "9px", ["--pnf" as string]: item.height > 1 ? "6px" : "5px" };
  const n = item.ports || preset.ports || 24;
  return (
    <span className={`hw back t-${look.t} s-${"style" in look ? look.style : "generic"} h${Math.min(item.height, 4)} ${narrow ? "narrow" : ""}`}>
      <span className="hw-ear l" style={{ width: ear }}><PanelBadge item={item} /></span>
      <span className="hw-plate" style={{ flexBasis: `${plate * 100}%` }}>
        <span className="hw-name">
          {node && <Led lamp={lampOf(node, ups)} />}
          <span>{name}</span>
        </span>
        <span className={`hw-sub ${item.height > 1 || narrow ? "" : "inline"}`}>{tc("side", "back")}</span>
      </span>
      <span className="hw-main">
        {look.t === "patch" ? (
          <PatchPorts panelID={item.panel_id} n={n} rows={Math.max(item.height === 1 && n > 24 ? 2 : 1, Math.ceil(n / (narrow ? 12 : 24)))} fiber={look.fiber} rear ctx={ctx} mainW={Math.max(20, (widthPx - 2 * ear) * (1 - plate) - 10)} mainH={Math.max(8, heightPx - 4)} />
        ) : isGear(preset) && preset.faces.rear ? (
          <GearFace gear={preset.gear} side={preset.faces.rear} lib={gearLibrary()} parts={preset.parts} live={live} itemId={item.id} plugs={plugs} selected={selected} onPort={onPort} w={Math.max(20, (widthPx - 2 * ear) * (1 - plate) - 10)} h={Math.max(8, heightPx - 4)} />
        ) : (
          <span className="hw-rear">
            {server &&
              (live ? (
                <Nics live={live} ctx={ctx} mgmt={mgmt ?? { kind: "BMC", on: false }} />
              ) : (
                <span className="hw-net" style={small}>
                  <BmcJack ctx={ctx} mgmt={mgmt ?? { kind: "BMC", on: false }} num={mgmt?.kind ?? "BMC"} />
                  {plugs?.has("nic") && <NetJack ctx={ctx} on={false} num="net" />}
                </span>
              ))}
            {look.t === "ups" && node && (
              <span className="hw-net" style={small}>
                <NetJack ctx={ctx} on={statusOf(node) === "up"} num="NET" />
              </span>
            )}
            <span className="vents" />
            {look.t === "ups" ? range(narrow ? 3 : 6).map((i) => <i key={i} className="outlet" />) : server && range(2).map((i) => <i key={i} className="psu" />)}
          </span>
        )}
      </span>
      <span className="hw-ear r" style={{ width: ear }} />
    </span>
  );
}

/** The whole front: ears, a name plate and the hardware. */
export function RackFace(props: FaceProps) {
  const detail = detailedChassis(props, false) ?? rackDrawing(props, "front");
  if (detail) return detail;
  const { item, preset, node, live, narrow, widthPx, heightPx, plugs, selected, onPort, thumb, mgmt: mgmtIn, ups, slim, ears } = props;
  const ear = earWidth({ narrow, thumb, ears }, item.panel_id);
  const look = preset.look;
  const st = node ? statusOf(node) : "";
  const on = st === "up";
  const name = item.label || node?.name || item.model || preset.name;
  const model = modelText(item, preset, node);
  const sub = [name !== model ? model : kindNames[item.kind], node?.mgmt_ip].filter(Boolean).join(" · ");
  const style = "style" in look ? look.style : "generic";
  const showPlate = !thumb && (!quiet.has(look.t) || !!item.label || !!node);
  const isServer = look.t === "server" || look.t === "blade" || look.t === "pc";
  const drawn = isServer && isGear(preset) && preset.faces.front ? faceKeys(preset.faces.front, live, plugs) : undefined;
  const hasBmc = !isGear(preset) || sockets(preset.faces).some((s) => s.key === "bmc"); // a disk shelf has none
  const mgmt = mgmtIn ?? { kind: bmcKind(preset.vendor, item.model, item.preset, node?.vendor), on: false };
  const portHeavy = look.t === "switch" || look.t === "patch";
  const plateFrac = !showPlate ? 0 : slim ? SHELF_PLATE : narrow ? 0.4 : portHeavy ? 0.25 : 0.32;
  const mainW = Math.max(20, (widthPx - 2 * ear) * (1 - plateFrac) - 10);
  const mainH = Math.max(8, heightPx - 4);
  const speed = live?.ports.filter((p) => p.physical && p.oper_up).reduce((m, p) => Math.max(m, p.speed_mbps ?? 0), 0) ?? 0;
  const ctx: PortCtx = { itemId: item.id, plugs, selected, onPort };
  const front = frontLook(live?.faceplate?.look);
  const finish = front ? `f-${front.finish} ${front.light ? "f-light" : "f-dark"} ${front.desk && !narrow && !isServer ? "desk" : ""}` : "";
  return (
    <span className={`hw t-${look.t} s-${style} ${finish} h${Math.min(item.height, 4)} ${narrow ? "narrow" : ""} ${thumb ? "thumb" : ""}`}>
      {ear > 0 && <span className="hw-ear l" style={{ width: ear }}>{!thumb && <PanelBadge item={item} />}</span>}
      {showPlate && (
        <span className="hw-plate" style={{ flexBasis: `${plateFrac * 100}%` }}>
          <span className="hw-name">
            {!ear && <PanelBadge item={item} />}
            {node && <Led lamp={lampOf(node, ups)} />}
            <span>{name}</span>
          </span>
          {item.height > 1 || narrow ? <span className="hw-sub">{sub}</span> : <span className="hw-sub inline">{sub}</span>}
          {!!item.id && isServer && live && item.height > 1 && <Nics live={live} ctx={ctx} mgmt={mgmt} drawn={drawn} />}
          {!!item.id && isServer && !(live && item.height > 1) && (
            <span className="hw-net" style={{ ["--ptw" as string]: "10px", ["--pt" as string]: "8px", ["--pnf" as string]: item.height > 1 ? "6px" : "4.5px" }}>
              {hasBmc && !drawn?.has("bmc") && (
                <span className="mgmt-port">
                  <BmcJack ctx={ctx} mgmt={mgmt} num={mgmt.kind} />
                </span>
              )}
              {plugs?.has("nic") && !drawn?.has("nic") && <NetJack ctx={ctx} on={false} num="net" />}
            </span>
          )}
          {!!item.id && node && !portHeavy && !isServer && !(isGear(preset) && preset.faces.front && sockets({ front: preset.faces.front }).some(isNetwork)) && (
            <span className="hw-net" style={{ ["--ptw" as string]: "10px", ["--pt" as string]: "8px", ["--pnf" as string]: item.height > 1 ? "6px" : "4.5px" }}>
              <NetJack ctx={ctx} on={on} num="NET" />
            </span>
          )}
          {isServer && live && item.height > 2 && speed > 0 && <span className="hw-sub">{tr("up to {speed}", { speed: formatSpeed(speed) })}</span>}
        </span>
      )}
      <span className="hw-main">
        <Main look={look} item={item} preset={preset} node={node} live={live} on={on} ups={ups} ctx={ctx} narrow={narrow} mainW={mainW} mainH={mainH} />
      </span>
      {ear > 0 && <span className="hw-ear r" style={{ width: ear }} />}
    </span>
  );
}

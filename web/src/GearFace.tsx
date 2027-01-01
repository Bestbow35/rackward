// Draws one side of a gear model (decision 0117): every socket where it is, in
// lines of blocks, sized to the space. Shapes are our own CSS; no photos. The
// front, the back and board edges all use this.
import { detailButton } from "./detailButton";
import type { CSSProperties } from "react";
import type { PortDTO, Ports } from "./api";
import { describe, portState } from "./Faceplate";
import { partIn, socketFor, socketMap, socketName, type Gear, type GearLibrary, type GearSide, type Parts, type Socket, type SocketBlock } from "./gear";
import { t } from "./i18n";

/** Width of a socket in port widths (an RJ45 jack = 1), and its CSS shape. */
export function shape(type: string): { w: number; cls: string } {
  if (type === "rj45" || type === "console-rj45" || type === "console-rj12") return { w: 1, cls: "rj" };
  if (/^q?sfp/.test(type)) return { w: type.startsWith("qsfp") ? 1.6 : 1.3, cls: "sfp" };
  if (type === "lc") return { w: 1, cls: "lc" };
  if (type === "usb-a" || type === "usb-b" || type === "ps2") return { w: 0.9, cls: "usb" };
  if (type === "usb-c" || type === "usb-micro" || type === "console-usb" || type === "audio") return { w: 0.7, cls: "tiny-c" };
  if (type === "card") return { w: 1, cls: "slit" };
  if (type === "c8" || type === "dc") return { w: 1, cls: "dc" };
  if (type === "c14" || type === "c20" || type === "cord") return { w: 1.8, cls: "inlet" };
  if (/^(nema|c13|c19|schuko|bs1363)/.test(type)) return { w: 1.6, cls: "outlet" };
  return { w: 1.4, cls: "wide" }; // video, serial, SAS
}

const blockWidth = (b: SocketBlock) => (b.ports.length === 0 ? 2.4 : b.cols * Math.max(...b.ports.map((p) => shape(p.type).w)) + (b.cluster ? Math.floor((b.cols - 1) / b.cluster) * 0.3 : 0));

/** Rows of sockets on a side, all its lines together. */
export const sideRows = (side: GearSide) => Math.max(1, side.lines.reduce((n, l) => n + Math.max(1, ...l.map((b) => b.rows)), 0));

/** Widest bank, in units of one copper socket. */
export const sideWidth = (side: GearSide) => Math.max(1, ...side.lines.map((l) => l.reduce((n, b) => n + blockWidth(b) + (b.gap ?? 0) + 0.5, 0)));

/** Port size in px so the widest line and all rows fit. */
export function fitSide(side: GearSide, w: number, h: number): { ptw: number; pt: number; label: number } {
  const wide = sideWidth(side);
  const rows = sideRows(side);
  const frames = side.lines.filter((l) => l.some((b) => b.slot)).length * 6; // the border around a slot
  // Numbers as on the other fronts (sizeVars in RackFace.tsx), left out where three rows share one unit.
  const label = rows > 2 && h / rows < 14 ? 0 : Math.min(8, Math.max(4, Math.round(h / rows / 4.2)));
  const ptw = Math.min(30, Math.max(3, Math.min(w / wide - 1, ((h - 2 - frames) / rows - label - 2) * 1.25)));
  return { ptw, pt: Math.max(3, ptw * 0.8), label };
}

export interface GearFaceProps {
  gear: Gear;
  side: GearSide;
  lib: GearLibrary;
  parts?: Parts;
  itemId: number;
  w: number;
  h: number;
  live?: Ports;
  /** Saved port (a socket key, a live port's name or "nic") → cable color. */
  plugs?: Map<string, string>;
  selected?: string;
  onPort?: (key: string, iface?: string) => void;
}

export function GearFace(p: GearFaceProps) {
  const { ptw, pt, label } = fitSide(p.side, p.w, p.h);
  const tiny = ptw < 9 || pt < 7;
  const { portAt, plugged } = inSockets(p.side, p.live, p.plugs);
  const slotName = (id?: string) => p.gear.slots?.find((s) => s.id === id)?.name;
  return (
    <span className={`gf ${tiny ? "tiny" : ""} ${label === 0 ? "bare" : ""}`} style={{ ["--ptw" as string]: `${ptw}px`, ["--pt" as string]: `${pt}px`, ["--pnf" as string]: `${label}px` }}>
      {p.side.lines.map((line, i) => (
        <span key={i} className="gf-line">
          {line.map((b, j) => (
            <span
              key={j}
              className={`gf-block ${b.slot ? "slot" : ""} ${b.ports.length === 0 ? "empty" : ""}`}
              style={{ marginLeft: b.gap ? ptw * b.gap : undefined, gridTemplateColumns: b.ports.length ? columns(b, ptw) : undefined }}
              title={b.slot && b.ports.length === 0 ? `${slotName(b.slot)} · ${p.lib.partById.get(partIn(p.gear, b.slot, p.parts))?.name ?? t("empty")}` : undefined}
            >
              {b.ports.map((s) => (
                <Hole key={s.key} s={s} b={b} p={p} live={portAt(s.key)} plugged={plugged.get(s.key) ?? []} name={socketName(s, slotName(b.slot))} />
              ))}
            </span>
          ))}
        </span>
      ))}
    </span>
  );
}

/** The live port and the cables in each socket of a side. */
export function inSockets(side: GearSide, live: Ports | undefined, plugs: Map<string, string> | undefined) {
  const names = socketMap(live).port;
  const portAt = (key: string) => live?.ports.find((x) => x.name === names.get(key));
  // Cables are saved with a socket's key or its live port's name; an old one may have the other.
  const plugged = new Map<string, string[]>();
  for (const k of plugs?.keys() ?? []) {
    const at = socketFor(k, { front: side }, live);
    if (at) plugged.set(at, [...(plugged.get(at) ?? []), k]);
  }
  return { portAt, plugged };
}

/** What pointing at a socket tells. */
export const socketTitle = (s: Socket, name: string, live?: PortDTO) =>
  live ? `${name}\n${describe({ slot: 0, number: 0, row: 0, col: 0, label: s.label, kind: s.type, name: live.name, interface: live.name }, live)}` : name;

function columns(b: SocketBlock, ptw: number): string {
  const w = Math.max(...b.ports.map((s) => shape(s.type).w)) * ptw;
  return Array.from({ length: b.cols }, (_, c) => (b.cluster && c > 0 && c % b.cluster === 0 ? `${ptw * 0.3}px ${w}px` : `${w}px`)).join(" ");
}

function Hole({ s, b, p, live, plugged, name }: { s: Socket; b: SocketBlock; p: GearFaceProps; live?: PortDTO; plugged: string[]; name: string }) {
  const key = live?.name ?? s.key; // a cable is saved with the live port's name when there is one
  const color = plugged.length ? p.plugs?.get(plugged[0]!) : live?.oper_up ? "#5d6b80" : undefined;
  const { cls, w } = shape(s.type);
  const flip = b.rows > 1 && b.rows <= 3 && s.row === b.rows - 1; // in a tall column every number is above its socket
  const at: CSSProperties = { gridRow: s.row + 1, gridColumn: s.col + 1 + (b.cluster ? Math.floor(s.col / b.cluster) : 0) };
  return (
    <span className={`gf-hole ${flip ? "below" : ""}`} style={at}>
      <small>{s.label}</small>
      <i
        className={`pt ${cls} ${flip ? "flip" : ""} ${live ? `st-${portState(live)}` : ""} ${color ? "plugged" : ""} ${p.selected === key ? "sel" : ""} ${p.onPort ? "click" : ""}`}
        style={{ width: `calc(var(--ptw) * ${w})`, ...(color ? ({ "--cc": color } as CSSProperties) : {}) }}
        data-pk={p.itemId ? `${p.itemId}:${key}` : undefined}
        {...(!p.itemId && live && p.onPort ? detailButton(name, p.selected === key) : {})}
        title={socketTitle(s, name, live)}
        onClick={
          p.onPort &&
          ((e) => {
            e.stopPropagation();
            p.onPort!(key, live?.name);
          })
        }
      >
        {(cls === "rj" || cls === "sfp") && <b className="lk" />}
        {color && <u />}
        {!!p.itemId && plugged.filter((k) => k !== key).map((k) => (
          <s key={k} data-pk={`${p.itemId}:${k}`} />
        ))}
      </i>
    </span>
  );
}

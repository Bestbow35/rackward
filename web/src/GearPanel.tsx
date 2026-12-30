// Draws the front of a model as it really looks (decision 0195): the panel in
// its gear file, in millimetres, with a fitted module's plate beside it. The
// metal and the print are one SVG; every socket is an element over it, for
// clicks, cables and live status. Our own shapes; no photos and no logos.
import { memo, type CSSProperties } from "react";
import type { PortDTO, Ports } from "./api";
import { drawsPoE, ledOffset, portState } from "./Faceplate";
import { inSockets, socketTitle } from "./GearFace";
import { partIn, socketName, withParts, type Gear, type GearLibrary, type GearPart, type Panel, type PanelMark, type PanelSockets, type Parts, type Socket } from "./gear";

type XY = [number, number];
interface Plate {
  panel: Panel;
  x: number; // mm from the left of the drawing
  w: number;
  h: number;
  slot?: string;
}

/** Where each socket of a frame is: its cell, in mm from the plate's corner, and the way its latch looks. */
export function cells(g: PanelSockets): { key: string; x: number; y: number; w: number; h: number; turn: "left" | "right" | "up" | "" }[] {
  const cols = g.cols || 1;
  const w = g.size[0] / cols;
  const h = g.size[1] / Math.ceil(g.of.length / cols);
  return g.of.map((key, i) => {
    const c = i % cols;
    return { key, x: g.at[0] + c * w, y: g.at[1] + Math.floor(i / cols) * h, w, h, turn: g.turn === "out" || g.turn === "in" ? ((c === 0) === (g.turn === "out") ? "left" : "right") : (g.turn ?? "") };
  });
}

/** A module whose front nobody drew: its sockets in a column or two on a plain plate. */
export function plainPanel(p: GearPart, like: Panel): Panel | undefined {
  const [w, , h] = p.mm ?? [];
  if (!w || !h || !p.block?.ports.length) return undefined;
  const left = 11.3;
  const pitch = Math.min(15, (h - 30) / p.block.rows);
  const x0 = left + (w - left - p.block.cols * 26) / 2;
  const sockets = p.block.ports.map((s): PanelSockets => {
    const at: XY = [x0 + s.col * 26 + 6, 18 + s.row * pitch];
    return { of: [s.key], at, size: [s.type === "rj45" ? 13.5 : 10.5, pitch], turn: "left", num: [[at[0] - 3.5, at[1] + pitch / 2]] };
  });
  return { color: like.color, radius: like.radius, left, sockets, marks: [{ draw: "text", at: [left + (w - left) / 2, h - 6], text: p.name.split(/[ ,(]/)[0]!, size: [0, 3.4], bold: true }] };
}

/** The plates of a model with these parts, left to right; nothing when it has no drawn panel. */
export function platesOf(g: Gear, parts: Parts | undefined, lib: GearLibrary): Plate[] {
  if (!g.panel || !g.mm) return [];
  const out: Plate[] = [{ panel: g.panel, x: 0, w: g.mm[0], h: g.mm[2] }];
  let x = g.mm[0];
  for (const s of g.slots ?? []) {
    const part = lib.partById.get(partIn(g, s.id, parts));
    const panel = part && (part.panel ?? plainPanel(part, g.panel));
    if (!panel || !part.mm) continue;
    out.push({ panel, x, w: part.mm[0], h: part.mm[2], slot: s.id });
    x += part.mm[0];
  }
  return out;
}

/** The size of all plates together, mm. */
export const platesSize = (plates: Plate[]): XY => [plates.reduce((n, p) => n + p.w, 0), Math.max(...plates.map((p) => p.h))];

export function GearPanel(p: {
  gear: Gear;
  lib: GearLibrary;
  parts?: Parts;
  itemId: number;
  /** The room there is, px: the panel keeps its proportions in it. */
  w: number;
  h: number;
  live?: Ports;
  plugs?: Map<string, string>;
  selected?: string;
  onPort?: (key: string, iface?: string) => void;
  /** Every port can be reached with the keyboard, as on the device page. */
  keys?: boolean;
  /** On the map: only these marks of each plate, and no lamps or printed numbers (panelLabels.ts). */
  plain?: PanelMark[][];
}) {
  const plates = platesOf(p.gear, p.parts, p.lib);
  const side = withParts(p.gear, p.parts, p.lib).front;
  if (!plates.length || !side) return null;
  const [mw, mh] = platesSize(plates);
  const k = Math.min(p.w / mw, p.h / mh);
  const { portAt, plugged } = inSockets(side, p.live, p.plugs);
  const sockets = new Map(side.lines.flat().flatMap((b) => b.ports.map((s) => [s.key, s] as const)));
  return (
    <span className="gp" style={{ width: mw * k, height: mh * k, ["--mm" as string]: `${k}px` }}>
      {plates.map((pl, i) => (
        <span key={i} className="gp-plate" style={{ left: pl.x * k, width: pl.w * k, height: pl.h * k }}>
          <PanelArt panel={pl.panel} w={pl.w} h={pl.h} sockets={sockets} slot={pl.slot} plain={p.plain?.[i]} />
          {pl.panel.sockets.flatMap((g) =>
            cells(g).map((c, n) => {
              const key = pl.slot ? `${pl.slot}.${c.key}` : c.key;
              const s = sockets.get(key);
              if (!s) return null;
              const name = socketName(s, p.gear.slots?.find((x) => x.id === pl.slot)?.name);
              const lamp = p.plain ? undefined : g.lamps?.[n];
              const live = portAt(key);
              return (
                <Hole key={key} s={s} name={name} box={c} k={k} itemId={p.itemId} live={live} plugged={plugged.get(key) ?? []} plugs={p.plugs} selected={p.selected} onPort={p.onPort} keys={p.keys}>
                  {lamp && live?.oper_up && <LampOn at={[lamp[0] - c.x, lamp[1] - c.y]} shape={pl.panel.lamp} />}
                </Hole>
              );
            }),
          )}
        </span>
      ))}
    </span>
  );
}

const LAMP: Record<string, XY> = { round: [2.4, 2.4], bar: [1.1, 2.4], arrow: [2, 2], dome: [3.4, 3.4] };

function LampOn({ at, shape = "round" }: { at: XY; shape?: string }) {
  const [w, h] = LAMP[shape]!;
  const mm = (n: number) => `calc(${n.toFixed(2)} * var(--mm))`;
  return <b className={`gp-lamp ${shape}`} style={{ left: mm(at[0] - w / 2), top: mm(at[1] - h / 2), width: mm(w), height: mm(h) }} />;
}

function Hole({ s, name, box, k, itemId, live, plugged, plugs, selected, onPort, keys, children }: {
  s: Socket;
  name: string;
  box: { x: number; y: number; w: number; h: number; turn: string };
  k: number;
  itemId: number;
  live?: PortDTO;
  plugged: string[];
  plugs?: Map<string, string>;
  selected?: string;
  onPort?: (key: string, iface?: string) => void;
  keys?: boolean;
  children?: React.ReactNode;
}) {
  const key = live?.name ?? s.key; // a cable is saved with the live port's name when there is one
  const color = plugged.length ? plugs?.get(plugged[0]!) : undefined;
  const cage = /^q?sfp/.test(s.type);
  const jack = cage || s.type === "rj45" || s.type.startsWith("console-rj");
  const title = socketTitle(s, name, live);
  const lit = !!live?.oper_up;
  // On the device page a socket without a network port in it can't be chosen.
  const pick = onPort && (!keys || live) ? () => onPort(key, live?.name) : undefined;
  const style: CSSProperties = { left: box.x * k, top: box.y * k, width: box.w * k, height: box.h * k, ...ledOffset(key), ...(color ? { ["--cc" as string]: color } : {}) };
  return (
    <i
      className={`pt gp-hole ${cage ? "cage" : ""} t-${box.turn || "down"} ${live ? `st-${portState(live)}` : ""} ${lit && (live.speed_mbps ?? 0) >= 10000 ? "fast" : ""} ${selected === key ? "sel" : ""} ${pick ? "click" : ""}`}
      style={style}
      data-pk={`${itemId}:${key}`}
      title={title}
      {...(keys && pick ? { role: "button", tabIndex: 0, "aria-label": title, "aria-pressed": selected === key, onKeyDown: (e: React.KeyboardEvent) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), pick()) } : {})}
      onClick={
        pick &&
        ((e) => {
          e.stopPropagation();
          pick();
        })
      }
    >
      {jack && (color || (lit && !plugs)) && <u />}
      {children ?? (lit && jack && <b className="gp-lamp in" />)}
      {drawsPoE(live) && <b className="gp-lamp poe" />}
      {plugged.filter((x) => x !== key).map((x) => (
        <s key={x} data-pk={`${itemId}:${x}`} />
      ))}
    </i>
  );
}

// --- the metal and the print ---

/** A panel light print goes on. */
export const dark = (hex: string) => parseInt(hex.slice(1, 3), 16) * 0.3 + parseInt(hex.slice(3, 5), 16) * 0.59 + parseInt(hex.slice(5, 7), 16) * 0.11 < 110;

const PanelArt = memo(function PanelArt({ panel, w, h, sockets, slot, plain }: { panel: Panel; w: number; h: number; sockets: Map<string, Socket>; slot?: string; plain?: PanelMark[] }) {
  const black = dark(panel.color);
  const ink = black ? "#d3d5d8" : "#262725";
  const left = panel.left ?? 0;
  const r = panel.radius ?? 2;
  const socket = (key: string) => sockets.get(slot ? `${slot}.${key}` : key);
  return (
    <svg className="gp-art" viewBox={`0 0 ${w} ${h}`} aria-hidden="true" style={{ color: ink }}>
      {left > 0 && <rect className="gp-body" x={-0.5} y={3} width={left + 3} height={h - 7} fill={panel.color} />}
      <rect x={left + 0.25} y={0.25} width={w - left - 0.5} height={h - 0.5} rx={r} fill={panel.color} stroke={black ? "#111214" : "#7f817a"} strokeWidth={0.5} />
      <rect x={left + 0.9} y={0.9} width={w - left - 1.8} height={h - 1.8} rx={Math.max(0, r - 0.6)} fill="none" stroke="#fff" strokeOpacity={black ? 0.12 : 0.4} strokeWidth={0.4} />
      {(plain ?? panel.marks)?.map((m, i) => <Mark key={i} m={m} panel={panel} ink={ink} plain={!!plain} />)}
      {panel.sockets.map((g, i) => (
        <Frame key={i} g={g} panel={panel} ink={ink} socket={socket} plain={!!plain} />
      ))}
    </svg>
  );
});

function Frame({ g, panel, ink, socket, plain }: { g: PanelSockets; panel: Panel; ink: string; socket: (key: string) => Socket | undefined; plain: boolean }) {
  const type = socket(g.of[0]!)?.type ?? "rj45";
  const [x, y] = g.at;
  const [w, h] = g.size;
  const cage = /^q?sfp/.test(type);
  const [lw, lh] = LAMP[panel.lamp ?? "round"]!;
  return (
    <>
      {!plain && g.lamps?.map(([lx, ly], i) =>
        panel.lamp === "arrow" ? (
          <path key={i} d={arrow(lx, ly, g, i)} fill="#666861" />
        ) : (
          <rect key={i} x={lx - lw / 2} y={ly - lh / 2} width={lw} height={lh} rx={panel.lamp === "bar" ? 0.2 : lw / 2} fill={dark(panel.color) ? "#4a4c50" : "#777970"} stroke={dark(panel.color) ? "#1a1b1d" : "#54564f"} strokeWidth={0.2} />
        ),
      )}
      {!plain && g.num?.map((at, i) => {
        const s = socket(g.of[i]!);
        return s ? <Print key={i} m={{ draw: "text", at, text: s.label, size: [0, 2.7] }} ink={ink} /> : null;
      })}
      {g.bare ? null : plain && type === "dc" ? (
        <Block x={x} y={y} w={w} h={h} poles={2} color={g.color} />
      ) : plain && (type === "card" || type === "console-usb") ? (
        <Outline x={x} y={y} w={w} h={h} />
      ) : type === "dc" ? (
        <Terminal x={x} y={y} w={w} h={h} poles={2} color={g.color} />
      ) : type === "card" ? (
        <Latch x={x} y={y} w={w} h={h} color={panel.color} />
      ) : type === "console-usb" ? (
        <Cover m={{ draw: "cover", at: g.at, size: g.size, points: [[w > h * 1.4 ? x + w * 0.24 : x + w / 2, y + h / 2]] }} color={panel.color} />
      ) : (
        <g opacity={plain && type.startsWith("console") ? 0.45 : undefined}>
          <rect x={x} y={y} width={w} height={h} rx={0.4} fill="#101113" />
          <rect x={x + 0.35} y={y + 0.35} width={w - 0.7} height={h - 0.7} rx={0.3} fill={g.color ?? (cage ? "#8b8579" : "#b3ada2")} stroke="#e3ded5" strokeWidth={0.25} />
          {cells(g).map(({ key, ...c }) => (cage ? <Cage key={key} {...c} /> : <Jack key={key} {...c} />))}
        </g>
      )}
    </>
  );
}

/** A lit triangle points at the jack it belongs to. */
const arrow = (x: number, y: number, g: PanelSockets, i: number) => ((g.cols || 1) > 1 && i % 2 === 1 ? `M${x - 1} ${y - 1.1} V${y + 1.1} L${x + 1} ${y} Z` : `M${x + 1} ${y - 1.1} V${y + 1.1} L${x - 1} ${y} Z`);

/** An RJ45 opening, its latch to the left, right or down, the contacts opposite. Drawn for a latch to the left. */
function Jack({ x, y, w, h, turn }: { x: number; y: number; w: number; h: number; turn: string }) {
  const [a, b] = turn ? [w, h] : [h, w]; // along the latch, across it
  const o = Math.min(b * 0.84, 12.4); // the opening
  const t = (b - o) / 2;
  const d = `M${a * 0.24} ${t} H${a * 0.86} V${b - t} H${a * 0.24} V${b - t - o * 0.2} H${a * 0.13} V${b - t - o * 0.34} H${a * 0.055} V${t + o * 0.34} H${a * 0.13} V${t + o * 0.2} H${a * 0.24} Z`;
  const move = turn === "right" ? `translate(${x + w} ${y}) scale(-1 1)` : turn === "left" ? `translate(${x} ${y})` : turn === "up" ? `translate(${x + w} ${y}) rotate(90)` : `translate(${x} ${y + h}) rotate(-90)`;
  return (
    <g transform={move}>
      <path d={d} fill="#0b0c0e" stroke="#3b3833" strokeWidth={0.2} />
      <path d={`M${a * 0.24} ${t} H${a * 0.6} V${t + 1} H${a * 0.24} Z`} fill="#24262a" />
      {Array.from({ length: 8 }, (_, i) => (
        <rect key={i} x={a * 0.62} y={t + o * (0.13 + i * 0.1)} width={a * 0.2} height={o * 0.045} fill="#8a7444" opacity={0.6} />
      ))}
    </g>
  );
}

/** An empty SFP cage, on its side, with the latch of the cage beside it. */
function Cage({ x, y, w, h, turn }: { x: number; y: number; w: number; h: number; turn: string }) {
  const tab = turn === "left" ? x - w * 0.09 : x + w * 0.88;
  return (
    <g>
      <rect x={x + 0.8} y={y + 0.8} width={w - 1.6} height={h - 1.6} rx={0.3} fill="#121315" stroke="#4a463f" strokeWidth={0.25} />
      <rect x={x + w * 0.2} y={y + h * 0.16} width={w * 0.5} height={h * 0.68} fill="#1f2124" />
      {[0.26, 0.42, 0.58, 0.74].map((f) => (
        <rect key={f} x={x + w * 0.26} y={y + h * f - 0.2} width={w * 0.3} height={0.4} fill="#4d4a40" />
      ))}
      {turn !== "up" && <rect x={tab} y={y + h * 0.36} width={w * 0.21} height={h * 0.3} rx={0.3} fill="#17181a" stroke="#54524c" strokeWidth={0.2} />}
    </g>
  );
}

function Screw({ x, y, d, black }: { x: number; y: number; d: number; black?: boolean }) {
  const r = d / 2;
  return (
    <g>
      <circle cx={x} cy={y} r={r} fill={black ? "#1b1c1e" : "#c9ced2"} stroke={black ? "#000" : "#6e7378"} strokeWidth={d * 0.07} />
      <circle cx={x - r * 0.2} cy={y - r * 0.25} r={r * 0.55} fill="#fff" opacity={black ? 0.08 : 0.4} />
      <path d={`M${x - r * 0.55} ${y - r * 0.3} L${x + r * 0.55} ${y + r * 0.3} M${x + r * 0.3} ${y - r * 0.55} L${x - r * 0.3} ${y + r * 0.55}`} stroke={black ? "#55585c" : "#4c5156"} strokeWidth={d * 0.13} strokeLinecap="round" />
    </g>
  );
}

/** A plug-in screw terminal: a screw at each end and one for every wire in the wider middle. */
function Terminal({ x, y, w, h, poles, color }: { x: number; y: number; w: number; h: number; poles: number; color?: string }) {
  const few = poles <= 2;
  const end = few ? h * 0.24 : Math.min(w * 0.85, h * 0.14);
  const mid = h - 2 * end;
  const step = mid / poles;
  const cx = x + w / 2;
  const sr = Math.min(w * 0.17, step * 0.4, 1.7);
  const slot = (sx: number, sy: number, r: number, turn: number) => <path d={`M${sx - r * 0.75 * Math.cos(turn)} ${sy - r * 0.75 * Math.sin(turn)} L${sx + r * 0.75 * Math.cos(turn)} ${sy + r * 0.75 * Math.sin(turn)}`} stroke="#33363a" strokeWidth={r * 0.38} />;
  return (
    <g>
      <rect x={x + w * 0.16} y={y} width={w * 0.68} height={h} rx={0.6} fill="#1a1b1d" stroke="#050506" strokeWidth={0.3} />
      <rect x={x} y={y + end} width={w} height={mid} rx={0.5} fill="#222427" stroke="#08090a" strokeWidth={0.3} />
      <rect x={x + w * 0.06} y={y + end + 0.4} width={w * 0.1} height={mid - 0.8} fill="#34373b" />
      {[y + end / 2, y + h - end / 2].map((sy, i) => (
        <g key={i}>
          <circle cx={cx} cy={sy} r={Math.min(end * 0.34, w * 0.2)} fill="#54585d" stroke="#0c0d0e" strokeWidth={0.3} />
          {slot(cx, sy, Math.min(end * 0.34, w * 0.2), 0.9)}
        </g>
      ))}
      {Array.from({ length: poles * (few && h > 20 && color ? 2 : 1) }, (_, i, n = poles * (few && h > 20 && color ? 2 : 1)) => {
        const sy = y + end + (mid * (i + 0.5)) / n;
        if (color) {
          return (
            <g key={i}>
              <rect x={x + w * 0.52} y={sy - (mid / n) * 0.36} width={w * 0.36} height={(mid / n) * 0.72} rx={0.3} fill={color} stroke="#7a4208" strokeWidth={0.2} />
              <circle cx={x + w * 0.3} cy={sy} r={Math.min(w * 0.13, (mid / n) * 0.33)} fill="#050506" />
            </g>
          );
        }
        return (
          <g key={i}>
            <circle cx={cx} cy={sy} r={sr} fill="#c6cacd" stroke="#0c0d0e" strokeWidth={0.3} />
            {slot(cx, sy, sr, 0.4 + i * 0.9)}
          </g>
        );
      })}
    </g>
  );
}

/** A terminal on the map: its shape and how many wires it takes, no screws. */
function Block({ x, y, w, h, poles, color }: { x: number; y: number; w: number; h: number; poles: number; color?: string }) {
  const n = color && poles <= 2 && h > 20 ? poles * 2 : poles;
  const end = Math.min(w * 0.8, h * (poles <= 2 ? 0.22 : 0.14));
  const step = (h - 2 * end) / n;
  return (
    <g>
      <path d={`M${x + w * 0.16} ${y} h${w * 0.68} v${h} h${-w * 0.68} Z M${x} ${y + end} h${w} v${h - 2 * end} h${-w} Z`} fill="#3a3d41" />
      {Array.from({ length: n }, (_, i) => {
        const cy = y + end + step * (i + 0.5);
        return color ? <rect key={i} x={x + w * 0.5} y={cy - step * 0.36} width={w * 0.38} height={step * 0.72} fill={color} /> : <circle key={i} cx={x + w / 2} cy={cy} r={Math.min(w * 0.15, step * 0.32)} fill="#8d9298" />;
      })}
    </g>
  );
}

/** A cover on the map: just where it is. */
function Outline({ x, y, w, h }: { x: number; y: number; w: number; h: number }) {
  return <rect x={x + 0.3} y={y + 0.3} width={w - 0.6} height={h - 0.6} rx={Math.min(1.8, w * 0.2)} fill="#808080" fillOpacity={0.12} stroke="#808080" strokeOpacity={0.6} strokeWidth={0.5} />;
}

/** The screwed latch over a memory card. */
function Latch({ x, y, w, h, color }: { x: number; y: number; w: number; h: number; color: string }) {
  const s = Math.min(w * 0.72, 6.6);
  return (
    <g>
      <rect x={x} y={y} width={w} height={h} rx={w * 0.2} fill="#000" fillOpacity={0.28} />
      <rect x={x + w * 0.1} y={y + 0.8} width={w * 0.8} height={h - 1.6} rx={w * 0.18} fill={color} stroke="#5b5d57" strokeWidth={0.3} />
      <rect x={x + w * 0.02} y={y + h * 0.76} width={w * 0.96} height={h * 0.24} rx={1} fill={color} stroke="#5b5d57" strokeWidth={0.35} />
      <rect x={x + w * 0.2} y={y + h * 0.78} width={w * 0.6} height={h * 0.2} rx={0.8} fill="#3c3d3b" />
      <rect x={x + w * 0.22} y={y + h * 0.89} width={w * 0.56} height={h * 0.07} rx={0.5} fill="#b9bdbf" />
      <Screw x={x + w * 0.44} y={y + s * 0.62} d={s} />
    </g>
  );
}

function Cover({ m, color }: { m: PanelMark; color: string }) {
  const [x, y] = m.at!;
  const [w, h] = m.size!;
  const d = Math.min(6, Math.min(w, h) * 0.55);
  return (
    <g>
      <rect x={x + 0.3} y={y + 0.5} width={w} height={h} rx={1.8} fill="#000" opacity={0.3} />
      <rect x={x} y={y} width={w} height={h} rx={1.8} fill={color} stroke="#6b6d66" strokeWidth={0.3} />
      <rect x={x + 0.5} y={y + 0.5} width={w - 1} height={h - 1} rx={1.4} fill="#fff" opacity={0.1} />
      {m.points?.map(([sx, sy], i) => <Screw key={i} x={sx} y={sy} d={d} />)}
    </g>
  );
}

function Print({ m, ink }: { m: PanelMark; ink: string }) {
  const [x, y] = m.at!;
  const [w, size] = m.size ?? [0, 2.4];
  return (
    <text
      x={x}
      y={y}
      fontSize={size}
      fill={m.color ?? ink}
      opacity={m.dim ? 0.5 : undefined}
      fontWeight={m.bold ? 700 : 500}
      fontStyle={m.italic ? "italic" : undefined}
      textAnchor={m.from ?? "middle"}
      dominantBaseline="central"
      transform={m.turn ? `rotate(${m.turn} ${x} ${y})` : undefined}
      {...(w ? { textLength: w, lengthAdjust: "spacingAndGlyphs" as const } : {})}
    >
      {m.text}
    </text>
  );
}

function Mark({ m, panel, ink, plain }: { m: PanelMark; panel: Panel; ink: string; plain: boolean }) {
  if (m.draw === "text") return <Print m={m} ink={ink} />;
  if (m.draw === "line") return <path d={m.path} fill="none" stroke={ink} strokeWidth={0.32} strokeLinejoin="round" />;
  const [x, y] = m.at!;
  const [w, h] = m.size ?? [2.4, 2.4];
  const r = w / 2;
  const black = dark(panel.color);
  if (plain && m.draw === "cover") return <Outline x={x} y={y} w={w} h={h} />;
  if (plain && m.draw === "terminal") return <Block x={x} y={y} w={w} h={h} poles={m.poles || 6} color={m.color} />;
  switch (m.draw) {
    case "led": // we don't read what these say, so they are never lit
    case "lamp": {
      const at = m.draw === "led" ? { x: x - r, y: y - r, rx: r } : { x, y, rx: 0.3 };
      return <rect {...at} width={w} height={h} fill={black ? "#4a4c50" : "#777970"} stroke={black ? "#17181a" : "#54564f"} strokeWidth={0.25} />;
    }
    case "hole":
      return <circle cx={x} cy={y} r={r} fill="#0b0c0d" stroke={black ? "#55585c" : "#6b6d66"} strokeWidth={0.25} />;
    case "button":
      return <circle cx={x} cy={y} r={r} fill="#3a2f33" stroke="#17181a" strokeWidth={0.4} />;
    case "screw":
    case "knob":
      return (
        <g>
          {m.draw === "knob" && <circle cx={x} cy={y} r={r * 1.08} fill="#8f959a" stroke="#4c5156" strokeWidth={0.5} strokeDasharray="0.5 0.35" />}
          <Screw x={x} y={y} d={m.draw === "knob" ? w * 0.84 : w} />
        </g>
      );
    case "bolt":
      return <Screw x={x} y={y} d={w} black />;
    case "cap":
      return (
        <g>
          <circle cx={x} cy={y} r={r} fill="#cbb98a" />
          <circle cx={x} cy={y} r={r * 0.88} fill="#f3f3f0" stroke="#bdbdb6" strokeWidth={0.4} />
          <circle cx={x} cy={y} r={r * 0.5} fill="#fff" stroke="#d3d3cd" strokeWidth={0.4} />
        </g>
      );
    case "disc":
      return <circle cx={x} cy={y} r={r} fill={ink} />;
    case "cover":
      return <Cover m={m} color={panel.color} />;
    case "terminal":
      return <Terminal x={x} y={y} w={w} h={h} poles={m.poles || 6} color={m.color} />;
    case "plate":
    case "strip":
      return (
        <g>
          <rect x={x} y={y} width={w} height={h} rx={m.draw === "plate" ? 1.2 : 0.4} fill={m.draw === "plate" ? "#b9bec2" : "#141517"} stroke={m.draw === "plate" ? "#787d81" : "#08090a"} strokeWidth={0.3} />
          {m.points?.map(([sx, sy], i) => <Screw key={i} x={sx} y={sy} d={Math.min(w, h) * 0.72} />)}
        </g>
      );
    case "slot":
      return <rect x={x} y={y} width={w} height={h} rx={1} fill="#1b1c1e" stroke="#0b0c0d" strokeWidth={0.4} />;
    case "badge":
      return <rect x={x} y={y} width={w} height={h} rx={0.8} fill="#2b2c2b" />;
    case "warn":
    case "hot": {
      const hot = m.draw === "hot";
      return (
        <g>
          <path d={`M${x} ${y - r * 0.9} L${x + r} ${y + r * 0.85} H${x - r} Z`} fill={hot ? "#f2b705" : "none"} stroke={hot ? "#f2b705" : ink} strokeWidth={0.35} strokeLinejoin="round" opacity={black && !hot ? 0.55 : 1} />
          <path d={`M${x} ${y - r * 0.3} V${y + r * 0.35} M${x} ${y + r * 0.52} V${y + r * 0.62}`} stroke={hot ? "#26272a" : ink} strokeWidth={0.4} opacity={black && !hot ? 0.55 : 1} />
        </g>
      );
    }
    case "earth":
      return (
        <g fill="none" stroke={ink} strokeWidth={0.32}>
          <circle cx={x} cy={y} r={r} />
          <path d={`M${x} ${y - r * 0.65} V${y} M${x - r * 0.65} ${y} H${x + r * 0.65} M${x - r * 0.42} ${y + r * 0.28} H${x + r * 0.42} M${x - r * 0.2} ${y + r * 0.55} H${x + r * 0.2}`} />
        </g>
      );
    case "chassis":
      return <path d={`M${x} ${y - r} V${y} M${x - r * 0.9} ${y} H${x + r * 0.9} M${x - r * 0.9} ${y} l${-r * 0.4} ${r * 0.7} M${x} ${y} l${-r * 0.4} ${r * 0.7} M${x + r * 0.9} ${y} l${-r * 0.4} ${r * 0.7}`} fill="none" stroke={ink} strokeWidth={0.32} />;
    case "usb":
      return (
        <g fill="none" stroke={black ? ink : "#6b6d66"} strokeWidth={h * 0.055} strokeLinecap="round" strokeLinejoin="round">
          <path d={`M${x} ${y + h * 0.36} V${y - h * 0.42} M${x} ${y + h * 0.22} L${x - w * 0.2} ${y + h * 0.04} V${y - h * 0.1} M${x} ${y + h * 0.08} L${x + w * 0.2} ${y - h * 0.08} V${y - h * 0.2} M${x - w * 0.08} ${y - h * 0.3} L${x} ${y - h * 0.44} L${x + w * 0.08} ${y - h * 0.3}`} />
          <circle cx={x} cy={y + h * 0.41} r={h * 0.05} />
        </g>
      );
  }
  return null;
}

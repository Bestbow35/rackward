// A router or switch on the map as the hardware it is (decision 0120): its real
// front with every socket in its place, wide enough to see them, and where a
// cable goes into each. FrontView.tsx draws it.
import type { Block, Ports } from "./api";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import { cage, describe, drawsPoE, flipped, panelRows } from "./Faceplate";
import { NODE_W } from "./layout";
import { frontLook } from "./looks";
import { panelBlocks } from "./PortPanel";
import type { PanelMark } from "./gear";
import type { Face, Lane } from "./panelFront";
import type { Label } from "./panelLabels";
import type { Box } from "./snap";

export interface FrontPort {
  x: number; // from the card's left and the front's top
  y: number;
  w: number;
  h: number;
  sfp: boolean;
  flip: boolean; // a lower row: upside down
  under: boolean; // another row is below it
  over: boolean; // and above it
  bypass?: number; // gap past an offset socket on the other line
  num: string;
  name?: string; // its interface
  bond?: string; // the bond it is in
  color?: string; // in use: its cable's
  poe: boolean;
  title: string;
  lanes?: { bottom: Lane; top: Lane }; // of a drawn panel: where its cable runs, from below and from above
}

export interface Front {
  artwork?: import("./faces/compact").CompactFace;
  w: number;
  h: number;
  rack: boolean; // with ears; else a desktop box
  screen: boolean;
  finish: string;
  light: boolean;
  pitch: number;
  ports: FrontPort[];
  up: number;
  /** The model's real front instead (panelFront.ts): its scale, its corner, and the ports with a cable. */
  panel?: { face: Face; k: number; x: number; y: number; cabled: FrontPort[]; labels: Label[]; plain: PanelMark[][] };
}

/** A 19-inch front, about its real shape beside a card's text. */
export const RACK_W = 520;
/** The name above the front. */
export const HEAD_H = 48;
const FRONT_H = 52; // up to two rows of ports; with the name a card is as tall as any other
const EAR = 14;
const PAD = 9;
const SCREEN = 32;
const PITCH = 21; // from port to port, at most
const WIDE = 1.25; // an SFP cage, in ports
const CLUSTER = 0.35;
const APART = 0.7;
const NUM_H = 7;

function short(b: Block, label: string, extra: boolean): string {
  // "Port 1", "Port 2" would all read "Port". Mark extra interfaces so a
  // breakout lane is distinct from a physical socket with the same number.
  if (!extra && b.label && b.ports.length === 1) return b.label.split("/")[0]!.slice(0, 4);
  const number = /^Port (\d{1,4})$/.exec(label)?.[1];
  return number ? (extra && number.length < 4 ? "+" : "") + number : label.slice(0, 4);
}

/** An upright panel (a switch on a DIN rail) laid on its side, so its ports have the room a card gives them: the top at the
 *  left, or the bottom when the ports count up from there (decision 0195). */
function lying(lines: Block[][]): Block[][] {
  const line = lines[0]!;
  const high = Math.max(...line.map((b) => b.rows));
  const across = line.reduce((n, b) => n + b.cols, 0);
  if (lines.length > 1 || high <= 4 || across >= high) return lines;
  const numbered = line.flatMap((b) => b.ports).filter((s) => s.index).sort((a, b) => a.number - b.number);
  const up = line.some((b) => { // in one block, the first number is under the last
    const own = numbered.filter((s) => b.ports.includes(s) && !s.mgmt_only);
    return own.length > 1 && own[0]!.row > own[own.length - 1]!.row;
  });
  let row = 0;
  const ports = line.flatMap((b) => {
    const at = row;
    row += b.cols;
    return b.ports.map((s) => ({ ...s, row: at + s.col, col: up ? high - 1 - s.row : s.row }));
  });
  return [[{ type: "rj45", rows: across, cols: high, ports }]];
}

/** Its front, `width` px wide or as wide as it wants to be; null when nobody knows its ports. */
export function frontOf(data: Ports, width?: number): Front | null {
  const byName = new Map(data.ports.map((p) => [p.name, p]));
  const blocks = panelBlocks(data, byName);
  if (!blocks.length) return null;
  const look = frontLook(data.faceplate?.look);
  let lines = lying(panelRows(blocks));
  // Read a desktop router's single column from left to right on the map.
  // Leave the physical panel untouched for the rack and device views.
  if (data.kind === "router" && look?.desk && lines.length === blocks.length && blocks.every((b) => b.cols === 1)) {
    lines = [blocks.map((b) => ({
      ...b, rows: 1, cols: b.rows,
      ports: b.ports.map((s) => ({ ...s, col: s.row, row: 0 })),
    }))];
  }
  // In ports, from the left.
  const cells = lines.map((line) => {
    let x = 0;
    const at = line.flatMap((b, i) => {
      x += (i > 0 ? APART : 0) + (b.gap ?? 0);
      const step = cage(b.type) ? WIDE : 1;
      const col = (c: number) => c * step + (b.cluster_cols ? Math.floor(c / b.cluster_cols) * CLUSTER : 0);
      const from = x;
      x += col(b.cols - 1) + step;
      return b.ports.map((s) => ({ s, b, x: from + col(s.col), step }));
    });
    return { at, wide: x, rows: Math.max(...line.map((b) => b.rows)) };
  });
  const wide = Math.max(...cells.map((c) => c.wide));
  const rack = look ? !look.desk : wide > 12;
  const w = width ?? (rack ? RACK_W : Math.min(RACK_W, Math.max(NODE_W, Math.ceil(wide * PITCH + 2 * PAD))));
  const screen = !!look?.screen && w > NODE_W;
  const left = (rack ? EAR : 0) + PAD + (screen ? SCREEN : 0);
  const room = w - left - PAD - (rack ? EAR : 0);
  const rows = cells.reduce((n, c) => n + c.rows, 0);
  const between = (lines.length - 1) * 3;
  // Three rows and more leave no room for numbers, and get smaller sockets.
  const low = (FRONT_H - 6 - between) / rows - 2;
  const pitch = Math.min(PITCH, room / wide, rows > 2 ? low / 0.8 + 1.8 : PITCH);
  const air = pitch > 10 ? 1.8 : 1;
  const pw = pitch - air;
  const numbered = pitch >= 11 && rows <= 2;
  const extra = (numbered ? NUM_H : 0) + 2;
  // As tall as its rows leave room for, but no taller than a socket is; one that has to be narrow stands on end.
  const ph = Math.max(5, Math.min(pw * (pitch < 12 ? 1.4 : 0.95), low + 2 - extra));
  const row = ph + extra;
  const high = rows * row + between;
  const h = Math.max(FRONT_H, Math.ceil(high + 10));
  const r = (n: number) => Math.round(n * 10) / 10;
  const align = look?.align ?? "center";
  let y = (h - high) / 2;
  const ports: FrontPort[] = [];
  for (const c of cells) {
    const free = room - c.wide * pitch;
    const x0 = left + (align === "right" ? free : align === "center" || !rack ? free / 2 : 0);
    for (const { s, b, x, step } of c.at) {
      const live = s.interface ? byName.get(s.interface) : undefined;
      const flip = flipped(b, s);
      // A block with fewer rows than its line stands in the middle of it.
      const top = y + (s.row + (c.rows - b.rows) / 2) * row;
      ports.push({
        x: r(x0 + x * pitch + air / 2),
        y: r(top + 1 + (numbered ? NUM_H : 0)), // numbers are above: most cables leave downwards
        w: r(step * pitch - air),
        h: r(ph),
        sfp: cage(s.kind || b.type),
        flip,
        under: s.row < b.rows - 1,
        over: s.row > 0,
        num: numbered ? short(b, s.label, !!s.interface && !!data.faceplate?.extra?.includes(s.interface)) : "",
        name: s.interface,
        bond: live?.bond_parent,
        color: live?.oper_up ? (live.speed_mbps ? speedColor(live.speed_mbps) : UNKNOWN_SPEED) : undefined,
        poe: drawsPoE(live),
        title: describe(s, live),
      });
    }
    y += c.rows * row + 3;
  }
  // Two single-row lines can have different gaps or different numbers of
  // sockets. Only divert a cable if its straight path meets the other line.
  if (rows === 2 && lines.length === 2) {
    for (const p of ports) {
      const x = p.x + p.w / 2;
      const q = ports.find((q) => q.y !== p.y && q.x <= x && x <= q.x + q.w);
      if (!q) continue;
      p.under = q.y > p.y;
      p.over = q.y < p.y;
      p.bypass = x < q.x + q.w / 2 ? q.x - air / 2 : q.x + q.w + air / 2;
    }
  }
  return { w, h, rack, screen, finish: look?.finish ?? "silver", light: look?.light ?? true, pitch: r(pitch), ports, up: ports.filter((p) => p.color).length };
}

/** Where a cable meets a card's edge, and its way from there into the socket, from the card's top left. */
export interface Plug {
  edge: number; // along the top or bottom
  path: { x: number; y: number }[]; // from the edge into the socket
  more?: { x: number; y: number }[][]; // paths from the same edge into the remaining member sockets
  num?: { x: number; y: number; text: string; light: boolean; name: string; tag?: { w: number; h: number; size: number } }; // its number again, where the cable covers it; on a drawn panel in a tag
}

/** The way into the port called names[0], with the others of its bond, from below the card, or from above it, clear of the text (up to `text` px from the left).
 * A name can be a bond's (trunk1): which of its ports a cable is in isn't known then, so it goes to all of them. */
export function plugInto(f: Front, names: string[], from: "top" | "bottom", text: number): Plug | null {
  const [p, ...rest] = new Set(names.flatMap((n) => f.ports.find((x) => x.name === n) ?? f.ports.filter((x) => x.bond === n)));
  if (!p) return null;
  const plug = socketPlug(f, p, from, text);
  if (!rest.length) return plug;
  if (rest.length === 1) {
    const pair = stackedFork(f, p, rest[0]!, from, text);
    if (pair) return pair;
  }

  // Share one exit, then fan out in the margin. Keep each jack's own
  // bypass so a lead to a lower row never ends on the jack above it.
  const join = from === "top" ? HEAD_H - 3 : HEAD_H + f.h - 3;
  const more = rest.map((q) => {
    const { path } = socketPlug(f, q, from, 0);
    return [plug.path[0]!, { x: plug.edge, y: join }, { x: path[0]!.x, y: join }, ...path.slice(1)];
  });
  return { ...plug, more };
}

// Two stacked members can share a Y in the free space beside the column.
// Enter both jacks horizontally, leaving the numbers and other rows clear.
function stackedFork(f: Front, p: FrontPort, q: FrontPort, from: "top" | "bottom", text: number): Plug | null {
  const x = p.x + p.w / 2;
  const a = HEAD_H + p.y + p.h / 2;
  const b = HEAD_H + q.y + q.h / 2;
  const y = (a + b) / 2;
  if (Math.abs(x - q.x - q.w / 2) > 0.1 || Math.abs(a - b) < 8) return null;
  const arm = Math.max(p.w, q.w) / 2 + 3;
  const split = arm + Math.min(9, Math.abs(a - b) / 2);
  const approach = from === "top" ? -1 : 1;
  for (const dir of [-1, 1]) {
    const lane = x + dir * (split + 7);
    if (lane < 8 || lane > f.w - 8) continue;
    const left = Math.min(x, lane) - 3, right = Math.max(x, lane) + 3;
    if (f.ports.some((s) => s !== p && s !== q && s.x < right && s.x + s.w > left)) continue;
    const edge = from === "top" ? Math.max(lane, Math.min(text, f.w - 16)) : lane;
    const stem = [{ x: edge, y: from === "top" ? 0 : HEAD_H + f.h }];
    if (edge !== lane) stem.push({ x: edge, y: HEAD_H - 3 }, { x: lane, y: HEAD_H - 3 });
    // Round the common elbow before splitting into two equal leads.
    for (let i = 0; i <= 4; i++) {
      const angle = i * Math.PI / 8;
      stem.push({ x: lane - dir * 4 * (1 - Math.cos(angle)), y: y + approach * 4 * (1 - Math.sin(angle)) });
    }
    stem.push({ x: x + dir * split, y });
    const lead = (tip: number) => [...stem, { x: x + dir * arm, y: tip }, { x, y: tip }];
    return { edge, path: lead(a), more: [lead(b)] };
  }

  // Between two occupied columns the fork belongs in the margin. Keep
  // the nearer lead inside its column and the other in the adjacent gap.
  const top = from === "top";
  const near = top ? Math.min(a, b) : Math.max(a, b);
  const gap = (p.bypass ?? q.bypass) ?? x + f.pitch * (p.sfp ? WIDE : 1) / 2;
  const inner = x - Math.sign(gap - x) * Math.min(4, p.w / 4);
  const mid = (inner + gap) / 2;
  const edge = top ? Math.max(mid, Math.min(text, f.w - 16)) : mid;
  const start = top ? 0 : HEAD_H + f.h;
  const join = top ? HEAD_H - 3 : start - 2;
  const stem = [{ x: edge, y: start }];
  if (edge !== mid) stem.push({ x: edge, y: join });
  stem.push({ x: mid, y: join });
  const lead = (tip: number) => {
    const lane = tip === near ? inner : gap;
    const room = Math.abs(near - join) - (near === a ? p.h : q.h) / 2;
    const spread = Math.min(7, Math.max(0, room - 1));
    const radius = Math.min(4, Math.abs(lane - x));
    return [...stem, { x: lane, y: join - approach * spread },
      { x: lane, y: tip + approach * radius }, { x: lane + Math.sign(x - lane) * radius, y: tip }, { x, y: tip }];
  };
  return { edge, path: lead(a), more: [lead(b)] };
}

function socketPlug(f: Front, p: FrontPort, from: "top" | "bottom", text: number): Plug {
  const x = p.x + p.w / 2;
  const y = HEAD_H + p.y;
  const beside = p.bypass ?? x + (f.pitch * (p.sfp ? WIDE : 1)) / 2; // halfway into the gap, including on wider SFP cages
  const H = HEAD_H + f.h;
  if (from === "bottom") {
    const foot = y + p.h - 2;
    return p.under ? { edge: beside, path: [{ x: beside, y: H }, { x: beside, y: foot + 4 }, { x, y: foot + 1 }, { x, y: foot - 3 }] } : { edge: x, path: [{ x, y: H }, { x, y: foot }] };
  }
  const down = p.over ? beside : x;
  const into = p.over ? [{ x: down, y: y - 3 }, { x, y }, { x, y: y + 3 }] : [{ x, y: y + 3 }];
  const num = p.num && !p.over && !p.under ? { x, y: y + p.h + 7, text: p.num, light: f.light, name: p.name! } : undefined;
  if (down > text) return { edge: down, path: [{ x: down, y: 0 }, ...into], num };
  // Down beside the name, then along the front's upper edge.
  const edge = Math.min(text, f.w - 16);
  return { edge, path: [{ x: edge, y: 0 }, { x: edge, y: HEAD_H - 3 }, { x: down, y: HEAD_H - 3 }, ...into], num };
}

const ASIDE = 24; // between a front and the card beside it
const LEAST = 330; // narrower than this it is no wider than a card

/** How wide each front can be, and where it starts: over nothing beside it, around its card's usual place, and moved
 * aside a little where that lets it be whole. `cards` are all cards at their usual size. */
export function frontRooms(cards: Map<string, Box>, want: Map<string, number>): Map<string, { x: number; w: number }> {
  const at = new Map([...cards].map(([id, b]) => [id, { ...b }]));
  const out = new Map<string, { x: number; w: number }>();
  const order = [...want].filter(([id]) => cards.has(id)).sort(([a], [b]) => cards.get(a)!.y - cards.get(b)!.y || cards.get(a)!.x - cards.get(b)!.x);
  for (const [id, w] of order) {
    const me = cards.get(id)!;
    const mid = me.x + me.w / 2;
    let lo = -Infinity;
    let hi = Infinity;
    for (const [other, b] of at) {
      if (other === id || b.y >= me.y + me.h + 8 || me.y >= b.y + b.h + 8) continue;
      if (b.x + b.w / 2 <= mid) lo = Math.max(lo, b.x + b.w + ASIDE);
      else hi = Math.min(hi, b.x - ASIDE);
    }
    let width = Math.min(w, hi - lo);
    if (width < Math.min(w, LEAST)) width = me.w;
    const x = width <= me.w ? me.x : Math.min(Math.max(mid - width / 2, lo), hi - width);
    out.set(id, { x, w: width });
    at.set(id, { ...me, x, w: width });
  }
  return out;
}

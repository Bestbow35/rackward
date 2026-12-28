// A router or switch on the map as the hardware it is (decision 0120): its real
// front with every socket in its place, wide enough to see them, and where a
// cable goes into each. FrontView.tsx draws it.
import type { Block, Ports } from "./api";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import { cage, describe, drawsPoE, panelLines } from "./Faceplate";
import { NODE_W } from "./layout";
import { frontLook } from "./looks";
import { panelBlocks } from "./PortPanel";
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
  sideNum?: string; // a vertical column leaves room to the left instead of above
  name?: string; // its interface
  color?: string; // in use: its cable's
  poe: boolean;
  title: string;
}

export interface Front {
  w: number;
  h: number;
  rack: boolean; // with ears; else a desktop box
  screen: boolean;
  finish: string;
  light: boolean;
  pitch: number;
  ports: FrontPort[];
  up: number;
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

/** Its front, `width` px wide or as wide as it wants to be; null when nobody knows its ports. */
export function frontOf(data: Ports, width?: number): Front | null {
  const byName = new Map(data.ports.map((p) => [p.name, p]));
  const lines = panelLines(panelBlocks(data, byName)).map((l) => l.map((x) => x.b));
  if (lines.length === 0) return null;
  const look = frontLook(data.faceplate?.look);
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
  // Compact routers can stack all their ports in a single column. Their
  // numbers fit beside the sockets without making the map card taller.
  const column = !rack && rows > 2 && rows <= 5 && wide <= WIDE && data.kind === "router";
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
      const flip = b.rows > 1 && s.row % 2 === 1;
      // A block with fewer rows than its line stands in the middle of it.
      const top = y + (s.row + (c.rows - b.rows) / 2) * row;
      const label = numbered || column ? short(b, s.label, !!s.interface && !!data.faceplate?.extra?.includes(s.interface)) : "";
      ports.push({
        x: r(x0 + x * pitch + air / 2),
        y: r(top + 1 + (numbered ? NUM_H : 0)), // numbers are above: most cables leave downwards
        w: r(step * pitch - air),
        h: r(ph),
        sfp: cage(s.kind || b.type),
        flip,
        under: s.row < b.rows - 1 || (column && c !== cells.at(-1)),
        over: s.row > 0 || (column && c !== cells[0]),
        num: numbered ? label : "",
        sideNum: column ? label : undefined,
        name: s.interface,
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
  more?: { x: number; y: number }[][]; // the other cables of a bond, from their sockets to this one
  num?: { x: number; y: number; text: string; light: boolean; name: string }; // its number again, where the cable covers it
}

/** The way into the port called names[0], with the others of its bond, from below the card, or from above it, clear of the text (up to `text` px from the left). */
export function plugInto(f: Front, names: string[], from: "top" | "bottom", text: number): Plug | null {
  const [p, ...rest] = names.flatMap((n) => f.ports.find((x) => x.name === n) ?? []);
  if (!p) return null;
  const x = p.x + p.w / 2;
  const y = HEAD_H + p.y;
  const beside = p.bypass ?? x + (f.pitch * (p.sfp ? WIDE : 1)) / 2; // halfway into the gap, including on wider SFP cages
  const H = HEAD_H + f.h;
  if (p.sideNum) {
    // A vertical port stack has no second column to route through. Give
    // each row its own path to the right of the widest socket. Labels are
    // on the left. The top edge has at least 24 px clear of the header.
    const right = Math.max(...f.ports.map((q) => q.x + q.w));
    const i = f.ports.indexOf(p);
    const top = from === "top";
    const edge = top ? Math.max(text, right + 30) + i * 4 : right + 6 + (f.ports.length - 1 - i) * 4;
    const mid = y + p.h / 2;
    const more = rest.map((q) => {
      const row = HEAD_H + q.y + q.h / 2;
      return [{ x: q.x + q.w / 2, y: row }, { x: edge, y: row }, { x: edge, y: mid }];
    });
    return { edge, path: [{ x: edge, y: top ? 0 : H }, { x: edge, y: mid }, { x, y: mid }], more };
  }
  if (from === "bottom") {
    const foot = y + p.h - 2;
    if (!p.under && rest.length > 0) {
      const join = Math.min(H - 5, foot + 7);
      const more = rest.filter((q) => !q.under).map((q) => [{ x: q.x + q.w / 2, y: HEAD_H + q.y + q.h - 2 }, { x: q.x + q.w / 2, y: join }, { x, y: join }]);
      return { edge: x, path: [{ x, y: H }, { x, y: foot }], more };
    }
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

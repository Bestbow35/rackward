// A switch on the map with its real front (decision 0195): the measured panel
// of its gear file, without what can't be read on a map (panelLabels.ts), as
// big as the room under its name allows. Its cables run beside the sockets, each in a lane of its own, never
// over another one. FrontView.tsx draws it.
import type { Ports } from "./api";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import { describe, drawsPoE } from "./Faceplate";
import { HEAD_H, type Front, type FrontPort, type Plug } from "./front";
import { isNetwork, socketMap, withParts, type Gear, type GearLibrary, type Parts, type Socket } from "./gear";
import { cells, dark, platesOf, platesSize } from "./GearPanel";
import { NODE_W } from "./layout";
import { panelLabels, plainMarks, type Spot } from "./panelLabels";
import type { Box } from "./snap";

/** A front with a drawn panel. */
export interface Face {
  gear: Gear;
  parts?: Parts;
  lib: GearLibrary;
  live: Ports;
  size: [number, number]; // mm
}

/** Where a port's cable runs beside its socket, and where it leaves the card, px from the left. */
export interface Lane {
  x: number;
  edge: number;
}

const TOP = 9; // px above the panel, for the cables that come from above
const FOOT = 17; // and below it, where they spread
const BESIDE = 26; // to its left and right
const FULL = 1.1; // px to a mm, with all the room it wants
const LEAST = 0.4; // smaller than this no socket can be told from the next: an ordinary card says more
const AIR = 44; // to the card under it. Closer, squareCables.ts takes them to be side by side and leads a cable between them around

/** The drawn front of a device, when its model has one and the library is there. */
export function faceOf(live: Ports | undefined, lib: GearLibrary): Face | null {
  const f = live?.faceplate;
  const gear = f?.drawn && f.gear ? lib.byId.get(f.gear) : undefined;
  if (!gear?.panel) return null;
  const parts = f!.override?.parts;
  const plates = platesOf(gear, parts, lib);
  return plates.length ? { gear, parts, lib, live: live!, size: platesSize(plates) } : null;
}

const widthAt = (face: Face, k: number) => Math.max(NODE_W, Math.ceil(face.size[0] * k + 2 * BESIDE));

/** The card it has with all the room it wants. */
export const fullSize = (face: Face) => ({ w: widthAt(face, FULL), h: Math.ceil(HEAD_H + TOP + face.size[1] * FULL + FOOT) });

/** How big each drawn front can be: down to the next card below it, or to the frame of a zone it isn't in. One without the
 *  room for any keeps an ordinary card, and isn't in the answer. `cards` are all cards at their usual size, `want` how wide
 *  the fronts would like to be, `frames` the zones a card isn't in. */
export function panelRooms(cards: Map<string, Box>, faces: Map<string, Face>, want: Map<string, number>, frames: (id: string) => Box[] = () => []): Map<string, { w: number; h: number }> {
  const out = new Map<string, { w: number; h: number }>();
  const reach = (id: string, b: Box) => {
    const w = Math.max(b.w, want.get(id) ?? 0, faces.has(id) ? fullSize(faces.get(id)!).w : 0);
    return { l: b.x + b.w / 2 - w / 2, r: b.x + b.w / 2 + w / 2 };
  };
  for (const [id, face] of faces) {
    const me = cards.get(id);
    if (!me) continue;
    const { l, r } = reach(id, me);
    let h = fullSize(face).h;
    for (const [other, b] of cards) {
      if (other === id || b.y <= me.y) continue;
      const o = reach(other, b);
      if (o.l < r && l < o.r) h = Math.min(h, b.y - me.y - AIR);
    }
    for (const b of frames(id)) if (b.y > me.y && b.x < r && l < b.x + b.w) h = Math.min(h, b.y - me.y - AIR);
    const k = (h - HEAD_H - TOP - FOOT) / face.size[1];
    if (k >= LEAST) out.set(id, { w: widthAt(face, k), h });
  }
  return out;
}

/** The colors of the plugs in its ports, by interface. */
export const plugColors = (live: Ports) => new Map(live.ports.flatMap((p) => (p.oper_up ? [[p.name, p.speed_mbps ? speedColor(p.speed_mbps) : UNKNOWN_SPEED] as const] : [])));

/** The front in a card of this size; null when that is too small. */
export function panelFront(face: Face, w: number, h: number): Front | null {
  const [mw, mh] = face.size;
  const k = Math.min(FULL, (w - 12) / mw, (h - HEAD_H - TOP - FOOT) / mh);
  if (k < LEAST) return null;
  const [x0, y0] = [(w - mw * k) / 2, TOP];
  const high = Math.ceil(TOP + mh * k + FOOT);
  const { live, gear, parts, lib } = face;
  const byName = new Map(live.ports.map((p) => [p.name, p]));
  const names = socketMap(live).port;
  const sockets = new Map((withParts(gear, parts, lib).front?.lines ?? []).flat().flatMap((b) => b.ports.map((s): [string, Socket] => [s.key, s])));
  const ports: FrontPort[] = [];
  const holes: Hole[] = [];
  const cabled = new Set<FrontPort>();
  const plates = platesOf(gear, parts, lib);
  const seen: { hole: Hole; s?: Socket; name?: string; plate: number; frame: number; printed?: number }[] = [];
  for (const [plate, pl] of plates.entries())
    for (const [frame, g, c, i] of pl.panel.sockets.flatMap((g, n) => cells(g).map((c, i) => [n, g, c, i] as const))) {
      const key = pl.slot ? `${pl.slot}.${c.key}` : c.key;
      const s = sockets.get(key);
      const hole: Hole = { x: x0 + (pl.x + c.x) * k, y: y0 + c.y * k, w: c.w * k, h: c.h * k, turn: c.turn };
      holes.push(hole);
      const name = names.get(key);
      seen.push({ hole, s: s && isNetwork(s) ? s : undefined, name, plate, frame, printed: g.num?.[i] && x0 + (pl.x + g.num[i]![0]) * k });
      const p = name ? byName.get(name) : undefined;
      if (!s || !p || !isNetwork(s)) continue;
      hole.port = {
        x: hole.x, y: hole.y, w: hole.w, h: hole.h, sfp: /^q?sfp/.test(s.type), flip: false, under: false, over: false, num: "", name, bond: p.bond_parent,
        color: p.oper_up ? (p.speed_mbps ? speedColor(p.speed_mbps) : UNKNOWN_SPEED) : undefined,
        poe: drawsPoE(p), title: describe({ slot: 0, number: 0, row: 0, col: 0, label: s.label, kind: s.type, name: p.name, interface: p.name }, p),
      };
      ports.push(hole.port);
      if (hole.port.color || p.links?.length) cabled.add(hole.port);
    }
  const to = { l: 5, r: w - 5, top: y0, bottom: y0 + mh * k };
  const bottom = lanes(holes, cabled, to);
  // From above it is the same, upside down.
  const over = holes.map((o) => ({ ...o, y: to.top + to.bottom - o.y - o.h }));
  const top = lanes(over, cabled, to);
  for (const p of ports) p.lanes = { bottom: bottom.get(p)!, top: top.get(p)! };
  // Its numbers, where no cable goes: every one that could come, from below or above.
  const runs = [...cabled].flatMap((p): Box[] =>
    (["bottom", "top"] as const).flatMap((from) => {
      const { x } = p.lanes![from];
      const mid = p.y + p.h / 2;
      const [a, b] = from === "bottom" ? [mid, to.bottom] : [to.top, mid];
      const end = p.x + p.w / 2;
      return [{ x: x - 1.6, y: a - 1.6, w: 3.2, h: b - a + 3.2 }, { x: Math.min(x, end), y: mid - 1.6, w: Math.abs(end - x), h: 3.2 }];
    }),
  );
  const boxes = plates.map((pl) => ({ x: x0 + (pl.x + (pl.panel.left ?? 0)) * k + 1, y: y0 + 1, w: (pl.w - (pl.panel.left ?? 0)) * k - 2, h: pl.h * k - 2 }));
  const solid = plates.flatMap((pl) => (pl.panel.marks ?? []).filter((m) => m.draw === "terminal").map((m) => ({ x: x0 + (pl.x + m.at![0]) * k, y: y0 + m.at![1] * k, w: m.size![0] * k, h: m.size![1] * k })));
  const labels = panelLabels(
    seen.map(({ hole, s, name, plate, frame, printed }): Spot => ({ ...hole, plate, frame, socket: s, iface: name, printed, cabled: !!hole.port && cabled.has(hole.port), away: hole.port && hole.port.lanes!.bottom.x < hole.x ? 1 : -1 })),
    boxes, solid, runs,
  );
  const plain = plates.map((pl) => plainMarks(pl.panel, k, labels.map((l) => ({ x: (l.x - x0) / k - pl.x, y: (l.y - y0) / k, w: l.w / k, h: l.h / k }))));
  return { w, h: high, rack: false, screen: false, finish: "panel", light: !dark(gear.panel!.color), pitch: 0, ports, up: ports.filter((p) => p.color).length, panel: { face, k, x: x0, y: y0, cabled: ports.filter((p) => cabled.has(p)), labels, plain } };
}

interface Hole extends Box {
  turn: string;
  port?: FrontPort;
}
interface Run {
  hole: Hole;
  side: -1 | 1; // the way out of the socket
  room: [number, number]; // where its cable can go down, px from the socket
}

const OFF = 2; // px from the socket to its nearest lane
const EDGE = 8; // from cable to cable where they leave the card

/** A lane for the cable of every port, downwards: beside the sockets under it, on the side of its latch if there is room.
 *  The lowest socket has the nearest lane, so no cable crosses another. */
function lanes(holes: Hole[], cabled: Set<FrontPort>, to: { l: number; r: number; bottom: number }): Map<FrontPort, Lane> {
  const runs = holes.flatMap((hole): Run[] => {
    if (!hole.port) return [];
    const [l, r] = [wayDown(hole, holes, -1, hole.x - to.l), wayDown(hole, holes, 1, to.r - hole.x - hole.w)];
    const worth = ([from, till]: [number, number], latch: boolean) => Math.min(till - from, 12) - from + (latch ? 5 : 0);
    const side = worth(l, hole.turn === "left") >= worth(r, hole.turn === "right") ? -1 : 1;
    return [{ hole, side, room: side < 0 ? l : r }];
  });
  runs.sort((a, b) => b.hole.y - a.hole.y);
  const start = (r: Run) => (r.side < 0 ? r.hole.x : r.hole.x + r.hole.w);
  const out = new Map<FrontPort, Lane>();
  // Those that share the space between two columns share it evenly.
  const spaces: { l: number; r: number; runs: Run[] }[] = [];
  const span = (r: Run) => r.room.map((d) => start(r) + r.side * d).sort((a, b) => a - b) as [number, number];
  const near = (r: Run) => r.room[0] + Math.min(OFF, (r.room[1] - r.room[0]) / 2);
  for (const run of runs.filter((r) => cabled.has(r.hole.port!)).sort((a, b) => span(a)[0] - span(b)[0])) {
    const [l, r] = span(run);
    const last = spaces[spaces.length - 1];
    if (last && l < last.r - 0.5) (last.runs.push(run), (last.r = Math.max(last.r, r)));
    else spaces.push({ l, r, runs: [run] });
  }
  for (const s of spaces) {
    s.runs.sort((a, b) => b.hole.y - a.hole.y);
    for (const apart of [4, 3, 2.4, 1.9, 1.5, 1.1, 0.8, 0.5, 0]) {
      const at = lay(s.runs, apart, start, near);
      if (!at && apart) continue;
      s.runs.forEach((r, i) => out.set(r.hole.port!, { x: at?.[i] ?? start(r) + r.side * near(r), edge: 0 }));
      break;
    }
  }
  const own = [...out.values()].sort((a, b) => a.x - b.x);
  const gap = Math.min(EDGE, (to.r - to.l - 10) / Math.max(1, own.length - 1));
  even(own.map((o) => o.x), gap, to.l + 5, to.r - 5).forEach((x, i) => (own[i]!.edge = x));
  // One nobody knows a cable of: beside its socket, in case there comes one.
  for (const r of runs) if (!out.has(r.hole.port!)) {
    const x = start(r) + r.side * near(r);
    out.set(r.hole.port!, { x, edge: x });
  }
  return out;
}

/** Where a cable can go down on this side of a socket, px from it: the first space wide enough with nothing in the way,
 *  neither below it nor on the way there. */
function wayDown(hole: Hole, holes: Hole[], side: -1 | 1, far: number): [number, number] {
  const mid = hole.y + hole.h / 2;
  let free: [number, number][] = [];
  const blocks: [number, number][] = [];
  for (const o of holes) {
    if (o === hole || o.y + o.h <= mid - 2) continue; // above it
    const at: [number, number] = side < 0 ? [hole.x - o.x - o.w, hole.x - o.x] : [o.x - hole.x - hole.w, o.x + o.w - hole.x - hole.w];
    if (at[1] <= 0.5) continue; // on its other side, or right below it
    if (o.y < mid + 2) far = Math.min(far, Math.max(0, at[0]));
    else blocks.push(at);
  }
  let from = 0;
  for (const [a, b] of blocks.sort((p, q) => p[0] - q[0])) {
    if (a > from) free.push([from, Math.min(a, far)]);
    from = Math.max(from, b);
  }
  free.push([from, far]);
  free = free.filter(([a, b]) => b > a);
  return free.find(([a, b]) => b - a >= 4) ?? free.sort((p, q) => q[1] - q[0] - p[1] + p[0])[0] ?? [0, 0];
}

/** The lanes `apart` px from each other, from the lowest socket up; null when they don't fit. */
function lay(runs: Run[], apart: number, start: (r: Run) => number, near: (r: Run) => number): number[] | null {
  const at: { x: number; side: number }[] = [];
  for (const r of runs) {
    let off = near(r);
    // Past every lane on its own side, and not through one from the other.
    for (const a of at) if (a.side === r.side) off = Math.max(off, (a.x - start(r)) * r.side + apart);
    const x = start(r) + r.side * off;
    if (off > r.room[1] - Math.min(1, (r.room[1] - r.room[0]) / 2) || at.some((a) => a.side !== r.side && (a.x - x) * r.side < apart && (a.x - start(r)) * r.side > 0)) return null;
    at.push({ x, side: r.side });
  }
  return at.map((a) => a.x);
}

/** Sorted places moved as little as possible to be `gap` apart within lo..hi. */
function even(want: number[], gap: number, lo: number, hi: number): number[] {
  const out: number[] = [];
  // Neighbours that are too close become one group around their middle.
  const groups: { mid: number; n: number }[] = [];
  for (const w of want) {
    groups.push({ mid: w, n: 1 });
    for (;;) {
      const [a, b] = [groups[groups.length - 2], groups[groups.length - 1]!];
      if (!a || b.mid - a.mid >= (gap * (a.n + b.n)) / 2) break;
      groups.splice(-2, 2, { mid: (a.mid * a.n + b.mid * b.n) / (a.n + b.n), n: a.n + b.n });
    }
  }
  for (const g of groups) for (let i = 0; i < g.n; i++) out.push(g.mid + (i - (g.n - 1) / 2) * gap);
  // Then in from the ends.
  for (let i = 0; i < out.length; i++) out[i] = Math.max(out[i]!, i ? out[i - 1]! + gap : lo);
  for (let i = out.length - 1; i >= 0; i--) out[i] = Math.min(out[i]!, i < out.length - 1 ? out[i + 1]! - gap : hi);
  return out;
}

/** As plugInto (front.ts), for a drawn panel. */
export function panelPlug(f: Front, names: string[], from: "top" | "bottom", text: number): Plug | null {
  const [p, ...rest] = new Set(names.flatMap((n) => f.ports.find((x) => x.name === n) ?? f.ports.filter((x) => x.bond === n)));
  if (!p) return null;
  const into = (q: FrontPort) => {
    const { x } = q.lanes![from];
    const y = HEAD_H + q.y + q.h / 2;
    return [{ x, y }, { x: x < q.x ? q.x + q.w * 0.45 : q.x + q.w * 0.55, y }];
  };
  // Its number once more, over the cables.
  const tag = f.panel!.labels.find((l) => l.look === "tag" && l.spot?.iface === p.name);
  const num = tag && { x: tag.x + tag.w / 2, y: HEAD_H + tag.y + tag.h / 2, text: tag.text, light: false, name: p.name!, tag: { w: tag.w, h: tag.h, size: tag.size } };
  if (from === "bottom") {
    const foot = HEAD_H + f.panel!.y + f.panel!.face.size[1] * f.panel!.k + 2;
    const H = HEAD_H + f.h;
    const edge = p.lanes!.bottom.edge;
    const way = (q: FrontPort) => [{ x: edge, y: H }, { x: edge, y: H - 3 }, { x: q.lanes!.bottom.x, y: foot }, ...into(q)];
    return { edge, path: way(p), num, ...(rest.length ? { more: rest.map(way) } : {}) };
  }
  // Past the name, then over the panel's upper edge; the one furthest left is the highest.
  const order = [...new Set([...f.panel!.cabled, p, ...rest])].sort((a, b) => a.lanes!.top.x - b.lanes!.top.x);
  const [lo, hi] = [Math.min(text + 5, f.w - 8), f.w - 8];
  const edge = even(order.map((q) => Math.max(q.lanes!.top.edge, lo)), Math.min(EDGE, (hi - lo) / Math.max(1, order.length - 1)), lo, hi)[order.indexOf(p)]!;
  const way = (q: FrontPort) => {
    const y = HEAD_H + 2.5 + (order.indexOf(q) + 0.5) * Math.min(2.5, (TOP - 3) / order.length);
    return [{ x: edge, y: 0 }, { x: edge, y }, { x: q.lanes!.top.x, y }, ...into(q)];
  };
  return { edge, path: way(p), num, ...(rest.length ? { more: rest.map(way) } : {}) };
}

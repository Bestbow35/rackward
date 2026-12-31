// Automatic placement for map nodes that have no saved position.
//
// - Nothing placed yet: a tree from the router (or the best-connected
//   device), one tier per hop. A device's leaf neighbours (end hosts) stand in
//   columns under it, so a 24-port switch doesn't make a 24-wide row: clients
//   (small pills) 8 to a column, short cards 3 to a column, and a card with a
//   long list of its own (decision 0112). A few devices joined to nothing stand
//   beside the router, more of them in a grid after the rest.
// - Some nodes placed: each new node goes under its first placed neighbour,
//   in the first free slot, so nothing that was already placed ever moves.

import type { Point, TopoNode } from "./api";

/** Two devices placed near each other: a cable, or a device and its access point. */
export interface Join {
  a: { device_id: string };
  b: { device_id: string };
}

/** A device's card as styles.css draws it (.node), without the lists some have under it. */
export const NODE_W = 230;
export const NODE_H = 100;
/** A client's pill at its widest. */
export const PILL_W = 200;
export const PILL = { w: PILL_W, h: 38 };
const COL = NODE_W + 44;
const TIER = NODE_H + 80;
const ROW = NODE_H + 28;
const PILL_ROW = 46;
/** How wide a card over several columns is at most; a front (front.ts) takes two: 520. */
const spread = (span: number) => (span > 1 ? span * COL - 28 : NODE_W);
/** How many columns a card this wide takes. */
export const spanOf = (w: number) => Math.max(1, Math.ceil((w + 28) / COL));
const BESIDE = 16; // a cable that goes in at the side comes down this far from it (cableRoutes.ts)
/** Pills stand in from their column's edge, leaving room for the cable that comes down beside them. */
const PILL_IN = 26;
const PILLS = 8; // to a column
const CARDS = 3;
/** Columns side by side under a device before what hangs there goes on in another row. */
const WIDE = 8;
/** The shape a wrapped map aims for: about a screen's. */
const SHAPE = 1.8;
const GAP_Y = TIER - NODE_H;
const LANE_ROOM = 9; // between cables in lanes of their own (cableRoutes.ts)

const kindRank: Record<string, number> = { router: 0, switch: 1, server: 2, nas: 3, ap: 4, unmanaged: 5, other: 6, client: 7 };

function byKindThenName(a: TopoNode, b: TopoNode): number {
  return (kindRank[a.kind] ?? 9) - (kindRank[b.kind] ?? 9) || a.name.localeCompare(b.name, undefined, { numeric: true });
}

function adjacency(nodes: TopoNode[], links: Join[]): Map<string, Set<string>> {
  const adj = new Map<string, Set<string>>(nodes.map((n) => [n.id, new Set<string>()]));
  for (const l of links) {
    if (l.a.device_id === l.b.device_id) continue;
    adj.get(l.a.device_id)?.add(l.b.device_id);
    adj.get(l.b.device_id)?.add(l.a.device_id);
  }
  return adj;
}

function pickRoot(nodes: TopoNode[], adj: Map<string, Set<string>>): TopoNode | undefined {
  const routers = nodes.filter((n) => n.kind === "router");
  const pool = routers.length > 0 ? routers : nodes;
  return [...pool].sort((a, b) => (adj.get(b.id)?.size ?? 0) - (adj.get(a.id)?.size ?? 0) || byKindThenName(a, b))[0];
}

/** Lays out every node from scratch. `extra` is how much taller than usual a
 * node's card is, so nothing is put under a long one; `span` is how many columns
 * it takes: a switch drawn as its front two (decision 0120), a card made wider
 * as many as it needs (decision 0123). It is placed in the middle of them, as a
 * card of the usual width. Tidy up can keep the tree's parents to place
 * them above devices whose positions are fixed by a zone. */
export function treeLayout(nodes: TopoNode[], links: Join[], extra: (id: string) => number = () => 0,
  span: (id: string) => number = () => 1, parents?: Map<string, string>): Map<string, Point> {
  const adj = adjacency(nodes, links);
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const reach = (id: string) => spread(span(id));
  const out = new Map<string, Point>();
  const seen = new Set<string>();
  let cursor = 0; // next free column, across components
  const roots: string[] = [];

  // Devices joined to nothing (no cable, no access point) don't each get a
  // tree: they go in one compact grid after the connected parts.
  const loners = nodes.filter((n) => (adj.get(n.id)?.size ?? 0) === 0).sort(byKindThenName);
  for (const n of loners) seen.add(n.id);

  while (seen.size < nodes.length) {
    const rest = nodes.filter((n) => !seen.has(n.id));
    const root = pickRoot(rest, adj);
    if (!root) break;
    roots.push(root.id);

    // BFS tree: each node's parent is the first node that reached it.
    const children = new Map<string, TopoNode[]>();
    seen.add(root.id);
    const queue = [root.id];
    while (queue.length > 0) {
      const id = queue.shift()!;
      const kids = [...(adj.get(id) ?? [])]
        .filter((k) => !seen.has(k))
        .map((k) => byId.get(k)!)
        .sort(byKindThenName);
      for (const k of kids) {
        seen.add(k.id);
        parents?.set(k.id, id);
      }
      children.set(id, kids);
      queue.push(...kids.map((k) => k.id));
    }

    const isLeaf = (id: string) => (children.get(id)?.length ?? 0) === 0;
    // A node's leaf neighbours, column by column.
    const columns = (id: string): TopoNode[][] => {
      const leaves = (children.get(id) ?? []).filter((k) => isLeaf(k.id));
      // As few columns as `most` to each allows, evenly filled.
      const chunk = (l: TopoNode[], most: number) => {
        const cols = Math.ceil(l.length / most);
        const n = Math.ceil(l.length / cols);
        return Array.from({ length: cols }, (_, i) => l.slice(i * n, (i + 1) * n));
      };
      return [
        ...chunk(leaves.filter((k) => k.kind !== "client" && span(k.id) > 1 && extra(k.id) === 0), CARDS),
        ...chunk(leaves.filter((k) => k.kind !== "client" && extra(k.id) > 0), 1),
        ...chunk(leaves.filter((k) => k.kind !== "client" && span(k.id) === 1 && extra(k.id) === 0), CARDS),
        ...chunk(leaves.filter((k) => k.kind === "client"), PILLS),
      ];
    };
    // What hangs under a device, in rows of at most `most` columns: the devices with devices of their own, then its
    // columns of leaves.
    type Part = { kid?: TopoNode; column?: TopoNode[]; w: number; h: number };
    interface Size { w: number; h: number; rows: Part[][]; under: number }
    const size = new Map<string, Size>();
    const measure = (id: string, most: number): Size => {
      const parts: Part[] = [
        ...(children.get(id) ?? []).filter((k) => !isLeaf(k.id)).map((kid) => ({ kid, ...measure(kid.id, most) })),
        ...columns(id).map((column) => ({ column, w: Math.max(...column.map((k) => span(k.id))), h: column.reduce((h, k) => h + (k.kind === "client" ? PILL_ROW : ROW + extra(k.id)), 0) })),
      ];
      const rows: Part[][] = [];
      let used = 0;
      for (const p of parts) {
        if (rows.length === 0 || used + p.w > most) (rows.push([]), (used = 0));
        rows[rows.length - 1]!.push(p);
        used += p.w;
      }
      const under = Math.max(GAP_Y, 20 + LANE_ROOM * Math.ceil(parts.length / 2)); // room for its cables' lanes
      const w = Math.max(span(id), ...rows.map((r) => r.reduce((n, p) => n + p.w, 0)));
      const h = NODE_H + extra(id) + rows.reduce((n, r) => n + under + Math.max(...r.map((p) => p.h)), 0);
      const out = { w, h, rows, under };
      size.set(id, out);
      return out;
    };
    // One row under each device while that is no wider than a screen; else as wide as fits a screen best.
    let best = Infinity;
    const all = measure(root.id, Infinity).w;
    if (all > WIDE) {
      let cost = Infinity;
      for (let most = WIDE; most <= all; most++) {
        const m = measure(root.id, most);
        const c = Math.max((m.w * COL) / SHAPE, m.h);
        if (c < cost) (cost = c), (best = most);
      }
    }
    measure(root.id, best);
    const place = (id: string, col: number, y: number) => {
      const { w, rows, under } = size.get(id)!;
      out.set(id, { x: (col + w / 2) * COL - COL / 2, y });
      let top = y + NODE_H + extra(id) + under;
      const above: { l: number; r: number }[] = []; // what the rows so far cover
      for (const [nth, row] of rows.entries()) {
        const spare = (w - row.reduce((n, p) => n + p.w, 0)) / 2;
        let c = col + (span(id) > 1 ? spare : Math.floor(spare));
        if (nth > 0) {
          // Their cables come down past the rows above: as near the middle as they can without running behind anything there.
          const hits = (from: number) => {
            let at = from;
            return row.reduce((n, p) => {
              const over = (x: number) => above.filter((b) => x > b.l - 4 && x < b.r + 4).length;
              const left = at * COL;
              const mid = left + ((p.w - 1) * COL + NODE_W) / 2;
              const half = reach(p.kid?.id ?? p.column![0]!.id) / 2;
              at += p.w;
              // Clients are entered from the side, a card from above or, where that is taken, from the side.
              return n + (p.column?.[0]!.kind === "client" ? over(left + PILL_IN - BESIDE) : Math.min(over(mid), over(mid - half - BESIDE)));
            }, 0);
          };
          let least = Infinity;
          const middle = col + spare;
          for (let i = -1; i <= Math.round(spare * 20); i++) {
            const from = col + i / 10;
            const cost = hits(from) * 1000 + Math.abs(from - middle);
            if (cost < least) (least = cost), (c = from);
          }
        }
        const placedBefore = new Set(out.keys());
        for (const p of row) {
          if (p.kid) place(p.kid.id, c, top);
          let at = top;
          for (const k of p.column ?? []) {
            const pill = k.kind === "client";
            out.set(k.id, { x: c * COL + (pill ? PILL_IN : ((p.w - 1) * COL) / 2), y: at });
            at += pill ? PILL_ROW : ROW + extra(k.id);
          }
          c += p.w;
        }
        for (const [k, p] of out) {
          if (placedBefore.has(k)) continue;
          const pill = byId.get(k)?.kind === "client";
          const side = (reach(k) - NODE_W) / 2;
          above.push({ l: p.x - side, r: p.x + (pill ? PILL_W : NODE_W + side) });
        }
        top += Math.max(...row.map((p) => p.h)) + under;
      }
    };
    place(root.id, cursor, 0);
    cursor += size.get(root.id)!.w + 1;
  }
  // The router has its tier to itself, so a few fit beside it: the nearest places that don't make the map wider first.
  const top = roots.length === 1 ? out.get(roots[0]!) : undefined;
  if (top && loners.length <= 6 && loners.every((n) => extra(n.id) === 0)) {
    const xs = [...out.values()].map((p) => p.x);
    const [lo, hi] = [Math.min(...xs), Math.max(...xs)];
    const aside = ((span(roots[0]!) - 1) * COL) / 2;
    const spots = [1, 2, 3, -1, -2, -3].map((k) => top.x + k * COL + Math.sign(k) * aside);
    const inside = spots.filter((x) => x >= lo && x <= hi);
    const order = [...inside, ...spots.filter((x) => !inside.includes(x))];
    loners.forEach((n, i) => out.set(n.id, { x: order[i]!, y: top.y }));
    return out;
  }
  const cols = loners.length > 6 ? 3 : 2;
  let y = TIER;
  for (let i = 0; i < loners.length; i += cols) {
    const row = loners.slice(i, i + cols);
    row.forEach((n, c) => out.set(n.id, { x: (cursor + c) * COL, y }));
    y += ROW + Math.max(...row.map((n) => extra(n.id))); // a Docker host's list of containers makes its card taller
  }
  return out;
}

type Tall = Point & { w: number; h: number };
function overlaps(p: Tall, taken: Tall[]): boolean {
  return taken.some((t) => t.x < p.x + p.w + 20 && p.x < t.x + t.w + 20 && p.y < t.y + t.h + 8 && t.y < p.y + p.h + 8);
}

/**
 * Returns positions for the nodes that have none, leaving placed nodes where
 * they are. `placed` holds every position already on the map.
 */
export function placeNew(nodes: TopoNode[], links: Join[], placed: Map<string, Point>, extra: (id: string) => number = () => 0, span: (id: string) => number = () => 1, width: (id: string) => number = () => NODE_W): Map<string, Point> {
  const todo = nodes.filter((n) => !placed.has(n.id));
  if (todo.length === 0) return new Map();
  if (placed.size === 0) return treeLayout(nodes, links, extra, span);

  const adj = adjacency(nodes, links);
  const kinds = new Map(nodes.map((n) => [n.id, n.kind]));
  const height = (id: string) => (kinds.get(id) === "client" ? PILL_ROW - 8 : NODE_H + extra(id));
  const taken = [...placed].map(([id, p]) => ({ ...p, w: width(id), h: height(id) }));
  const out = new Map<string, Point>();
  const all = () => [...taken, ...[...out].map(([id, p]) => ({ ...p, w: width(id), h: height(id) }))];
  let maxX = Math.max(...taken.map((p) => p.x));
  let minY = Math.min(...taken.map((p) => p.y));

  // Nodes next to a placed one first, so chains of new nodes hang off each other.
  const pending = [...todo].sort(byKindThenName);
  for (let guard = 0; pending.length > 0 && guard < 10_000; guard++) {
    const idx = pending.findIndex((n) => [...(adj.get(n.id) ?? [])].some((m) => placed.has(m) || out.has(m)));
    const n = pending.splice(idx >= 0 ? idx : 0, 1)[0]!;
    const anchorId = [...(adj.get(n.id) ?? [])].find((m) => placed.has(m) || out.has(m));
    const anchor = anchorId ? (placed.get(anchorId) ?? out.get(anchorId)) : undefined;
    const [w, h] = [width(n.id), height(n.id)];
    let p: Tall;
    if (anchor) {
      const pill = n.kind === "client";
      const x = anchor.x + (pill ? PILL_IN : 0);
      const y = anchor.y + TIER + extra(anchorId!);
      p = { x, y, w, h };
      // Under an access point: straight down its column, as far as it takes.
      for (let i = 1; kinds.get(anchorId!) === "ap" && overlaps(p, all()) && i < 60; i++) p = { x, y: y + i * (pill ? PILL_ROW : ROW), w, h };
      for (let i = 1; overlaps(p, all()) && i < 400; i++) {
        // spiral outwards: right, left, then a row further down
        const ring = Math.ceil(i / 2);
        const dir = i % 2 === 1 ? 1 : -1;
        p = { x: x + dir * (ring % 8) * COL, y: y + Math.floor(ring / 8) * ROW, w, h };
      }
    } else {
      maxX += COL;
      p = { x: maxX, y: minY, w, h };
    }
    out.set(n.id, { x: p.x, y: p.y });
    maxX = Math.max(maxX, p.x);
    minY = Math.min(minY, p.y);
  }
  return out;
}

/** A box on the map. */
export interface Space {
  x: number;
  y: number;
  w: number;
  h: number;
}

/**
 * The nearest free spot for a w × h block to just below `at` (an access
 * point), clear of everything `taken` with a margin: below is preferred to
 * beside, beside to above. A map with no room that close: below everything.
 * Used for an access point's Wi-Fi block and, on Tidy up, its Wi-Fi group.
 */
export function nearestFree(at: Space, w: number, h: number, taken: Space[]): Space {
  const hit = (s: Space, t: Space) => s.x < t.x + t.w + 20 && t.x < s.x + s.w + 20 && s.y < t.y + t.h + 16 && t.y < s.y + s.h + 16;
  const free = (s: Space) => !taken.some((t) => hit(s, t));
  const cx = at.x + at.w / 2;
  const foot = at.y + at.h;
  let best: Space | undefined;
  let bestCost = Infinity;
  for (let dy = -h - at.h - 600; dy <= 2400; dy += 40) {
    for (let dx = -2400; dx <= 2400; dx += 60) {
      const s = { x: cx - w / 2 + dx, y: foot + 50 + dy, w, h };
      const cost = Math.abs(dx) * 1.2 + (dy >= 0 ? dy : -dy * 1.8);
      if (cost < bestCost && free(s)) (best = s), (bestCost = cost);
    }
  }
  return best ?? { x: cx - w / 2, y: Math.max(...taken.map((t) => t.y + t.h)) + 60, w, h };
}

/**
 * Where the others go when a card grew to the right or down over them (decision
 * 0123): what stood beside it moves right, what stood below moves down, and so
 * on for what those then cover. What already overlapped stays. `boxes` holds
 * the card as it is now, `was` as it was.
 */
export function makeRoom(boxes: Map<string, Space>, id: string, was: Space): Map<string, Point> {
  const at = new Map(boxes);
  const out = new Map<string, Point>();
  const hit = (s: Space, t: Space, gap: number) => s.x < t.x + t.w + gap && t.x < s.x + s.w + gap && s.y < t.y + t.h + gap && t.y < s.y + s.h + gap;
  const queue = [{ id, was }];
  for (let guard = 0; queue.length > 0 && guard < 2000; guard++) {
    const m = queue.shift()!;
    const now = at.get(m.id);
    if (!now) continue;
    for (const [other, o] of at) {
      if (other === m.id || other === id || !hit(now, o, 12) || hit(m.was, o, 0)) continue;
      const right = o.x >= m.was.x + m.was.w ? now.x + now.w + 24 - o.x : Infinity;
      const down = o.y >= m.was.y + m.was.h ? now.y + now.h + 24 - o.y : Infinity;
      if (Math.min(right, down) === Infinity) continue;
      const to = right <= down ? { ...o, x: o.x + right } : { ...o, y: o.y + down };
      at.set(other, to);
      out.set(other, { x: to.x, y: to.y });
      queue.push({ id: other, was: o });
    }
  }
  return out;
}

/** The room an access point's Wi-Fi group takes for `n` devices: its grid, in cells of one size (at least one cell). */
export function groupSize(n: number, grid: Grid, cell: { w: number; h: number }): { w: number; h: number } {
  const k = Math.max(1, n);
  const count = Math.min(Math.max(1, Math.round(grid.count)), k);
  const cols = grid.by === "columns" ? count : Math.ceil(k / count);
  const rows = grid.by === "columns" ? Math.ceil(k / count) : count;
  return { w: cols * cell.w + (cols - 1) * Math.max(0, grid.gapX), h: rows * cell.h + (rows - 1) * Math.max(0, grid.gapY) };
}

const AIR_W = 215; // a pill and the space beside it
const AIR_H = 46;

/**
 * Places the devices shown for their Wi-Fi alone: a block under (or else
 * beside) each access point, clear of everything already on the map. These
 * positions aren't saved, so a device follows when it roams. `pinned` are the
 * ones that were dragged: they stay where they were put, their place in the
 * block is left empty, and the others keep clear of them. `avoid` says what
 * else an access point's block keeps clear of: the zones it isn't in.
 */
export function placeOnAir(
  devices: { id: string; ap: string; name: string }[],
  boxes: Map<string, Space>,
  pinned: Map<string, Point>,
  avoid: (ap: string) => Space[] = () => [],
): Map<string, Point> {
  const out = new Map<string, Point>();
  // Whole pixels, as positions are saved: the same map places the same way after a reload.
  const whole = (s: Space) => ({ ...s, x: Math.round(s.x), y: Math.round(s.y) });
  const aps = new Map([...boxes].map(([id, s]) => [id, whole(s)]));
  const taken: Space[] = [...aps.values()];
  const hit = (s: Space, t: Space) => s.x < t.x + t.w + 20 && t.x < s.x + s.w + 20 && s.y < t.y + t.h + 16 && t.y < s.y + s.h + 16;
  const dragged: Space[] = [...pinned.values()].map((p) => ({ ...p, w: PILL_W, h: AIR_H - 12 }));
  const underDragged = (p: Point) => dragged.some((t) => p.x < t.x + t.w && t.x < p.x + PILL_W && p.y < t.y + t.h && t.y < p.y + AIR_H - 12);
  const byAP = new Map<string, typeof devices>();
  for (const d of devices) byAP.set(d.ap, [...(byAP.get(d.ap) ?? []), d]);
  // The busiest access point first: it needs the most room.
  for (const [ap, list] of [...byAP].sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]))) {
    const at = aps.get(ap);
    if (!at) continue;
    list.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }) || a.id.localeCompare(b.id));
    const cols = Math.max(1, Math.min(4, Math.ceil(list.length / 8)));
    const w = cols * AIR_W - (AIR_W - PILL_W);
    const h = Math.ceil(list.length / cols) * AIR_H;
    const zones = avoid(ap);
    const free = (s: Space) => ![...taken, ...zones].some((t) => hit(s, t));
    const block = nearestFree(at, w, h, [...taken, ...zones]);
    taken.push(block);
    const cell = (i: number) => ({ x: Math.round(block.x + (i % cols) * AIR_W), y: Math.round(block.y + Math.floor(i / cols) * AIR_H) });
    let spare = Math.ceil(list.length / cols) * cols; // the first cell below the block
    list.forEach((d, i) => {
      if (pinned.has(d.id)) return;
      let p = cell(i);
      // A dragged device sits there: take a cell further down instead.
      for (let tries = 0; underDragged(p) || (p.y >= block.y + block.h && !free({ ...p, w: PILL_W, h: AIR_H - 12 })); tries++) {
        p = cell(spare++);
        if (tries > 400) break;
      }
      out.set(d.id, p);
      if (p.y >= block.y + block.h) taken.push({ ...p, w: PILL_W, h: AIR_H - 12 });
    });
  }
  return out;
}

/** A device's box on the map. */
export interface Placed {
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

/** How picked devices are set out: `count` rows (and as many columns as it takes) or `count` columns (and as many rows). */
export interface Grid {
  by: "rows" | "columns";
  count: number;
  /** Space between columns and between rows, in map pixels. */
  gapX: number;
  gapY: number;
}

export const GAP_MAX = 200;
export const DEFAULT_GRID: Grid = { by: "columns", count: 3, gapX: 24, gapY: 16 };

/**
 * Sets devices out in a grid from the top-left corner of where they stand now.
 * `count` rows fill down a column at a time and grow to the right without
 * limit; `count` columns fill across a row at a time and grow downward. They
 * keep their order on the map (left to right for rows, top to bottom for
 * columns). A column is as wide as its widest card and a row as tall as its
 * tallest, so tall cards never touch what's below them.
 */
export function gridPositions(items: Placed[], grid: Grid): Map<string, Point> {
  if (items.length === 0) return new Map();
  const byRows = grid.by === "rows";
  const sorted = [...items].sort((a, b) => (byRows ? a.x - b.x || a.y - b.y : a.y - b.y || a.x - b.x) || a.id.localeCompare(b.id));
  return gridFrom(sorted, grid, { x: Math.min(...items.map((i) => i.x)), y: Math.min(...items.map((i) => i.y)) });
}

/**
 * An access point's Wi-Fi group (decision 0059): its Wi-Fi devices set out in
 * the Wi-Fi group's grid, in natural name order, from the Wi-Fi group's top-left
 * corner, wherever they stand now. A device that joins slots in by name and
 * one that leaves closes the gap. It is the grid Line up makes.
 */
export function groupPositions(items: { id: string; name: string; w: number; h: number }[], grid: Grid, corner: Point): Map<string, Point> {
  if (items.length === 0) return new Map();
  const sorted = [...items].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }) || a.id.localeCompare(b.id));
  return gridFrom(sorted, grid, corner);
}

/** The grid itself, shared by Line up and Wi-Fi groups: `sorted` fill it in order from the corner. */
function gridFrom(sorted: { id: string; w: number; h: number }[], grid: Grid, { x: x0, y: y0 }: Point): Map<string, Point> {
  const out = new Map<string, Point>();
  const count = Math.min(Math.max(1, Math.round(grid.count)), sorted.length);
  const byRows = grid.by === "rows";
  const cell = (i: number) => (byRows ? { col: Math.floor(i / count), row: i % count } : { col: i % count, row: Math.floor(i / count) });
  const cols = new Map<number, number>(); // column → widest card
  const rows = new Map<number, number>(); // row → tallest card
  sorted.forEach((it, i) => {
    const c = cell(i);
    cols.set(c.col, Math.max(cols.get(c.col) ?? 0, it.w));
    rows.set(c.row, Math.max(rows.get(c.row) ?? 0, it.h));
  });
  const at = (sizes: Map<number, number>, gap: number) => {
    const starts: number[] = [];
    let pos = 0;
    for (let i = 0; i < sizes.size; i++) (starts.push(pos), (pos += (sizes.get(i) ?? 0) + gap));
    return starts;
  };
  const xs = at(cols, Math.max(0, grid.gapX));
  const ys = at(rows, Math.max(0, grid.gapY));
  sorted.forEach((it, i) => {
    const c = cell(i);
    out.set(it.id, { x: x0 + xs[c.col]!, y: y0 + ys[c.row]! });
  });
  return out;
}

/** Which side of its access point a Wi-Fi group sits on (decision 0062). */
export type Side = "below" | "above" | "left" | "right";
/** How far a Wi-Fi group stands off its access point when put on a side. */
export const SIDE_GAP = 50;
type Rect = { x: number; y: number; w: number; h: number };

/** Where a block of `size` goes on `side` of `ap`: centred on that side, `gap` away. */
export function sideCorner(side: Side, ap: Rect, size: { w: number; h: number }, gap = SIDE_GAP): Point {
  const cx = ap.x + ap.w / 2 - size.w / 2;
  const cy = ap.y + ap.h / 2 - size.h / 2;
  switch (side) {
    case "above":
      return { x: cx, y: ap.y - gap - size.h };
    case "left":
      return { x: ap.x - gap - size.w, y: cy };
    case "right":
      return { x: ap.x + ap.w + gap, y: cy };
    default:
      return { x: cx, y: ap.y + ap.h + gap };
  }
}

/** Which side of `ap` a block is on: the way its centre lies furthest, measured in the gap between them. */
export function sideOf(ap: Rect, block: Rect): Side {
  const dx = block.x + block.w / 2 - (ap.x + ap.w / 2);
  const dy = block.y + block.h / 2 - (ap.y + ap.h / 2);
  // Past the access point's own half and the block's: how far apart they are each way.
  const gx = Math.abs(dx) - (ap.w + block.w) / 2;
  const gy = Math.abs(dy) - (ap.h + block.h) / 2;
  if (gx > gy) return dx < 0 ? "left" : "right";
  return dy < 0 ? "above" : "below";
}

/**
 * Where a block that was `was` and is now `size` (its settings changed) goes so it stays on the same side of its
 * access point: the middle of the edge that faces it stays put. Below: the top's middle; above: the bottom's;
 * left: the right edge's; right: the left edge's.
 */
export function keepSide(side: Side, was: Rect, size: { w: number; h: number }): Point {
  const cx = was.x + was.w / 2 - size.w / 2;
  const cy = was.y + was.h / 2 - size.h / 2;
  switch (side) {
    case "above":
      return { x: cx, y: was.y + was.h - size.h };
    case "left":
      return { x: was.x + was.w - size.w, y: cy };
    case "right":
      return { x: was.x, y: cy };
    default:
      return { x: cx, y: was.y };
  }
}

/**
 * The access point whose Wi-Fi devices are exactly the picked ones (decision 0062), or null. Picked that way,
 * however they were picked, Line up arranges that access point's Wi-Fi group. `apOf` is each Wi-Fi device's
 * access point (devices shown for their Wi-Fi alone); `ofAP` the ones on an access point that a Wi-Fi group
 * sets out (not taken out of it).
 */
export function wholeWiFiOf(picked: string[], apOf: Map<string, string>, ofAP: (ap: string) => string[]): string | null {
  const ap = apOf.get(picked[0] ?? "");
  if (!ap || picked.some((id) => apOf.get(id) !== ap)) return null;
  const all = ofAP(ap);
  return all.length === picked.length && all.every((id) => picked.includes(id)) ? ap : null;
}

/** ids by the access point `apOf` gives each, in the order given; those without one are left out. */
function byAP(ids: string[], apOf: Map<string, string>): { ap: string; ids: string[] }[] {
  const out = new Map<string, string[]>();
  for (const id of ids) {
    const ap = apOf.get(id);
    if (ap) out.set(ap, [...(out.get(ap) ?? []), id]);
  }
  return [...out].map(([ap, ids]) => ({ ap, ids }));
}

/**
 * The picks in Select mode with every Wi-Fi group whole (decision 0062): Select works on the map's main devices
 * and never splits a Wi-Fi group, so picking one of its devices picks them all, and dropping one drops them all.
 * `before` and `after` are the picks before and after a change; `members` is each group device's access point.
 */
export function wholeGroups(before: ReadonlySet<string>, after: ReadonlySet<string>, members: Map<string, string>): Set<string> {
  const out = new Set(after);
  for (const { ids } of byAP([...members.keys()], members)) {
    const added = ids.some((id) => after.has(id) && !before.has(id));
    const dropped = ids.some((id) => before.has(id) && !after.has(id));
    if (dropped) ids.forEach((id) => out.delete(id));
    else if (added) ids.forEach((id) => out.add(id));
  }
  return out;
}

/**
 * Wi-Fi devices with a place of their own on an access point with a Wi-Fi group that aren't listed as taken
 * out of it (decision 0062). A place of its own keeps a device out of the grid, so it is out: these are
 * recorded as such, for its panel to say so and offer Add back. Before 0062 a Line up of a group's devices
 * left them like this. `pinned` are the Wi-Fi devices with a saved place on the access point they're on now.
 */
export function strayMembers(pinned: { id: string; ap: string }[], groups: { ap_id: string; out: string[] }[]): { ap: string; ids: string[] }[] {
  const out = new Map(groups.map((c) => [c.ap_id, new Set(c.out)]));
  return byAP(
    pinned.filter((p) => out.has(p.ap) && !out.get(p.ap)!.has(p.id)).map((p) => p.id),
    new Map(pinned.map((p) => [p.id, p.ap])),
  );
}

/** What the map was holding when devices were let go (Select mode or a single drag). */
export interface Drop {
  /** Every device dragged by the reader, where it landed. */
  dragged: Map<string, Point>;
  /** Wi-Fi devices that went along with their dragged access point: device → access point, and where they landed. */
  carried: Map<string, { ap: string; at: Point }>;
  /** Wi-Fi devices that have a saved place (pinned). */
  pinned: Set<string>;
  /** Devices in a Wi-Fi group: device → its access point. */
  members: Map<string, string>;
  /** Where each access point with a Wi-Fi group stands. */
  groups: Map<string, Point>;
}

/** What to do about a drop: places to save, Wi-Fi groups moved (their new offset), devices to ask about. */
export interface DropResult {
  saves: Map<string, Point>;
  moved: { ap: string; dx: number; dy: number }[];
  /** Some of a Wi-Fi group's devices were dragged without the rest: ask whether to take them out of it. */
  takeOut: { ap: string; ids: string[] }[];
}

/**
 * The drop rules for Wi-Fi devices (decisions 0054, 0059), apart from the drag code so they can be tested.
 * - **Carry:** a Wi-Fi device that went along with its access point is saved only if it was pinned; the others
 *   are placed under the access point again, which lets them follow it when they roam. A Wi-Fi group's devices
 *   that went along aren't saved either: the group goes with its access point.
 * - **Move the group:** all of a Wi-Fi group's devices dragged together (without their access point) move the
 *   group: its corner, the top-left of where they landed, is saved relative to the access point. They aren't pinned.
 * - **Remove some:** some of them dragged on their own are to be taken out of the group, if the reader says so
 *   (`takeOut`); they're in `saves`, where they were dropped, and come out of it if the reader says no.
 */
export function dropRules(d: Drop): DropResult {
  const saves = new Map(d.dragged);
  for (const [id, c] of d.carried) if (d.dragged.has(c.ap) && d.pinned.has(id)) saves.set(id, c.at);
  const moved: DropResult["moved"] = [];
  const takeOut: DropResult["takeOut"] = [];
  const byAP = new Map<string, string[]>();
  for (const id of saves.keys()) {
    const ap = d.members.get(id);
    if (ap) byAP.set(ap, [...(byAP.get(ap) ?? []), id]);
  }
  for (const [ap, ids] of byAP) {
    const at = d.groups.get(ap);
    if (saves.has(ap) || !at) {
      ids.forEach((id) => saves.delete(id));
      continue;
    }
    const all = [...d.members].filter(([, a]) => a === ap).map(([id]) => id);
    if (all.every((id) => saves.has(id))) {
      const x = Math.min(...all.map((id) => saves.get(id)!.x));
      const y = Math.min(...all.map((id) => saves.get(id)!.y));
      all.forEach((id) => saves.delete(id));
      moved.push({ ap, dx: Math.round(x - at.x), dy: Math.round(y - at.y) });
      continue;
    }
    takeOut.push({ ap, ids });
  }
  return { saves, moved, takeOut };
}

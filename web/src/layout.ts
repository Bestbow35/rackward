// Automatic placement for map nodes that have no saved position.
//
// - Nothing placed yet: a tree from the router (or the best-connected
//   device), one tier per hop. A device's leaf neighbours (end hosts) sit in
//   a small grid under it so a 24-port switch doesn't make a 24-wide row. An
//   access point's devices stand in one column under it instead (a second
//   column only past 8), so what's on an AP reads at a glance.
// - Some nodes placed: each new node goes under its first placed neighbour,
//   in the first free slot, so nothing that was already placed ever moves.

import type { Point, TopoNode } from "./api";

/** Two devices placed near each other: a cable, or a device and its access point. */
export interface Join {
  a: { device_id: string };
  b: { device_id: string };
}

export const NODE_W = 200;
export const NODE_H = 78;
const COL = NODE_W + 40;
const TIER = 170;
const ROW = NODE_H + 34;
const GRID_COLS = 4;
/** The devices on an access point stand in columns under it, this many to a column (as the Wi-Fi-only ones do). */
const AP_COLUMN = 8;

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
 * node's card is, so nothing is put under a long one. */
export function treeLayout(nodes: TopoNode[], links: Join[], extra: (id: string) => number = () => 0): Map<string, Point> {
  const adj = adjacency(nodes, links);
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const out = new Map<string, Point>();
  const seen = new Set<string>();
  let cursor = 0; // next free column, across components

  // Devices joined to nothing (no cable, no access point) don't each get a
  // tree: they go in one compact grid after the connected parts.
  const loners = nodes.filter((n) => (adj.get(n.id)?.size ?? 0) === 0).sort(byKindThenName);
  for (const n of loners) seen.add(n.id);

  while (seen.size < nodes.length) {
    const rest = nodes.filter((n) => !seen.has(n.id));
    const root = pickRoot(rest, adj);
    if (!root) break;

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
      for (const k of kids) seen.add(k.id);
      children.set(id, kids);
      queue.push(...kids.map((k) => k.id));
    }

    const isLeaf = (id: string) => (children.get(id)?.length ?? 0) === 0;
    // How many columns a node's leaf neighbours take.
    const leafCols = (id: string, leaves: number) =>
      byId.get(id)?.kind === "ap" ? Math.min(GRID_COLS, Math.max(1, Math.ceil(leaves / AP_COLUMN))) : Math.min(GRID_COLS, leaves);
    const width = new Map<string, number>();
    const measure = (id: string): number => {
      const kids = children.get(id) ?? [];
      const inner = kids.filter((k) => !isLeaf(k.id));
      const leaves = kids.length - inner.length;
      const w = Math.max(1, inner.reduce((s, k) => s + measure(k.id), 0) + leafCols(id, leaves));
      width.set(id, w);
      return w;
    };
    const place = (id: string, col: number, y: number) => {
      const w = width.get(id) ?? 1;
      out.set(id, { x: (col + w / 2) * COL - COL / 2, y });
      const kids = children.get(id) ?? [];
      let c = col;
      for (const k of kids.filter((k) => !isLeaf(k.id))) {
        place(k.id, c, y + TIER + extra(id));
        c += width.get(k.id) ?? 1;
      }
      const leaves = kids.filter((k) => isLeaf(k.id));
      const cols = leafCols(id, leaves.length);
      const top = y + TIER + extra(id);
      if (byId.get(id)?.kind === "ap") {
        // Down each column in turn.
        const per = Math.ceil(leaves.length / cols);
        for (let j = 0; j < cols; j++) {
          let at = top;
          for (const k of leaves.slice(j * per, (j + 1) * per)) {
            out.set(k.id, { x: (c + j) * COL, y: at });
            at += ROW + extra(k.id);
          }
        }
      } else {
        let at = top;
        for (let i = 0; i < leaves.length; i += cols) {
          const row = leaves.slice(i, i + cols);
          row.forEach((k, j) => out.set(k.id, { x: (c + j) * COL, y: at }));
          at += ROW + Math.max(...row.map((k) => extra(k.id)));
        }
      }
    };
    measure(root.id);
    place(root.id, cursor, 0);
    cursor += (width.get(root.id) ?? 1) + 1;
  }
  const cols = loners.length > 6 ? 3 : 2;
  loners.forEach((n, i) => out.set(n.id, { x: (cursor + (i % cols)) * COL, y: TIER + Math.floor(i / cols) * ROW }));
  return out;
}

function overlaps(p: Point, taken: Point[]): boolean {
  return taken.some((t) => Math.abs(t.x - p.x) < NODE_W + 20 && Math.abs(t.y - p.y) < NODE_H + 20);
}

/**
 * Returns positions for the nodes that have none, leaving placed nodes where
 * they are. `placed` holds every position already on the map.
 */
export function placeNew(nodes: TopoNode[], links: Join[], placed: Map<string, Point>, extra?: (id: string) => number): Map<string, Point> {
  const todo = nodes.filter((n) => !placed.has(n.id));
  if (todo.length === 0) return new Map();
  if (placed.size === 0) return treeLayout(nodes, links, extra);

  const adj = adjacency(nodes, links);
  const kinds = new Map(nodes.map((n) => [n.id, n.kind]));
  const taken = [...placed.values()];
  const out = new Map<string, Point>();
  const all = () => [...taken, ...out.values()];
  let maxX = Math.max(...taken.map((p) => p.x));
  let minY = Math.min(...taken.map((p) => p.y));

  // Nodes next to a placed one first, so chains of new nodes hang off each other.
  const pending = [...todo].sort(byKindThenName);
  for (let guard = 0; pending.length > 0 && guard < 10_000; guard++) {
    const idx = pending.findIndex((n) => [...(adj.get(n.id) ?? [])].some((m) => placed.has(m) || out.has(m)));
    const n = pending.splice(idx >= 0 ? idx : 0, 1)[0]!;
    const anchorId = [...(adj.get(n.id) ?? [])].find((m) => placed.has(m) || out.has(m));
    const anchor = anchorId ? (placed.get(anchorId) ?? out.get(anchorId)) : undefined;
    let p: Point;
    if (anchor) {
      p = { x: anchor.x, y: anchor.y + TIER };
      // Under an access point: straight down its column, as far as it takes.
      for (let i = 1; kinds.get(anchorId!) === "ap" && overlaps(p, all()) && i < 60; i++) p = { x: anchor.x, y: anchor.y + TIER + i * ROW };
      for (let i = 1; overlaps(p, all()) && i < 400; i++) {
        // spiral outwards: right, left, then a row further down
        const ring = Math.ceil(i / 2);
        const dir = i % 2 === 1 ? 1 : -1;
        p = { x: anchor.x + dir * (ring % 8) * COL, y: anchor.y + TIER + Math.floor(ring / 8) * ROW };
      }
    } else {
      maxX += COL;
      p = { x: maxX, y: minY };
    }
    out.set(n.id, p);
    maxX = Math.max(maxX, p.x);
    minY = Math.min(minY, p.y);
  }
  return out;
}

/** A box on the map. */
interface Space {
  x: number;
  y: number;
  w: number;
  h: number;
}

const AIR_W = 215; // a pill and the space beside it
const AIR_H = 46;

/**
 * Places the devices shown for their Wi-Fi alone: a block under (or else
 * beside) each access point, clear of everything already on the map. These
 * positions aren't saved, so a device follows when it roams. `pinned` are the
 * ones that were dragged: they stay where they were put, their place in the
 * block is left empty, and the others keep clear of them.
 */
export function placeOnAir(
  devices: { id: string; ap: string; name: string }[],
  boxes: Map<string, Space>,
  pinned: Map<string, Point>,
): Map<string, Point> {
  const out = new Map<string, Point>();
  // Whole pixels, as positions are saved: the same map places the same way after a reload.
  const whole = (s: Space) => ({ ...s, x: Math.round(s.x), y: Math.round(s.y) });
  const aps = new Map([...boxes].map(([id, s]) => [id, whole(s)]));
  const taken: Space[] = [...aps.values()];
  const hit = (s: Space, t: Space) => s.x < t.x + t.w + 20 && t.x < s.x + s.w + 20 && s.y < t.y + t.h + 16 && t.y < s.y + s.h + 16;
  const free = (s: Space) => !taken.some((t) => hit(s, t));
  const dragged: Space[] = [...pinned.values()].map((p) => ({ ...p, w: NODE_W, h: AIR_H - 12 }));
  const underDragged = (p: Point) => dragged.some((t) => p.x < t.x + t.w && t.x < p.x + NODE_W && p.y < t.y + t.h && t.y < p.y + AIR_H - 12);
  const byAP = new Map<string, typeof devices>();
  for (const d of devices) byAP.set(d.ap, [...(byAP.get(d.ap) ?? []), d]);
  // The busiest access point first: it needs the most room.
  for (const [ap, list] of [...byAP].sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]))) {
    const at = aps.get(ap);
    if (!at) continue;
    list.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }) || a.id.localeCompare(b.id));
    const cols = Math.max(1, Math.min(4, Math.ceil(list.length / 8)));
    const w = cols * AIR_W - (AIR_W - NODE_W);
    const h = Math.ceil(list.length / cols) * AIR_H;
    const cx = at.x + at.w / 2;
    const foot = at.y + at.h;
    // The nearest free spot to just below the access point; below is preferred to beside, beside to above.
    let best: Space | undefined;
    let bestCost = Infinity;
    for (let dy = -h - at.h - 600; dy <= 2400; dy += 40) {
      for (let dx = -2400; dx <= 2400; dx += 60) {
        const s = { x: cx - w / 2 + dx, y: foot + 50 + dy, w, h };
        const cost = Math.abs(dx) * 1.2 + (dy >= 0 ? dy : -dy * 1.8);
        if (cost < bestCost && free(s)) (best = s), (bestCost = cost);
      }
    }
    // A map with no room that close: below everything.
    best ??= { x: cx - w / 2, y: Math.max(...taken.map((t) => t.y + t.h)) + 60, w, h };
    taken.push(best);
    const block = best;
    const cell = (i: number) => ({ x: Math.round(block.x + (i % cols) * AIR_W), y: Math.round(block.y + Math.floor(i / cols) * AIR_H) });
    let spare = Math.ceil(list.length / cols) * cols; // the first cell below the block
    list.forEach((d, i) => {
      if (pinned.has(d.id)) return;
      let p = cell(i);
      // A dragged device sits there: take a cell further down instead.
      for (let tries = 0; underDragged(p) || (p.y >= block.y + block.h && !free({ ...p, w: NODE_W, h: AIR_H - 12 })); tries++) {
        p = cell(spare++);
        if (tries > 400) break;
      }
      out.set(d.id, p);
      if (p.y >= block.y + block.h) taken.push({ ...p, w: NODE_W, h: AIR_H - 12 });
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
  const out = new Map<string, Point>();
  if (items.length === 0) return out;
  const count = Math.min(Math.max(1, Math.round(grid.count)), items.length);
  const byRows = grid.by === "rows";
  const sorted = [...items].sort((a, b) => (byRows ? a.x - b.x || a.y - b.y : a.y - b.y || a.x - b.x) || a.id.localeCompare(b.id));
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
  const x0 = Math.min(...items.map((i) => i.x));
  const y0 = Math.min(...items.map((i) => i.y));
  sorted.forEach((it, i) => {
    const c = cell(i);
    out.set(it.id, { x: x0 + xs[c.col]!, y: y0 + ys[c.row]! });
  });
  return out;
}

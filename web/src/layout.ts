// Automatic placement for map nodes that have no saved position.
//
// - Nothing placed yet: a tree from the router (or the best-connected
//   device), one tier per hop. A device's leaf neighbours (end hosts) sit in
//   a small grid under it so a 24-port switch doesn't make a 24-wide row.
// - Some nodes placed: each new node goes under its first placed neighbour,
//   in the first free slot, so nothing that was already placed ever moves.

import type { Point, TopoLink, TopoNode } from "./api";

export const NODE_W = 200;
export const NODE_H = 78;
const COL = NODE_W + 40;
const TIER = 170;
const ROW = NODE_H + 34;
const GRID_COLS = 4;

const kindRank: Record<string, number> = { router: 0, switch: 1, server: 2, nas: 3, ap: 4, unmanaged: 5, other: 6, client: 7 };

function byKindThenName(a: TopoNode, b: TopoNode): number {
  return (kindRank[a.kind] ?? 9) - (kindRank[b.kind] ?? 9) || a.name.localeCompare(b.name);
}

function adjacency(nodes: TopoNode[], links: TopoLink[]): Map<string, Set<string>> {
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
export function treeLayout(nodes: TopoNode[], links: TopoLink[], extra: (id: string) => number = () => 0): Map<string, Point> {
  const adj = adjacency(nodes, links);
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const out = new Map<string, Point>();
  const seen = new Set<string>();
  let cursor = 0; // next free column, across components

  // Devices with no cable at all (wireless cameras, sensors…) don't each
  // get a tree: they go in one compact grid after the connected parts.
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
    const width = new Map<string, number>();
    const measure = (id: string): number => {
      const kids = children.get(id) ?? [];
      const inner = kids.filter((k) => !isLeaf(k.id));
      const leaves = kids.length - inner.length;
      const w = Math.max(1, inner.reduce((s, k) => s + measure(k.id), 0) + Math.min(GRID_COLS, leaves));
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
      const cols = Math.min(GRID_COLS, leaves.length);
      let top = y + TIER + extra(id);
      for (let i = 0; i < leaves.length; i += cols) {
        const row = leaves.slice(i, i + cols);
        row.forEach((k, j) => out.set(k.id, { x: (c + j) * COL, y: top }));
        top += ROW + Math.max(...row.map((k) => extra(k.id)));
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
export function placeNew(nodes: TopoNode[], links: TopoLink[], placed: Map<string, Point>, extra?: (id: string) => number): Map<string, Point> {
  const todo = nodes.filter((n) => !placed.has(n.id));
  if (todo.length === 0) return new Map();
  if (placed.size === 0) return treeLayout(nodes, links, extra);

  const adj = adjacency(nodes, links);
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

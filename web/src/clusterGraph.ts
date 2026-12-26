// The Cluster page's drawing (decision 0139): names on the left, apps in the middle, what they use on the right. Pure;
// ClusterGraphPage.tsx draws it.
import type { ClusterDTO, ClusterEdge, ClusterNode } from "./api";

export const CARD = { w: 236, h: 58 };
const GAP_X = 96;
const GAP_Y = 12;
const TOP = 34; // the columns' titles
export const COLUMNS = ["Names", "Apps", "Databases and services"];

export interface ClusterFilter {
  /** "" = every namespace. */
  ns: string;
  q: string;
  /** Kubernetes' own parts too. */
  system: boolean;
  /** Also the ones nothing leads to and that use nothing. */
  alone: boolean;
}

export interface Placed {
  node: ClusterNode;
  x: number;
  y: number;
}

export interface ClusterView {
  placed: Placed[];
  edges: ClusterEdge[];
  w: number;
  h: number;
  /** Apps left out because nothing links them. */
  alone: number;
}

/** What the filter lets through, with the neighbours of what it finds, and where each card goes. */
export function clusterView(c: ClusterDTO, f: ClusterFilter): ClusterView {
  const byId = new Map(c.nodes.filter((n) => f.system || !n.system).map((n) => [n.id, n]));
  const links = c.edges.filter((e) => byId.has(e.from) && byId.has(e.to));
  const q = f.q.trim().toLowerCase();
  const near = new Map<string, Set<string>>();
  for (const e of links) for (const [a, b] of [[e.from, e.to], [e.to, e.from]] as const) near.set(a, (near.get(a) ?? new Set()).add(b));
  const hit = (n: ClusterNode) =>
    (!f.ns || n.namespace === f.ns) && (!q || [n.name, n.namespace ?? "", n.role, n.kind, n.image ?? ""].some((x) => x.toLowerCase().includes(q)));
  const kept = new Set<string>();
  let alone = 0;
  for (const n of byId.values()) {
    if (!hit(n)) continue;
    // Something wrong is always shown.
    if (!near.has(n.id) && !f.alone && !q && n.status !== "down" && n.status !== "warning") {
      alone++;
      continue;
    }
    kept.add(n.id);
    if (f.ns || q) near.get(n.id)?.forEach((id) => kept.add(id));
  }
  const edges = links.filter((e) => kept.has(e.from) && kept.has(e.to));

  // Apps in order of namespace; the others next to what they are linked to, so fewer lines cross. Cards without a line go last.
  const cols: ClusterNode[][] = [[], [], []];
  for (const id of kept) {
    const n = byId.get(id)!;
    cols[n.layer]?.push(n);
  }
  const linked = new Set(edges.flatMap((e) => [e.from, e.to]));
  const label = (n: ClusterNode) => `${n.namespace ?? ""}/${n.name}`;
  const byLabel = (a: ClusterNode, b: ClusterNode) => Number(linked.has(b.id)) - Number(linked.has(a.id)) || label(a).localeCompare(label(b));
  cols[1]!.sort(byLabel);
  const row = new Map(cols[1]!.map((n, i) => [n.id, i]));
  for (const col of [cols[0]!, cols[2]!]) {
    const at = new Map(
      col.map((n) => {
        const rows = [...(near.get(n.id) ?? [])].map((id) => row.get(id)).filter((x): x is number => x !== undefined);
        return [n.id, rows.length ? rows.reduce((a, b) => a + b, 0) / rows.length : Infinity];
      }),
    );
    col.sort((a, b) => {
      const [x, y] = [at.get(a.id)!, at.get(b.id)!];
      return x === y ? byLabel(a, b) : x - y;
    });
  }
  const placed = cols.flatMap((col, i) => col.map((node, j) => ({ node, x: i * (CARD.w + GAP_X), y: TOP + j * (CARD.h + GAP_Y) })));
  const most = Math.max(1, ...cols.map((x) => x.length));
  // Room on the right for lines between two cards of the last column.
  return { placed, edges, alone, w: 3 * CARD.w + 2 * GAP_X + 48, h: TOP + most * (CARD.h + GAP_Y) };
}

/** A line from a card to a card: across to the next column, or out and back within one. */
export function edgePath(a: Placed, b: Placed): string {
  const y1 = a.y + CARD.h / 2;
  const y2 = b.y + CARD.h / 2;
  if (a.x === b.x) {
    const x = a.x + CARD.w;
    return `M ${x} ${y1} C ${x + 44} ${y1}, ${x + 44} ${y2}, ${x} ${y2}`;
  }
  const right = a.x < b.x;
  const x1 = right ? a.x + CARD.w : a.x;
  const x2 = right ? b.x : b.x + CARD.w;
  const m = (x1 + x2) / 2;
  return `M ${x1} ${y1} C ${m} ${y1}, ${m} ${y2}, ${x2} ${y2}`;
}

/** How a use is known, in words. */
export function edgeText(e: ClusterEdge): string {
  if (e.via === "traffic") {
    const n = e.requests ?? 0;
    return `${n.toLocaleString()} request${n === 1 ? "" : "s"} in the last hour${e.errors ? `, ${e.errors.toLocaleString()} failed` : ""}`;
  }
  if (e.via === "ingress") return e.protocol.toUpperCase();
  return e.env ? `set in ${e.env}` : e.protocol;
}

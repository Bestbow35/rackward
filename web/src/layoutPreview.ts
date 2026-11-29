// Client-side copy of internal/faceplate place() for the layout editor's
// preview. The server stays the authority: saving re-resolves on the server.
import type { Block, FaceplateGroup, Layout } from "./api";

export function previewBlocks(l: Layout): Block[] {
  const out: Block[] = [];
  let slot = 0;
  for (const g of l.groups) {
    const count = Math.max(0, Math.min(512, Math.floor(g.count || 0)));
    const rows = Math.max(1, Math.min(8, Math.floor(g.rows || 1)));
    const order = g.order || (rows > 1 ? "odd-top" : "sequential");
    const cols = Math.max(1, Math.ceil(count / rows));
    let clusterCols = 0;
    if (g.cluster && g.cluster > 0) {
      clusterCols = order === "odd-top" ? Math.max(1, Math.floor(g.cluster / rows)) : g.cluster;
      if (clusterCols >= cols) clusterCols = 0;
    }
    const start = g.start && g.start > 0 ? g.start : slot + 1;
    const b: Block = { type: g.type, label: g.label, rows, cols, cluster_cols: clusterCols || undefined, ports: [] };
    for (let i = 0; i < count; i++) {
      slot++;
      const n = start + i;
      const [row, col] = order === "odd-top" ? [i % rows, Math.floor(i / rows)] : [Math.floor(i / cols), i % cols];
      b.ports.push({ slot, number: n, row, col, kind: g.type, label: g.label && count === 1 ? g.label : String(n) });
    }
    out.push(b);
  }
  return out;
}

export const groupTypes = ["rj45", "sfp", "sfp+", "sfp28", "qsfp", "qsfp+", "qsfp28"];

export function newGroup(prev?: FaceplateGroup): FaceplateGroup {
  return { type: prev?.type ?? "rj45", count: 4, rows: 1, order: "sequential" };
}

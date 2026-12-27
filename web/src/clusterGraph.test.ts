import { describe, expect, it } from "vitest";
import type { ClusterDTO, ClusterNode } from "./api";
import { clusterView, edgeText, laneOrder } from "./clusterGraph";

const node = (id: string, layer: number, p: Partial<ClusterNode> = {}): ClusterNode => ({
  id, name: id.split("/")[1]!, namespace: id.split("/")[0], kind: "Deployment", role: "app", layer, status: "up", ready: 1, want: 1, reasons: [], hosts: [], ...p,
});
const c: ClusterDTO = {
  source: "k3s", read_at: "", namespaces: ["a", "b", "kube-system"],
  nodes: [node("a/web", 1), node("b/shop", 1), node("a/idle", 1), node("a/broken", 1, { status: "down" }), node("a/db", 2), node("b/cache", 2), node("kube-system/dns", 2, { system: true }),
    { ...node("domain/web.example", 0), kind: "domain", namespace: undefined, status: undefined }],
  edges: [
    { from: "domain/web.example", to: "a/web", protocol: "https", via: "ingress" },
    { from: "a/web", to: "a/db", protocol: "postgres", via: "env", env: "DB_URL" },
    { from: "b/shop", to: "b/cache", protocol: "redis", via: "traffic", requests: 1200, errors: 3 },
  ],
};
const ids = (f: Partial<Parameters<typeof clusterView>[1]>) => {
  const v = clusterView(c, { ns: "", q: "", system: false, alone: false, ...f });
  return [...v.placed.map((p) => p.node.id), ...v.loose.map((n) => n.id)].sort();
};

describe("clusterView", () => {
  it("leaves out Kubernetes' own parts and healthy apps without a line, and counts those", () => {
    expect(ids({})).toEqual(["a/broken", "a/db", "a/web", "b/cache", "b/shop", "domain/web.example"]);
    expect(clusterView(c, { ns: "", q: "", system: false, alone: false }).alone).toBe(1);
    expect(ids({ alone: true, system: true })).toHaveLength(8);
  });
  it("keeps the neighbours of what a filter finds", () => {
    expect(ids({ ns: "b" })).toEqual(["b/cache", "b/shop"]);
    expect(ids({ q: "db" })).toEqual(["a/db", "a/web"]);
    expect(ids({ q: "idle" })).toEqual(["a/idle"]);
  });
  // Every corner of a cable's line.
  const corners = (d: string) => [...d.matchAll(/(-?[\d.]+) (-?[\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])] as const);
  it("never lets a card cover another one, or a cable", () => {
    const direct = { ...c, edges: [...c.edges, { from: "domain/web.example", to: "a/idle", protocol: "https", via: "ingress" as const }, { from: "a/idle", to: "a/web", protocol: "http", via: "env" as const },
      { from: "domain/db.example", to: "a/db", protocol: "https", via: "ingress" as const }, { from: "b/cache", to: "a/db", protocol: "http", via: "env" as const }],
      nodes: [...c.nodes, { ...node("domain/db.example", 0), kind: "domain", namespace: undefined }] };
    for (const width of [0, 1000, 2000]) {
      const v = clusterView(direct, { ns: "", q: "", system: true, alone: true }, width);
      expect(v.w).toBeGreaterThanOrEqual(width);
      for (const p of v.placed) {
        expect(v.placed.filter((o) => o !== p && o.x < p.x + p.w && p.x < o.x + o.w && o.y < p.y + p.h && p.y < o.y + o.h)).toEqual([]);
        expect(p.x + p.w).toBeLessThanOrEqual(v.w);
        expect(p.y + p.h).toBeLessThanOrEqual(v.h);
      }
      expect(v.cables.flatMap((x) => x.parts)).toHaveLength(v.edges.length);
      for (const part of v.cables.flatMap((x) => x.parts)) {
        expect(part.d).not.toContain("NaN");
        const at = corners(part.d);
        for (const p of v.placed) {
          expect(at.some(([x, y]) => x > p.x && x < p.x + p.w && y > p.y && y < p.y + p.h), `${part.edge.from} to ${part.edge.to} at ${p.node.id}`).toBe(false);
          // A straight stretch past a column runs between its cards.
          at.slice(1).forEach(([x, y], i) => {
            const [x0, y0] = at[i]!;
            if (y0 === y) expect(Math.min(x, x0) < p.x && Math.max(x, x0) > p.x + p.w && y > p.y && y < p.y + p.h).toBe(false);
          });
        }
      }
    }
  });
  it("puts a name beside its app, and what only others use on the right", () => {
    const v = clusterView(c, { ns: "", q: "", system: false, alone: false });
    const at = new Map(v.placed.map((p) => [p.node.id, p]));
    const mid = (id: string) => at.get(id)!.y + at.get(id)!.h / 2;
    expect(mid("domain/web.example")).toBe(mid("a/web"));
    expect(at.get("a/db")!.x).toBeGreaterThan(at.get("a/web")!.x);
    expect(v.cols.map((x) => x.title)).toEqual(["Names", "Apps", "What they use"]);
    expect(v.loose.map((n) => n.id)).toEqual(["a/broken"]);
  });
  it("shows only what is down, with its neighbours", () => {
    expect(clusterView(c, { ns: "", q: "", system: false, alone: false, only: "down" }).loose.map((n) => n.id)).toEqual(["a/broken"]);
  });
});

it("orders the lanes so that fewer cables cross", () => {
  // With b's lane on the left, a's cable would cross it going in and b's would cross a's going out.
  expect(laneOrder([{ to: "b", left: [5], right: [30] }, { to: "a", left: [10], right: [50] }])).toEqual(["a", "b"]);
});

it("says how a use is known", () => {
  expect(c.edges.map(edgeText)).toEqual(["HTTPS", "set in DB_URL", "1,200 requests in the last hour, 3 failed"]);
});

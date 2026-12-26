import { describe, expect, it } from "vitest";
import type { ClusterDTO, ClusterNode } from "./api";
import { clusterView, edgePath, edgeText } from "./clusterGraph";

const node = (id: string, layer: number, p: Partial<ClusterNode> = {}): ClusterNode => ({
  id, name: id.split("/")[1]!, namespace: id.split("/")[0], kind: "Deployment", role: "app", layer, status: "up", ready: 1, want: 1, reasons: [], hosts: [], ...p,
});
const c: ClusterDTO = {
  source: "k3s", read_at: "", namespaces: ["a", "b", "kube-system"],
  nodes: [node("a/web", 1), node("b/shop", 1), node("a/idle", 1), node("a/broken", 1, { status: "down" }), node("a/db", 2), node("b/cache", 2), node("kube-system/dns", 2, { system: true }),
    { ...node("domain/web.example", 0), namespace: undefined, status: undefined }],
  edges: [
    { from: "domain/web.example", to: "a/web", protocol: "https", via: "ingress" },
    { from: "a/web", to: "a/db", protocol: "postgres", via: "env", env: "DB_URL" },
    { from: "b/shop", to: "b/cache", protocol: "redis", via: "traffic", requests: 1200, errors: 3 },
  ],
};
const ids = (f: Partial<Parameters<typeof clusterView>[1]>) => clusterView(c, { ns: "", q: "", system: false, alone: false, ...f }).placed.map((p) => p.node.id).sort();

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
  it("never puts two cards on one place, and draws every line", () => {
    const v = clusterView(c, { ns: "", q: "", system: true, alone: true });
    expect(new Set(v.placed.map((p) => `${p.x},${p.y}`)).size).toBe(v.placed.length);
    const at = new Map(v.placed.map((p) => [p.node.id, p]));
    for (const e of v.edges) expect(edgePath(at.get(e.from)!, at.get(e.to)!)).not.toContain("NaN");
  });
});

it("says how a use is known", () => {
  expect(c.edges.map(edgeText)).toEqual(["HTTPS", "set in DB_URL", "1,200 requests in the last hour, 3 failed"]);
});

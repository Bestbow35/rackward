import { describe, expect, it } from "vitest";

import type { TopoNode } from "./api";
import { gridPositions, NODE_H, NODE_W, placeNew, treeLayout, type Join } from "./layout";

const node = (id: string, kind: string): TopoNode => ({ id, kind, name: id }) as TopoNode;
const join = (a: string, b: string): Join => ({ a: { device_id: a }, b: { device_id: b } });

/** A router, a switch, two access points and a second switch, with devices on the access points. */
function lab(onAP1: number, onAP2 = 3) {
  const nodes = [node("rt", "router"), node("sw", "switch"), node("ap1", "ap"), node("ap2", "ap"), node("sw2", "switch")];
  const links = [join("rt", "sw"), join("sw", "ap1"), join("sw", "ap2"), join("sw", "sw2")];
  for (let i = 0; i < onAP1; i++) (nodes.push(node(`c${i}`, "client")), links.push(join("ap1", `c${i}`)));
  for (let i = 0; i < onAP2; i++) (nodes.push(node(`d${i}`, "client")), links.push(join("ap2", `d${i}`)));
  for (let i = 0; i < 5; i++) (nodes.push(node(`e${i}`, "client")), links.push(join("sw2", `e${i}`)));
  return { nodes, links };
}

const overlapping = (ps: Map<string, { x: number; y: number }>) => {
  const all = [...ps.entries()];
  let n = 0;
  for (let i = 0; i < all.length; i++)
    for (let j = i + 1; j < all.length; j++)
      if (Math.abs(all[i]![1].x - all[j]![1].x) < NODE_W && Math.abs(all[i]![1].y - all[j]![1].y) < NODE_H) n++;
  return n;
};

describe("treeLayout", () => {
  it("stands an access point's devices in one column under it", () => {
    const { nodes, links } = lab(5);
    const p = treeLayout(nodes, links);
    const ap = p.get("ap2")!;
    const xs = new Set(["d0", "d1", "d2"].map((id) => p.get(id)!.x));
    expect(xs.size).toBe(1);
    expect([...xs][0]).toBe(ap.x);
    const ys = ["d0", "d1", "d2"].map((id) => p.get(id)!.y);
    expect(ys).toEqual([...ys].sort((a, b) => a - b));
    expect(ys[0]).toBeGreaterThan(ap.y);
  });

  it("starts a second column only past eight, and nothing overlaps", () => {
    const { nodes, links } = lab(11);
    const p = treeLayout(nodes, links);
    const cols = new Set(Array.from({ length: 11 }, (_, i) => p.get(`c${i}`)!.x));
    expect(cols.size).toBe(2);
    expect(lab(8).nodes.length).toBeGreaterThan(0);
    const eight = treeLayout(lab(8).nodes, lab(8).links);
    expect(new Set(Array.from({ length: 8 }, (_, i) => eight.get(`c${i}`)!.x)).size).toBe(1);
    expect(overlapping(p)).toBe(0);
  });

  it("keeps the grid of four for other devices", () => {
    const { nodes, links } = lab(2);
    const p = treeLayout(nodes, links);
    expect(new Set(Array.from({ length: 5 }, (_, i) => p.get(`e${i}`)!.x)).size).toBe(4);
  });

  it("sorts names naturally", () => {
    const { nodes, links } = lab(11);
    const p = treeLayout(nodes, links);
    // c2 stands above c10 in the column
    expect(p.get("c2")!.y).toBeLessThan(p.get("c10")!.y);
  });
});

describe("placeNew", () => {
  it("puts a new device at the bottom of its access point's column", () => {
    const { nodes, links } = lab(5);
    const placed = treeLayout(nodes, links);
    const more = [...nodes, node("new", "client")];
    const p = placeNew(more, [...links, join("ap2", "new")], placed).get("new")!;
    const ap = placed.get("ap2")!;
    const lowest = Math.max(...["d0", "d1", "d2"].map((id) => placed.get(id)!.y));
    expect(p.x).toBe(ap.x);
    expect(p.y).toBeGreaterThan(lowest);
  });

  it("never moves what is placed", () => {
    const { nodes, links } = lab(3);
    const placed = treeLayout(nodes, links);
    expect(placeNew(nodes, links, placed).size).toBe(0);
  });
});

describe("gridPositions", () => {
  const box = (id: string, x: number, y: number, w = NODE_W, h = NODE_H) => ({ id, x, y, w, h });
  const six = [box("a", 0, 0), box("b", 10, 5), box("c", 20, 9), box("d", 30, 4), box("e", 40, 2), box("f", 50, 1)];

  it("makes N columns and grows downward without limit", () => {
    const p = gridPositions(six, { by: "columns", count: 3, gapX: 10, gapY: 6 });
    const xs = new Set([...p.values()].map((q) => q.x));
    const ys = new Set([...p.values()].map((q) => q.y));
    expect(xs.size).toBe(3);
    expect(ys.size).toBe(2);
    const more = gridPositions([...six, box("g", 60, 0), box("h", 70, 0), box("i", 80, 0)], { by: "columns", count: 3, gapX: 10, gapY: 6 });
    expect(new Set([...more.values()].map((q) => q.x)).size).toBe(3);
    expect(new Set([...more.values()].map((q) => q.y)).size).toBe(3);
  });

  it("makes N rows and grows sideways without limit", () => {
    const p = gridPositions(six, { by: "rows", count: 2, gapX: 10, gapY: 6 });
    expect(new Set([...p.values()].map((q) => q.y)).size).toBe(2);
    expect(new Set([...p.values()].map((q) => q.x)).size).toBe(3);
    const more = gridPositions([...six, box("g", 60, 0), box("h", 70, 0)], { by: "rows", count: 2, gapX: 10, gapY: 6 });
    expect(new Set([...more.values()].map((q) => q.x)).size).toBe(4);
  });

  it("one row and one column are the extremes", () => {
    const row = gridPositions(six, { by: "rows", count: 1, gapX: 10, gapY: 6 });
    expect(new Set([...row.values()].map((q) => q.y)).size).toBe(1);
    const col = gridPositions(six, { by: "columns", count: 1, gapX: 10, gapY: 6 });
    expect(new Set([...col.values()].map((q) => q.x)).size).toBe(1);
  });

  it("uses the spacing asked for, in each direction on its own", () => {
    const p = gridPositions([box("a", 0, 0), box("b", 0, 0), box("c", 0, 0), box("d", 0, 0)], { by: "columns", count: 2, gapX: 30, gapY: 7 });
    const at = (id: string) => p.get(id)!;
    expect(at("b").x - at("a").x).toBe(NODE_W + 30);
    expect(at("c").y - at("a").y).toBe(NODE_H + 7);
    const tight = gridPositions([box("a", 0, 0), box("b", 0, 0)], { by: "rows", count: 1, gapX: 0, gapY: 0 });
    expect(tight.get("b")!.x - tight.get("a")!.x).toBe(NODE_W);
  });

  it("sizes a column by its widest card and a row by its tallest", () => {
    const p = gridPositions([box("a", 0, 0, 200, 300), box("b", 0, 0, 200, 80), box("c", 0, 0, 200, 80), box("d", 0, 0, 200, 80)], { by: "columns", count: 2, gapX: 0, gapY: 10 });
    // a and b share row 0 (300 tall): c and d start below it, not below b
    expect(p.get("c")!.y).toBe(310);
    expect(p.get("d")!.y).toBe(310);
  });

  it("starts at the top-left of where they were and never asks for more rows than devices", () => {
    const p = gridPositions([box("a", 500, 400), box("b", 900, 100)], { by: "columns", count: 9, gapX: 24, gapY: 16 });
    expect(Math.min(...[...p.values()].map((q) => q.x))).toBe(500);
    expect(Math.min(...[...p.values()].map((q) => q.y))).toBe(100);
    expect(new Set([...p.values()].map((q) => q.y)).size).toBe(1);
  });
});

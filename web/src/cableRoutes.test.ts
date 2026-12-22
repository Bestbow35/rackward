import { describe, expect, it } from "vitest";

import { routeCables, type Cable } from "./cableRoutes";
import type { Box } from "./snap";

const cable = (id: string, source: string, target: string, x: Partial<Cable> = {}): Cable => ({ id, source, target, offset: 0, aLabel: "", bLabel: "", midLabel: "", ...x });
const card = (x: number, y: number, h = 100): Box => ({ x, y, w: 230, h });
const pill = (x: number, y: number): Box => ({ x, y, w: 160, h: 35 });
/** The corners and ends of a path. */
const points = (path: string) => [...path.matchAll(/[MLQ] (-?[\d.]+),(-?[\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])] as const);

describe("routeCables", () => {
  it("runs down, across and down, with only right angles", () => {
    const boxes = new Map([["a", card(0, 0)], ["b", card(600, 300)]]);
    const corners = [...routeCables(boxes, [cable("1", "a", "b")]).get("1")!.path.matchAll(/Q (-?[\d.]+),(-?[\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])]);
    expect(corners).toHaveLength(2);
    expect(corners[0]![0]).toBe(115); // under the middle of a
    expect(corners[1]![0]).toBe(715); // over the middle of b
    expect(corners[0]![1]).toBe(corners[1]![1]);
  });

  it("goes the same way whichever end is the source", () => {
    const boxes = new Map([["a", card(0, 0)], ["b", card(600, 300)]]);
    const there = points(routeCables(boxes, [cable("1", "a", "b")]).get("1")!.path);
    const back = points(routeCables(boxes, [cable("1", "b", "a")]).get("1")!.path);
    expect(back[0]).toEqual(there[there.length - 1]);
    expect(back[back.length - 1]).toEqual(there[0]);
  });

  it("enters a client, and a card under another one, from the side", () => {
    const boxes = new Map([["sw", card(0, 0)], ["p", pill(300, 300)], ["top", card(600, 300)], ["low", card(600, 428)]]);
    const r = routeCables(boxes, [cable("1", "sw", "p"), cable("2", "sw", "top"), cable("3", "sw", "low")]);
    const end = (id: string) => points(r.get(id)!.path).at(-1);
    expect(end("1")).toEqual([300, 317.5]);
    expect(end("2")).toEqual([715, 300]);
    expect(end("3")).toEqual([600, 458]);
  });

  it("draws a straight cable between devices side by side, and everywhere when asked", () => {
    const boxes = new Map([["a", card(0, 0)], ["b", card(600, 20)], ["c", card(600, 400)]]);
    expect(routeCables(boxes, [cable("1", "a", "b")]).get("1")!.path).not.toContain("Q");
    expect(routeCables(boxes, [cable("1", "a", "c")], false).get("1")!.path).not.toContain("Q");
  });

  it("gives each cable its own lane and never lets two from one device cross", () => {
    const boxes = new Map([["sw", card(800, 0)], ...[0, 300, 600, 1000, 1300, 1600].map((x, i) => [`d${i}`, card(x, 300)] as [string, Box])]);
    const r = routeCables(boxes, Array.from({ length: 6 }, (_, i) => cable(`c${i}`, "sw", `d${i}`)));
    const lanes = Array.from({ length: 6 }, (_, i) => Number(/Q -?[\d.]+,(-?[\d.]+)/.exec(r.get(`c${i}`)!.path)![1]));
    expect(lanes[0]).toBeLessThan(lanes[1]!); // the furthest is nearest the device
    expect(lanes[1]).toBeLessThan(lanes[2]!);
    expect(lanes[5]).toBeLessThan(lanes[4]!);
    expect(Math.max(...lanes)).toBeLessThan(300);
  });

  it("ends cables from two devices apart on the one they share", () => {
    const boxes = new Map([["a", card(0, 0)], ["b", card(600, 0)], ["c", card(300, 300)]]);
    const r = routeCables(boxes, [cable("1", "a", "c"), cable("2", "b", "c")]);
    expect(points(r.get("1")!.path).at(-1)![0]).toBeLessThan(points(r.get("2")!.path).at(-1)![0]);
  });

  it("never puts one port label on another: it slides, or says there's no room", () => {
    const boxes = new Map([["sw", card(0, 0)], ...Array.from({ length: 7 }, (_, i) => [`p${i}`, pill(300, 250 + i * 46)] as [string, Box])]);
    const r = [...routeCables(boxes, Array.from({ length: 7 }, (_, i) => cable(`c${i}`, "sw", `p${i}`, { aLabel: `Port ${i}` }))).values()].filter((x) => !x.tightA);
    for (const p of r) for (const q of r) if (p !== q) expect(Math.abs(p.la.x - q.la.x) > 40 || Math.abs(p.la.y - q.la.y) >= 17).toBe(true);
    expect(r.length).toBeGreaterThan(1);
  });
});

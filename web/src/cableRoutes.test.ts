import { describe, expect, it } from "vitest";

import { routeCables, type Cable } from "./cableRoutes";
import type { Box } from "./snap";

/** Kept out of bundles, as a cable between two switches is. */
const alone = { backbone: true };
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
    const r = routeCables(boxes, [cable("1", "sw", "p", alone), cable("2", "sw", "top", alone), cable("3", "sw", "low", alone)]);
    const end = (id: string) => points(r.get(id)!.path).at(-1);
    expect(end("1")).toEqual([300, 317.5]);
    expect(end("2")).toEqual([715, 300]);
    expect(end("3")).toEqual([600, 458]);
  });

  it("draws a level line between devices side by side, and a straight cable everywhere when asked", () => {
    const boxes = new Map([["a", card(0, 0)], ["b", card(600, 20)], ["c", card(600, 400)]]);
    const [from, to] = points(routeCables(boxes, [cable("1", "a", "b")]).get("1")!.path);
    expect([from![0], to![0]]).toEqual([230, 600]);
    expect(from![1]).toBe(to![1]);
    expect(routeCables(boxes, [cable("1", "a", "c")], false).get("1")!.path).not.toContain("Q");
  });

  it("gives each cable its own lane and never lets two from one device cross", () => {
    const boxes = new Map([["sw", card(800, 0)], ...[0, 300, 600, 1000, 1300, 1600].map((x, i) => [`d${i}`, card(x, 300)] as [string, Box])]);
    const r = routeCables(boxes, Array.from({ length: 6 }, (_, i) => cable(`c${i}`, "sw", `d${i}`, alone)));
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
    const r = [...routeCables(boxes, Array.from({ length: 7 }, (_, i) => cable(`c${i}`, "sw", `p${i}`, { ...alone, aLabel: `Port ${i}` }))).values()].filter((x) => !x.tightA);
    for (const p of r) for (const q of r) if (p !== q) expect(Math.abs(p.la.x - q.la.x) > 40 || Math.abs(p.la.y - q.la.y) >= 17).toBe(true);
    expect(r.length).toBeGreaterThan(1);
  });

  it("keeps eight lanes on one side apart in the gap of a row", () => {
    const kids = Array.from({ length: 8 }, (_, i) => i);
    const boxes = new Map([["sw", card(0, 0)], ...kids.map((i) => [`k${i}`, card(300 + i * 274, 180)] as const)]);
    const r = routeCables(boxes, kids.map((i) => cable(`c${i}`, "sw", `k${i}`, alone)));
    const lanes = kids.map((i) => [...r.get(`c${i}`)!.path.matchAll(/Q (-?[\d.]+),(-?[\d.]+)/g)].map((m) => Number(m[2]))[0]!).sort((a, b) => a - b);
    const gaps = lanes.slice(1).map((y, i) => y - lanes[i]!);
    expect(Math.min(...gaps)).toBeGreaterThanOrEqual(8); // 6 px and less looks like one cable
    expect(lanes[0]).toBeGreaterThanOrEqual(110);
    expect(lanes.at(-1)).toBeLessThanOrEqual(170);
  });

  it("keeps a port label off the other cables", () => {
    const boxes = new Map([["sw", card(800, 0)], ...[0, 300, 600, 1000, 1300, 1600].map((x, i) => [`d${i}`, card(x, 300)] as [string, Box])]);
    const r = [...routeCables(boxes, Array.from({ length: 6 }, (_, i) => cable(`c${i}`, "sw", `d${i}`, { ...alone, aLabel: `Port ${i}`, bLabel: "Port 1" }))).values()];
    expect(r.filter((x) => x.tightA || x.tightB)).toEqual([]);
    const half = { x: ("Port 1".length * 6.1 + 14) / 2, y: 8.5 };
    for (const mine of r)
      for (const at of [mine.la, mine.lb])
        for (const other of r) {
          if (other === mine) continue;
          const ps = points(other.path);
          ps.slice(1).forEach(([x, y], i) => {
            const [px, py] = ps[i]!;
            for (let k = 0; k <= 1; k += 0.01) expect(Math.abs(px + (x - px) * k - at.x) < half.x && Math.abs(py + (y - py) * k - at.y) < half.y).toBe(false);
          });
        }
  });

  it("leaves out a label the device at the other end already shows", () => {
    const boxes = new Map([["sw", card(0, 0)], ["p", pill(300, 300)]]);
    const r = routeCables(boxes, [cable("1", "sw", "p", { aLabel: "Port 4", aSaid: true, bLabel: "eth0" })]).get("1")!;
    expect(r.tightA).toBe(true);
    expect(r.tightB).toBe(false);
  });

  it("doesn't cross two cables onto one device when each has its own socket", () => {
    const boxes = new Map([["sw", { ...card(0, 0), w: 520 }], ["b", card(145, 300)]]);
    const plug = (edge: number) => ({ bottom: { edge, path: [] }, top: { edge, path: [] } });
    const r = routeCables(boxes, [cable("right", "sw", "b", { offset: -8, aPlug: plug(400) }), cable("left", "sw", "b", { offset: 8, aPlug: plug(100) })]);
    const x = (id: string) => points(r.get(id)!.path).at(-1)![0];
    expect(points(r.get("left")!.path)[0]![0]).toBe(100);
    expect(points(r.get("right")!.path)[0]![0]).toBe(400);
    expect(x("left")).toBeLessThan(x("right"));
  });

  it("keeps what is said on a cable that is down off the others and off the devices", () => {
    // Two clients in a column share a way; the one that is down has its own.
    const boxes = new Map<string, Box>([["sw", card(0, 0)], ["c1", pill(400, 300)], ["c2", pill(400, 346)]]);
    const r = routeCables(boxes, [cable("1", "sw", "c1", alone), cable("2", "sw", "c2", { ...alone, midLabel: "down", apart: true })]);
    const xs = (id: string) => new Set(points(r.get(id)!.path).map((p) => p[0]));
    expect(r.get("2")!.tightMid).toBe(false);
    expect([...xs("2")].some((x) => x > 300 && x < 400 && !xs("1").has(x))).toBe(true);
    // A straight cable that passes under a card.
    const under = new Map<string, Box>([["a", card(0, 0)], ["mid", card(0, 280)], ["b", card(0, 600)]]);
    const at = routeCables(under, [cable("1", "a", "b", { midLabel: "down" })], false).get("1")!;
    expect(at.tightMid).toBe(false);
    expect(at.mid.y < 280 || at.mid.y > 380).toBe(true);
  });

  it("marks a cable that is down where the word doesn't fit, still on that cable alone", () => {
    // Seven close lanes in the gap of a row, one of them down.
    const boxes = new Map<string, Box>([["sw", card(600, 0)], ...Array.from({ length: 7 }, (_, i) => [`b${i}`, card(900 + i * 274, 150)] as const)]);
    const r = routeCables(boxes, Array.from({ length: 7 }, (_, i) => cable(`${i}`, "sw", `b${i}`, { ...alone, ...(i === 2 && { midLabel: "down here, a long text for it", apart: true }) })));
    const it = r.get("2")!;
    expect(it.miniMid).toBe(true);
    expect(it.tightMid).toBe(false);
    for (const [id, o] of r) {
      if (id === "2") continue;
      const ps = points(o.path);
      ps.slice(1).forEach((q, i) => {
        const p = ps[i]!;
        const near = it.mid.x > Math.min(p[0], q[0]) - 5 && it.mid.x < Math.max(p[0], q[0]) + 5 && it.mid.y > Math.min(p[1], q[1]) - 5 && it.mid.y < Math.max(p[1], q[1]) + 5;
        expect(near && (p[0] === q[0] || p[1] === q[1])).toBe(false);
      });
    }
  });
});

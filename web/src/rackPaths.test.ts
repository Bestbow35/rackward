import { describe, expect, it } from "vitest";
import { rackSize } from "./rackView";
import { betweenRacks, exitPath, exitY, inRack, leavesUp, type Box, type End } from "./rackPaths";

/** A media box's bay and a switch lying flat on its bottom holes. */
const bay: Box = { l: 0, r: 400, t: 0, b: 676, top: -26, bottom: 702 };
const flat: Box = { l: 80, r: 320, t: 560, b: 676 };
const port = (x: number, y: number, box: Box, edge?: End["edge"]): End => ({ p: { x, y }, box, rear: false, edge });

/** The points a path passes, corners included. */
const points = (d: string) => [...d.matchAll(/(-?[\d.]+),(-?[\d.]+)/g)].map((m) => ({ x: Number(m[1]), y: Number(m[2]) }));
const last = (d: string) => points(d).at(-1)!;

it("joins the same ports on 19″ and 10″ racks at either unit pitch", () => {
  for (const compact of [false, true]) {
    const left = rackSize({ width: 19 }, compact);
    const right = rackSize({ width: 10 }, compact);
    const a = port(300, left.U / 2, { l: 1, r: left.bayW - 1, t: 1, b: left.U - 1 });
    const b = port(700, 7.5 * right.U, { l: 601, r: 600 + right.bayW - 1, t: 7 * right.U + 1, b: 8 * right.U - 1 });
    const A = { l: 0, r: left.bayW, t: 0, b: 12 * left.U };
    const B = { l: 600, r: 600 + right.bayW, t: 0, b: 8 * right.U };
    const d = betweenRacks(a, b, A, B, 0);
    expect(points(d)[0]).toEqual(a.p);
    expect(last(d)).toEqual(b.p);
  }
});

describe("leaving a media box", () => {
  it("goes by the nearer end", () => {
    const low = port(120, 570, flat, "top");
    const high = port(120, 40, { l: 80, r: 320, t: 30, b: 140 }, "top");
    expect(leavesUp(low, bay)).toBe(false);
    expect(leavesUp(high, bay)).toBe(true);
    expect(last(exitPath(low, bay, -3)).y).toBe(exitY(bay, false));
    expect(last(exitPath(high, bay, -3)).y).toBe(exitY(bay, true));
  });
  it("a rack's cables still leave over the top", () => {
    expect(leavesUp(port(120, 600, flat), bay)).toBe(true);
  });
  it("leaves the item by the side its ports face", () => {
    const up = points(exitPath(port(120, 570, flat, "top"), bay, -3));
    expect(Math.min(...up.slice(0, 3).map((p) => p.y))).toBeLessThan(flat.t);
    const down = points(exitPath(port(120, 665, flat, "bottom"), bay, -3));
    expect(Math.max(...down.slice(0, 3).map((p) => p.y))).toBeGreaterThan(flat.b);
  });
  it("goes round an upright item when the channel is behind its ports", () => {
    const upright: Box = { l: 8, r: 120, t: 200, b: 440 };
    // Ports face right, the channel is on the left.
    const d = points(exitPath(port(100, 300, upright, "right"), bay, -3));
    // Nothing crosses the item on the way back: the run passes above it (the nearer end is the top).
    expect(d.filter((p) => p.x < upright.l).every((p) => p.y < upright.t)).toBe(true);
  });
});

describe("between two things in a box", () => {
  it("runs down the nearer side from port to port", () => {
    const a = port(120, 570, flat, "top");
    const b = port(130, 140, { l: 80, r: 320, t: 40, b: 150 }, "bottom");
    const d = inRack(a, b, bay, 0);
    expect(points(d)[0]).toEqual({ x: 120, y: 570 });
    expect(last(d)).toEqual({ x: 130, y: 140 });
    expect(Math.min(...points(d).map((p) => p.x))).toBeLessThan(bay.l);
  });
  it("hangs a short hop above top ports, not across the item", () => {
    const d = inRack(port(100, 570, flat, "top"), port(150, 570, flat, "top"), bay, 0);
    expect(Math.min(...points(d).map((p) => p.y))).toBeLessThan(570);
  });
  it("reaches a rack beside it over the top", () => {
    const B: Box = { l: 500, r: 900, t: 0, b: 600, top: -26 };
    const d = betweenRacks(port(120, 570, flat, "top"), port(600, 100, { l: 500, r: 900, t: 90, b: 120 }), bay, B, 0);
    expect(points(d)[0]).toEqual({ x: 120, y: 570 });
    expect(last(d)).toEqual({ x: 600, y: 100 });
    expect(Math.min(...points(d).map((p) => p.y))).toBeLessThan(0);
  });
});

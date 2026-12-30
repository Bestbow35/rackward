// DIN rails on a wall (decision 0195): what the drawing and the rules say.
import { describe, expect, it } from "vitest";
import type { Rack, RackItem } from "./api";
import { DIN_PX_MM, dinDraw, dinNeeds, fitTo, RAIL_PX, spot, thingsOn } from "./boxView";
import { makeLibrary, sizeOf, type Gear, type GearPart } from "./gear";
import { presetById, presets } from "./hardware";
import { inRack, type Box, type End } from "./rackPaths";
import { canSwap, freeStarts, usedUnits } from "./rackView";

const rail = (id: number, position: number): RackItem => ({ id, rack_id: 1, kind: "shelf", preset: "din-rail", position, height: 1 });
const on = (id: number, shelf_id: number, position: number, slot: number): RackItem => ({ id, rack_id: 1, kind: "switch", position, height: 1, shelf_id, slot });
const wall: Rack = { id: 1, name: "Wall", units: 2, width: 19, form: "din", items: [rail(1, 1), rail(2, 2), on(3, 2, 2, 0), on(4, 2, 2, 1)] };

describe("DIN rails", () => {
  it("count what is on them, not the rails", () => {
    expect(usedUnits(wall)).toBe(1);
    expect(thingsOn(wall)).toBe(2);
    expect(spot(wall, 2, 1)).toBe("rail 2");
  });
  it("take nothing but on a rail, and rails stay", () => {
    expect(freeStarts(wall, { kind: "switch", height: 1 })).toEqual([]);
    const rack: Rack = { id: 2, name: "R", units: 6, width: 19, items: [{ id: 9, rack_id: 2, kind: "switch", position: 1, height: 1 }] };
    expect(canSwap([wall, rack], wall.items[0]!, rack.items[0]!)).toBe(false);
    expect(canSwap([wall], wall.items[0]!, wall.items[1]!)).toBe(false);
  });
  it("drop a rack's side and depth", () => {
    expect(fitTo({ form: "din" }, { rack_id: 1, kind: "switch", position: 1, height: 1, side: "rear", depth: "full", mount: "upright" })).toMatchObject({ side: "front", depth: "", mount: "" });
  });
  it("aren't offered as hardware, but are drawn", () => {
    expect(presets.some((p) => p.id === "din-rail")).toBe(false);
    expect(presetById.get("din-rail")?.look).toEqual({ t: "shelf", holds: "din" });
  });
});

describe("what is on a rail", () => {
  const sizes = [{ mm: [91.4, 134.6, 152.4] }, { mm: [45.7, 115, 127] }, { ports: 8 }, {}];
  it("is drawn to scale, side by side, in the middle of the rail", () => {
    const at = dinDraw(sizes, 900);
    expect(at[0]!.width).toBe(Math.round(91.4 * DIN_PX_MM));
    expect(at[1]!.height).toBe(Math.round(127 * DIN_PX_MM));
    at.forEach((a, i) => {
      expect(a.height).toBeLessThan(RAIL_PX);
      expect(Math.abs(a.bottom + a.height / 2 - RAIL_PX / 2)).toBeLessThanOrEqual(1);
      if (i) expect(a.left).toBeGreaterThan(at[i - 1]!.left + at[i - 1]!.width);
    });
  });
  it("is drawn narrower when the rail is too full", () => {
    const many = Array.from({ length: 12 }, () => ({ mm: [155, 130, 155] }));
    expect(dinNeeds(many)).toBeGreaterThan(1100);
    const last = dinDraw(many, 1100).at(-1)!;
    expect(last.left + last.width).toBeLessThanOrEqual(1100);
  });
  it("is as wide as the switch and its module", () => {
    const g = { id: "a", mm: [91, 134, 152], slots: [{ id: "exp", name: "", type: "x" }], faces: {} } as unknown as Gear;
    const lib = makeLibrary([g], [{ id: "m", name: "", fits: "x", mm: [66, 134, 152] } as GearPart]);
    expect(sizeOf(g, undefined, lib)).toEqual([91, 134, 152]);
    expect(sizeOf(g, { exp: "m" }, lib)).toEqual([157, 134, 152]);
  });
  it("is joined by a cable under both", () => {
    const bay: Box = { l: 0, r: 600, t: 0, b: 472 };
    const end = (x: number, box: Box): End => ({ p: { x, y: 100 }, box, rear: false, edge: "bottom" });
    const d = inRack(end(50, { l: 20, r: 120, t: 20, b: 200 }), end(200, { l: 150, r: 250, t: 40, b: 180 }), bay, 0);
    const ys = [...d.matchAll(/,(-?[\d.]+)/g)].map((m) => Number(m[1]));
    expect(Math.max(...ys)).toBeGreaterThan(200);
    expect(Math.min(...[...d.matchAll(/(-?[\d.]+),/g)].map((m) => Number(m[1])))).toBe(50);
  });
});

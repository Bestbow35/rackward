import { describe, expect, it } from "vitest";
import type { MapZone } from "./api";
import { assignZone, spotInZone, zoneFrames, zoneTree } from "./mapZones";
import type { Box } from "./snap";

const zone = (id: string, patch: Partial<MapZone>): MapZone => ({
  id, name: id, color: "blue", x: 0, y: 0, w: 266, h: 186, locked: false, members: [], ...patch,
});
const size = { w: 230, h: 100 };
const card = (x: number, y: number): Box => ({ x, y, ...size });
const overlaps = (a: Box, b: Box) =>
  a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

function place(zones: MapZone[], obstacles: Record<string, Box>) {
  const cards = new Map(Object.entries(obstacles));
  cards.set("ups", card(2000, 800));
  const position = spotInZone(zones, "rack", "ups", cards, size);
  expect(position).toBeDefined();
  const placed = { ...size, ...position! };
  cards.set("ups", placed);
  const frames = zoneFrames(zoneTree(assignZone(zones, "ups", "rack")), cards);
  const rack = frames.get("rack")!;
  expect(placed.x).toBeGreaterThanOrEqual(rack.x);
  expect(placed.y).toBeGreaterThanOrEqual(rack.y);
  expect(placed.x + placed.w).toBeLessThanOrEqual(rack.x + rack.w);
  expect(placed.y + placed.h).toBeLessThanOrEqual(rack.y + rack.h);
  const collisions = Object.keys(obstacles).filter((id) => overlaps(placed, obstacles[id]!));
  expect(collisions).toEqual([]);
}

describe("assigning a device to a full rack from the map panel", () => {
  const rack = zone("rack", { members: ["pdu"] });
  it("can grow past the last row when only the right side is occupied", () => {
    place([rack], { pdu: card(18, 68), plug: card(280, 68) });
  });

  it("keeps clear of devices just outside both the right and bottom edges", () => {
    place([rack], { pdu: card(18, 68), plug: card(280, 68), ap: card(18, 208) });
  });

  it("keeps clear of the cards in neighboring racks in the same room", () => {
    const room = zone("room", { w: 1100, h: 900 });
    place([
      room,
      { ...rack, parent: room.id, x: 20, y: 80 },
      zone("right", { parent: room.id, x: 300, y: 80, members: ["plug"] }),
      zone("below", { parent: room.id, x: 20, y: 280, members: ["ap"] }),
    ], { pdu: card(38, 148), plug: card(318, 148), ap: card(38, 348) });
  });

  it("only keeps the old place of a device that had no card of its own when that is still free", () => {
    const cards = new Map([["pdu", card(18, 68)], ["speaker", card(300, 200)], ["switch", card(300, 200)]]);
    const zones = [zone("rack", { w: 800, h: 600, members: ["pdu"] })];
    const spot = (shown: boolean) => spotInZone(zones, "rack", "speaker", cards, size, undefined, shown);
    expect(spot(true)).toBeUndefined(); // someone put it there
    expect(spot(false)).toEqual({ x: 18, y: 208 });
    cards.delete("switch");
    expect(spot(false)).toBeUndefined();
  });

  it("finds a place at once among hundreds of cards at odd places", () => {
    const cards = new Map(Array.from({ length: 400 }, (_, i) => [`d${i}`, card((i % 20) * 260 + (i * 37) % 23, Math.floor(i / 20) * 150 + (i * 53) % 41)] as const));
    const p = spotInZone([zone("rack", { x: 2300, y: 1400, members: ["d190"] })], "rack", "ups", cards, size)!;
    for (const b of cards.values()) expect(overlaps({ ...size, ...p }, b)).toBe(false);
  });

  it("puts a front that can grow where it has room for it, or as it is when there is none", () => {
    const zones = [zone("rack", { x: 0, y: 0, w: 520, h: 300, members: ["nas", "pdu"] })];
    const now = { x: 900, y: 68, w: 230, h: 139 }, full = { ...now, h: 246 }; // small, for want of room below it
    const cards = new Map<string, Box>([["nas", card(18, 68)], ["pdu", card(272, 68)], ["switch", now], ["below", card(280, 400)]]);
    const spot = (f?: Box) => spotInZone(zones, "rack", "switch", cards, now, undefined, true, f)!;
    expect(spot()).toEqual({ x: 18, y: 208 }); // grown there, the frame would reach over the card below
    expect(spot(full)).toEqual({ x: 526, y: 68 });
    cards.set("wall", { x: 560, y: 0, w: 230, h: 900 });
    expect(spot(full)).toEqual({ x: 18, y: 208 });
  });
});

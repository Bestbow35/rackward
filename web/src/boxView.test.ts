import { describe, expect, it } from "vitest";
import type { Rack, RackItem, RackItemInput } from "./api";
import { BOX_W, boxDraw, boxHoles, colsFor, columns, edgeOf, edgesFor, fitTo, spot, thirdAt } from "./boxView";
import { canSwap, freeStarts, placeAt, portOn } from "./rackView";

/** UniFi Switch Flex 2.5G 8 PoE: width, depth, height in mm. */
const FLEX = [212.9, 99.4, 33.5];

const item = (id: number, position: number, height: number, more: Partial<RackItem> = {}): RackItem => ({ id, rack_id: 1, kind: "other", position, height, side: "front", ...more });
const box = (...items: RackItem[]): Rack => ({ id: 1, name: "Closet", units: 52, width: 19, form: "box", items });

describe("holes covered", () => {
  it("is the depth lying flat and the width standing upright", () => {
    expect(boxHoles(FLEX, "")).toBe(9);
    expect(boxHoles(FLEX, "upright")).toBe(19);
    expect(boxHoles(undefined, "")).toBe(9);
  });
});

describe("thirds of the width", () => {
  it("follow from the size across the backboard", () => {
    expect(colsFor(FLEX, "")).toBe(2);
    expect(colsFor(FLEX, "upright")).toBe(1);
    expect(colsFor(undefined, "")).toBe(2);
    expect(colsFor(undefined, "upright")).toBe(1);
    expect(colsFor(FLEX, "", "shelf")).toBe(3);
  });
  it("reach all three from the middle when two wide", () => {
    expect(columns({ cols: 1, across: "left" })).toBe(0b001);
    expect(columns({ cols: 1 })).toBe(0b010);
    expect(columns({ cols: 2, across: "right" })).toBe(0b110);
    expect(columns({ cols: 2 })).toBe(0b111);
    expect([thirdAt(0.1), thirdAt(0.5), thirdAt(0.9)]).toEqual(["left", "", "right"]);
  });
});

describe("where it is drawn", () => {
  it("fits three upright things side by side", () => {
    const [l, m, r] = (["left", "", "right"] as const).map((across) => boxDraw({ mount: "upright", across }, FLEX));
    expect(l!.left + l!.width).toBeLessThan(m!.left);
    expect(m!.left + m!.width).toBeLessThan(r!.left);
    expect(r!.left + r!.width).toBeLessThan(BOX_W);
  });
  it("leaves room for something upright beside a flat switch", () => {
    const flat = boxDraw({ across: "left", cols: 2 }, FLEX);
    const beside = boxDraw({ mount: "upright", across: "right" }, FLEX);
    expect(flat.left + flat.width).toBeLessThan(beside.left);
  });
  it("faces its ports up, or toward the middle when upright", () => {
    expect(edgeOf({})).toBe("top");
    expect(edgeOf({ mount: "upright", across: "left" })).toBe("right");
    expect(edgeOf({ mount: "upright", across: "right" })).toBe("left");
    expect(edgeOf({ mount: "upright", across: "left", edge: "left" })).toBe("left");
    expect(edgesFor("upright")).toEqual(["left", "right"]);
  });
});

describe("in words", () => {
  it("counts holes in a box and U in a rack", () => {
    expect(spot(box(), 1, 9)).toBe("holes 1–9");
    expect(spot(box(), 4, 19, { across: "right" })).toBe("holes 4–22, right side");
    expect(spot(box(), 4, 19, { cols: 1 })).toBe("holes 4–22, middle");
    expect(spot({}, 4, 2)).toBe("U4–U5");
  });
  it("drops the other kind's words on the way in", () => {
    const it_ = { rack_id: 1, kind: "switch" as const, position: 1, height: 1, mount: "upright" as const, across: "left" as const, edge: "right" as const, side: "rear" as const };
    expect(fitTo({}, it_)).toMatchObject({ mount: "", across: "", cols: 0, edge: "", side: "rear" });
    expect(fitTo({ form: "box" }, it_)).toMatchObject({ mount: "upright", across: "left", side: "front", depth: "" });
  });
  it("gives a box's item its type's usual look, whatever holes it covers", () => {
    const server: RackItemInput = { rack_id: 1, kind: "server", position: 1, height: 9 };
    expect(fitTo({ form: "box" }, server).preset).toBe("generic-server-1u");
    expect(fitTo({ form: "box" }, { ...server, gear: "some-model" }).preset).toBeFalsy();
    expect(fitTo({}, server).preset).toBeUndefined();
  });
});

describe("room in a box", () => {
  const upright = item(1, 1, 19, { mount: "upright", across: "left" });
  it("leaves the other thirds free beside something upright", () => {
    const r = box(upright);
    const up = (across: "left" | "" | "right") => freeStarts(r, { kind: "other", height: 19, mount: "upright", across });
    expect(up("")).toContain(1);
    expect(up("right")).toContain(1);
    expect(up("left")).not.toContain(1);
    expect(freeStarts(r, { kind: "other", height: 9, across: "right" })).toContain(1); // two thirds, from the right
    expect(freeStarts(r, { kind: "other", height: 9 })).not.toContain(1); // and from the middle all three
    expect(freeStarts(r, { kind: "other", height: 9 })).toContain(20);
  });
  it("doesn't swap with a rack", () => {
    const r = box(upright);
    const rack: Rack = { id: 2, name: "R", units: 12, width: 19, items: [item(2, 1, 1, { rack_id: 2 })] };
    expect(canSwap([r, rack], upright, rack.items[0]!)).toBe(false);
  });
  it("lets two things change places", () => {
    const flat = item(2, 30, 9);
    expect(canSwap([box(upright, flat)], upright, flat)).toBe(true);
  });
  it("draws a box's ports whichever way they face", () => {
    expect(portOn("front", { item: 1, port: "p1" }, upright, undefined)).toBe(true);
  });
});

describe("where a shelf is", () => {
  it("has no side: it goes from one to the other", () => {
    expect(spot({ form: "box" }, 30, 6, { kind: "shelf", across: "left", cols: 3 })).toBe("holes 30–35");
    expect(spot({ form: "box" }, 30, 6, { kind: "other", across: "left", cols: 1 })).toBe("holes 30–35, left side");
  });
});

it("keeps an orientation only between ordinary rack shelves", () => {
  const item: RackItemInput = { rack_id: 1, position: 2, kind: "router", height: 3, shelf_id: 4, orientation: "vertical" };
  expect(fitTo({}, item).orientation).toBe("vertical");
  expect(fitTo({ form: "box" }, item).orientation).toBeUndefined();
  expect(fitTo({ form: "din" }, item).orientation).toBeUndefined();
  expect(placeAt(item, { rack_id: 2, position: 1, side: "front" }).orientation).toBeUndefined();
});

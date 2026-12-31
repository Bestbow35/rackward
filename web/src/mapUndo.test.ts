import { describe, expect, it } from "vitest";

import type { MapCard, Point, WiFiGroup } from "./api";
import { back, forget, neverMade, remember, undoStep, type Snapshot, type Step } from "./mapUndo";

const group = (ap_id: string, x: Partial<WiFiGroup> = {}): WiFiGroup => ({ ap_id, by: "columns", count: 2, gap_x: 10, gap_y: 10, dx: 0, dy: 120, out: [], ...x });
const snap = (at: Record<string, [number, number] | null>, groups: WiFiGroup[] = []): Snapshot => ({
  at: new Map(Object.entries(at).map(([id, p]) => [id, p && { x: p[0], y: p[1] }])),
  groups,
});

describe("back", () => {
  it("saves only what moved, and leaves devices that joined since", () => {
    const c = back(snap({ a: [0, 0], b: [10, 10] }), snap({ a: [0, 0.3], b: [50, 10], fresh: [5, 5] }));
    expect([...c.save]).toEqual([["b", { x: 10, y: 10 }]]);
    expect(c.clear).toEqual([]);
  });
  it("lets go of a place a Wi-Fi device didn't have, and gives back one it had", () => {
    const c = back(snap({ phone: null, tv: [1, 2] }), snap({ phone: [9, 9], tv: null }));
    expect(c.clear).toEqual(["phone"]);
    expect(c.save.get("tv")).toEqual({ x: 1, y: 2 });
  });
  it("puts Wi-Fi groups back: moved, made, removed, and who was taken out", () => {
    const c = back(snap({}, [group("ap1"), group("ap2", { out: ["p"] })]), snap({}, [group("ap1", { dx: 40, out: ["q"] }), group("ap3")]));
    expect(c.setGroups.map((g) => [g.ap_id, g.dx])).toEqual([["ap1", 0], ["ap2", 0]]);
    expect(c.dropGroups).toEqual(["ap3"]);
    expect(c.out).toEqual([{ ap: "ap1", id: "q", out: false }, { ap: "ap2", id: "p", out: true }]);
  });
  it("is nothing when nothing changed", () => {
    const s = snap({ a: [1, 1], p: null }, [group("ap1")]);
    expect(back(s, s)).toEqual({ save: new Map(), clear: [], setGroups: [], dropGroups: [], out: [], cards: [] });
  });
  it("gives cards back their size and lists", () => {
    const cards = (c: [string, MapCard][]): Snapshot => ({ ...snap({}), cards: new Map(c) });
    expect(back(cards([["a", { w: 300 }], ["b", { look: ["all", "no-pools"] }]]), cards([["b", { look: ["no-pools", "all"] }], ["c", { h: 200 }]])).cards).toEqual([
      { device_id: "a", w: 300 },
      { device_id: "c" },
    ]);
  });
});

describe("remember", () => {
  it("keeps one step for changes made in one go, and not without end", () => {
    const steps: Step[] = [];
    remember(steps, { label: "grid", before: snap({ a: [1, 1] }), key: "grid:ap" });
    remember(steps, { label: "grid", before: snap({ a: [2, 2] }), key: "grid:ap" });
    expect(steps).toHaveLength(1);
    expect(steps[0]!.before.at.get("a")).toEqual({ x: 1, y: 1 });
    for (let i = 0; i < 50; i++) remember(steps, { label: `${i}`, before: snap({}) });
    expect(steps).toHaveLength(30);
  });
});

it("forgets a change that couldn't be saved, and keeps the one before it", () => {
  const steps: Step[] = [];
  const good: Step = { label: "good", before: snap({}) }, bad: Step = { label: "bad", before: snap({}) };
  remember(steps, good);
  remember(steps, bad);
  forget(steps, bad);
  expect(steps).toEqual([good]);
  forget(steps, bad); // already undone meanwhile
  expect(steps).toEqual([good]);
});

describe("a change that was refused", () => {
  const at = (ups: Point | null, nas: Point) => ({ at: new Map([["ups", ups], ["nas", nas]]), groups: [] });
  it("leaves its places in nothing that was remembered since", () => {
    const [from, to, nas] = [{ x: 0, y: 900 }, { x: 18, y: 68 }, { x: 5, y: 5 }];
    const old: Step = { label: "old", before: at(to, nas) };
    const bad: Step = { label: "UPS to Room A", before: at(from, nas) };
    const drag: Step = { label: "Moved nas", before: at(to, nas) };
    const later: Step = { label: "Moved ups", before: at({ x: 300, y: 300 }, nas) };
    const steps = [old, bad, drag, later];
    neverMade(steps, bad, new Map([["ups", to]]));
    expect(steps).toEqual([old, drag, later]);
    expect(steps.map((s) => s.before.at.get("ups"))).toEqual([to, from, { x: 300, y: 300 }]);
    bad.before.at.set("ups", null); // it had no place of its own
    const again: Step = { label: "Moved nas", before: at(to, nas) };
    neverMade([bad, again], bad, new Map([["ups", to]]));
    expect(again.before.at.get("ups")).toBeNull();
  });
});

describe("an edit of who follows their switch", () => {
  const rack = (follow?: boolean) => ({ id: "rack", name: "Rack 01", color: "blue", x: 0, y: 0, w: 400, h: 300, locked: false, members: [], follow });
  const at = new Map([["cam", { x: 10, y: 80 }]]);
  const map = (zones: Snapshot["zones"], none?: string[]): Snapshot => ({ zones, none, at, groups: [] });
  it("is undone together with who was set to no zone", () => {
    const step: Step = { label: "Edited Rack 01", before: map([rack()], ["pc"]), zoneEdit: { after: [rack(true)], none: [], moved: [] } };
    expect(undoStep(step, map([rack(true)]))).toMatchObject({ zones: [rack()], none: ["pc"] });
    expect(undoStep(step, map([rack(true)], ["tv"]))).toBeNull(); // someone changed it since
    expect(undoStep(step, map([rack()]))).toBeNull();
  });
  it("saves no zones when neither changed, and doesn't need the option to be spelled out", () => {
    expect(back(map([rack()]), map([rack(false)], [])).zones).toBeUndefined();
    expect(back(map([rack()], ["pc"]), map([rack()]))).toMatchObject({ zones: [rack()], none: ["pc"] });
  });
});

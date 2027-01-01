import { describe, expect, it } from "vitest";

import type { MapZone, TopoNode } from "./api";
import { treeLayout } from "./layout";
import { back, undoStep, type Snapshot } from "./mapUndo";
import { ancestors, around, assignZone, avoidZones, editZone, insertZone, MIN_ZONE, moveZone, removeZone, spotInZone, zoneFrames, zoneFromEditor, zoneNodeID, zonePath, zoneTree, zoneUnder, zoneWithLock } from "./mapZones";
import type { Box } from "./snap";

const zone = (id: string, patch: Partial<MapZone> = {}): MapZone => ({
  id, name: id, color: "blue", x: 0, y: 0, w: 400, h: 300, locked: false, members: [], ...patch,
});

describe("queued zone edits", () => {
  it.each([true, false])("applies the requested lock state (%s) only if still needed", (locked) => {
    const current = zone("rack", { locked, members: ["ups"] });
    expect(zoneWithLock([current], "rack", locked)).toBeUndefined();
    expect(zoneWithLock([current], "rack", !locked)).toEqual({ ...current, locked: !locked });
    expect(zoneWithLock([], "rack", locked)).toBeUndefined();
  });

  it("renames a zone without replaying a rejected assignment or removal", () => {
    const empty = zone("rack");
    const full = zone("rack", { members: ["ups"], x: 900 });
    for (const [current, opened] of [[empty, full], [full, empty]] as const) {
      expect(zoneFromEditor([current], { ...opened, name: "Changed" }, opened)).toEqual({ ...current, name: "Changed" });
    }
  });

  it("preserves newer members and applies explicit checkbox changes to the latest zone", () => {
    const opened = zone("rack", { members: ["drop", "refused"] });
    const current = zone("rack", { members: ["drop", "added"], color: "amber", parent: "room" });
    const submitted = { ...opened, members: ["refused", "new"] };
    expect(zoneFromEditor([current], submitted, opened)).toEqual({ ...current, members: ["added", "new"] });
    expect(zoneFromEditor([], submitted)).toEqual(submitted);
  });

  it("does not restore a removed zone or override a lock acquired while editing", () => {
    const opened = zone("rack");
    const submitted = { ...opened, members: ["ups"] };
    const locked = zone("room", { locked: true, members: ["ups"] });
    expect(zoneFromEditor([], submitted, opened)).toBeUndefined();
    expect(zoneFromEditor([{ ...opened, locked: true }], submitted, opened)).toBeUndefined();
    expect(zoneFromEditor([opened, locked], submitted, opened)).toBeUndefined();
    expect(zoneFromEditor([locked], { ...opened, parent: "room" })).toBeUndefined();
  });
});

describe("nested zones", () => {
  const room = zone("room", { members: ["sw"] });
  const rack = zone("rack", { parent: room.id, members: ["nas"] });
  const other = zone("other", { parent: room.id, members: ["backup"] });
  const zones = [rack, other, room]; // children can arrive before parents

  it("shows only the outer closed frame and reveals only the traced path, keeping the previous view", () => {
    const collapsed = new Set(["room", "rack", "other"]);
    const tree = zoneTree(zones, undefined, collapsed);
    expect(tree.contents.get("room")).toEqual(["sw", "nas", "backup"]);
    expect(tree.hidden.get("nas")).toBe(zoneNodeID("room"));
    const boxes = new Map([["nas", { x: 200, y: 170, w: 720, h: 220 }]]);
    expect(zoneFrames(tree, boxes)).toEqual(new Map([["room", { x: 0, y: 0, w: 260, h: 100 }]]));
    const open = tree.reveal(["router", "nas"]);
    expect(open).toEqual(new Set(["rack", "room"]));
    const traced = zoneTree(zones, undefined, new Set([...collapsed].filter((id) => !open.has(id))));
    expect(traced.hidden).toEqual(new Map([["backup", zoneNodeID("other")]]));
    expect(zoneFrames(traced, boxes).get("rack")!.w).toBeGreaterThan(720);
    expect(tree.reveal(["nas", "backup"])).toEqual(new Set(["room", "rack", "other"]));
    expect(collapsed).toEqual(new Set(["room", "rack", "other"]));
    expect(rack.w).toBe(400);
  });

  it("keeps a closed child inside an open parent, including an empty zone", () => {
    const empty = zone("empty", { x: 500, y: 125, parent: "room" });
    const tree = zoneTree([...zones, empty], undefined, new Set(["rack", "empty"]));
    expect(tree.reveal(["sw", "nas", "backup"])).toEqual(new Set(["rack"]));
    const frames = zoneFrames(tree, new Map());
    expect(frames.get("empty")).toEqual({ x: 500, y: 125, w: 260, h: 100 });
    expect(frames.get("room")!.w).toBeGreaterThan(760);
    expect(tree.contents.get("empty")).toEqual([]);
  });

  it("transfers direct membership on create and edit without duplicating a device", () => {
    const added = editZone(zones, zone("new", { parent: rack.id, members: ["nas"] }));
    expect(ancestors(added, "new")).toEqual([expect.objectContaining({ id: "rack", members: [] }), room]);
    expect(zoneTree(added).contents.get("rack")).toEqual(["nas"]);
    const next = editZone(added, { ...other, name: "Storage", members: ["backup", "nas"] });
    expect(next).toHaveLength(4);
    expect(next.filter((z) => z.members.includes("nas")).map((z) => z.name)).toEqual(["Storage"]);
    expect(rack.members).toEqual(["nas"]);
  });

  it("promotes a removed zone's children and members, and releases direct members of a removed root", () => {
    const cabinet = zone("cabinet", { parent: rack.id, members: ["host"] });
    const next = removeZone([...zones, cabinet], rack);
    expect(zoneTree(next).owner.get("nas")?.id).toBe("room");
    expect(ancestors(next, "cabinet").map((z) => z.id)).toEqual(["room"]);
    const ungrouped = zoneTree(removeZone(next, next.find((z) => z.id === "room")!));
    expect(ungrouped.owner.has("nas")).toBe(false);
    expect(ungrouped.roots.map((z) => z.id)).toEqual(["other", "cabinet"]);
    expect(ungrouped.owner.get("host")?.id).toBe("cabinet");
  });
});

describe("Wi-Fi membership", () => {
  const room = zone("room");
  const rack = zone("rack", { parent: room.id, members: ["ap"] });
  const office = zone("office", { members: ["ap2", "laptop"] });
  const zones = [rack, office, room];

  it("reveals the current AP's zone after roaming, even for an old wired member", () => {
    const collapsed = new Set(["office", "room", "rack"]);
    const before = zoneTree(zones, new Map([["laptop", "ap"]]), collapsed);
    expect(before.hidden.get("laptop")).toBe(zoneNodeID("room"));
    expect(before.reveal(["laptop"])).toEqual(new Set(["room", "rack"]));
    const after = zoneTree(zones, new Map([["laptop", "ap2"]]), collapsed);
    expect(after.hidden.get("laptop")).toBe(zoneNodeID("office"));
    expect(after.reveal(["laptop"])).toEqual(new Set(["office"]));
  });

  it("counts clients in the AP's zone and its ancestors, following roaming without changing saved assignments", () => {
    const tree = zoneTree(zones, new Map([["phone", "ap"], ["laptop", "ap"]]));
    expect(tree.owner.get("phone")).toBe(rack);
    expect(tree.owner.get("laptop")).toBe(rack); // a former wired assignment no longer applies
    expect(tree.contents.get("room")).toEqual(["ap", "phone", "laptop"]);
    expect(tree.contents.get("office")).toEqual(["ap2"]);

    const roamed = zoneTree(zones, new Map([["phone", "ap2"], ["laptop", "unassigned"]]));
    expect(roamed.owner.get("phone")).toBe(office);
    expect(roamed.owner.has("laptop")).toBe(false);
    expect(roamed.contents.get("room")).toEqual(["ap"]);
    expect(roamed.contents.get("office")).toEqual(["ap2", "phone"]);
    expect(rack.members).toEqual(["ap"]);
    expect(office.members).toEqual(["ap2", "laptop"]);
    expect(zoneTree(zones).owner.get("laptop")).toBe(office);
  });

  it("fits nested frames to Wi-Fi cards without turning them into explicit pins", () => {
    const wifi = new Map([["phone", "ap"]]);
    const phone = { x: 660, y: 120, w: 200, h: 35 };
    const frames = zoneFrames(zoneTree(zones, wifi), new Map([["phone", phone]]));
    const inner = frames.get("rack")!, outer = frames.get("room")!;
    expect(inner.x + inner.w).toBeGreaterThan(phone.x + phone.w);
    expect(outer.x + outer.w).toBeGreaterThan(inner.x + inner.w);
    const placed = new Map([["phone", { x: phone.x, y: phone.y }], ["ap", { x: 30, y: 80 }]]);
    const fresh = new Map([["new", { x: 720, y: 180 }]]);
    avoidZones(fresh, zones, placed, () => ({ w: 200, h: 35 }), wifi);
    expect(fresh.get("new")!.y).toBeGreaterThan(outer.y + outer.h);
    const { moved } = moveZone(zones, { id: "room", resize: false, dx: 50, dy: 100 }, placed);
    expect(moved).toEqual(new Map([["ap", { x: 80, y: 180 }]]));
  });
});

describe("zone layout", () => {
  const room = zone("room");
  const rack = zone("rack", { parent: room.id, x: 30, y: 60, w: 240, h: 180, locked: true, members: ["nas", "missing"] });
  const zones = [room, rack, zone("other")];
  const positions = new Map([["nas", { x: 50, y: 120 }], ["outside", { x: 800, y: 100 }]]);

  it("keeps a switch above its devices when the zone header takes most of the cable gap", () => {
    const nodes = ["router", "switch", "nas"].map((kind) => ({ id: kind, kind, name: kind }) as TopoNode);
    const link = (a: string, b: string) => ({ a: { device_id: a }, b: { device_id: b } });
    const parent = new Map<string, string>();
    const ps = treeLayout(nodes, [link("router", "switch"), link("nas", "switch")], undefined, undefined, parent);
    const nas = ps.get("nas")!, sw = ps.get("switch")!;
    const frame = zone("rack", { x: nas.x - 18, y: nas.y - 68, members: ["nas"], locked: true });
    avoidZones(ps, [frame], ps, () => ({ w: 230, h: 100 }), undefined, parent);
    expect(ps.get("nas")).toEqual(nas);
    expect(ps.get("switch")!.x).toBe(sw.x);
    expect(ps.get("switch")!.y + 100).toBeLessThan(frame.y);
    expect(ps.get("router")!.y + 100).toBeLessThan(ps.get("switch")!.y);
    expect(Math.abs(ps.get("switch")!.y - sw.y)).toBeLessThan(80);
  });

  it("makes room for the upstream chain above the outer frame without moving a nested rack", () => {
    const ps = new Map([["gateway", { x: 0, y: 0 }], ["core", { x: 0, y: 180 }], ["sw", { x: 0, y: 360 }], ...positions]);
    const parent = new Map([["nas", "sw"], ["sw", "core"], ["core", "gateway"]]);
    avoidZones(ps, [room, rack], ps, () => ({ w: 230, h: 100 }), undefined, parent);
    expect(ps.get("nas")).toEqual(positions.get("nas"));
    expect(ps.get("outside")).toEqual(positions.get("outside"));
    expect(ps.get("sw")!.y + 100).toBeLessThan(room.y);
    expect(ps.get("core")!.y + 100).toBeLessThan(ps.get("sw")!.y);
    expect(ps.get("gateway")!.y + 100).toBeLessThan(ps.get("core")!.y);
  });

  it("keeps a shared switch clear of both rooms and the frame just above them", () => {
    const high = zone("high", { x: 400, y: 440, members: ["a"] });
    const low = zone("low", { y: 800, members: ["b"] });
    const blocker = zone("other", { y: 260, h: 150 });
    const parent = new Map([["a", "sw"], ["b", "sw"]]);
    for (const frames of [[high, low, blocker], [blocker, low, high]]) {
      const ps = new Map([["sw", { x: 30, y: 540 }], ["a", { x: 450, y: 540 }], ["b", { x: 30, y: 900 }]]);
      avoidZones(ps, frames, ps, () => ({ w: 230, h: 100 }), undefined, parent);
      expect(ps.get("sw")!.y + 100).toBeLessThan(blocker.y);
    }
  });

  it("keeps a switch downstream when its uplink is inside the room", () => {
    const ps = new Map([["router", { x: 30, y: 80 }], ["sw", { x: 30, y: 180 }], ["pc", { x: 30, y: 360 }]]);
    const parent = new Map([["sw", "router"], ["pc", "sw"]]);
    avoidZones(ps, [{ ...room, members: ["router"] }], ps, () => ({ w: 230, h: 100 }), undefined, parent);
    expect(ps.get("router")).toEqual({ x: 30, y: 80 });
    expect(ps.get("sw")!.y).toBeGreaterThan(room.y + room.h);
    expect(ps.get("pc")!.y).toBeGreaterThan(ps.get("sw")!.y + 100);
  });

  it("keeps new cards and Tidy up clear of the room and its locked rack", () => {
    const next = new Map([...positions, ["a", { x: 10, y: 120 }] as const, ["b", { x: 10, y: 330 }] as const]);
    avoidZones(next, [room, rack], next, () => ({ w: 200, h: 100 }));
    expect(next.get("nas")).toEqual(positions.get("nas"));
    expect(next.get("outside")).toEqual(positions.get("outside"));
    expect(next.get("a")!.y).toBeGreaterThan(room.y + room.h);
    expect(next.get("b")!.y).toBeGreaterThan(next.get("a")!.y + 100);
  });

  it("fits hand-sized frames around larger cards and nested frames without overwriting their saved sizes", () => {
    const card = { x: 50, y: 120, w: 450, h: 220 };
    const frames = zoneFrames(zoneTree(zones), new Map([["nas", card]]));
    const inner = frames.get("rack")!, outer = frames.get("room")!;
    expect(inner.x + inner.w).toBeGreaterThan(card.x + card.w);
    expect(outer.y + outer.h).toBeGreaterThan(inner.y + inner.h);
    expect(rack.w).toBe(240);
    expect(zoneFrames(zoneTree(zones), new Map()).get("rack")).toMatchObject({ w: 240, h: 180 });
    expect(around([], room)).toEqual(room);
  });

  it("locks a frame relative to its parent, moving the entire subtree only with the parent", () => {
    const drag = { id: "rack", resize: false, dx: -25, dy: 80 };
    for (const resize of [true, false]) {
      expect(moveZone(zones, { ...drag, resize }, positions)).toEqual({ zones, moved: new Map() });
    }
    const next = moveZone(zones, { ...drag, id: "room" }, positions);
    expect(next.zones.map((z) => [z.x, z.y])).toEqual([[-25, 80], [5, 140], [0, 0]]);
    expect(next.moved).toEqual(new Map([["nas", { x: 25, y: 200 }]]));
    expect(positions.get("nas")).toEqual({ x: 50, y: 120 });
  });

  it("clamps resizing to the minimum frame without moving any cards or children", () => {
    const next = moveZone(zones, { id: "room", resize: true, dx: -500, dy: -500 }, positions);
    expect(next.zones).toEqual([{ ...room, ...MIN_ZONE }, rack, zones[2]]);
    expect(next.moved.size).toBe(0);
  });

  it("resizes from the visible corner after a nested frame grew to fit its cards", () => {
    const start = { x: -40, y: -50, w: 940, h: 850 };
    const next = moveZone(zones, { id: "room", resize: true, start, dx: 25, dy: 35 }, positions);
    expect(next.zones[0]).toMatchObject({ x: -40, y: -50, w: 965, h: 885 });
    expect(next.moved.size).toBe(0);
  });

  it("leaves other zone edits and unrelated positions alone on undo", () => {
    const before: Snapshot = { at: positions, groups: [], zones };
    const after = moveZone(zones, { id: "room", resize: false, dx: 20, dy: 50 }, positions);
    const now = { ...before, zones: after.zones, at: new Map([...after.moved, ["outside", { x: 900, y: 120 }] as const]) };
    const step = { before, label: "Move", zoneEdit: { after: after.zones, moved: ["nas"] } };
    expect(undoStep(step, now)?.save).toEqual(new Map([["nas", positions.get("nas")]]));
    expect(undoStep(step, now)?.zones).toEqual(zones);
    expect(undoStep(step, { ...now, zones: now.zones.map((z) => ({ ...z, locked: true })) })).toBeNull();
    expect(undoStep(step, { ...now, zones: [...now.zones, zone("new")] })).toBeNull();
    expect(undoStep({ before, label: "Line up" }, now)?.zones).toBeUndefined();
  });

  it("clears a new pin on undo without writing positions for missing or unassigned cards", () => {
    const before: Snapshot = { at: new Map([["nas", null], ["outside", null]]), groups: [] };
    const after = [zone("rack", { members: ["nas", "missing"] })];
    const step = { before, label: "Create", zoneEdit: { after, moved: ["nas"] } };
    const undo = undoStep(step, { at: positions, groups: [], zones: after });
    expect(undo?.clear).toEqual(["nas"]);
    expect(undo?.save.size).toBe(0);
    expect(undo?.zones).toEqual([]);
  });

  it("undoes frame and device motion together, sending an empty layout only when needed", () => {
    const before: Snapshot = { at: positions, groups: [], zones };
    const next = moveZone(zones, { id: "room", resize: false, dx: 12, dy: 13 }, positions);
    const changes = back(before, { ...before, zones: next.zones, at: new Map([...positions, ...next.moved]) });
    expect(changes.zones).toEqual(zones);
    expect([...changes.save]).toEqual([["nas", { x: 50, y: 120 }]]);
    expect(back({ ...before, zones: undefined }, before).zones).toEqual([]);
    expect(back(before, { ...before, zones: zones.map((z) => ({ ...z })) }).zones).toBeUndefined();
    expect(back(before, { ...before, zones: zones.map((z) => ({ ...z, members: [...z.members].reverse() })) }).zones).toBeUndefined();
  });
});

describe("setting a device's zone from its panel", () => {
  const card = (x: number, y: number, w = 230, h = 100) => ({ x, y, w, h });
  const size = { w: 230, h: 100 };
  const room = zone("room", { name: "Equipment room", w: 1000, h: 700, members: ["sw"] });
  const rack = zone("rack", { name: "Rack 01", parent: "room", x: 20, y: 300, w: 300, h: 380, members: ["nas"] });
  const zones = [rack, room];
  const cards = new Map([["sw", card(18, 68)], ["nas", card(38, 368)], ["far", card(4000, 3000)]]);
  /** The frames once the card stands in its new place. */
  const after = (zs: MapZone[], to: string, id: string, at: Map<string, ReturnType<typeof card>>) => {
    const p = spotInZone(zs, to, id, at, size)!;
    const next = new Map(at).set(id, { ...(at.get(id) ?? size), ...p });
    return { p, frames: zoneFrames(zoneTree(assignZone(zs, id, to)), next) };
  };

  it("keeps one direct zone per device, and names the whole path", () => {
    const next = assignZone(zones, "sw", "rack");
    expect(next.map((z) => z.members)).toEqual([["nas", "sw"], []]);
    expect(assignZone(zones, "nas").map((z) => z.members)).toEqual([[], ["sw"]]);
    expect(assignZone(zones, "nas")[1]).toBe(room);
    expect(assignZone(assignZone(zones, "sw", "room"), "sw", "room")[1]!.members).toEqual(["sw"]);
    expect(zonePath(zones, rack)).toBe("Equipment room › Rack 01");
    expect(zones[1]!.members).toEqual(["sw"]);
  });

  it("brings a far card to a free place without growing the frame", () => {
    const { p, frames } = after(zones, "room", "far", cards);
    expect(p).toEqual({ x: 272, y: 68 }); // beside the switch
    expect(frames.get("room")).toEqual({ x: 0, y: 0, w: 1000, h: 700 });
  });

  it("leaves a card that already stands in the frame, unless that is in a zone nested in it", () => {
    expect(spotInZone(zones, "room", "x", new Map(cards).set("x", card(600, 400)), size)).toBeUndefined();
    const { p, frames } = after(zones, "room", "nas", cards);
    expect(p.y < 300 || p.x > 320).toBe(true);
    expect(frames.get("room")).toEqual({ x: 0, y: 0, w: 1000, h: 700 });
  });

  it("grows a full frame to the side that is free, and covers no card in it", () => {
    const full = zone("full", { x: 0, y: 0, w: 266, h: 186, members: ["a"] });
    const at = new Map([["a", card(18, 68)], ["beside", card(320, 60)], ["far", card(4000, 3000)]]);
    const { p, frames } = after([full], "full", "far", at);
    expect(p).toEqual({ x: 18, y: 208 });
    expect(frames.get("full")).toEqual({ x: 0, y: 0, w: 266, h: 326 });
    at.delete("beside");
    at.set("below", card(18, 220));
    expect(after([full], "full", "far", at).p).toEqual({ x: 272, y: 68 });
  });

  it("never puts two cards in one place, however many follow", () => {
    let zs = [zone("small", { w: 200, h: 96 })];
    const at = new Map(Array.from({ length: 12 }, (_, i) => [`d${i}`, card(5000, i * 200)] as const));
    for (const id of [...at.keys()]) {
      at.set(id, { ...at.get(id)!, ...spotInZone(zs, "small", id, at, size)! });
      zs = assignZone(zs, id, "small");
    }
    const all = [...at.values()];
    for (const [i, a] of all.entries()) for (const b of all.slice(i + 1))
      expect(a.x >= b.x + b.w || b.x >= a.x + a.w || a.y >= b.y + b.h || b.y >= a.y + a.h).toBe(true);
  });

  it("makes room for a device without a card of its own, and for an access point's Wi-Fi cards", () => {
    expect(spotInZone(zones, "rack", "folded", cards, size)).toEqual({ x: 38, y: 508 });
    const wifi = new Map([["phone", "ap"]]);
    const at = new Map(cards).set("ap", card(4000, 3000)).set("phone", card(3900, 3120, 200, 35));
    const p = spotInZone(zones, "room", "ap", at, size, wifi)!;
    expect(p).toEqual({ x: 372, y: 68 }); // the phone, 100 to its left, starts beside the switch
  });

  it("places a card beside a Wi-Fi client in the same spot whether visible or hidden", () => {
    const desk = zone("desk", { w: 460, h: 186 });
    const wifi = new Map([["laptop", "ap"]]);
    const place = (w: number, h: number) => spotInZone([desk], desk.id, "ups",
      new Map([["laptop", card(18, 68, w, h)]]), size, wifi);
    expect(place(167, 36)).toEqual(place(200, 38));
    expect(place(167, 36)!.x).toBeGreaterThanOrEqual(18 + 200);
  });

  it("is undone in one step with the move", () => {
    const next = assignZone(zones, "far", "room");
    const before: Snapshot = { zones, at: new Map([["far", { x: 4000, y: 3000 }], ["sw", { x: 18, y: 68 }]]), groups: [] };
    const now: Snapshot = { ...before, zones: next, at: new Map(before.at).set("far", { x: 272, y: 68 }) };
    const c = undoStep({ label: "", before, zoneEdit: { after: next, moved: ["far"] } }, now)!;
    expect(c.zones).toEqual(zones);
    expect([...c.save]).toEqual([["far", { x: 4000, y: 3000 }]]);
  });
});

it("finds the zone a card stands on, the innermost first, also when it only overlaps the edge", () => {
  const frames = new Map([["room", { x: 0, y: 0, w: 900, h: 700 }], ["rack", { x: 20, y: 60, w: 300, h: 400 }]]);
  const at = (x: number, y: number) => zoneUnder({ x, y, w: 230, h: 100 }, frames);
  expect(at(40, 100)).toBe("rack");
  expect(at(500, 100)).toBe("room");
  expect(at(850, 650)).toBe("room");
  expect(at(900, 100)).toBeUndefined();
});

describe("a new zone's frame", () => {
  const card = (x: number, y: number, w = 230, h = 100) => ({ x, y, w, h });
  const over = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
  /** Every card and frame where it is afterwards. */
  const clear = (zones: MapZone[], id: string, cards: Map<string, Box>, wifi?: Map<string, string>) => {
    const { zones: next, by } = insertZone(zones.filter((z) => z.id !== id), zones.find((z) => z.id === id)!, cards, wifi);
    const of = (k: string) => by.get(k) ?? by.get(wifi?.get(k) ?? "") ?? { x: 0, y: 0 };
    const at = new Map([...cards].map(([k, b]) => [k, { ...b, x: b.x + of(k).x, y: b.y + of(k).y }]));
    return { by, zones: next, at, frames: zoneFrames(zoneTree(next, wifi), at) };
  };
  const rack = zone("rack", { w: 600, h: 400, members: ["nas"] });

  it("pushes out what doesn't belong there by the shortest way, and nothing else", () => {
    const { by, at, frames } = clear([rack], "rack", new Map([
      ["nas", card(18, 68)], ["left", card(-100, 200)], ["low", card(300, 350)], ["beside", card(620, 0)],
    ]));
    expect(by).toEqual(new Map([["left", { x: -154, y: 0 }], ["low", { x: 0, y: 90 }]]));
    for (const id of ["left", "low", "beside"]) expect(over(at.get(id)!, frames.get("rack")!)).toBe(false);
  });

  it("puts no card on another, or on another zone, however many there are", () => {
    const cards = new Map(Array.from({ length: 240 }, (_, i) => [`d${i}`, card((i % 16) * 254, Math.floor(i / 16) * 140)] as const));
    const zones = [zone("new", { x: 900, y: 500, w: 1100, h: 800, members: ["d70"] }), zone("old", { x: 2286, y: 700, w: 300, h: 300, members: ["d89"] })];
    const { by, at, frames } = clear(zones, "new", cards);
    expect(by.size).toBeGreaterThan(20);
    const own = new Set(["d70", "d89"]);
    for (const [id, a] of at) {
      if (own.has(id)) continue;
      expect(over(a, frames.get("new")!)).toBe(false);
      if (!by.has(id)) continue;
      expect(over(a, frames.get("old")!)).toBe(false);
      for (const [k, b] of at) if (k !== id) expect(over(a, b)).toBe(false);
    }
  });

  it("moves another zone as a whole, with the zones in it, and leaves what is locked", () => {
    const zones = [rack, zone("lab", { x: 500, y: 0, members: ["pc"] }), zone("bench", { parent: "lab", x: 520, y: 200, w: 260, h: 96, members: ["scope"] }),
      zone("fixed", { x: 0, y: 380, h: 200, locked: true, members: ["cam"] })];
    const cards = new Map([["nas", card(18, 68)], ["pc", card(518, 68)], ["scope", card(530, 268)], ["cam", card(18, 450)]]);
    const { by, zones: next } = clear(zones, "rack", cards);
    const d = { x: 130, y: 0 }; // lab's frame reaches 6 further left, to go round bench
    expect(by).toEqual(new Map([["pc", d], ["scope", d]]));
    expect(next.map((z) => [z.id, z.x])).toEqual([["lab", 630], ["bench", 650], ["fixed", 0], ["rack", 0]]);
  });

  it("keeps a device of the room in the room while there is room, and others out of it", () => {
    const zones = [zone("room", { w: 1200, h: 700, members: ["sw"] }), zone("rack", { parent: "room", x: 20, y: 80, w: 500, h: 560, members: ["nas"] })];
    const { at, frames } = clear(zones, "rack", new Map([["nas", card(38, 148)], ["sw", card(30, 300)], ["loose", card(200, 400)]]));
    expect(frames.get("room")).toEqual({ x: 0, y: 0, w: 1200, h: 700 });
    expect(at.get("sw")!.x).toBe(544);
    expect(over(at.get("loose")!, frames.get("room")!)).toBe(false);
  });

  it("moves what the room comes to cover as it grows round the rack, not what stood on it already", () => {
    const zones = [zone("room", { w: 266, h: 186, members: ["nas"] }), zone("rack", { parent: "room", w: 266, h: 186, members: ["nas"] })];
    const { by, frames } = clear(zones, "rack", new Map([["nas", card(18, 68)], ["near", card(270, 60)], ["on", card(100, -90)]]));
    expect(frames.get("room")).toEqual({ x: -18, y: -68, w: 302, h: 272 });
    expect([...by.keys()].sort()).toEqual(["near", "on"]);
    const still = clear([zone("room", { x: -400, y: -400, w: 900, h: 900, members: ["nas"] }), zones[1]!], "rack", new Map([["nas", card(18, 68)], ["on", card(-300, -300)]]));
    expect(still.by.size).toBe(0);
  });

  it("takes an access point's Wi-Fi cards along, also when only one of them is in the way", () => {
    const wifi = new Map([["phone", "ap"], ["tablet", "ap"], ["mine", "nas"]]);
    const { by, at, frames } = clear([rack], "rack", new Map([
      ["nas", card(18, 68)], ["mine", card(18, 200, 200, 35)], ["ap", card(700, 100)], ["phone", card(560, 220, 200, 35)], ["tablet", card(780, 220, 200, 35)],
    ]), wifi);
    expect([...by]).toEqual([["ap", { x: 64, y: 0 }]]);
    expect(at.get("tablet")!.x - at.get("ap")!.x).toBe(80);
    expect(over(at.get("phone")!, frames.get("rack")!)).toBe(false);
  });
});

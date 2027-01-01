import { describe, expect, it } from "vitest";
import type { DeviceDTO, HomeRoom, Rack, RackCable, RackItem, TopoNode } from "./api";
import { buildWires } from "./RackCables";
import { toRoomPath } from "./rackPaths";
import { findInRooms, holderOf, holders, intoRoom, offMap, placeOf, removeRoomQuestion, roomGroups, roomLabel, roomNamed, roomsOfWires, runsOfRoom, textCables, wiresOfRoom } from "./rooms";

const gear = (id: number, x: Partial<RackItem> = {}): RackItem => ({ id, rack_id: 1, position: id, height: 1, kind: "other", label: `g${id}`, ...x });
const inRoom = (id: number, room: number, x: Partial<RackItem> = {}) => gear(id, { rack_id: 0, room_id: room, position: 0, ...x });
const cable = (id: number, a: [number, string], x: Partial<RackCable> = {}): RackCable => ({ id, a_item: a[0], a_port: a[1], color: "blue", ...x });
const to = (item: number, port: string) => ({ b_item: item, b_port: port });

const rack: Rack = { id: 1, name: "Main", units: 12, width: 19, items: [gear(1, { kind: "switch" }), gear(2, { kind: "patch", ports: 24 })] };
const living: HomeRoom = { id: 1, name: "Living room", group: "Ground floor", items: [inRoom(10, 1, { spot: "TV stand", device_id: "tv" }), inRoom(11, 1)] };
const hall: HomeRoom = { id: 2, name: "Hall", group: "Ground floor", items: [] };
const terrace: HomeRoom = { id: 3, name: "Terrace", items: [] };
const rooms = [living, hall, terrace];
const panels = new Set([2]);
const wiresOf = (cables: RackCable[], rs = rooms) => buildWires({ racks: [rack], rooms: rs, cables, links: [], byId: new Map(), live: new Map(), showFound: false });

describe("rooms in their groups", () => {
  it("puts rooms with no group first, and one group however its name is written", () => {
    const more = [...rooms, { id: 4, name: "Attic", group: "ground FLOOR", items: [] }, { id: 5, name: "Room 10", group: "Annex", items: [] }, { id: 6, name: "Room 9", group: "Annex", items: [] }];
    expect(roomGroups(more).map((g) => [g.group, g.rooms.map((r) => r.name)])).toEqual([
      ["", ["Terrace"]],
      ["Annex", ["Room 9", "Room 10"]],
      ["Ground floor", ["Attic", "Hall", "Living room"]],
    ]);
  });
  it("names the group only where two rooms share a name", () => {
    const up = { ...hall, id: 9, name: "hall", group: "Upstairs" };
    expect(roomLabel(hall, rooms)).toBe("Hall");
    expect(roomLabel(hall, [...rooms, up])).toBe("Hall (Ground floor)");
  });
  it("says where gear is, with or without a note", () => {
    const at = holderOf(holders([rack], rooms));
    expect(placeOf(at.get(1)!, rack.items[0]!)).toBe("Main · U1");
    expect(placeOf(at.get(10)!, living.items[0]!)).toBe("Living room · TV stand");
    expect(placeOf(at.get(11)!, living.items[1]!)).toBe("Living room");
  });
});

describe("cables to rooms", () => {
  // switch → panel front 1, back 1 → the TV; switch → the hall alone; TV → g11 in the same room
  const cables = [cable(1, [1, "p1"], to(2, "1")), cable(2, [2, "r1"], to(10, "lan")), cable(3, [1, "p2"], { b_room: 2, exit: "Hall" }), cable(4, [10, "hdmi"], to(11, "in")), cable(5, [1, "p3"], { exit: "hall" })];
  const wires = wiresOf(cables);

  it("keeps cables to gear in a room, and to a room alone", () => {
    expect(wires.map((w) => w.key)).toEqual(["c1", "c2", "c3", "c4", "c5"]);
    expect(wires.find((w) => w.key === "c3")).toMatchObject({ room: 2, exit: "Hall" });
    expect(wires.find((w) => w.key === "c5")!.room).toBeUndefined();
  });
  it("lights a room's own runs through the patch panel, and nothing else", () => {
    expect([...wiresOfRoom(wires, living, panels)].sort()).toEqual(["c1", "c2", "c4"]);
    expect([...wiresOfRoom(wires, hall, panels)]).toEqual(["c3"]);
    expect(wiresOfRoom(wires, terrace, panels).size).toBe(0);
  });
  it("tells each run once, toward the room", () => {
    const runs = runsOfRoom(wires, living, panels);
    expect(runs.map((r) => r.legs.map((l) => l.key))).toEqual([["c1", "c2"], ["c4"]]);
    expect(runs[0]!.stops.map((s) => s.item)).toEqual([1, 2, 10]);
    // Typed from the room's end, it is still told toward the room.
    const back = runsOfRoom(wiresOf([cable(1, [10, "lan"], to(1, "p1"))]), living, panels)[0]!;
    expect(back.stops).toEqual([{ item: 1, in: undefined, out: "p1" }, { item: 10, in: "lan", out: undefined }]);
    expect(runsOfRoom(wires, hall, panels)[0]!.stops[1]).toMatchObject({ exit: "Hall", room: 2 });
  });
  it("marks the rooms what is picked goes to", () => {
    expect([...roomsOfWires(wires, holderOf(holders([rack], rooms)))].sort()).toEqual([1, 2]);
  });
});

describe("a cable typed as text", () => {
  it("is offered a room only when exactly one has that name", () => {
    expect(roomNamed(rooms, " living ROOM ")?.id).toBe(1);
    expect(roomNamed(rooms, "living")).toBeUndefined();
    expect(roomNamed(rooms, "")).toBeUndefined();
    expect(roomNamed([...rooms, { ...hall, id: 9, group: "Upstairs" }], "Hall")).toBeUndefined();
  });
  it("leaves out cables that already end somewhere", () => {
    const cs = [cable(1, [1, "1"], { exit: "hall" }), cable(2, [1, "2"], { exit: "Hall", b_room: 2 }), cable(3, [1, "3"], { exit: "Hall", jack_id: 7 }), cable(4, [1, "4"], to(2, "1")), cable(5, [1, "5"], { exit: "Hallway" })];
    expect(textCables(hall, rooms, cs).map((c) => c.id)).toEqual([1]);
  });
});

describe("removing a room", () => {
  it("lists what goes and what stays", () => {
    const standing = [{ ...rack, room_id: 1 }];
    const cs = [cable(1, [1, "1"], to(10, "lan")), cable(2, [1, "2"], { b_room: 1, exit: "Living room" }), cable(3, [10, "hdmi"], to(11, "in")), cable(4, [11, "x"], { exit: "street" }), cable(5, [1, "9"], { exit: "street" }), cable(6, [11, "y"], { b_room: 2, exit: "Hall" })];
    const q = removeRoomQuestion(living, standing, cs);
    expect(q).toContain("1 linked device goes back to the list.");
    expect(q).toContain("1 item that isn't linked to a device and 3 cables are deleted. Move it first to keep it.");
    expect(q).toContain("2 cables from elsewhere stay, and then go to “Living room” as text.");
    expect(q).toContain("Main stays, in no room.");
  });
  it("is short for an empty room", () => {
    expect(removeRoomQuestion(hall, [], [])).toBe("Remove Hall? You can undo it.");
  });
});

describe("finding and moving", () => {
  const text = (it: RackItem) => it.label ?? "";
  it("finds a room by its name or group, and gear by its note", () => {
    expect(findInRooms("hall", rooms, text)).toEqual([-2]);
    expect(findInRooms("ground living", rooms, text)).toEqual([-1, 10, 11]);
    expect(findInRooms("tv stand", rooms, text)).toEqual([10]);
    expect(findInRooms(" ", rooms, text)).toEqual([]);
  });
  it("drops a rack's place from gear that goes into a room, not its height", () => {
    expect(intoRoom(gear(5, { shelf_id: 3, slot: 2, side: "rear", height: 2 }), 7, "Desk")).toMatchObject({ rack_id: 0, room_id: 7, spot: "Desk", position: 0, shelf_id: 0, slot: 0, side: "front", height: 2 });
  });
});

describe("devices the map leaves out", () => {
  it("adds the TV on Wi-Fi, and no guest", () => {
    const d = (id: string, x = {}) => ({ id, name: id, kind: "client", status: "up", present: true, source: "", sources: [], manual_fields: [], first_seen: "", last_seen: "", ...x }) as DeviceDTO;
    const nodes = offMap([d("sw"), d("tv"), d("vm", { parent_id: "host" }), d("lxc", { guest_kind: "lxc" })], [{ id: "sw" } as TopoNode]);
    expect(nodes.map((n) => [n.id, n.ports])).toEqual([["tv", 0]]);
  });
});

describe("the line to a room", () => {
  const port = { p: { x: 100, y: 200 }, box: { l: 20, r: 500, t: 180, b: 220 }, rear: false };
  const bay = { l: 20, r: 500, t: 50, b: 600 };
  const nums = (d: string) => [...d.matchAll(/(-?[\d.]+),(-?[\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])] as const);
  it("ends at the tile and turns only in the gap before it", () => {
    const pts = nums(toRoomPath(port, bay, { x: 760, y: 400 }, 600, 3));
    expect(pts[0]).toEqual([100, 200]);
    expect(pts[pts.length - 1]).toEqual([760, 400]);
    expect(pts.some(([x]) => x === 585)).toBe(true); // down the gap
    expect(pts.filter(([x]) => x >= 600).every(([, y]) => y === 400)).toBe(true); // straight from there, behind the other tiles
  });
  it("goes over the racks in between", () => {
    const pts = nums(toRoomPath(port, bay, { x: 1200, y: 400 }, 1200, 0, 30));
    expect(Math.min(...pts.map(([, y]) => y))).toBe(30);
  });
});

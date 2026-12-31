import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ReactFlowProvider } from "@xyflow/react";
import { describe, expect, it, vi } from "vitest";

import type { MapZone, Point, TopoNode, Topology } from "./api";
import type { DeviceNode } from "./DeviceNodeView";
import { useMapZones } from "./useMapZones";

const room = (patch: Partial<MapZone> = {}): MapZone => ({ id: "a", name: "Room A", color: "blue", x: 0, y: 0, w: 440, h: 650, locked: false, members: [], ...patch });

/** The map as it was at the click, and as it is when the edit's turn comes: the change before it was refused. */
function map(seen: MapZone[], now: MapZone[], act: (zones: ReturnType<typeof useMapZones>) => void,
  after?: (zones: ReturnType<typeof useMapZones>) => void, cards: DeviceNode[] = [], more: Partial<Topology> = {}) {
  const saved: MapZone[][] = [];
  const who: Pick<Topology, "no_zone" | "no_room">[] = [];
  const cleared: string[] = [];
  const moved: string[] = [];
  const places = new Map<string, Point>();
  const boxOf = (n: DeviceNode) => ({ ...n.position, w: 230, h: 100 });
  const onOutdated = vi.fn();
  const turns: (() => Promise<unknown>)[] = [];
  let zones = seen;
  const nodes = ["ups", "pdu"].map((id) => ({ id, name: id, position: { x: 0, y: 900 } }) as TopoNode);
  const nobody = new Set<string>();
  const Map_ = () => {
    const topo = { nodes, wireless: [], links: [], zones, ...more } as unknown as Topology;
    const it = useMapZones({ topo, cards, collapsed: nobody, issues: nobody, selected: null, onFold: vi.fn(), stand: (id) => id, clearSelection: vi.fn(),
      boxOf, fullBoxOf: boxOf, hiddenWiFi: async () => new Map(), onUnread: vi.fn(), onOutdated, onCleared: (what) => cleared.push(what),
      inTurn: async (edit) => void turns.push(() => edit(async () => true)),
      commit: async (next, to, _label, _followers, off) => (who.push(off ?? {}), moved.push(...to.keys()), to.forEach((p, id) => places.set(id, p)), !!saved.push(next)) });
    if (!turns.length) act(it);
    else after?.(it);
    if (turns.length) zones = now;
    return null;
  };
  renderToStaticMarkup(<ReactFlowProvider><Map_ /></ReactFlowProvider>);
  return { saved, moved, places, who, cleared, onOutdated, turn: () => turns[0]!() };
}

describe("a zone change after one that was refused", () => {
  const drawn = (zones: ReturnType<typeof useMapZones>) => zones.render([])[0]!.data;
  // Static rendering has no second render of the same map, so the click gets the zone as it was drawn at the time.
  const lock = async (seen: boolean, now: boolean) => {
    const m = map([room({ locked: now })], [room({ locked: now })], (zones) => drawn(zones).actions.toggle(room({ locked: seen })));
    await m.turn();
    return m.saved.map((z) => z[0]!.locked);
  };
  it("locks or unlocks a zone as it was asked at the click", async () => {
    expect(await lock(false, false)).toEqual([true]);
    expect(await lock(true, true)).toEqual([false]);
  });
  it("saves nothing when the zone is already as it was asked", async () => {
    expect(await lock(false, true)).toEqual([]); // Unlock was refused, then Lock
    expect(await lock(true, false)).toEqual([]); // the other way round
  });

  const edit = async (seen: MapZone, now: MapZone, change: Partial<MapZone>, cards?: DeviceNode[]) => {
    const m = map([seen], [now], (zones) => {
      const editor = zones.editor as ReactElement<{ draft: MapZone; onSave: (z: MapZone) => void }> | false | null;
      if (editor) editor.props.onSave({ ...editor.props.draft, ...change });
      else drawn(zones).actions.edit(seen); // draws again, with the editor
    }, undefined, cards);
    await m.turn();
    return { saved: m.saved.map((z) => z[0]), told: m.onOutdated.mock.calls.length, moved: m.moved };
  };
  it("saves only what was changed in the editor", async () => {
    expect(await edit(room({ members: ["ups"] }), room(), { name: "New name" })).toEqual({ saved: [room({ name: "New name" })], told: 0, moved: [] });
    expect(await edit(room({ members: ["ups"] }), room({ members: ["ups"] }), { name: "New name" })).toEqual({ saved: [room({ name: "New name", members: ["ups"] })], told: 0, moved: [] });
  });
  it("moves no card for another name of an empty zone, but makes room for its first device", async () => {
    const card = (id: string, x: number) => ({ id, position: { x, y: 100 }, data: { device: { id } } }) as unknown as DeviceNode;
    const cards = [card("ups", 20), card("pdu", 120)]; // both stand on it
    expect((await edit(room(), room(), { name: "New name" }, cards)).moved).toEqual([]);
    expect((await edit(room(), room(), { members: ["ups"] }, cards)).moved).toEqual(["ups", "pdu"]);
  });
  it("doesn't edit a zone that is still locked, and says so", async () => {
    expect(await edit(room(), room({ locked: true }), { name: "New name" })).toEqual({ saved: [], told: 1, moved: [] });
  });

  it("leaves a zone where it was put while it waits for its turn", async () => {
    let frame: unknown;
    const m = map([room()], [room()], (zones) => {
      drawn(zones).actions.move({ id: "a", start: drawn(zones).frame, resize: false, dx: 30, dy: 40 }, true);
    }, (zones) => (frame = drawn(zones).frame));
    expect(frame).toMatchObject({ x: 30, y: 40 });
    await m.turn();
    expect(m.saved).toEqual([[room({ x: 30, y: 40 })]]);
  });
});

describe("several devices put in a zone at once", () => {
  const card = (id: string, x: number, y: number) => ({ id, position: { x, y }, data: { device: { id } } }) as unknown as DeviceNode;
  const add = async (zones: MapZone[], cards: DeviceNode[], to = "a") => {
    let said: Promise<string | undefined> | undefined;
    const m = map(zones, zones, (it) => (said = it.assignAll(["ups", "pdu"], to)), undefined, cards);
    await said;
    return { said: await m.turn(), saved: m.saved.map((s) => s.map((z) => z.members)), places: Object.fromEntries(m.places) };
  };
  it("saves them together, and moves only the card that isn't in the frame yet", async () => {
    const r = await add([room()], [card("ups", 20, 100), card("pdu", 900, 100)]);
    expect(r).toMatchObject({ said: "Added 2 devices to Room A", saved: [[["ups", "pdu"]]], places: { ups: { x: 20, y: 100 } } });
    expect(r.places.pdu).not.toEqual({ x: 900, y: 100 });
  });
  it("gives each its own place", async () => {
    const { ups, pdu } = (await add([room()], [card("ups", 900, 100), card("pdu", 900, 300)])).places;
    expect(Math.abs(ups!.x - pdu!.x) >= 230 || Math.abs(ups!.y - pdu!.y) >= 100).toBe(true);
  });
  it("leaves the devices of a locked zone where they are, and puts nothing in one", async () => {
    const lab = room({ id: "b", name: "Lab", x: 2000, members: ["pdu"], locked: true });
    const cards = [card("ups", 20, 100), card("pdu", 2020, 100)];
    expect(await add([room(), lab], cards)).toMatchObject({ said: "Moved ups to Room A", saved: [[["ups"], ["pdu"]]] });
    expect(await add([room(), lab], cards, "b")).toMatchObject({ said: undefined, saved: [] });
  });
});

describe("clients that follow their switch (decision 0205)", () => {
  type Zones = ReturnType<typeof useMapZones>;
  const node = (id: string, kind: string, x: number, y: number) => ({ id, name: id, kind, position: { x, y } }) as TopoNode;
  const nodes = [node("sw", "switch", 20, 100), node("cam", "client", 1000, 100), node("pc", "client", 1300, 100), node("nas", "nas", 1600, 100)];
  const cards = nodes.map((n) => ({ id: n.id, position: n.position, data: { device: n } }) as unknown as DeviceNode);
  const links = ["cam", "pc", "nas"].map((id) => ({ id, a: { device_id: "sw", interface: "", label: "" }, b: { device_id: id, interface: "", label: "" } })) as unknown as Topology["links"];
  const zone = (patch: Partial<MapZone> = {}) => room({ members: ["sw"], follow: true, ...patch });
  const run = async (zones: MapZone[], act: (it: Zones) => unknown, more: Partial<Topology> = {}, others: DeviceNode[] = []) => {
    const m = map(zones, zones, (it) => void act(it), undefined, [...cards, ...others], { nodes, links, ...more });
    const said = await m.turn();
    return { said, members: m.saved[0]?.map((z) => z.members), saved: m.saved[0], none: m.who[0]?.no_zone, room: m.who[0]?.no_room, places: Object.fromEntries(m.places), cleared: m.cleared };
  };
  const edit = (zones: MapZone[], change: Partial<MapZone>, out: string[] = [], more: Partial<Topology> = {}, others: DeviceNode[] = []) => run(zones, (it) => {
    const editor = it.editor as ReactElement<{ draft: MapZone; onSave: (z: MapZone, out: string[]) => void }> | false | null;
    if (editor) editor.props.onSave({ ...editor.props.draft, ...change }, out);
    else it.render([])[0]!.data.actions.edit(it.render([])[0]!.data.zone);
  }, more, others);

  it("counts them in the zone, and says so in their panel", () => {
    map([zone()], [zone()], (it) => {
      expect(it.render([])[0]!.data.count).toBe(3);
      expect(it.zoneOf("cam")).toMatchObject({ auto: true, zone: { id: "a" }, cable: { id: "a" } });
      expect(it.zoneOf("nas")).toMatchObject({ auto: false, zone: undefined, cable: undefined });
    }, undefined, cards, { nodes, links });
  });
  it("gives them a place when the option is turned on, without making them members", async () => {
    const r = await edit([zone({ follow: false })], { follow: true });
    expect(r.saved).toEqual([zone()]);
    expect(Object.keys(r.places).sort()).toEqual(["cam", "pc"]);
    for (const p of Object.values(r.places)) expect(p.x).toBeLessThan(440);
    const { cam, pc } = r.places;
    expect(Math.abs(cam!.x - pc!.x) >= 230 || Math.abs(cam!.y - pc!.y) >= 100).toBe(true);
    expect(r.cleared).toEqual(["Edited Room A. 2 devices followed their switch."]);
  });
  it("brings them along when their switch is put in the zone, not those set to no zone by hand", async () => {
    const r = await run([zone({ members: [] })], (it) => it.assign("sw", "a"), { no_zone: ["pc"] });
    expect(r).toMatchObject({ said: "Moved sw to Room A. 1 device followed its switch.", members: [["sw"]], none: ["pc"] });
    expect(Object.keys(r.places).sort()).toEqual(["cam", "sw"]);
  });
  it("keeps a device out by hand, and lets it follow again", async () => {
    expect(await run([zone()], (it) => it.assign("cam"))).toMatchObject({ said: "Took cam out of Room A", members: [["sw"]], none: ["cam"], places: { cam: { x: 1000, y: 100 } } });
    const back = await run([zone()], (it) => it.assign("cam", undefined, true), { no_zone: ["cam", "pc"] });
    expect(back).toMatchObject({ said: "cam follows its switch", members: [["sw"]], none: ["pc"] });
    expect(back.places.cam!.x).toBeLessThan(440);
    expect(await run([zone()], (it) => it.assign("nas", undefined, true))).toMatchObject({ said: undefined, members: undefined });
  });
  it("makes one a member when its zone is chosen by hand", async () => {
    expect(await run([zone()], (it) => it.assign("cam", "a"))).toMatchObject({ members: [["sw", "cam"]], none: [] });
    expect(await run([zone()], (it) => it.assignAll(["cam", "pc"], "a"))).toMatchObject({ members: undefined }); // they are there
  });
  it("keeps one that is unchecked in the editor out of the zone, a member too", async () => {
    expect(await edit([zone()], {}, ["cam"])).toMatchObject({ members: [["sw"]], none: ["cam"] });
    expect(await edit([zone({ members: ["sw", "pc"] })], { members: ["sw"] })).toMatchObject({ members: [["sw"]], none: ["pc"] });
  });
  it("leaves the cards when the zone is removed, as devices of the zone around it", async () => {
    const zones = [room({ id: "room", name: "Room" }), zone({ parent: "room" })];
    const remove = (it: Zones) => {
      const editor = it.editor as ReactElement<{ onRemove: () => void }> | false | null;
      if (editor) editor.props.onRemove();
      else it.render([])[1]!.data.actions.edit(zones[1]!);
    };
    expect(await run(zones, remove)).toMatchObject({ members: [["sw", "cam", "pc"]], places: {} });
    expect(await run([{ ...zones[0]!, follow: true }, zones[1]!], remove)).toMatchObject({ members: [["sw"]], places: {} });
  });
  describe("when the zone has no room for them", () => {
    // Something stands right of the frame and below it.
    const beside = (id: string, x: number, y: number) => ({ id, position: { x, y }, data: { device: { id } } }) as unknown as DeviceNode;
    const small = { x: 0, y: 0, w: 280, h: 230 };
    const walls = [beside("right", 300, 60), beside("below", 20, 250)];
    const out = { cam: "a", pc: "a" };
    it("leaves them out when the option is turned on, and says so", async () => {
      const r = await edit([zone({ ...small, follow: false })], { follow: true }, [], {}, walls);
      expect(r).toMatchObject({ members: [["sw"]], room: out, places: {} });
      expect(r.cleared).toEqual(["Edited Room A. 2 devices stay where they are, because there's no room for them in the zone without covering another card."]);
    });
    it("takes in as many as fit, by port", async () => {
      const r = await edit([zone({ ...small, h: 370, follow: false })], { follow: true }, [], {}, [walls[0]!, beside("below", 20, 390)]);
      expect(r).toMatchObject({ room: { pc: "a" }, places: { cam: { x: 18, y: 240 } } });
      expect(Object.keys(r.places)).toEqual(["cam"]);
      expect(r.cleared[0]).toMatch(/^Edited Room A\. 1 device followed its switch\. 1 device stays where it is/);
    });
    it("counts them as in no zone, and says in their panel where they belong", () => {
      map([zone(small)], [zone(small)], (it) => {
        expect(it.render([])[0]!.data).toMatchObject({ count: 1, frame: { w: 280, h: 230 } });
        expect(it.zoneOf("cam")).toMatchObject({ auto: true, zone: undefined, cable: { id: "a" } });
      }, undefined, [...cards, ...walls], { nodes, links, no_room: out });
    });
    it("takes them in with the next edit that looks for free places, once there is room", async () => {
      const zones = [zone(small), room({ id: "b", name: "Room B", x: 1500 })];
      const put = (it: Zones) => it.assign("nas", "b");
      expect(await run(zones, put, { no_room: out })).toMatchObject({ said: "Moved nas to Room B. 2 devices followed their switch.", room: {} });
      // Still out: that was said before.
      expect(await run(zones, put, { no_room: out }, walls)).toMatchObject({ said: "Moved nas to Room B", room: out });
      // This one doesn't look, so nothing comes in unseen.
      expect(await edit([zone(small)], { name: "Room B" }, [], { no_room: out })).toMatchObject({ room: out, places: {}, cleared: [] });
    });
    it("lets one be put in the zone, or in none, by hand", async () => {
      // That can take the frame over a card, as for any device. Then there is room for the other one too.
      expect(await run([zone(small)], (it) => it.assign("cam", "a"), { no_room: out }, walls)).toMatchObject({ said: "Moved cam to Room A. 1 device followed its switch.", members: [["sw", "cam"]], room: {} });
      expect(await run([zone(small)], (it) => it.assign("cam"), { no_room: out }, walls)).toMatchObject({ said: "cam doesn't follow its switch any more", none: ["cam"], room: { pc: "a" }, places: { cam: { x: 1000, y: 100 } } });
    });
  });
  it("moves the place of one that is off the map with its zone", async () => {
    const away = { tv: { x: 40, y: 300, anchor: "a" }, old: { x: 9, y: 9 } };
    const r = await run([zone()], (it) => {
      const { actions, frame } = it.render([])[0]!.data;
      actions.move({ id: "a", start: frame, resize: false, dx: 30, dy: 40 }, true);
    }, { zone_positions: away });
    expect(r.saved).toEqual([zone({ x: 30, y: 40 })]);
    expect(r.places).toMatchObject({ sw: { x: 50, y: 140 }, cam: { x: 1030, y: 140 }, tv: { x: 70, y: 340 } });
    expect(r.places.old).toBeUndefined();
  });
});

import { describe, expect, it } from "vitest";
import type { MapZone, TopoLink, TopoNode, Topology } from "./api";
import { byCable, fitting, plugged, replugged, seat, unseat, withPlugged, zoneFrames, zoneFromEditor, zonesOf, zoneTree } from "./mapZones";
import type { Box } from "./snap";

const zone = (id: string, patch: Partial<MapZone> = {}): MapZone => ({ id, name: id, color: "blue", x: 0, y: 0, w: 400, h: 300, locked: false, members: [], ...patch });
const node = (id: string, kind = "client", patch: Partial<TopoNode> = {}) => ({ id, name: id, kind, ...patch }) as TopoNode;
const link = (a: string, b: string, port = "") => ({ id: `${a}-${b}`, a: { device_id: a, interface: port, label: "" }, b: { device_id: b, interface: "", label: "" } }) as TopoLink;

describe("clients that follow their switch", () => {
  const nodes = [node("sw1", "switch"), node("sw2", "switch"), node("dumb", "unmanaged"), node("gw", "router"),
    node("cam"), node("pc"), node("phone"), node("nas", "nas"), node("tv")];
  const links = [link("sw1", "cam", "10"), link("pc", "sw1"), link("sw1", "nas"), link("sw1", "dumb"), link("dumb", "tv"), link("sw1", "sw2"), link("sw2", "phone"), link("gw", "sw1")];
  const map = (zones: MapZone[], more: Partial<Topology> = {}) => ({ nodes, links, zones, ...more }) as Topology;
  const who = (zones: MapZone[], more: Partial<Topology> = {}) => {
    const t = map(zones, more);
    return Object.fromEntries([...plugged(t, t.zones, t.no_zone)].sort());
  };

  it("does nothing unless a zone has it on", () => {
    expect(who([zone("rack", { members: ["sw1"] })])).toEqual({});
  });
  it("takes the clients plugged straight into a switch in the zone, not what is behind another switch, and no other devices", () => {
    expect(who([zone("rack", { members: ["sw1"], follow: true })])).toEqual({ cam: "rack", pc: "rack" });
    expect(who([zone("rack", { members: ["dumb"], follow: true })])).toEqual({ tv: "rack" });
    expect(who([zone("rack", { members: ["gw"], follow: true })])).toEqual({});
  });
  it("lets a choice made by hand win, also when that is no zone", () => {
    const zones = [zone("rack", { members: ["sw1"], follow: true }), zone("desk", { members: ["pc"] })];
    expect(who(zones, { no_zone: ["cam"] })).toEqual({});
    expect(Object.fromEntries(byCable(map(zones), zones))).toEqual({ cam: "rack", pc: "rack" });
  });
  it("lets it win too when the cable is moved to a switch in another such zone", () => {
    const zones = [zone("a", { members: ["sw1", "pc"], follow: true }), zone("b", { members: ["sw2"], follow: true })];
    const moved = [link("sw2", "cam"), link("sw2", "pc"), link("sw2", "phone")];
    expect(who(zones, { links: moved })).toEqual({ cam: "b", phone: "b" });
    expect(who(zones, { links: moved, no_zone: ["cam"] })).toEqual({ phone: "b" });
    const { joined, left } = replugged(map(zones, { links: moved, no_zone: ["cam"], nodes: nodes.map((n) => (n.id === "cam" ? { ...n, anchor: "a" } : n)) }));
    expect([[...joined], [...left]]).toEqual([[["phone", "b"]], []]);
  });
  it("goes to the innermost zone around the switch that has it on", () => {
    const room = zone("room", { follow: true }), rack = zone("rack", { parent: "room", members: ["sw1"] });
    expect(who([room, rack])).toEqual({ cam: "room", pc: "room" });
    expect(who([room, { ...rack, follow: true }])).toEqual({ cam: "rack", pc: "rack" });
  });
  it("leaves out Wi-Fi-only devices, controllers, and those plugged into switches of different zones", () => {
    const also = [...links, link("sw2", "cam")];
    const [a, b] = [zone("a", { members: ["sw1"], follow: true }), zone("b", { members: ["sw2"], follow: true })];
    expect(who([a, b], { links: also })).toEqual({ pc: "a", phone: "b" });
    expect(who([{ ...a, members: ["sw1", "sw2"] }], { links: also })).toEqual({ cam: "a", pc: "a", phone: "a" });
    expect(who([a], { nodes: [nodes[0]!, node("cam", "client", { wifi_only: true }), node("pc", "client", { bmc_of: { name: "srv" } })] })).toEqual({});
  });
  it("lists them by port, and counts them among the devices of their zone without saving that", () => {
    const zones = [zone("rack", { members: ["sw1"], follow: true })];
    const t = map(zones, { nodes: [nodes[0]!, node("a"), node("b"), node("c")], links: [link("sw1", "a", "Port 12"), link("sw1", "b", "Port 2"), link("sw1", "c", "Port 3")] });
    expect(zonesOf(t)![0]!.members).toEqual(["sw1", "b", "c", "a"]);
    expect(zones[0]!.members).toEqual(["sw1"]);
  });

  it("leaves out those that their zone has no room for", () => {
    const t = map([zone("rack", { members: ["sw1"], follow: true })], { no_room: { cam: "rack", pc: "another" } });
    expect(zonesOf(t)![0]!.members).toEqual(["sw1", "pc"]);
    expect([...replugged(t).joined.keys()].sort()).toEqual(["cam", "pc"]); // they are tried again
  });
  it("knows whose cable was moved since they got their place", () => {
    const zones = [zone("a", { members: ["sw1"], follow: true }), zone("b", { members: ["sw2"], follow: true }), zone("c")];
    const at = (anchors: Record<string, string>) => ({ nodes: nodes.map((n) => ({ ...n, anchor: anchors[n.id] })) });
    const moved = (anchors: Record<string, string>, more: Partial<Topology> = {}) => {
      const { joined, left } = replugged(map(zones, { ...at(anchors), ...more }));
      return [Object.fromEntries(joined), [...left]];
    };
    expect(moved({ cam: "a", pc: "a", phone: "b" })).toEqual([{}, []]);
    expect(moved({ cam: "b", phone: "b", pc: "ap-7" })).toEqual([{ cam: "a", pc: "a" }, []]);
    expect(moved({ cam: "a", pc: "a", phone: "b", tv: "c" })).toEqual([{}, ["tv"]]);
    expect(moved({ cam: "a", pc: "a", phone: "b", tv: "c" }, { no_zone: ["tv"] })).toEqual([{}, []]);
  });

  it("is changed in the editor only when it was changed there", () => {
    const opened = zone("rack");
    expect(zoneFromEditor([zone("rack", { follow: true })], { ...opened, name: "New" }, opened)).toMatchObject({ name: "New", follow: true });
    expect(zoneFromEditor([opened], { ...opened, follow: true }, opened)).toMatchObject({ follow: true });
    expect(zoneFromEditor([zone("rack", { follow: true })], { ...opened, follow: false }, { ...opened, follow: true })).toMatchObject({ follow: false });
  });
});

describe("fitting", () => {
  it("tries again without those that find no place, as they can be in the way where they stay", () => {
    const tries: string[][] = [];
    const made = fitting((out) => {
      tries.push([...out]);
      return { n: tries.length, places: new Map([["a", { x: 1, y: 2 }], ["b", null], ["c", out.has("b") ? null : { x: 3, y: 4 }]].filter(([id]) => !out.has(id as string)) as [string, { x: number; y: number } | null][]) };
    }, ["z"]);
    expect(tries).toEqual([["z"], ["z", "b"], ["z", "b", "c"]]);
    expect(made).toMatchObject({ n: 3, places: new Map([["a", { x: 1, y: 2 }]]), out: new Set(["z", "b", "c"]) });
  });
});

describe("the place of a client that comes along with its switch", () => {
  const size = { w: 230, h: 100 };
  const card = (x: number, y: number): Box => ({ x, y, ...size });
  const over = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
  const join = (zones: MapZone[], ids: string[], cards: Record<string, Box>, shown?: (id: string) => boolean) => {
    const at = new Map(Object.entries(cards));
    const joined = new Map(ids.map((id) => [id, "rack"]));
    const live = withPlugged(zones, joined);
    const places = seat(live, unseat(live, joined, at, undefined, shown), at, () => size);
    return { places, at, frame: zoneFrames(zoneTree(live), at).get("rack")! };
  };

  it("is free, and the frame grows over nothing", () => {
    const ids = Array.from({ length: 8 }, (_, i) => `c${i}`);
    const around: Record<string, Box> = { left: card(-300, 80), right: card(700, 80), below: card(100, 900) };
    const { places, at, frame } = join([zone("rack", { members: ["sw"], w: 600 })], ids, { sw: card(20, 80), ...around, ...Object.fromEntries(ids.map((id, i) => [id, card(3000 + i * 250, 2000)])) });
    expect(places.size).toBe(8);
    const all = [...at];
    for (const [i, [a, box]] of all.entries()) for (const [b, other] of all.slice(i + 1)) expect(over(box, other), `${a} on ${b}`).toBe(false);
    for (const box of Object.values(around)) expect(over(frame, box)).toBe(false);
  });
  // Racks beside each other, with a card below: room below, room beside, and none on either side.
  it.each([["below", ["beside"], 12], ["beside", ["below"], 12], ["nowhere", ["beside", "below"], 0]] as const)(
    "is only one that leaves the frame clear of what is beside it: room %s", (_, taken, come) => {
      const ids = Array.from({ length: 12 }, (_, i) => `c${i}`);
      const next = { beside: card(450, 80), below: card(20, 330) };
      const strangers = taken.map((k) => next[k]);
      const zones = [zone("rack", { members: ["sw"] }), ...(strangers.includes(next.beside) ? [zone("rack2", { x: 430, members: ["beside"] })] : [])];
      const { places, at, frame } = join(zones, ids, { sw: card(20, 80), ...Object.fromEntries(taken.map((k) => [k, next[k]])), ...Object.fromEntries(ids.map((id, i) => [id, card(3000 + i * 250, 2000)])) });
      expect([...places.values()].filter(Boolean)).toHaveLength(come);
      const all = [...at];
      for (const [i, [a, box]] of all.entries()) for (const [b, other] of all.slice(i + 1)) expect(over(box, other), `${a} on ${b}`).toBe(false);
      expect(strangers.filter((box) => over(frame, box))).toEqual([]);
    });
  it("doesn't make the zone around it grow over something either", () => {
    const zones = [zone("room", { w: 460, h: 300 }), zone("rack", { parent: "room", x: 20, y: 70, w: 300, h: 200, members: ["sw"] })];
    const cards = { sw: card(40, 140), c: card(3000, 0) };
    expect(join(zones, ["c"], cards).places.get("c")).toBeTruthy();
    expect(join(zones, ["c"], { ...cards, right: card(480, 0), below: card(0, 310) }).places.get("c")).toBeNull();
    // Below the rack is as good as beside it, but there the room would come over that card.
    const { places, at } = join(zones, ["c"], { ...cards, below: card(0, 310) });
    expect(places.get("c")!.x).toBeGreaterThan(270);
    expect(over(zoneFrames(zoneTree(withPlugged(zones, new Map([["c", "rack"]]))), at).get("room")!, at.get("below")!)).toBe(false);
  });
  it("is where it stands already when that is in the frame, however far away the others come from", () => {
    const { places } = join([zone("rack", { members: ["sw"] })], ["in", "far"], { sw: card(20, 70), in: card(20, 190), far: card(5000, 70) });
    expect([...places.keys()]).toEqual(["far"]);
  });
  it("isn't in a zone nested in it, nor on a card when it had none of its own", () => {
    const nested = zone("inner", { parent: "rack", x: 20, y: 180, w: 250, h: 110 });
    expect(join([zone("rack", { members: ["sw"] }), nested], ["c"], { sw: card(20, 70), c: card(25, 185) }).places.has("c")).toBe(true);
    expect(join([zone("rack", { members: ["sw"] })], ["c"], { sw: card(20, 70), c: card(30, 80) }).places.has("c")).toBe(false);
    expect(join([zone("rack", { members: ["sw"] })], ["c"], { sw: card(20, 70), c: card(30, 80) }, () => false).places.has("c")).toBe(true);
  });
});

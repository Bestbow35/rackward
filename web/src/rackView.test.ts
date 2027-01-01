import { describe, expect, it } from "vitest";
import type { Ports, PowerMeter, Rack, RackCable, RackItem, TopoLink, TopoNode } from "./api";
import type { Preset } from "./hardware";
import type { Wire } from "./RackCables";
import {
  canSwap, copyLabel, deviceFrom, findItems, freeStarts, handPort, interfaceAt, knownLink, lampOf, modelText, farEnd, linkOfRun, nudge, originOf, plugIntoLink, portOn, rackSize, removeItemQuestion, removeRackQuestion, runOf, tintsFor, troubleOf, unitAt, unitPitch, upsScreen, usedUnits, wiresOf,
} from "./rackView";

const sw: Preset = { id: "sw", name: "Switch, 24 ports", category: "network", kind: "switch", height: 1, ports: 24, look: { t: "switch", style: "generic", sfp: 0 } };
const node = (x: Partial<TopoNode> = {}): TopoNode => ({ id: "d", name: "d", kind: "switch", status: "up", present: true, source: "", sources: [], ports: 0, position: null, ...x });
const ups = (x: Partial<PowerMeter>): PowerMeter => ({ device_id: "d", device_name: "d", source: "", kind: "ups", name: "u", read_at: "", ...x });
const cable = (id: number, a: [number, string], b?: [number, string]): RackCable => ({ id, a_item: a[0], a_port: a[1], b_item: b?.[0], b_port: b?.[1], color: "blue" });
const wire = (key: string, a: [number, string], b?: [number, string], link?: string): Wire => ({
  key, a: { item: a[0], port: a[1] }, b: b && { item: b[0], port: b[1] }, physical: "", media: "copper", speed: 0, down: false, idle: false, rear: false, about: "", title: "",
  link: link ? ({ id: link } as TopoLink) : undefined,
});

describe("rack proportions", () => {
  it("scales 1.75 inches to the face in the rack and in the hardware preview", () => {
    expect(rackSize({ width: 19 }, false)).toEqual({ W: 560, bayW: 488, U: 45 });
    expect(rackSize({ width: 10 }, false)).toEqual({ W: 314, bayW: 242, U: 42 });
    expect(unitPitch(19, 500, false)).toBe(46);
    expect(unitPitch(10, 250, false)).toBe(44);
  });
  it("keeps the original compact spacing and never compresses media boxes", () => {
    expect(rackSize({ width: 19 }, true).U).toBe(30);
    expect(rackSize({ width: 10 }, true).U).toBe(30);
    for (const compact of [false, true]) {
      expect(rackSize({ width: 19, form: "box" }, compact)).toEqual({ W: 478, bayW: 406, U: 13 });
    }
  });
  it("finds the same slot from a scaled pointer position in either view", () => {
    for (const width of [19, 10] as const) for (const compact of [false, true]) {
      const { U } = rackSize({ width }, compact);
      for (const zoom of [0.25, 0.6, 1, 1.25, 4]) {
        const bay = { height: 12 * U * zoom, bottom: 93 + 12 * U * zoom };
        for (const n of [1, 7, 12]) expect(unitAt(12, bay, bay.bottom - (n - 0.5) * U * zoom)).toBe(n);
        expect(unitAt(12, bay, 92)).toBe(12);
        expect(unitAt(12, bay, bay.bottom + 1)).toBe(1);
      }
    }
  });
});

describe("modelText", () => {
  it("prefers what was typed, then what the device reports, then the drawing", () => {
    expect(modelText({ model: "Mine", height: 1 }, sw, node({ model_name: "Lite 16" }))).toBe("Mine");
    expect(modelText({ height: 1 }, sw, node({ model: "L-16", model_name: "Lite 16" }))).toBe("Lite 16");
    expect(modelText({ height: 1 }, sw, node())).toBe("Switch, 24 ports");
    expect(modelText({ ports: 48, height: 1 }, sw)).toBe("Switch, 48 ports");
    expect(modelText({ height: 2 }, { ...sw, name: "Shelf, 1U" })).toBe("Shelf, 2U");
    expect(modelText({ height: 6, cols: 3 }, { ...sw, name: "Shelf, 1U" })).toBe("Shelf"); // six holes aren't six units
    expect(modelText({ height: 1, room_id: 2, preset: "sw" }, { ...sw, name: "Small server, 1U" })).toBe("Small server"); // nothing has units in a room
    expect(modelText({ height: 1, room_id: 2, kind: "other" }, { ...sw, name: "Other device, 1U" })).toBe("Other");
    expect(modelText({ height: 6, shelf_id: 9, preset: "sw" }, { ...sw, name: "Small server, 1U" })).toBe("Small server, 1U"); // the shelf's height
  });
});

describe("status", () => {
  it("doesn't call a UPS on battery, or a device with a health warning, fine", () => {
    expect(lampOf(node(), ups({ state: "on_battery" }))).toBe("warn");
    expect(lampOf(node({ health: { status: "warning", ok: 3, warning: 1, degraded: 0, unknown: 0 } }))).toBe("warn");
    expect(lampOf(node())).toBe("up");
    expect(lampOf(node({ status: "down" }))).toBe("down");
    expect(troubleOf(node(), ups({ state: "on_battery", low_battery: true }))).toBe("on battery, battery low");
  });
  it("says ON LINE only when the UPS reports mains", () => {
    expect(upsScreen(true, true, ups({ state: "online" }))).toBe("ON LINE");
    expect(upsScreen(true, true, ups({ state: "on_battery" }))).toBe("ON BATT");
    expect(upsScreen(true, true)).toBe("REACHABLE");
    expect(upsScreen(true, false, ups({ state: "online" }))).toBe("OFFLINE");
  });
});

describe("removing", () => {
  const cables = [cable(1, [1, "1"], [2, "p1"]), cable(2, [1, "2"]), cable(3, [3, "1"], [2, "p2"])];
  it("asks only when cables go too", () => {
    expect(removeItemQuestion("x", 9, cables)).toBe("");
    expect(removeItemQuestion("Panel", 1, cables)).toBe("Remove Panel from the rack? That also removes the 2 cables plugged into it. You can undo it.");
  });
  it("says what a rack takes with it", () => {
    const item = (id: number, device_id?: string) => ({ id, rack_id: 1, kind: "other" as const, device_id, position: id, height: 1 });
    const rack: Rack = { id: 1, name: "R", units: 9, width: 19, items: [item(1), item(2, "d")] };
    expect(removeRackQuestion(rack, cables)).toBe(
      "Remove R? 1 linked device goes back to the list. 1 item that isn't linked to a device and 3 cables are deleted. You can undo it.",
    );
    expect(removeRackQuestion({ ...rack, items: [] }, cables)).toBe("Remove R?");
  });
});

describe("wiresOf", () => {
  it("follows a run through a patch panel, both ways, and nothing else", () => {
    const ws = [wire("a", [1, "p5"], [2, "5"]), wire("b", [2, "r5"], [3, "nic"]), wire("c", [1, "p6"], [2, "6"])];
    expect([...wiresOf(ws, 3, new Set([2]))].sort()).toEqual(["a", "b"]);
    expect([...wiresOf(ws, 1, new Set([2]))].sort()).toEqual(["a", "b", "c"]);
  });
});

describe("runOf", () => {
  const panels = new Set([2, 4]);
  const ports = (r: ReturnType<typeof runOf>) => r.stops.map((s) => (s.item === undefined ? `out:${s.exit}` : `${s.item}:${s.in ?? ""}>${s.out ?? ""}`));
  it("tells the whole run from any of its cables, starting at the hardware", () => {
    const ws = [wire("a", [2, "5"], [1, "p5"]), wire("b", [2, "r5"], [4, "r9"]), { ...wire("c", [4, "9"]), exit: "desk" }, wire("x", [1, "p6"], [2, "6"])];
    for (const w of ws.slice(0, 3)) {
      const r = runOf(ws, w, panels);
      expect(ports(r)).toEqual(["1:>p5", "2:5>r5", "4:r9>9", "out:desk"]);
      expect(r.legs.map((l) => l.key)).toEqual(["a", "b", "c"]);
    }
  });
  it("stops at a panel port with nothing on its other side, and doesn't go round a loop for ever", () => {
    expect(ports(runOf([wire("a", [2, "5"], [1, "p5"])], wire("a", [2, "5"], [1, "p5"]), panels))).toEqual(["1:>p5", "2:5>"]);
    const loop = [wire("a", [2, "1"], [4, "1"]), wire("b", [2, "r1"], [4, "r1"])];
    expect(runOf(loop, loop[0]!, panels).legs).toHaveLength(2);
  });
  it("names what discovery sees at the far end, only when it is sure", () => {
    const link = (id: string, a: [string, string], b: [string, string]) => ({ id, a: { device_id: a[0], interface: a[1] }, b: { device_id: b[0], interface: b[1] } }) as TopoLink;
    const run = runOf([{ ...wire("a", [1, "p5"]), exit: "desk" }], { ...wire("a", [1, "p5"]), exit: "desk" }, panels);
    const dev = (item: number) => (item === 1 ? "sw" : undefined);
    const one = [link("L", ["pc", "eth0"], ["sw", "p5"]), link("M", ["tv", "eth0"], ["sw", "p6"])];
    expect(farEnd(run, linkOfRun(run, one, dev), dev)?.device_id).toBe("pc");
    expect(linkOfRun(run, [...one, link("N", ["nas", "eth0"], ["sw", "p5"])], dev)).toBeUndefined();
  });
});

describe("plugIntoLink", () => {
  const panels = new Set([2]);
  const w = wire("l", [7, "nic"], [1, "p5"], "L");
  it("opens the route, starting at the port clicked, from a free panel front", () => {
    const r = plugIntoLink({ item: 2, port: "5" }, { item: 1, port: "p5" }, w, panels, []);
    expect("route" in r && [r.route.a.item, r.route.b?.item]).toEqual([1, 7]);
  });
  it("saves one cable when the panel's back is already wired", () => {
    expect(plugIntoLink({ item: 2, port: "5" }, { item: 1, port: "p5" }, w, panels, [cable(1, [2, "r5"])])).toEqual({ cable: { link_id: "L" } });
  });
  it("ties the cable to the link only when the link runs through it", () => {
    expect(plugIntoLink({ item: 7, port: "eth1" }, { item: 1, port: "p5" }, w, panels, [])).toEqual({ cable: { link_id: "L" } });
    expect(plugIntoLink({ item: 8, port: "eth1" }, { item: 1, port: "p5" }, w, panels, [])).toEqual({ cable: {} });
  });
});

const thing = (id: number, x: Partial<RackItem> = {}): RackItem => ({ id, rack_id: 1, kind: "server", position: 1, height: 1, ...x });
const rackOf = (units: number, ...items: RackItem[]): Rack => ({ id: 1, name: "R", units, width: 19, items });

describe("where things fit", () => {
  it("lets shallow gear sit behind shallow gear, not behind a server", () => {
    const r = rackOf(4, thing(1, { kind: "patch", position: 1 }), thing(2, { position: 2 }));
    expect(freeStarts(r, { kind: "pdu", height: 1, side: "rear" })).toEqual([4, 3, 1]);
    expect(freeStarts(r, { kind: "pdu", height: 1 })).toEqual([4, 3]);
    expect(freeStarts(r, { kind: "pdu", height: 1, side: "rear", depth: "full" })).toEqual([4, 3]);
  });
  it("doesn't count what stands on a shelf, or two things in one unit twice", () => {
    const r = rackOf(6, thing(1, { kind: "shelf", height: 2 }), thing(2, { shelf_id: 1, height: 2 }), thing(3, { kind: "patch", position: 5 }), thing(4, { kind: "pdu", position: 5, side: "rear" }));
    expect(usedUnits(r)).toBe(3);
    expect(freeStarts(r, { kind: "server", height: 1 })).toEqual([6, 4, 3]);
  });
  it("moves with the arrows to the next free place, over what is in the way", () => {
    const r = rackOf(6, thing(1, { position: 2 }), thing(2, { position: 3, height: 2 }));
    expect(nudge(r, r.items[0]!, true)).toBe(5);
    expect(nudge(r, r.items[0]!, false)).toBe(1);
    expect(nudge(r, r.items[1]!, false)).toBeUndefined();
  });
  it("swaps equals anywhere, and neighbours of any height", () => {
    const a = thing(1, { position: 1, height: 2 });
    const b = thing(2, { position: 3 });
    const c = thing(3, { position: 6 });
    const r = [rackOf(6, a, b, c)];
    expect([canSwap(r, a, b), canSwap(r, b, c), canSwap(r, a, c), canSwap(r, a, a)]).toEqual([true, true, false, false]);
  });
});

describe("copies, search, sides and colors", () => {
  it("numbers a copy", () => {
    expect(copyLabel("node-09", new Set(["node-10"]))).toBe("node-11");
    expect(copyLabel("nas", new Set())).toBe("");
  });
  it("finds by every word", () => {
    const r = rackOf(4, thing(1, { label: "pve-01" }), thing(2, { label: "nas-01", position: 3 }));
    expect(findItems("01 nas", [r], (it) => it.label!)).toEqual([2]);
    expect(findItems(" ", [r], (it) => it.label!)).toEqual([]);
  });
  it("shows a panel's jacks on both sides, a switch's on one", () => {
    const patch = thing(1, { kind: "patch" });
    const look = { look: { t: "patch" } } as Preset;
    expect([portOn("rear", { item: 1, port: "r5" }, patch, look), portOn("rear", { item: 1, port: "5" }, patch, look)]).toEqual([true, false]);
    expect(portOn("rear", { item: 1, port: "p1" }, thing(1, { kind: "switch" }), sw)).toBe(false);
  });
  it("counts ports in use from cables when nothing is live", () => {
    const r = rackOf(4, thing(1, { kind: "patch", ports: 2 }));
    const t = tintsFor("ports", [r], { live: new Map(), cables: [cable(1, [1, "1"]), cable(2, [1, "r1"])], power: null, assets: [], portsOf: () => 2 });
    expect(t.get(1)).toEqual({ level: "ok", text: "1 / 2 ports" });
  });
});

describe("racks and the map (decision 0172)", () => {
  const panels = new Set([10, 11]);
  it("finds the hardware a cable starts at, through patch panels", () => {
    const wires = [wire("a", [1, "Port7"], [10, "3"]), wire("b", [11, "3"], [10, "r3"])];
    expect(originOf({ item: 1, port: "Port8" }, wires, panels)).toEqual({ item: 1, port: "Port8" });
    expect(originOf({ item: 10, port: "r3" }, wires.slice(0, 1), panels)).toEqual({ item: 1, port: "Port7" });
    expect(originOf({ item: 11, port: "r3" }, wires, panels)).toEqual({ item: 1, port: "Port7" });
    expect(originOf({ item: 10, port: "r4" }, wires, panels)).toBeUndefined(); // nothing plugged in in front
    expect(originOf({ item: 10, port: "r5" }, [wire("x", [10, "5"])], panels)).toBeUndefined(); // it leaves the rack
  });
  it("names the device's port, and none it doesn't have", () => {
    const live = { ports: [{ name: "Port7" }], faceplate: { groups: [{ ports: [{ socket: "a7", interface: "Port7" }] }] } } as unknown as Ports;
    expect(interfaceAt("Port7", live)).toBe("Port7");
    expect(interfaceAt("a7", live)).toBe("Port7");
    expect(interfaceAt("nic", live)).toBe("");
    expect(interfaceAt("Port7")).toBe("");
  });
  it("uses a link that is already known, whichever way round", () => {
    const l = { id: "l", a: { device_id: "ap", interface: "Port 1" }, b: { device_id: "sw", interface: "Port7" } } as TopoLink;
    expect(knownLink([l], { device_id: "sw", interface: "Port7" }, { device_id: "ap" })).toBe(l);
    expect(knownLink([l], { device_id: "sw", interface: "Port8" }, { device_id: "ap" })).toBeUndefined();
    expect(knownLink([l], { device_id: "sw", interface: "Port7" }, { device_id: "nas" })).toBeUndefined();
  });
  it("starts the device form with what the drawing says, cages after the copper ports", () => {
    const it2: RackItem = { id: 1, rack_id: 1, kind: "switch", position: 1, height: 1, label: "Core", ports: 16 };
    expect(deviceFrom(it2, { ...sw, look: { t: "switch", style: "generic", sfp: 2 } }, "unmanaged")).toMatchObject({ name: "Core", kind: "unmanaged", ports: 18, model: "" });
    expect(handPort("p7", 16, 18)).toBe("Port7");
    expect(handPort("s2", 16, 18)).toBe("Port18");
    expect(handPort("s3", 16, 18)).toBeUndefined(); // fewer ports were asked for
    expect(handPort("nic", 16, 18)).toBeUndefined();
  });
});

import { describe, expect, it } from "vitest";
import type { Ports } from "./api";
import { gearName, gearPreset, gearUnits, keepParts, makeLibrary, searchGear, socketFor, socketName, sockets, withParts, type Gear } from "./gear";
import { fitSide } from "./GearFace";

const rj = (n: number, from = 1) => ({ rows: 1, cols: n, ports: Array.from({ length: n }, (_, i) => ({ key: `p${from + i}`, label: String(from + i), type: "rj45", speed: "1G", row: 0, col: i })) });
const base = { category: "network", kind: "switch", u: 1, mount: "rack19" } as const;
const sw: Gear = { ...base, id: "acme-sw-8", brand: "Acme", model: "SW-8", rank: 5, faces: { front: { checked: true, lines: [[rj(8)]] } } };
const gw: Gear = { ...base, id: "acme-gw-max", brand: "Acme", model: "GW-Max", name: "Gateway Max", kind: "router", u: 0, mm: [140, 130, 30], mount: "desk", faces: { rear: { checked: false, lines: [[rj(4)]] } } };
const srv: Gear = {
  ...base, id: "acme-r1", brand: "Acme", model: "R1", category: "servers", kind: "server", u: 2,
  bays: [{ id: "lff8", name: "8× 3.5″", sets: [{ side: "front", size: "3.5", count: 8 }] }, { id: "sff16", name: "16× 2.5″", sets: [{ side: "front", size: "2.5", count: 16 }] }],
  slots: [{ id: "pcie1", name: "PCIe slot 1", type: "pcie" }, { id: "psu1", name: "Power supply 1", type: "psu", part: "psu" }],
  faces: { rear: { checked: true, lines: [[{ rows: 1, cols: 1, slot: "pcie1", ports: [] }, { rows: 1, cols: 1, ports: [{ key: "bmc", label: "Mgmt", type: "rj45", role: "mgmt", row: 0, col: 0 }] }, rj(2)]] } },
};
const lib = makeLibrary([sw, srv, gw], [
  { id: "card", name: "2-port card", fits: "pcie", block: { rows: 1, cols: 2, ports: [{ key: "s1", label: "1", type: "sfp+", speed: "10G", row: 0, col: 0 }, { key: "s2", label: "2", type: "sfp+", speed: "10G", row: 0, col: 1 }] } },
  { id: "psu", name: "Power supply", fits: "psu" },
]);

describe("gear search", () => {
  it("keeps the most common first without a query", () => expect(searchGear(lib.gear, "").map((g) => g.id)).toEqual(["acme-sw-8", "acme-r1", "acme-gw-max"]));
  it("ignores dashes and spaces, and finds everyday names", () => {
    expect(searchGear(lib.gear, "sw8")[0]?.id).toBe("acme-sw-8");
    expect(searchGear(lib.gear, "acme gateway").map((g) => g.id)).toEqual(["acme-gw-max"]);
    expect(searchGear(lib.gear, "nothing")).toEqual([]);
  });
  it("filters", () => {
    expect(searchGear(lib.gear, "", { rack: 10 }).map((g) => g.id)).toEqual(["acme-gw-max"]);
    expect(searchGear(lib.gear, "", { minPorts: 5 }).map((g) => g.id)).toEqual(["acme-sw-8"]);
    expect(searchGear(lib.gear, "", { checked: true }).map((g) => g.id)).toEqual(["acme-sw-8", "acme-r1"]);
  });
});

describe("parts", () => {
  it("puts a card's ports in its slot, under the slot's name", () => {
    expect(sockets(withParts(srv, { pcie1: "card" }, lib)).map((s) => s.key)).toEqual(["pcie1.s1", "pcie1.s2", "bmc", "p1", "p2"]);
    expect(withParts(srv, undefined, lib)).toBe(srv.faces);
  });
  it("saves only what differs", () => expect(keepParts(srv, { pcie1: "card", psu1: "psu", bays: "lff8" })).toEqual({ pcie1: "card" }));
});

describe("in a rack", () => {
  it("turns a model into a look", () => {
    const p = gearPreset(srv, { bays: "sff16" }, lib);
    expect(p).toMatchObject({ id: "gear:acme-r1", height: 2, width: 19, look: { t: "server", bays: 16, bay: "sff" } });
    expect(gearUnits(gw)).toBe(1);
  });
  it("finds the socket of a saved cable end", () => {
    const live = { ports: [], faceplate: { groups: [{ ports: [{ socket: "p2", interface: "eno2" }] }] } } as unknown as Ports;
    expect(socketFor("p1", srv.faces)).toBe("p1");
    expect(socketFor("eno2", srv.faces, live)).toBe("p2");
    expect(socketFor("nic", srv.faces)).toBe("p1"); // not the management port
    expect(socketFor("p9", srv.faces)).toBeUndefined();
  });
  it("names models", () => {
    expect(gearName({ brand: "Raspberry Pi", model: "5", name: "Pi 5" })).toBe("Raspberry Pi 5");
    expect(gearName({ brand: "Generic", model: "Keystone panel, 24 slots" })).toBe("Keystone panel, 24 slots");
  });
  it("names sockets", () => {
    expect(socketName({ key: "p7", label: "7", type: "rj45", speed: "2.5G", poe: "poe+", row: 0, col: 0 })).toBe("Port 7 · RJ45 · 2.5 Gb/s · PoE+");
    expect(socketName({ key: "pcie1.s1", label: "1", type: "sfp+", speed: "10G", row: 0, col: 0 }, "PCIe slot 1")).toBe("PCIe slot 1: Port 1 · SFP+ · 10 Gb/s");
    expect(socketName({ key: "o3", label: "3", type: "c13", row: 0, col: 0 })).toBe("Outlet 3 · C13");
  });
  it("fits a side in its space", () => {
    const { ptw } = fitSide(sw.faces.front!, 300, 40);
    expect(ptw * 8).toBeLessThan(300);
    expect(ptw).toBeGreaterThan(10);
  });
});

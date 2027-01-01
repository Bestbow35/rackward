import { describe, expect, it } from "vitest";
import type { Ports } from "./api";
import { changeGroup, gearName, gearOf, gearOutlets, gearPortText, gearPreset, gearSlug, gearUnits, keepParts, makeLibrary, ownBody, ownFrom, searchGear, socketFor, socketName, sockets, withParts, type Gear, type OwnGear } from "./gear";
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

describe("names on other pages", () => {
  it("names a saved cable end as it is printed", () => {
    const p = gearOf({ gear: "acme-r1", parts: { pcie1: "card" } }, undefined, lib);
    expect(gearPortText(p, "pcie1.s2")).toBe("PCIe slot 1: Port 2");
    expect(gearPortText(p, "bmc")).toBe("Mgmt");
    expect(gearPortText(p, "nic")).toBeUndefined();
    expect(gearPortText(gearOf({}, undefined, lib), "p1")).toBeUndefined();
  });
  it("lists outlets by their number, unless two share one", () => {
    const strip = (labels: string[]): Gear => ({ ...base, id: "acme-pdu", brand: "Acme", model: "PDU", kind: "pdu", faces: { front: { checked: true, lines: [[{ rows: 1, cols: 2, ports: labels.map((l, i) => ({ key: `o${i + 1}`, label: l, type: "c13", row: 0, col: i })) }]] } } });
    const of = (g: Gear) => gearOutlets(gearPreset(g, undefined, lib));
    expect(of(strip(["1", "2"])).map((o) => o.id)).toEqual(["1", "2"]);
    expect(of(strip(["1", "1"]))).toEqual([]);
    expect(of(sw)).toEqual([]);
  });
});

describe("your own gear", () => {
  it("makes an id that is free", () => {
    expect(gearSlug("Acme", "SW 8+ (v2)", () => false)).toBe("acme-sw-8-v2");
    expect(gearSlug("Acme", "SW-8", (s) => ["acme-sw-8", "acme-sw-8-2"].includes(s))).toBe("acme-sw-8-3");
    const long = gearSlug("a".repeat(58), "b c", (s) => !s.endsWith("-2"));
    expect(long.length).toBeLessThanOrEqual(60);
    expect(long).toMatch(/^[a-z0-9][a-z0-9-]*[a-z0-9]$/);
    expect(gearSlug("名", "前", () => false)).toBe("device");
  });
  it("starts from a copy without what says where it came from", () => {
    const d = ownFrom({ ...sw, source: "https://example.com", seen: "page", netbox: "acme-sw-8", own: true, front: { checked: true, groups: [{ type: "vga" }, { slot: "pcie1" }] } });
    expect(d).toEqual({ ...base, brand: "Acme", model: "SW-8", front: { checked: true, groups: [{ type: "vga", count: 1 }, { slot: "pcie1" }] } });
  });
  it("drops what a changed row no longer fits", () => {
    expect(changeGroup({ type: "rj45", speed: "1G", count: 8, poe: "poe+" }, { type: "sfp+" })).toEqual({ type: "sfp+", speed: "10G", count: 8 });
    expect(changeGroup({ type: "rj45", count: 3, labels: ["1", "2", "3"], titles: ["WAN", "", "LAN"] }, { count: 2 })).toMatchObject({ labels: ["1", "2"], titles: ["WAN", ""] });
    expect(changeGroup({ type: "rj45", count: 4, order: "descending" }, { rows: 2 }).order).toBeUndefined();
    expect(changeGroup({ type: "rj45", count: 4, order: "descending" }, { count: 5 }).order).toBe("descending");
    expect(changeGroup({ type: "rj45", count: 1, role: "mgmt", label: "Mgmt" }, { count: 4 })).toEqual({ type: "rj45", count: 4 });
  });
  it("sends a panel's sockets as a panel's, and no empty side", () => {
    const d: OwnGear = { brand: " Acme ", model: "P", category: "cabling", kind: "patch", u: 1, mount: "rack19", front: { checked: false, groups: [{ type: "rj45", count: 24 }] }, rear: { checked: false, groups: [] } };
    expect(ownBody(d)).toMatchObject({ brand: "Acme", front: { checked: true, groups: [{ role: "patch" }] }, rear: undefined });
    expect(ownBody({ ...d, kind: "switch", mount: "desk", front: { checked: true, groups: [{ type: "rj45", role: "patch" }] } })).toMatchObject({ u: 0, front: { groups: [{ role: undefined }] } });
  });
});

it("removing either module of a stacked pair preserves its neighbour and row", () => {
  const box: Gear = {...srv, slots:["psu1","psu2"].map(id=>({id,name:id,type:"psu",part:"psu"})),
    faces:{rear:{checked:true,lines:[[{slot:"psu1",rows:2,cols:1,ports:[0,1].map(row=>({
      key:`psu${row+1}.in1`,type:"c14",label:"AC",row,col:0,
    }))}]]}}};
  for (const i of [1,2]) {
    const socketsLeft = sockets(withParts(box,{["psu"+i]:""},lib));
    expect(socketsLeft).toHaveLength(1);
    expect(socketsLeft[0]).toMatchObject({key:`psu${3-i}.in1`,row:2-i});
  }
});

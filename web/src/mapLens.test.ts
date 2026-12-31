import { describe, expect, it } from "vitest";

import type { DeviceDTO, HealthDTO, Impact, IncidentDTO, IPAMReport, ServiceDTO, TopoLink, TopoNode, Topology } from "./api";
import { findsHardware, impactView, pathToRouter, portTag, problemsOf, problemView, unzoned, unzonedView, uplinks, vlanView } from "./mapLens";

const node = (id: string, kind = "switch", x: Partial<TopoNode> = {}) => ({ id, kind, name: id, status: "up", present: true, ...x }) as TopoNode;
const link = (id: string, a: string, b: string, x: Partial<TopoLink> = {}, pa = "p1", pb = "p1") =>
  ({ id, a: { device_id: a, interface: pa, label: pa }, b: { device_id: b, interface: pb, label: pb }, status: "up", source: "lldp", ...x }) as TopoLink;
const topo = (nodes: TopoNode[], links: TopoLink[]) => ({ nodes, links, wireless: [], wifi_more: 0, last_cycle: null, wifi_groups: [] }) as Topology;
const device = (id: string, x: Partial<DeviceDTO> = {}) => ({ id, name: id, present: true, ...x }) as DeviceDTO;
const incident = (x: Partial<IncidentDTO>) => ({ id: 1, title: "t", state: "open", ...x }) as IncidentDTO;

describe("pathToRouter", () => {
  const nodes = [node("rt", "router"), node("sw"), node("ap", "ap"), node("pc", "client"), node("lone")];
  const links = [link("1", "rt", "sw"), link("2", "ap", "sw"), link("3", "ap", "pc")];

  it("is the shortest way, both ends included, and keeps the neighbours", () => {
    expect(pathToRouter("pc", nodes, links).path).toEqual(["pc", "ap", "sw", "rt"]);
    expect(pathToRouter("sw", nodes, links).near).toEqual(new Set(["sw", "rt", "ap"]));
  });
  it("is the device alone when it leads nowhere, or is the router", () => {
    expect(pathToRouter("lone", nodes, links).path).toEqual(["lone"]);
    expect(pathToRouter("rt", nodes, links).path).toEqual(["rt"]);
  });
});

describe("problemsOf", () => {
  const t = topo([node("rt", "router"), node("sw"), node("pve", "server"), node("pc", "client")], [link("l1", "rt", "sw"), link("l2", "sw", "pve"), link("l3", "sw", "pc")]);

  it("puts what is down first, and an alert about a guest or its service on the host", () => {
    const nodes = t.nodes.map((n) => (n.id === "sw" ? { ...n, status: "down" as const } : n));
    const ps = problemsOf(
      { ...t, nodes },
      [incident({ device_id: "vm", title: "VM stopped" }), incident({ service_id: 7, title: "web down" }), incident({ device_id: "vm", title: "old", state: "resolved" }), incident({ device_id: "vm", title: "new device", notice: true })],
      [device("pve"), device("vm", { parent_id: "pve" }), device("ct", { parent_id: "vm" })],
      [{ id: 7, device_id: "ct" } as ServiceDTO],
      [],
    );
    expect(ps.map((p) => [p.key, p.level])).toEqual([["sw", "down"], ["pve", "warn"]]);
    expect(ps[1]).toMatchObject({ lines: ["VM stopped", "web down"], alerts: 2 });
  });
  it("counts a device that is down once, not once more for each of its cables", () => {
    const down = { ...t, nodes: t.nodes.map((n) => (n.id === "sw" ? { ...n, status: "down" as const } : n)), links: t.links.map((l) => ({ ...l, status: "down" as const })) };
    expect(problemsOf(down, [incident({ link_id: "l1", title: "link down" })], [], [], []).map((p) => p.key)).toEqual(["sw"]);
  });
  it("names both ends of a cable that is down between devices that are up, and lights it", () => {
    const ps = problemsOf({ ...t, links: [{ ...t.links[1]!, status: "down" }] }, [], [], [], []);
    expect(ps).toMatchObject([{ key: "l2", level: "down", title: "sw p1 ↔ pve p1", nodes: ["sw", "pve"] }]);
    expect(problemView(ps).links.get("l2")).toBe("bad");
  });
  it("says what the health warning is", () => {
    const nodes = [node("nas", "nas", { health: { status: "degraded", ok: 1, warning: 0, degraded: 1, unknown: 0 } })];
    const ps = problemsOf(topo(nodes, []), [], [], [], [{ device_id: "nas", name: "tank", status: "degraded", summary: "a disk is missing" } as HealthDTO]);
    expect(ps[0]!.lines).toEqual(["tank: a disk is missing"]);
    expect(problemsOf(t, [], [], [], [])).toEqual([]);
  });
});

describe("impactView", () => {
  it("marks what is cut off, counts guests on their host, and the cables lost", () => {
    const t = topo([node("rt", "router"), node("sw"), node("pve", "server"), node("nas", "nas")], [link("l1", "rt", "sw"), link("l2", "sw", "pve"), link("l3", "sw", "nas"), link("l4", "rt", "nas")]);
    const im = {
      devices: [{ id: "pve", reason: "cut_off" }, { id: "vm", reason: "runs_on", guest: true }, { id: "ct", reason: "runs_on", guest: true }],
      degraded: [{ id: "nas" }],
    } as Impact;
    const v = impactView(im, "sw", t, [device("vm", { parent_id: "pve" }), device("ct", { parent_id: "vm" })]);
    expect(v.nodes.get("pve")).toEqual({ tone: "bad", note: "cut off +2 guests" });
    expect(v.nodes.get("nas")!.tone).toBe("warn");
    expect(v.nodes.has("rt")).toBe(false);
    expect([...v.links]).toEqual([["l2", "bad"], ["l3", "warn"]]);
  });
});

describe("impactView over USB", () => {
  it("says a printer goes with its machine", () => {
    const im = { devices: [{ id: "prn", reason: "attached" }], degraded: [] as Impact["degraded"] } as Impact;
    expect(impactView(im, "pi", topo([node("pi", "server"), node("prn", "other")], []), []).nodes.get("prn")).toEqual({ tone: "bad", note: "goes with it" });
  });
});

describe("vlanView", () => {
  const t = topo(
    [node("rt", "router"), node("sw"), node("sw2"), node("cam", "client"), node("pve", "server")],
    [link("up", "sw", "sw2", {}, "p24", "p8"), link("cam", "sw", "cam", {}, "p1", ""), link("pve", "sw", "pve", {}, "p2", ""), link("rt", "rt", "sw", {}, "e0", "p3")],
  );
  const report = (sw2: object) =>
    ({
      vlans: [{ id: 30, ports: 2, devices: [{ id: "vm" }, { id: "rt" }] }],
      switches: [
        { id: "sw", ports: [{ name: "p24", native: 1, tagged: [30] }, { name: "p1", native: 30 }, { name: "p2", native: 1 }, { name: "p3", all: true }, { name: "p9", native: 30, bond: "lag1" }] },
        { id: "sw2", ports: [{ name: "p8", native: 1, ...sw2 }] },
      ],
    }) as unknown as IPAMReport;

  it("follows the cables whose ports carry it, tagged or not", () => {
    const v = vlanView(report({ tagged: [30] }), 30, t, [device("vm", { parent_id: "pve" })]);
    expect([...v.links.keys()].sort()).toEqual(["cam", "rt", "up"]);
    expect(v.tags.get("cam")).toEqual({ a: "untagged", b: undefined });
    expect(v.tags.get("up")).toEqual({ a: "tagged", b: "tagged" });
    expect(v.nodes.get("sw")!.note).toBe("3 ports, 2 tagged");
    expect(v.nodes.get("pve")!.note).toBe("1 guest on it");
    expect(v.oneSided).toEqual([]);
  });
  it("points out a cable that carries it at one end only", () => {
    const v = vlanView(report({}), 30, t, []);
    expect(v.oneSided.map((l) => l.id)).toEqual(["up"]);
    expect(v.links.get("up")).toBe("warn");
  });
});

describe("findsHardware", () => {
  const d = device("a", { macs: ["02:00:00:00:02:0a"], serial: "DEMO0042" });
  it("finds a MAC however it's written, and a serial", () => {
    for (const q of ["02:00:00:00:02:0a", "0200.0000.020a", "02-00-00", "02000000020a"]) expect(findsHardware(q, d)).toBe("02:00:00:00:02:0a");
    expect(findsHardware("demo004", d)).toBe("serial DEMO0042");
  });
  it("doesn't take a short text or a name for one", () => {
    for (const q of ["02", "cafe-tv", "nas", ""]) expect(findsHardware(q, d)).toBeUndefined();
  });
});

describe("uplinks", () => {
  it("is the port on the way to the router, one per cable", () => {
    const nodes = [node("rt", "router"), node("sw"), node("nas", "nas"), node("pc", "client")];
    const links = [link("1", "sw", "rt", {}, "p24", "lan1"), link("2", "sw", "nas", {}, "p11"), link("3", "nas", "sw", {}, "e2", "p12"), link("4", "sw", "pc", {}, "p3", "")];
    const u = uplinks(nodes, links);
    expect(u.has("rt")).toBe(false);
    expect(u.get("sw")).toEqual({ on: "rt", ports: ["lan1"] });
    expect(u.get("nas")).toEqual({ on: "sw", ports: ["p11", "p12"] });
    expect(u.get("pc")).toEqual({ on: "sw", ports: ["p3"] });
  });
  it("starts at the device with the most cables where there is no router", () => {
    const u = uplinks([node("a"), node("sw"), node("b")], [link("1", "a", "sw"), link("2", "b", "sw", {}, "p1", "p7")]);
    expect(u.has("sw")).toBe(false);
    expect(u.get("b")).toEqual({ on: "sw", ports: ["p7"] });
  });
  it("prints a port as beside its socket", () => {
    expect([["Port 12"], ["sfp-sfpplus3"], ["Port 25 (SFP+ 1)"], ["Port 11", "Port 12"], ["uplink-left"], [""], []].map(portTag)).toEqual(["12", "3", "25", "11+1", "uplin…", "", ""]);
  });
});

describe("a source that stopped answering", () => {
  const no_data = { since: "2026-12-01T14:05:00Z", source: "unifi" };
  it("is one problem for all its devices, and marks each", () => {
    const t = topo([node("rt", "router"), node("sw", "switch", { no_data }), node("ap", "ap", { no_data })], []);
    const ps = problemsOf(t, [], [], [], []);
    expect(ps).toHaveLength(1);
    expect(ps[0]).toMatchObject({ key: "source:unifi", level: "warn", nodes: ["sw", "ap"], source: "unifi", title: "unifi doesn't answer" });
    expect([...problemView(ps).nodes.keys()]).toEqual(["sw", "ap"]);
  });
  it("is the device's own problem when it reports only one, and never hides that it is down", () => {
    expect(problemsOf(topo([node("sw", "switch", { no_data })], []), [], [], [], [])[0]).toMatchObject({ key: "sw", level: "warn" });
    expect(problemsOf(topo([node("sw", "switch", { no_data, status: "down" })], []), [], [], [], [])[0]).toMatchObject({ key: "sw", level: "down", lines: ["not answering"] });
  });
});

it("lists the devices in no zone, not those that go with another card or an access point", () => {
  const n = (id: string, more = {}) => ({ id, name: id, kind: "server", ...more }) as unknown as Topology["nodes"][number];
  const t = { nodes: [n("in"), n("out"), n("bmc"), n("phone", { wifi_only: true })], zones: [{ id: "z", members: ["in", "gone"] }] } as unknown as Topology;
  const list = unzoned(t, new Map([["bmc", "in"]]));
  expect(list.map((x) => x.id)).toEqual(["out"]);
  expect([...unzonedView(list).nodes.keys()]).toEqual(["out"]);
  expect(unzoned({ ...t, zones: undefined }, new Map()).map((x) => x.id)).toEqual(["in", "out", "bmc"]);
});

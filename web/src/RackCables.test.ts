import { describe, expect, it } from "vitest";
import type { Ports, RackCable, RackItem, TopoLink } from "./api";
import { buildWires } from "./RackCables";

const sw: RackItem = { id: 1, rack_id: 1, position: 1, height: 1, kind: "switch", device_id: "sw", label: "Switch" };
const server: RackItem = { ...sw, id: 2, position: 2, kind: "server", device_id: "host", label: "Server" };
const legacy: RackItem = { ...sw, id: 3, position: 3, kind: "computer", device_id: "ctl", label: "Controller" };
const link: TopoLink = {
  id: "mgmt", source: "fdb", status: "up", confidence: 1, first_seen: "", last_seen: "",
  a: { device_id: "sw", interface: "p1", label: "" }, b: { device_id: "ctl", interface: "", label: "" },
};

function wires(items: RackItem[], cables: RackCable[] = [], links = [link], live = new Map<string, Ports>()) {
  return buildWires({
    racks: [{ id: 1, name: "Lab", width: 19, units: 6, items: [sw, ...items] }],
    cables, links, byId: new Map(), live, showFound: true, bmcItem: new Map([["ctl", server.id]]),
  });
}

describe("a MAC table link between two aggregates", () => {
  const aggregate: TopoLink = {
    ...link, id: "group", aggregate_only: true,
    a: { device_id: "sw", interface: "LAG 1", label: "", is_bond: true },
    b: { device_id: "host", interface: "ovs_bond0", label: "", is_bond: true },
  };
  const live = new Map<string, Ports>([["host", {
    device_id: "host", name: "NAS", kind: "nas", faceplate: null, unattached: [],
    ports: ["eth0", "eth1"].map((name) => ({ name, display: name, physical: true, oper_up: true, bond_parent: "ovs_bond0", source: "synology", links: [] })),
  }]]);

  it("draws only the cable routed by hand and keeps its chosen ports", () => {
    expect(wires([server], [], [aggregate])).toEqual([]);
    const cable = { id: 5, a_item: sw.id, a_port: "Port 1", b_item: server.id, b_port: "eth1", color: "blue", link_id: aggregate.id };
    expect(wires([server], [cable], [aggregate], live)).toMatchObject([{ cable, link: aggregate, a: { port: "Port 1" }, b: { port: "eth1" } }]);
  });

  it("leaves all jacks available to the reported member cables", () => {
    const member = (port: string) => ({ ...aggregate, id: port, a: { device_id: "sw", interface: port, label: "", bond: "LAG 1" } });
    const out = wires([server], [], [member("Port 2"), aggregate, member("Port 1")], live);
    expect(out.map((w) => [w.a.port, w.b?.port])).toEqual([["Port 2", "eth1"], ["Port 1", "eth0"]]);
  });
});

describe("a controller with an older rack placement", () => {
  it("keeps the host's network cable separate from its management port", () => {
    const data = { ...link, id: "data", a: { ...link.a, interface: "p2" }, b: { ...link.b, device_id: "host", interface: "eno1" } };
    const both = wires([server, legacy], [], [link, data]);
    expect(both.map((w) => w.b)).toEqual([{ item: server.id, port: "bmc" }, { item: server.id, port: "eno1" }]);
    expect(wires([server])[0]?.b).toEqual({ item: server.id, port: "bmc" });
    expect(wires([legacy])[0]?.b).toEqual({ item: legacy.id, port: "nic" });
  });

  it("also finds a rack-only host with the controller at the first end of the link", () => {
    const reversed = { ...link, a: link.b, b: link.a };
    const out = wires([{ ...server, device_id: undefined }, legacy], [], [reversed]);
    expect(out[0]?.a).toEqual({ item: server.id, port: "bmc" });
    expect(out[0]?.b).toEqual({ item: sw.id, port: "p1" });
  });

  it("keeps a saved route and never draws a second link over a manually patched port", () => {
    for (const patch of [
      { a_item: legacy.id, a_port: "custom", link_id: link.id },
      { a_item: legacy.id, a_port: "nic" },
      { a_item: server.id, a_port: "bmc" },
    ]) {
      const cable = { id: 4, color: "blue", exit: "Room", ...patch };
      const out = wires([server, legacy], [cable]);
      expect(out).toHaveLength(1);
      expect(out[0]?.a).toEqual({ item: patch.a_item, port: patch.a_port });
      expect(out[0]?.cable).toBe(cable);
    }
  });
});

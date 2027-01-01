import { describe, expect, it } from "vitest";
import type { RackCable, RackItem, TopoLink } from "./api";
import { buildWires } from "./RackCables";

const sw: RackItem = { id: 1, rack_id: 1, position: 1, height: 1, kind: "switch", device_id: "sw", label: "Switch" };
const server: RackItem = { ...sw, id: 2, position: 2, kind: "server", device_id: "host", label: "Server" };
const legacy: RackItem = { ...sw, id: 3, position: 3, kind: "computer", device_id: "ctl", label: "Controller" };
const link: TopoLink = {
  id: "mgmt", source: "fdb", status: "up", confidence: 1, first_seen: "", last_seen: "",
  a: { device_id: "sw", interface: "p1", label: "" }, b: { device_id: "ctl", interface: "", label: "" },
};

function wires(items: RackItem[], cables: RackCable[] = [], links = [link]) {
  return buildWires({
    racks: [{ id: 1, name: "Lab", width: 19, units: 6, items: [sw, ...items] }],
    cables, links, byId: new Map(), live: new Map(), showFound: true, bmcItem: new Map([["ctl", server.id]]),
  });
}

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

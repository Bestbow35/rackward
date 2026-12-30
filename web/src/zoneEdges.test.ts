import { describe, expect, it } from "vitest";

import type { TopoLink } from "./api";
import { routeCables } from "./cableRoutes";
import { buildEdges, foldEdge, midText, wifiEdges } from "./edges";
import { zoneConnections, zoneEdges, zoneNodeID } from "./mapZones";

const cable = (port: number, peer = "nas", bond?: string): TopoLink => ({
  id: String(port), source: bond ? "lacp" : "lldp", status: "up", speed_mbps: 1000, confidence: 1, first_seen: "", last_seen: "",
  a: { device_id: "sw", interface: `p${port}`, label: `Port ${port}`, bond },
  b: { device_id: peer, interface: `eth${port}`, label: "" },
});
const rack = zoneNodeID("rack");
const network = zoneNodeID("network");
const names = new Map([["sw", "Switch"], ["nas", "Storage"]]);

describe("cables at a zone boundary", () => {
  it.each(["up", "down"] as const)("keeps a bond together through collapse and expansion with its second member %s", (status) => {
    const edges = buildEdges([cable(1, "nas", "lag1"), { ...cable(2, "nas", "lag1"), status }]);
    const partial = status === "down";
    const states = [
      new Map<string, string>(),
      new Map([["nas", rack]]),
      new Map([["nas", rack], ["sw", network]]),
      new Map([["sw", network]]),
      new Map<string, string>(),
    ];
    for (const hidden of states) {
      const shown = zoneEdges(edges, hidden, names);
      expect(shown).toHaveLength(1);
      const edge = shown[0]!;
      expect(edge).toMatchObject({
        type: "link", id: edges[0]!.id, source: hidden.get("nas") ?? "nas", target: hidden.get("sw") ?? "sw",
        data: {
          aLabel: "2 ports", bLabel: "lag1 (2×)", down: false, partial, downs: partial ? 1 : 0, speedMbps: partial ? 1000 : 2000,
          links: [
            { id: "1", status: "up", a: { device_id: "nas", interface: "eth1" }, b: { device_id: "sw", interface: "p1", label: "Port 1" } },
            { id: "2", status, a: { device_id: "nas", interface: "eth2" }, b: { device_id: "sw", interface: "p2", label: "Port 2" } },
          ],
        },
      });
      expect(edge.data!.zoneEnds).toEqual(hidden.size ? ["Storage", "Switch"] : undefined);
      if (edge.type === "link") expect(midText(edge.data!, true)).toBe(partial ? "1 of 2 down" : "×2 · 2G");
    }
    expect(zoneEdges(edges, new Map([["nas", rack], ["sw", rack]]), names)).toHaveLength(0);
  });

  it("keeps ordinary parallel cables separate alongside a bond between the same devices", () => {
    const edges = buildEdges([cable(1, "nas", "lag1"), cable(2, "nas", "lag1"), cable(3), cable(4)]);
    const shown = zoneEdges(edges, new Map([["nas", rack], ["sw", network]]), names);
    expect(shown).toMatchObject([
      { data: { links: [{ id: "1" }, { id: "2" }] } },
      { data: { links: [{ id: "3" }], bLabel: "Port 3" } },
      { data: { links: [{ id: "4" }], bLabel: "Port 4" } },
    ]);
    expect(new Set(shown.map((e) => e.data!.offset)).size).toBe(3);
    for (const id of [rack, network]) expect(zoneConnections(shown).get(id)).toEqual({ links: 3, cables: 4 });
  });

  it("counts two bonds and an independent cable as three links over five cables", () => {
    const links = [1, 2].map((n) => {
      const link = cable(n, "nas", "lag1");
      return { ...link, b: { ...link.b, interface: "bond0", is_bond: true } };
    });
    const edges = buildEdges([...links, cable(3, "pve", "lag2"), cable(4, "pve", "lag2"), cable(5, "ws")]);
    const hidden = new Map([["nas", rack], ["pve", rack], ["ws", rack]]);
    const shown = zoneEdges(edges, hidden, names);
    expect(shown.map((e) => e.id)).toEqual(edges.map((e) => e.id));
    expect(zoneConnections(shown)).toEqual(new Map([[rack, { links: 3, cables: 5 }]]));
    expect(zoneConnections(edges).size).toBe(0);
    expect(zoneEdges(edges, new Map(), names)).toBe(edges);
  });

  it("omits a physical count when only the aggregates are reported", () => {
    const link = cable(3, "pve");
    const aggregate = { ...link, a: { ...link.a, is_bond: true }, b: { ...link.b, is_bond: true } };
    const edges = buildEdges([cable(1, "nas", "lag1"), cable(2, "nas", "lag1"), aggregate, cable(4, "ws")]);
    const shown = zoneEdges(edges, new Map([["sw", network]]), names);
    expect(zoneConnections(shown).get(network)).toEqual({ links: 3, cables: 0 });
  });

  it("counts identified members once and never counts a list of possible ports as cables", () => {
    const ports = ["port25", "port26", "port27"];
    const trunk = { device_id: "sw", interface: "isl", label: "isl", ports };
    const members = [1, 2].map((n) => ({ ...cable(n), a: trunk }));
    const hidden = new Map([["sw", network]]);
    const shown = zoneEdges(buildEdges(members), hidden, names);
    expect(zoneConnections(shown).get(network)).toEqual({ links: 1, cables: 2 });
    expect(shown[0]!.data!.links).toMatchObject([{ b: { ports } }, { b: { ports } }]);
    const otherTrunk = { ...members[0]!, b: { ...trunk, device_id: "nas" } };
    const unknown = zoneEdges(buildEdges([otherTrunk]), hidden, names);
    expect(zoneConnections(unknown).get(network)).toEqual({ links: 1, cables: 0 });
  });

  it("keeps folded clients on their card with a real, traceable line per connection", () => {
    const links = [cable(1, "nas", "lag1"), cable(2, "nas", "lag1"), cable(3, "vm")];
    const fold = foldEdge({ id: "fold:sw", on: "sw", ids: ["nas", "vm"], at: "nas", more: false }, links);
    const edges = buildEdges(links);
    const labels = new Map(names).set("vm", "Workstation");
    const shown = zoneEdges([fold], new Map([["sw", network]]), labels);
    expect(shown.map((e) => e.id)).toEqual(edges.map((e) => e.id));
    expect(shown).toMatchObject([
      { source: "fold:sw", target: network, ariaLabel: "Cable between Storage and Switch", data: { zoneEnds: ["Storage", "Switch"] } },
      { source: network, target: "fold:sw", ariaLabel: "Cable between Switch and Workstation", data: { zoneEnds: ["Switch", "Workstation"] } },
    ]);
    expect(zoneConnections(shown).get(network)).toEqual({ links: 2, cables: 3 });
    const traced = zoneEdges([fold], new Map(), labels, true, shown[1]!.id);
    expect(traced[1]).toMatchObject({ id: shown[1]!.id, source: "sw", target: "fold:sw" });
    expect(zoneEdges([fold], new Map(), labels, true, "unrelated")[0]).toBe(fold);
    expect(zoneEdges([fold], new Map(), labels)[0]).toBe(fold);
  });

  it("retains a grouped management controller's real name and omits internal and non-cable counts", () => {
    const external = buildEdges([cable(1, "bmc")])[0]!;
    const controller = { ...external, source: "server" };
    const wireless = wifiEdges([{ ap_id: "ap", ap_name: "AP", device_id: "phone", device_name: "Phone", source: "manual", read_at: "" }], new Set());
    const hidden = new Map([["server", rack], ["bmc", rack], ["ap", rack], ["phone", rack]]);
    const shown = zoneEdges([controller, ...wireless, {
      type: "mgmt", id: "m:unrelated", source: "server", target: "outside", data: { kind: "iLO", down: false },
    }], hidden, new Map(names).set("bmc", "Controller").set("server", "Host"));
    expect(shown).toMatchObject([
      { source: rack, target: "sw", data: { zoneEnds: ["Controller", "Switch"] } },
      { source: rack, target: "outside", type: "mgmt" },
    ]);
    expect(zoneConnections(shown).get(rack)).toEqual({ links: 1, cables: 1 });
    expect(controller.source).toBe("server");
    expect(controller.data!.zoneEnds).toBeUndefined();
  });

  it("keeps all nine links to a short folded card individually reachable beside a closed zone", () => {
    const ids = Array.from({ length: 9 }, (_, i) => "client" + i);
    const fold = foldEdge({ id: "fold:sw", on: "sw", ids, at: ids[0]!, more: false }, ids.map((id, i) => cable(i, id)));
    const shown = zoneEdges([fold], new Map([["sw", rack]]), names, true);
    const cables = shown.map(({ id, source, target, data }) => ({
      id, source, target, offset: Number(data!.offset), aLabel: "", bLabel: "", midLabel: "", backbone: true, zone: true,
    }));
    const boxes = new Map([[fold.target, { x: 0, y: 0, w: 145, h: 35 }], [rack, { x: 600, y: 0, w: 260, h: 100 }]]);
    const routes = [...routeCables(boxes, cables).values()];
    expect(new Set(routes.map((r) => r.mid.y)).size).toBe(ids.length);
  });

  it.each([true, false])("gives opposite directions separate paths with square routing %s", (square) => {
    // Device IDs on either side of "sw" make buildEdges orient the cables both ways.
    const hidden = new Map([["nas", rack], ["vm", rack]]);
    const links = Array.from({ length: 6 }, (_, i) => cable(i + 1, i % 2 ? "nas" : "vm"));
    const shown = zoneEdges(buildEdges(links), hidden, names, square);
    const cables = shown.map(({ id, source, target, data }) => ({
      id, source, target, offset: Number(data!.offset), aLabel: "", bLabel: "", midLabel: "", backbone: true, zone: true,
    }));
    const boxes = new Map([["sw", { x: 0, y: 0, w: 230, h: 100 }], [rack, { x: 600, y: 0, w: 260, h: 100 }]]);
    const routes = [...routeCables(boxes, cables, square).values()];
    expect(routes).toHaveLength(links.length);
    expect(new Set(routes.map((r) => r.mid.y)).size).toBe(links.length);
    expect(routes.every((r) => !r.bundle)).toBe(true);
  });
});

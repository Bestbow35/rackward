import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { TopoLink } from "./api";
import { buildEdges, cablePorts, midText } from "./edges";
import { CablePorts, look } from "./LinkEdgeView";

const member = (port: string, peer: string): TopoLink => ({
  id: port, source: "lldp", confidence: 100, status: "up", first_seen: "", last_seen: "",
  a: { device_id: "a", interface: port, label: port, bond: "uplink" },
  b: { device_id: "b", interface: peer, label: peer, bond: "bond0" },
});
const aggregate = { device_id: "b", interface: "bond0", label: "bond0", is_bond: true };
const show = (links: TopoLink[]) => renderToStaticMarkup(<CablePorts links={links} />);

describe("bond members on hover, tap and trace", () => {
  it("labels the learned aggregate at its own speed and leaves individual 1G links alone", () => {
    const a = { device_id: "a", interface: "LAG 1", label: "LAG 1", is_bond: true };
    const b = { device_id: "b", interface: "ovs_bond0", label: "ovs_bond0", is_bond: true };
    const learned: TopoLink = { ...member("Port 1", ""), source: "fdb", speed_mbps: 1000 };
    const single = buildEdges([learned])[0]!.data!;
    expect(look(single).color).toBe("#2f7de1");
    expect(midText(single, true)).toBe("1G");
    expect(midText(single, false)).toBe("");
    expect(midText(buildEdges([{ ...learned, a, b }])[0]!.data!, false)).toBe("");
    const group = buildEdges([{ ...learned, a, b, aggregate_only: true, speed_mbps: 2000 }])[0]!.data!;
    expect(look(group).color).toBe("#22b8c4");
    expect(midText(group, false)).toBe("Bond · 2G");
    expect(group.aLabel).toBe("LAG 1");
    expect(group.bLabel).toBe("ovs_bond0");
    expect(show(group.links)).toContain("Port pairing unknown");
  });

  it("lists both aggregate memberships without drawing a pairing or hiding missing data", () => {
    const group: TopoLink = {
      ...member("", ""), source: "fdb", aggregate_only: true, speed_mbps: 2000,
      a: { ...aggregate, bond_members: ["LAN 1", "LAN 2"] },
      b: { device_id: "a", interface: "LAG 2", label: "LAG 2", is_bond: true, bond_members: ["Port 5", "Port 6"] },
    };
    const data = buildEdges([group])[0]!.data!;
    const html = show(data.links);
    expect(html).toContain("Port 5 + Port 6");
    expect(html).toContain("LAN 1 + LAN 2");
    expect(html).not.toContain("Port pairing unknown");
    expect(html).not.toContain("lt-join");
    expect(data.aLabel).toBe("LAG 2");
    expect(data.bLabel).toBe("bond0");
    expect(show([{ ...group, b: { ...group.b, bond_members: ["Port 5"] } }])).toContain("Port pairing unknown");
    expect(show([{ ...group, aggregate_only: false }])).toContain("Port pairing unknown");
  });

  it("keeps the reported crossed wiring, even with one member down", () => {
    const links = [member("p1", "eno2"), { ...member("p2", "eno1"), status: "down" as const }];
    const html = show(links);
    expect(html.match(/lt-join/g)).toHaveLength(2);
    expect(html).toMatch(/p1.*eno2.*lt-row down.*p2.*eno1/);
    expect(html).not.toContain("Port pairing unknown");
  });

  it.each(["lacp", "lldp"] as const)("shows %s members with an aggregate peer once and no invented port pairs", (source) => {
    const links = ["p1", "p2"].map((p) => ({ ...member(p, ""), source, b: aggregate }));
    const [edge, ...rest] = buildEdges(links);
    expect(rest).toHaveLength(0);
    const html = show(edge!.data!.links);
    expect(html.match(/bond0/g)).toHaveLength(1);
    expect(html).toContain("uplink");
    expect(html).toContain("p1");
    expect(html).toContain("p2");
    expect(html).toContain("Port pairing unknown");
    expect(html).not.toContain("lt-join");
  });

  it("only connects a confirmed member when the other is reported on the bond", () => {
    const pair = member("p1", "eno2");
    const other = { ...member("p2", ""), b: aggregate };
    const edges = buildEdges([other, pair]);
    expect(edges).toHaveLength(1);
    const ports = cablePorts(edges[0]!.data!.links);
    expect(ports.pairs).toEqual([pair]);
    expect(ports.a.members).toEqual([{ label: "p2", down: false }]);
    expect(ports.b.members).toEqual([]);
    expect(show([other, pair]).match(/lt-join/g)).toHaveLength(1);
  });

  it("shows candidate ports once until a scan identifies the crossed wiring", () => {
    const trunk = { device_id: "b", interface: "bond0", label: "bond0", ports: ["eno1", "eno2"] };
    const pending = ["p1", "p2"].map((p) => ({ ...member(p, ""), b: trunk }));
    const resolved = [member("p1", "eno2"), member("p2", "eno1")];
    const edges = buildEdges(pending);
    expect(edges).toHaveLength(1);
    expect(edges[0]!.id).toBe(buildEdges(resolved)[0]!.id);
    expect(show(pending).match(/eno1 or eno2/g)).toHaveLength(1);
    expect(show(pending)).not.toContain("lt-join");
    expect(show([pending[0]!])).not.toContain("lt-join");
    expect(show(resolved)).toMatch(/p1.*eno2.*p2.*eno1/);
    expect(show(resolved)).not.toContain("eno1 or eno2");
  });

  it("only pairs bond members identified by LLDP or manual wiring", () => {
    expect(show([{ ...member("p1", "eno1"), source: "manual" }])).toContain("lt-join");
    expect(show([{ ...member("p1", "eno1"), source: "fdb" }])).not.toContain("lt-join");
    expect(show([{ ...member("p1", "eno1"), source: "lacp" }])).not.toContain("lt-join");
  });

  it("does not turn a repeated interface or a bond into individual pairs", () => {
    expect(show([member("p1", "eno1"), member("p2", "eno1")])).not.toContain("lt-join");
    expect(show([{ ...member("p1", ""), b: aggregate }])).not.toContain("lt-join");
  });

  it("groups a reported aggregate even when the peer has no bond metadata", () => {
    const links = ["p1", "p2"].map((p) => ({
      ...member(p, ""), a: { device_id: "a", interface: p, label: p }, b: aggregate,
    }));
    expect(buildEdges(links)).toHaveLength(1);
    expect(show(links)).not.toContain("lt-join");
    expect(buildEdges(links.map((l) => ({ ...l, b: { ...aggregate, is_bond: false } })))).toHaveLength(2);
  });

  it("keeps a member missing its peer with the same bond without inventing its far end", () => {
    const missing = { ...member("p1", ""), b: { device_id: "b", interface: "", label: "" } };
    const pair = member("p2", "eno2");
    const second = { ...member("p3", "eno3"), b: { ...aggregate, interface: "bond1", label: "bond1" } };
    for (const links of [[missing, pair], [pair, missing]]) {
      const edges = buildEdges(links);
      expect(edges).toHaveLength(1);
      expect(edges[0]!.data!.links[0]!.b).toEqual({ device_id: "b", interface: "", label: "" });
      expect(cablePorts(edges[0]!.data!.links).pairs).toEqual([pair]);
    }
    // Two distinct peers leave no safe group for the third member.
    expect(buildEdges([pair, missing, second])).toHaveLength(3);
  });
});

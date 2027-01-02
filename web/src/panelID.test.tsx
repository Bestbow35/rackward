import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { JackPort, Rack, RackItem } from "./api";
import { jackPatch, TraceView } from "./FloorsPage";
import { buildWires, itemName, portName } from "./RackCables";
import { RunCard, type RunNames } from "./RackRoute";
import { nextPanelID, panelName, runOf } from "./rackView";

const a: RackItem = { id: 1, rack_id: 1, position: 3, height: 1, kind: "patch", ports: 24, label: "Panel", panel_id: "A" };
const b: RackItem = { ...a, id: 2, position: 2, panel_id: "B" };
const sw: RackItem = { id: 3, rack_id: 1, position: 1, height: 1, kind: "switch", label: "Switch" };
const rack: Rack = { id: 1, name: "R1", width: 19, units: 6, items: [a, b, sw] };

describe("patch panel IDs", () => {
  it("suggests the first unused ID in this rack, independent of placement", () => {
    expect(nextPanelID([sw, { ...a, panel_id: undefined }])).toBe("A");
    expect(nextPanelID([a])).toBe("B");
    expect(nextPanelID([b, sw, a])).toBe("C");
    expect(nextPanelID([b, sw])).toBe("A");
    const full = [..."ABCDEFGHIJKLMNOPQRSTUVWXYZ"].map((panel_id, id) => ({ ...a, panel_id, id }));
    expect(nextPanelID(full)).toBe("AA");
    expect(nextPanelID([...full, { ...a, panel_id: "AA" }])).toBe("AB");
  });

  it("keeps the name separate and leaves unmarked ports and switch interfaces alone", () => {
    expect(itemName(a, new Map())).toBe("A · Panel");
    expect(panelName(a, "A")).toBe("A");
    expect(panelName({ ...a, panel_id: undefined }, "Panel")).toBe("Panel");
    expect(portName("24", "B")).toBe("port B24");
    expect(portName("r24", "AA")).toBe("back of port AA24");
    expect(portName("r24")).toBe("back of port 24");
    expect(portName("p7")).toBe("port 7");
    expect(portName("eth0")).toBe("eth0");
  });

  it("traces both sides of two panels by raw key and prints the matching ID at each step", () => {
    const wires = buildWires({
      racks: [rack], links: [], byId: new Map(), live: new Map(), showFound: false,
      cables: [
        { id: 1, a_item: sw.id, a_port: "p1", b_item: a.id, b_port: "7", color: "blue" },
        { id: 2, a_item: a.id, a_port: "r7", b_item: b.id, b_port: "r7", color: "red" },
        { id: 3, a_item: b.id, a_port: "7", exit: "Office", color: "blue" },
      ],
    });
    expect(wires[0]?.title).toContain("Switch port 1 → A · Panel port A7");
    expect(wires[1]?.about).toContain("A · Panel back of port A7 → B · Panel back of port B7");
    expect(wires[2]?.title).toContain("B · Panel port B7");
    const panels = new Set([a.id, b.id]);
    const run = runOf(wires, wires[0]!, panels);
    expect(run.stops.slice(1, 3)).toEqual([{ item: a.id, in: "7", out: "r7" }, { item: b.id, in: "r7", out: "7" }]);
    const items = new Map(rack.items.map((item) => [item.id, item]));
    const names: RunNames = {
      name: (id) => itemName(items.get(id), new Map()), port: (id, key) => portName(key, items.get(id)?.panel_id),
      panelID: (id) => items.get(id)?.panel_id ?? "", where: () => rack.name, device: () => undefined, links: [], byId: new Map(),
    };
    const html = renderToStaticMarkup(<RunCard run={run} names={names} panels={panels} more={0} />);
    expect(html).toContain("in at the front of port A7, out at the back");
    expect(html).toContain("in at the back of port B7, out at the front");
  });
});

describe("wall jack references", () => {
  const jack: JackPort = { port: 1, rack_item: a.id, rack_port: "r24", cable_id: 8, label: "Office" };
  function ref(jp: JackPort, racks = [rack]) {
    const items = racks.flatMap((r) => r.items);
    return jackPatch(jp, new Map(racks.map((r) => [r.id, r])), new Map(items.map((item) => [item.id, item])));
  }

  it("uses each socket's own panel and rack, including after a rename", () => {
    const other = { ...rack, id: 2, name: "R2", items: [{ ...a, id: 4, rack_id: 2 }] };
    const ports = [jack, { ...jack, port: 2, rack_item: b.id, rack_port: "24" }, { ...jack, port: 3, rack_item: 4 }, { port: 4 }];
    expect(ports.map((jp) => ref(jp, [rack, other]))).toEqual(["R1-A24", "R1-B24", "R2-A24", ""]);
    expect(ref(jack, [{ ...rack, name: "North", items: [{ ...a, panel_id: "AA" }] }])).toBe("North-AA24");
  });

  it("links a trace to the panel that needs a patch cord", () => {
    const html = renderToStaticMarkup(<TraceView trace={{
      jack_id: 8, jack: "Desk", port: 1, floor: "Office",
      hops: [{ kind: "panel", rack_id: rack.id, item_id: b.id, port: "24", text: "Studio (R1, U2) port B24 (front)" }],
      problem: "nothing is plugged into Studio's front port B24",
    }} />);
    expect(html).toContain('href="#/racks?item=2"');
    expect(html).toContain("Studio (R1, U2) port B24 (front)");
    expect(html).toContain("front port B24");
  });

  it("shows a bare port number only when one unmarked panel in that rack can own it", () => {
    const plain = { ...a, panel_id: undefined };
    expect(ref(jack, [{ ...rack, items: [plain, b, sw] }])).toBe("R1-24");
    expect(ref(jack, [{ ...rack, items: [plain, { ...b, panel_id: undefined }] }])).toBe("");
  });

  it("does not infer a panel from a switch, a missing item or a malformed port", () => {
    expect(ref({ port: 1, device_id: "sw", iface: "p7" })).toBe("");
    expect(ref({ ...jack, rack_item: sw.id, rack_port: "7" })).toBe("");
    expect(ref({ ...jack, rack_item: 99 })).toBe("");
    for (const rack_port of ["", "r0", "p7", "A24", "r7x", "r25"]) expect(ref({ ...jack, rack_port })).toBe("");
  });
});

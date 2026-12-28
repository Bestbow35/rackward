import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceDetail, DeviceDTO, TopoNode } from "./api";
import { cableChoices, isRenamed, RenameForm } from "./ManualTools";

const device = (x: Partial<DeviceDetail>) => ({ id: "dev_1", name: "ups", source: "nut", manual_fields: [], ...x }) as unknown as DeviceDetail;
const form = (d: DeviceDetail) => renderToStaticMarkup(<RenameForm d={d} onClose={() => {}} onDone={() => {}} />);

describe("renaming a device (decision 0142)", () => {
  it("knows which names are the user's", () => {
    expect(isRenamed(device({}))).toBe(false);
    expect(isRenamed(device({ manual_fields: ["name"] }))).toBe(true);
    expect(isRenamed(device({ source: "manual", manual_fields: ["name", "kind"] }))).toBe(false); // added by hand: all of it is the user's
  });
  it("offers the source's name only when there is one to go back to", () => {
    expect(form(device({}))).not.toContain("Use the source");
    const renamed = form(device({ name: "Rack UPS", reported_name: "ups", manual_fields: ["name"] }));
    expect(renamed).toContain("Use the source");
    expect(renamed).toContain("“ups”");
    expect(form(device({ name: "Printer", manual_fields: ["name"] }))).toContain("gives it no name");
  });
});

const mapNode = (id: string, name: string) => ({ id, name, kind: "switch" }) as TopoNode;
const listed = (id: string, name: string, x: Partial<DeviceDTO> = {}) => ({ id, name, kind: "client", present: true, ...x }) as DeviceDTO;

describe("what a cable can go to", () => {
  const nodes = [mapNode("b", "sw-10"), mapNode("a", "sw-2")];
  it("includes devices that aren't on the map, because no cable to them is known", () => {
    const all = [listed("a", "sw-2"), listed("b", "sw-10"), listed("tv", "tv"), listed("pc", "pc"), listed("vm", "web", { guest_kind: "vm" }), listed("old", "old", { present: false })];
    const c = cableChoices(nodes, all);
    expect(c.onMap.map((d) => d.id)).toEqual(["a", "b"]);
    expect(c.others.map((d) => d.id)).toEqual(["pc", "tv"]);
  });
  it("leaves out the other end, and works before the list is there", () => {
    expect(cableChoices(nodes, [listed("tv", "tv")], "tv").others).toEqual([]);
    expect(cableChoices(nodes, [], "a").onMap.map((d) => d.id)).toEqual(["b"]);
    // Several, as for a cable out of the racks: what is mounted in one isn't offered under either heading.
    const c = cableChoices(nodes, [listed("a", "sw-2"), listed("tv", "tv")], new Set(["a"]));
    expect([c.onMap, c.others].map((l) => l.map((d) => d.id))).toEqual([["b"], ["tv"]]);
  });
});

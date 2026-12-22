import { describe, expect, it } from "vitest";
import type { TopoLink } from "./api";
import { buildEdges, midText } from "./edges";

const link = (id: string, port: string, status: "up" | "down", x: Partial<TopoLink> = {}) =>
  ({ id, a: { device_id: "sw", interface: port, label: port, bond: "bond0" }, b: { device_id: "nas", interface: "", label: "" }, status, source: "lacp", speed_mbps: 10000, ...x }) as TopoLink;

describe("a bond", () => {
  it("says how many of its cables are down", () => {
    const [e, ...more] = buildEdges([link("1", "Port 1", "up"), link("2", "Port 2", "down")]);
    expect(more).toEqual([]);
    expect(e!.data).toMatchObject({ partial: true, downs: 1, down: false });
    expect(midText(e!.data!, false)).toBe("1 of 2 down");
    expect(midText(buildEdges([link("1", "Port 1", "up"), link("2", "Port 2", "up")])[0]!.data!, false)).toBe("×2 · 20G");
  });
  it("has no data only when none of its cables is reported", () => {
    const no_data = { since: "2026-12-01T14:05:00Z", source: "unifi" };
    expect(buildEdges([link("1", "Port 1", "up", { no_data }), link("2", "Port 2", "up", { no_data })])[0]!.data!.noData).toEqual(no_data);
    expect(buildEdges([link("1", "Port 1", "up", { no_data }), link("2", "Port 2", "up")])[0]!.data!.noData).toBeUndefined();
  });
});

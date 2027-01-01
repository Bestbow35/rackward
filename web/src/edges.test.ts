import { describe, expect, it } from "vitest";
import type { TopoLink } from "./api";
import { buildEdges, midText, portText, usbEdges } from "./edges";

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

describe("cables heard on a trunk", () => {
  const trunk = { device_id: "sw", interface: "4GNS-0", label: "4GNS-0", ports: ["port25", "port26"] };
  const cable = (id: string, port: string) => link(id, "", "up", { a: trunk, b: { device_id: "sw2", interface: port, label: port, bond: "4GFS-0" }, source: "lldp" });
  it("name the ports they can be in, not the trunk", () => {
    expect(portText(trunk)).toBe("port25 or port26");
    expect(buildEdges([cable("1", "port25"), cable("2", "port26")])[0]!.data!.aLabel).toBe("port25, port26");
    expect(buildEdges([cable("1", "port25")])[0]!.data!.aLabel).toBe("port25 or port26");
  });
  it("name the trunk when it has many", () => {
    const big = { ...trunk, ports: ["1", "2", "3", "4"] };
    expect(portText(big)).toBe("4GNS-0");
    expect(portText({ device_id: "sw", interface: "port1", label: "port1 (uplink)" })).toBe("port1 (uplink)");
    expect(portText({ device_id: "sw", interface: "", label: "" })).toBe("");
  });
});

describe("USB", () => {
  it("joins a device to its machine, and can't be selected", () => {
    const usb = { device_id: "prn", device_name: "printer-01", host_id: "pi", host_name: "pi-01", type: "usb" as const };
    expect(usbEdges([usb])).toEqual([{ id: "u:prn", type: "usb", source: "pi", target: "prn", selectable: false, data: {} }]);
  });
});

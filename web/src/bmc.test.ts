import { describe, expect, it } from "vitest";
import { maybeBmc } from "./bmc";

describe("maybeBmc", () => {
  it("asks about a server maker's unknown device, never about its network gear", () => {
    expect(maybeBmc({ kind: "other", vendor: "Hewlett Packard Enterprise" })).toBe(true);
    expect(maybeBmc({ kind: "client", vendor: "Cisco Systems, Inc." })).toBe(true); // a CIMC in a router's leases
    expect(maybeBmc({ kind: "switch", vendor: "Cisco", model: "C9200L-24P-4G" })).toBe(false);
    expect(maybeBmc({ kind: "ap", vendor: "Cisco", model: "C9120AXI-E" })).toBe(false);
    expect(maybeBmc({ kind: "other", vendor: "Cisco", model: "C9800-L-F-K9" })).toBe(false);
    expect(maybeBmc({ kind: "client", vendor: "Cisco", model: "IP Phone 8841" })).toBe(false);
    expect(maybeBmc({ kind: "switch", vendor: "MikroTik" })).toBe(false);
  });
});

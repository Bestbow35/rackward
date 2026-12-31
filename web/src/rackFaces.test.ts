import { describe, expect, it } from "vitest";
import type { Ports } from "./api";
import { awaitingFace, rackReadings } from "./rackFaces";

const net = { device_id: "switch" };
const ports: Ports = { device_id: "switch", name: "Demo", kind: "switch", ports: [], faceplate: null, unattached: [] };
const ready = {
  nodesReady: true, results: new Map<string, Ports | null>(),
  gearPending: false, netBoxPending: false, models: new Map<string, unknown>(),
};

describe("drawing a rack during the first read", () => {
  it("shows passive hardware immediately, even while the topology is loading", () => {
    expect(awaitingFace({}, 0, { ...ready, nodesReady: false, gearPending: true, netBoxPending: true })).toBe(false);
  });

  it("waits for the requested catalogue, independently of other models", () => {
    const gear = { gear: "switch-model" };
    expect(awaitingFace(gear, 0, { ...ready, gearPending: true })).toBe(true);
    expect(awaitingFace(gear, 0, { ...ready, netBoxPending: true })).toBe(false);
  });

  it("uses a NetBox model as soon as it arrives, even if a different one is still loading", () => {
    const data = { ...ready, netBoxPending: true, models: new Map([["nb/switch", {}]]) };
    expect(awaitingFace({ gear: "nb/switch" }, 0, data)).toBe(false);
    expect(awaitingFace({ gear: "nb/other" }, 0, data)).toBe(true);
    expect(awaitingFace({ gear: "nb/other" }, 0, ready)).toBe(false);
  });

  it("distinguishes a pending topology, a device without ports and an unsuccessful read", () => {
    expect(awaitingFace(net, 0, { ...ready, nodesReady: false })).toBe(true);
    expect(awaitingFace(net, 0, ready)).toBe(false);
    expect(awaitingFace(net, 16, ready)).toBe(true);
    expect(awaitingFace(net, 16, { ...ready, results: new Map([["switch", null]]) })).toBe(false);
  });

  it("draws a switch without waiting for a slow peer", () => {
    const results = rackReadings(["switch", "slow"], ready.results, new Map([["switch", ports]]));
    expect(awaitingFace(net, 16, { ...ready, results })).toBe(false);
    expect(awaitingFace({ device_id: "slow" }, 16, { ...ready, results })).toBe(true);
  });

  it("preserves confirmed faces during a scan and releases unmounted devices", () => {
    const old = new Map([["switch", ports], ["gone", ports]]);
    const now = rackReadings(["switch", "new"], old, new Map([["new", null]]));
    expect(now).toEqual(new Map([["switch", ports], ["new", null]]));
    expect(rackReadings(["switch"], now, new Map([["switch", null]]))).toEqual(new Map([["switch", null]]));
    expect(old.get("gone")).toBe(ports);
  });
});

import { describe, expect, it } from "vitest";
import type { DeviceDetail } from "./api";
import { buildHardwareModel } from "./HardwareCutaway";

function baseDevice(overrides: Partial<DeviceDetail> = {}): DeviceDetail {
  return {
    id: "dev-1",
    name: "node-1",
    kind: "server",
    status: "up",
    present: true,
    source: "proxmox",
    sources: ["proxmox"],
    manual_fields: [],
    first_seen: "2026-01-01T00:00:00Z",
    last_seen: "2026-01-01T00:00:00Z",
    wireless: [],
    interfaces: [],
    addresses: [],
    links: [],
    guests: [],
    events: [],
    services: [],
    health: [],
    ...overrides,
  };
}

describe("buildHardwareModel", () => {
  it("returns null for virtual guests", () => {
    const d = baseDevice({ guest_kind: "vm", vendor: "Lenovo", os: "Ubuntu" });
    expect(buildHardwareModel(d)).toBeNull();
  });

  it("returns null when a device has no hardware signals", () => {
    expect(buildHardwareModel(baseDevice())).toBeNull();
  });

  it("selects vendor-specific accents and falls back to theme token", () => {
    expect(buildHardwareModel(baseDevice({ vendor: "Lenovo", model: "ThinkStation P920" }))?.vendorAccent).toBe("#e11d48");
    expect(buildHardwareModel(baseDevice({ vendor: "Dell Inc.", model: "PowerEdge R740" }))?.vendorAccent).toBe("#007db8");
    expect(buildHardwareModel(baseDevice({ vendor: "HPE", model: "ProLiant DL380" }))?.vendorAccent).toBe("#01a982");
    expect(buildHardwareModel(baseDevice({ vendor: "Custom", model: "Homelab Box" }))?.vendorAccent).toBe("var(--accent)");
  });

  it("prioritizes physical up NICs by speed and maps storage, power, BMC, and guests", () => {
    const d = baseDevice({
      vendor: "Lenovo",
      model: "ThinkStation P700",
      os: "Ubuntu",
      os_version: "24.04",
      bmc: { device_id: "bmc-1", name: "iLO", mgmt_ip: "192.0.2.10", status: "up" },
      interfaces: [
        { name: "lo", display: "lo", oper_up: true, source: "k8s" },
        { name: "eth0", display: "eth0", oper_up: true, speed_mbps: 1000, source: "snmp" },
        { name: "ib0", display: "ib0", oper_up: true, speed_mbps: 40000, source: "snmp" },
        { name: "eth1", display: "eth1", oper_up: false, speed_mbps: 10000, source: "snmp" },
      ],
      health: [
        {
          device_id: "dev-1",
          device_name: "node-1",
          kind: "disk",
          name: "nvme0n1",
          status: "ok",
          summary: "NVMe healthy",
          reasons: [],
          used_pct: 64,
          temp_c: 41,
          source: "smart",
          since: "2026-01-01T00:00:00Z",
          read_at: "2026-01-01T00:00:00Z",
        },
        {
          device_id: "dev-1",
          device_name: "node-1",
          kind: "psu",
          name: "PSU 1",
          status: "warning",
          summary: "Redundancy lost",
          reasons: ["PSU 2 unplugged"],
          source: "redfish",
          since: "2026-01-01T00:00:00Z",
          read_at: "2026-01-01T00:00:00Z",
        },
      ],
      guests: [
        baseDevice({ id: "g1", name: "app-a", guest_kind: "app", status: "up", present: true }),
        baseDevice({ id: "g2", name: "app-b", guest_kind: "app", status: "down", present: true }),
      ],
    });

    const m = buildHardwareModel(d);
    expect(m).not.toBeNull();
    expect(m!.system).toHaveLength(2);
    expect(m!.nics.map((n) => n.title)).toEqual(["ib0", "eth0", "eth1"]);
    expect(m!.storage).toHaveLength(1);
    expect(m!.storage[0]?.badge).toBe("64% · 41°C");
    expect(m!.power).toHaveLength(2);
    expect(m!.power[0]?.tone).toBe("warn");
    expect(m!.power[1]?.badge).toBe("1/2");
  });
});

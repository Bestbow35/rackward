import { describe, expect, it } from "vitest";
import type { IPAMReport, IPDeviceRef, IPRow, SubnetDTO } from "./api";
import { allRows, isByHand, isFound, isPlanned, keeps, macOK, missing, noteOn, parseIP, rowAt, search, startAt, startNew, subnetAt } from "./ipRows";

const dev = (id: string, x: Partial<IPDeviceRef> = {}): IPDeviceRef => ({ id, name: id, kind: "server", present: true, last_seen: "", ...x });
const row = (ip: string, x: Partial<IPRow> = {}): IPRow => ({ ip, use: "static", active: true, devices: [], sources: ["unifi"], ...x });
const subnet = (cidr: string, x: Partial<SubnetDTO> = {}): SubnetDTO => ({
  cidr, role: "lan", sources: [], size: 254, used: 0, counts: { gateway: 0, reserved: 0, dynamic: 0, pool: 0, static: 0 }, ips: [], free: [], free_all: 0, scanned: true, ...x,
});
const rep = {
  subnets: [
    subnet("203.0.113.0/24", { role: "wan" }),
    subnet("10.0.0.0/16", {
      name: "LAN",
      next_free: "10.0.0.6",
      pools: [{ start: "10.0.1.10", end: "10.0.1.200", count: 191 }],
      ips: [
        row("10.0.0.2", { devices: [dev("sw-core-01", { interface: "vlan1" })] }),
        row("10.0.0.5", { active: false, sources: [], use: "planned", record: { id: 7, name: "nas-02", status: "planned", description: "Replaces nas-01", contact: "Facilities" } }),
        row("10.0.0.9", { active: false, use: "dynamic", lease: { hostname: "old-phone", expired: true, source: "kea" } }),
        row("10.0.1.50", { use: "dynamic", devices: [dev("tv", { from_lease: true })] }),
        row("10.0.0.7", { sources: ["manual"], devices: [dev("printer")] }),
      ],
    }),
    subnet("10.0.8.0/24", { name: "IoT", vlan: 8 }),
    subnet("fd00:0:0:1::/64", { ipv6: true }),
  ],
  outside: [row("192.0.2.4", { sources: [], record: { id: 9, name: "vpn-peer", status: "in_use" } })],
} as unknown as IPAMReport;
const lan = rep.subnets[1]!;

describe("the list of every address", () => {
  const rows = allRows(rep);
  it("has one row per address, without expired leases of nobody", () => {
    expect(rows.map((r) => r.ip)).toEqual(["10.0.0.2", "10.0.0.5", "10.0.1.50", "10.0.0.7", "192.0.2.4"]);
    expect(rows[0]!.subnet?.name).toBe("LAN");
    expect(rows[4]!.subnet).toBeUndefined();
  });
  it("tells what was found from what was typed in", () => {
    expect(rows.filter(isFound).map((r) => r.ip)).toEqual(["10.0.0.2", "10.0.1.50"]);
    expect(rows.filter(isByHand).map((r) => r.ip)).toEqual(["10.0.0.5", "10.0.0.7", "192.0.2.4"]);
    expect(rows.filter(isPlanned).map((r) => r.ip)).toEqual(["10.0.0.5"]);
    expect(rows.filter(keeps.all)).toHaveLength(5);
  });
  it("is searched by what is written down too", () => {
    const found = (q: string, cidr?: string) => search(rows, q, cidr).map((r) => r.ip);
    expect(found("replaces")).toEqual(["10.0.0.5"]);
    expect(found("FACILITIES nas")).toEqual(["10.0.0.5"]);
    expect(found("vlan1")).toEqual(["10.0.0.2"]);
    expect(found("lan sw-")).toEqual(["10.0.0.2"]);
    expect(found("", "-")).toEqual(["192.0.2.4"]);
    expect(found("", "10.0.0.0/16")).toHaveLength(4);
  });
});

describe("addresses", () => {
  it("are read like the server reads them", () => {
    expect(parseIP(" 10.0.0.1 ")).toEqual({ bits: 32, n: 0x0a000001n });
    expect(parseIP("FD00::1")).toEqual(parseIP("fd00:0:0:0:0:0:0:1"));
    expect(parseIP("::")).toEqual({ bits: 128, n: 0n });
    expect(parseIP("::ffff:10.0.0.1")?.n).toBe(0xffff0a000001n);
    for (const bad of ["", "10.0.0", "10.0.0.256", "10.0.0.01", "10.0.0.1.2", "10.0.0.", "nas", "fd00:::1", "fd00::1::2", "1:2:3:4:5:6:7", "1:2:3:4:5:6:7:8::", "fd00::12345", "fd00::1%eth0", ":1", "::10.0.0"])
      expect(parseIP(bad), bad).toBeNull();
  });
  it("belong to the smallest subnet", () => {
    expect(subnetAt(rep, "10.0.8.20")?.name).toBe("IoT");
    expect(subnetAt(rep, "10.0.9.20")?.name).toBe("LAN");
    expect(subnetAt(rep, "fd00:0:0:1::20")?.cidr).toBe("fd00:0:0:1::/64");
    expect(subnetAt(rep, "fd00:0:0:2::20")).toBeUndefined();
    expect(subnetAt(rep, "10.1.0.1")).toBeUndefined();
    expect(rowAt(rep, "192.0.2.4")?.record?.name).toBe("vpn-peer");
  });
});

describe("the form", () => {
  it("starts a new address at the next free one", () => {
    expect(startNew(rep)).toMatchObject({ cidr: "10.0.0.0/16", input: { ip: "10.0.0.6", status: "in_use" } });
    expect(startNew(rep, "10.0.8.0/24")).toMatchObject({ cidr: "10.0.8.0/24", input: { ip: "" } });
    expect(startNew({ ...rep, subnets: [] })).toMatchObject({ cidr: "", input: { ip: "" } });
  });
  it("fills in the device only where the address stays with it", () => {
    const at = (ip: string) => startAt(allRows(rep).find((r) => r.ip === ip)!);
    expect(at("10.0.0.2")).toMatchObject({ found: true, input: { device_id: "sw-core-01", interface: "vlan1", name: "" } });
    expect(at("10.0.1.50")).toMatchObject({ found: true, input: { device_id: "" } });
    expect(at("10.0.0.5")).toMatchObject({ id: 7, input: { ip: "10.0.0.5", name: "nas-02", status: "planned", contact: "Facilities", mac: "" } });
    expect(startAt({ ...row("10.0.0.3", { devices: [dev("a"), dev("b")] }), subnet: lan }).input.device_id).toBe("");
  });
  it("says what is known about the address", () => {
    const kind = (ip: string, self?: number, device?: string) => noteOn(rep, ip, self, device).kind;
    expect(["", "10.0.0", "10.0.0.6", "10.0.0.8", "10.0.1.20", "10.9.0.1", "10.0.0.5", "10.0.1.50", "10.0.0.2"].map((ip) => kind(ip))).toEqual([
      "empty", "invalid", "next", "none", "pool", "unknown", "recorded", "handed-out", "used",
    ]);
    expect(kind("10.0.0.5", 7)).toBe("none");
    expect(kind("10.0.0.2", 0, "sw-core-01")).toBe("none");
    expect(kind("10.0.0.9")).toBe("none"); // the lease ran out: free again
    // A record of a shared address, without a device, is about both of them; with one, another device there is news.
    const shared = { ...rep, subnets: [subnet("10.0.0.0/16", { ips: [row("10.0.0.3", { devices: [dev("a"), dev("b")], record: { id: 3, status: "in_use", description: "VRRP" } })] })] };
    expect([noteOn(shared, "10.0.0.3", 3).kind, noteOn(shared, "10.0.0.3", 3, "c").kind, noteOn(shared, "10.0.0.3", 3, "b").kind]).toEqual(["none", "used", "none"]);
  });
  it("saves once there is something to save", () => {
    const f = startNew(rep).input;
    expect(missing(f)).toBe("name");
    expect(missing({ ...f, description: "Heating" })).toBe("");
    expect(missing({ ...f, device_id: "dev_1" })).toBe("");
    expect(missing({ ...f, name: "x", ip: "10.0.0" })).toBe("address");
    expect(missing({ ...f, name: "x", mac: "02:00:00" })).toBe("mac");
    expect(["", "02:00:00:00:00:01", "2:0:0:0:0:1", "02-00-00-00-00-01", "0200.0000.0001", "020000000001"].filter((m) => !macOK(m))).toEqual([]);
    expect(["02:00:00:00:00", "02:00:00:00:00:0g", "nas-01"].filter(macOK)).toEqual([]);
  });
});

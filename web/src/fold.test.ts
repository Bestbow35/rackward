import { describe, expect, it } from "vitest";
import type { TopoLink, TopoNode, Topology } from "./api";
import { foldEdge, midText } from "./edges";
import { foldClients, folded } from "./fold";

const node = (id: string, kind = "client", x: Partial<TopoNode> = {}) => ({ id, kind, name: id, status: "up", present: true, position: null, ...x }) as TopoNode;
const link = (a: string, pa: string, b: string, x: Partial<TopoLink> = {}) =>
  ({ id: `${a}-${b}`, a: { device_id: a, interface: pa, label: pa }, b: { device_id: b, interface: "", label: "" }, status: "up", source: "fdb", speed_mbps: 1000, ...x }) as TopoLink;
/** A switch with n clients: c1 on Port 1, c2 on Port 2… */
const lab = (n: number, more: TopoNode[] = [], links: TopoLink[] = [], x: (i: number) => Partial<TopoNode> = () => ({})) => {
  const ids = Array.from({ length: n }, (_, i) => i + 1);
  return { nodes: [node("sw", "switch"), ...ids.map((i) => node(`c${i}`, "client", x(i))), ...more], links: [...ids.map((i) => link("sw", `Port ${i}`, `c${i}`)), ...links], wireless: [], wifi_more: 0, last_cycle: null, wifi_groups: [] } as Topology;
};

describe("foldClients", () => {
  it("folds more than eight clients of one device, by port", () => {
    expect(foldClients(lab(8), new Set())).toEqual([]);
    const [f, ...rest] = foldClients(lab(10), new Set());
    expect(rest).toEqual([]);
    expect(f).toMatchObject({ id: "fold:sw", on: "sw", more: false });
    expect(f!.ids).toEqual(["c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10"]);
  });
  it("leaves out what has a problem, two cables, a controller or Wi-Fi", () => {
    const t = lab(12, [node("sw2", "switch")], [link("sw2", "Port 1", "c2")], (i) => (i === 3 ? { bmc_of: { name: "pve" } } : i === 4 ? { wifi_only: true } : {}) as Partial<TopoNode>);
    const [f] = foldClients(t, new Set(["c1"]));
    expect(f!.ids).toEqual(["c5", "c6", "c7", "c8", "c9", "c10", "c11", "c12"]);
    expect(f!.more).toBe(true);
  });
  it("leaves out a client on either end of a USB connection", () => {
    const usb = (device_id: string, host_id: string) => ({ device_id, host_id, device_name: device_id, host_name: host_id, type: "usb" as const });
    const t = { ...lab(12), attached: [usb("c2", "sw"), usb("prn", "c3")] };
    expect(foldClients(t, new Set())[0]!.ids).toEqual(["c1", "c4", "c5", "c6", "c7", "c8", "c9", "c10", "c11", "c12"]);
  });
  it("stands where one of its clients was", () => {
    const t = lab(9, [], [], (i) => (i === 4 ? { position: { x: 5, y: 6 } } : {}));
    const fs = foldClients(t, new Set());
    expect(fs[0]!.at).toBe("c4");
    const d = folded(t, fs);
    expect(d.nodes.map((n) => n.id)).toEqual(["sw", "fold:sw"]);
    expect(d.nodes[1]).toMatchObject({ name: "9 clients", position: { x: 5, y: 6 } });
    expect(d.joins).toEqual([{ a: { device_id: "sw" }, b: { device_id: "fold:sw" } }]);
  });
});

describe("cables", () => {
  it("draws a fold's cables as one, from the device they are plugged into", () => {
    const t = lab(9);
    const e = foldEdge(foldClients(t, new Set())[0]!, t.links);
    expect(e).toMatchObject({ id: "e:fold:sw", source: "sw", target: "fold:sw" });
    expect(e.data!.links).toHaveLength(9);
    expect(midText(e.data!, true)).toBe("");
  });
});

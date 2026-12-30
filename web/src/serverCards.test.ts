import { describe, expect, it } from "vitest";

import type { Ports, TopoLink, TopoNode, Topology } from "./api";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import type { CardDetails } from "./cardDetails";
import { JACK_Y, jackLayout, serverCards, serverPlug } from "./serverCards";

const node = (id: string, fields: Partial<TopoNode> = {}) =>
  ({ id, name: id, kind: "other", present: true, status: "up", ...fields }) as TopoNode;
const host = node("host", { kind: "server", bmc: { device_id: "ctl", name: "ctl", status: "up" } });
const ctl = node("ctl", { bmc_of: { device_id: "host", name: "host", vendor: "HPE" } });
const sw = node("sw", { name: "switch", kind: "switch" });
const details = new Map<string, CardDetails>([["host", { host: { guests: [] }, services: [], pools: [], stopped: [] }]]);
const topo = (nodes: TopoNode[], links: TopoLink[] = []): Topology =>
  ({ nodes, links, wireless: [], wifi_groups: [], wifi_more: 0, last_cycle: null });
const end = (device_id: string, name: string) => ({ device_id, interface: name, label: name });
const link = (id: string, a: TopoLink["a"], b: TopoLink["b"], fields: Partial<TopoLink> = {}) =>
  ({ id, a, b, status: "up", source: "lldp", ...fields }) as TopoLink;

describe("serverCards", () => {
  it("keeps a controller separate when the host belongs to another zone", () => {
    const t = topo([host, ctl]);
    t.zones = [{ id: "rack", name: "Rack", color: "teal", x: 0, y: 0, w: 400, h: 250,
      members: ["host"], locked: false }];
    expect(serverCards(t, details, true).owner.size).toBe(0);
    t.zones[0]!.members.push("ctl");
    expect(serverCards(t, details, true).owner.get("ctl")).toBe("host");
  });

  it("only projects servers with host details", () => {
    expect(serverCards(null, details, true).panels.size).toBe(0);
    expect(serverCards(topo([host, ctl]), new Map(), true).owner.size).toBe(0);
    expect(serverCards(topo([{ ...host, kind: "nas" }, ctl]), details, true).panels.size).toBe(0);
    expect(serverCards(topo([host]), details, true).panels.get(host.id)).toEqual({ jacks: [] });
  });

  it("keeps every physical cable ID, orders the host ports numerically and puts management last", () => {
    const t = topo([host, sw, ctl], [
      link("a", end("sw", "Port 1"), end("ctl", "eth0")),
      link("b", end("host", "eno10"), end("sw", "Port 2"), { status: "down", speed_mbps: 1000 }),
      link("c", end("sw", "Port 3"), end("host", "eno2"), { speed_mbps: 10000 }),
      link("d", { ...end("host", ""), label: "unknown" }, end("sw", "Port 4")),
    ]);
    const before = structuredClone(t);
    const { owner, panels } = serverCards(t, details, true);
    expect([...owner]).toEqual([["ctl", "host"]]);
    expect(panels.get("host")).toEqual({
      controller: ctl,
      jacks: [
        { id: "c", management: false, label: "eno2", title: "eno2 → switch · Port 3", color: speedColor(10000) },
        { id: "b", management: false, label: "eno10", title: "eno10 → switch · Port 2", color: "var(--down)" },
        { id: "a", management: true, label: "iLO", title: "iLO · eth0 → switch · Port 1", color: UNKNOWN_SPEED },
      ],
    });
    const hidden = serverCards(t, details, false);
    expect(hidden.owner).toEqual(owner);
    expect(hidden.panels.get("host")).toEqual({ controller: ctl, jacks: [] });
    expect(t).toEqual(before);
  });

  it("uses the controller kind and supports multiple hosts on one map", () => {
    const second = node("other", { kind: "server", bmc: { device_id: "drac", name: "drac", status: "down" } });
    const drac = node("drac", { bmc_of: { device_id: "other", name: "other", vendor: "Dell" }, status: "down" });
    const t = topo([host, ctl, second, drac, sw], [link("mgmt", end("drac", "NIC"), end("sw", "Port 4"))]);
    const both = new Map(details).set("other", details.get("host")!);
    const { panels, owner } = serverCards(t, both, true);
    expect(owner).toEqual(new Map([["ctl", "host"], ["drac", "other"]]));
    expect(panels.get("other")?.jacks[0]?.label).toBe("iDRAC");
    expect(panels.get("host")?.jacks).toEqual([]);
  });

  it("keeps missing, ambiguous and wireless controllers separate", () => {
    const wireless = topo([host, ctl]);
    wireless.wireless.push({ device_id: "ctl", ap_id: "ap" } as Topology["wireless"][number]);
    for (const t of [
      topo([host, { ...ctl, bmc_of: undefined }]),
      topo([host, { ...ctl, bmc_of: { device_id: "other", name: "other" } }]),
      topo([host, ctl, node("another", { bmc: host.bmc })]),
      topo([host, ctl, node("another", { bmc_of: ctl.bmc_of })]),
      topo([host, { ...ctl, wifi_only: true }]),
      wireless,
      topo([host, ctl], [link("direct", end("ctl", "mgmt"), end("host", "eno1"))]),
      topo([host, ctl], [link("loop", end("ctl", "a"), end("ctl", "b"))]),
    ]) {
      const { panels, owner } = serverCards(t, details, true);
      expect(owner.size).toBe(0);
      expect(panels.get("host")?.controller).toBeUndefined();
    }
  });
});

describe("server cable geometry", () => {
  const panel = (count: number) => ({
    jacks: Array.from({ length: count }, (_, i) => ({ id: String(i), label: `nic${i}`, title: "", color: UNKNOWN_SPEED })),
  });

  it("uses the same centers at different card sizes and a distinct margin lane for each jack", () => {
    expect(jackLayout(panel(1).jacks, 320)[0]?.x).toBe(160);
    expect(jackLayout(panel(2).jacks, 320).map((s) => s.x)).toEqual([140, 180]);
    for (const [w, h] of [[230, 160], [441, 320]] as const) {
      const card = panel(8);
      const edges = new Set<number>();
      card.jacks.forEach((jack, i) => {
        const { top, bottom } = serverPlug(card, [jack], w, h)!;
        const x = jackLayout(card.jacks, w)[i]!.x;
        expect(top.edge).toBe(x);
        expect(top.path).toEqual([{ x, y: 0 }, { x, y: JACK_Y }]);
        const side = i < 4 ? bottom.edge : w - bottom.edge;
        expect(side).toBeGreaterThan(0);
        expect(side).toBeLessThan(12);
        edges.add(bottom.edge);
        expect(bottom.path).toEqual([{ x: bottom.edge, y: h }, { x: bottom.edge, y: 5 }, { x, y: 5 }, { x, y: JACK_Y }]);
      });
      expect(edges.size).toBe(8);
    }
  });

  it.each([0, 4])("groups LAN ports without reversing the management socket at index %i", (pos) => {
    const card = { jacks: panel(5).jacks.map((j, i) => ({ ...j, management: i === pos })) };
    for (const w of [230, 250, 335, 441, 1000]) {
      const slots = jackLayout(card.jacks, w);
      const spans = slots.slice(1).map((s, i) => s.x - slots[i]!.x);
      const gap = pos === 0 ? spans.shift()! : spans.pop()!;
      expect(gap).toBeGreaterThan(Math.max(...spans) + 20);
      expect(Math.max(...spans)).toBeLessThanOrEqual(40);
      expect(slots[0]!.x + slots[4]!.x).toBeCloseTo(w);
      card.jacks.forEach((jack, i) => {
        const { top, bottom } = serverPlug(card, [jack], w, 320)!;
        expect(top.edge).toBeCloseTo(slots[i]!.x);
        expect(bottom.path.at(-1)).toEqual({ x: slots[i]!.x, y: JACK_Y });
      });
    }
  });

  it("keeps eight sockets and a middle management label inside a narrow card", () => {
    const card = panel(8).jacks.map((j, i) => ({ ...j, management: i === 3 }));
    const slots = jackLayout(card, 230);
    expect(slots[3]!.size).toBeGreaterThanOrEqual(34);
    expect(slots[3]!.before).toBeGreaterThan(0);
    expect(slots[4]!.before).toBeGreaterThan(0);
    expect(slots.every((s) => s.size >= 22)).toBe(true);
    expect(slots.reduce((n, s) => n + s.size + s.before, 0)).toBeCloseTo(206);
  });

  it("connects the rest of a bond to the first cable from either side", () => {
    const { top, bottom } = serverPlug(panel(4), [{ id: "2" }, { id: "0" }, { id: "3" }], 424, 250)!;
    expect(top.edge).toBe(232);
    for (const plug of [top, bottom]) {
      expect(plug.more).toEqual([152, 272].map((x) => [{ x, y: JACK_Y }, { x, y: 5 }, { x: 232, y: 5 }]));
    }
  });

  it("falls back to the edge for an unknown cable, an incomplete bond or a count-only panel", () => {
    expect(serverPlug(panel(2), [], 300, 240)).toBeUndefined();
    expect(serverPlug(panel(2), [{ id: "unknown" }], 300, 240)).toBeUndefined();
    expect(serverPlug(panel(2), [{ id: "0" }, { id: "unknown" }], 300, 240)).toBeUndefined();
    expect(serverPlug(panel(9), [{ id: "0" }], 300, 240)).toBeUndefined();
  });
});

it("places the BMC and idle physical interfaces in panel order without using virtual devices as sockets", () => {
  const t = topo([host, sw, ctl], [
    link("lan", end("sw", "Port 1"), end("host", "eno1")),
    link("mgmt", end("ctl", "eth0"), end("sw", "Port 3")),
  ]);
  const ports = {
    ports: ["eno1", "eno2", "br0"].map((name) => ({ name, physical: name !== "br0" })),
    faceplate: { groups: [
      { type: "console", ports: [{ label: "Serial" }] },
      { type: "rj45", ports: [{ socket: "bmc" }, { interface: "eno2" }, { interface: "eno1" }] },
    ] },
  } as unknown as Ports;
  const faces = new Map([["host", ports]]);
  const panel = serverCards(t, details, true, faces).panels.get(host.id)!;
  expect(panel.jacks.map((j) => [j.label, j.id])).toEqual([["iLO", "mgmt"], ["eno2", ""], ["eno1", "lan"]]);
  expect(serverPlug(panel, [{ id: "lan" }], 230, 250)?.top.edge).toBe(jackLayout(panel.jacks, 230)[2]!.x);
  expect(serverCards(t, details, false, faces).panels.get(host.id)?.jacks).toEqual([]);
});

it("places a MAC-only controller link only when a dedicated socket and a single cable are known", () => {
  const unknown = link("mgmt", end("sw", "Port 3"), end("ctl", ""), { source: "fdb" });
  const t = topo([host, sw, ctl], [unknown]);
  const faces = new Map([["host", { ports: [], faceplate: { groups: [{ type: "rj45", ports: [{ socket: "bmc" }] }] } } as unknown as Ports]]);
  expect(serverCards(t, details, true).panels.get(host.id)?.jacks).toEqual([]);
  const jacks = serverCards(t, details, true, faces).panels.get(host.id)?.jacks;
  expect(jacks).toMatchObject([{ id: "mgmt", label: "iLO", management: true }]);
  t.links.push(link("second", end("sw", "Port 4"), end("ctl", ""), { source: "fdb" }));
  expect(serverCards(t, details, true, faces).panels.get(host.id)?.jacks).toEqual([]);
});

describe("catalog management ports on server cards", () => {
  const mac = link("mgmt", end("sw", "Port 3"), end("ctl", ""), { source: "fdb" });
  const lan = link("data", end("sw", "Port 4"), end("host", "eno1"));
  const names = ["eno1", "eno2", "eno3", "eno4"];
  const mgmt = { kind: "rj45", mgmt_only: true };
  const faces = (slots: object[], extra = {}) => new Map([["host", {
    ports: names.map((name) => ({ name, physical: true })),
    faceplate: { source: "catalog", groups: [
      { type: "rj45", ports: names.map(() => ({})) },
      { type: "rj45", ports: slots },
    ], ...extra },
  } as unknown as Ports]]);
  const panel = faces([mgmt]);

  it.each([["HPE", "iLO"], ["Dell", "iDRAC"], ["Lenovo", "XClarity"], ["Supermicro", "IPMI"], ["Other", "BMC"]])(
    "anchors one unnamed cable for %s without renaming or moving any physical link", (vendor, label) => {
      const t = topo([host, sw, { ...ctl, bmc_of: { ...ctl.bmc_of!, vendor } }], [lan, mac]);
      const before = structuredClone(t);
      const { panels, owner } = serverCards(t, details, true, panel);
      const card = panels.get(host.id)!;
      expect(owner.get(ctl.id)).toBe(host.id);
      expect(card.jacks.map((j) => j.label)).toEqual([...names, label]);
      expect(card.jacks.map((j) => j.id)).toEqual(["data", "", "", "", "mgmt"]);
      expect(serverPlug(card, [mac], 318, 220)).toBeDefined();
      expect(t).toEqual(before);
    },
  );

  it("does not infer an association, even when the host and controller look related", () => {
    const t = topo([{ ...host, bmc: undefined }, sw, { ...ctl, name: "iLO", bmc_of: undefined }], [lan, mac]);
    const { owner, panels } = serverCards(t, details, true, panel);
    expect(owner.size).toBe(0);
    expect(panels.get(host.id)?.controller).toBeUndefined();
    expect(panels.get(host.id)?.jacks.map((j) => j.label)).toEqual(names);
    expect(serverCards(t, new Map(), true, panel).panels.size).toBe(0);
  });

  it("leaves ambiguous, occupied or unidentified ports alone", () => {
    const t = topo([host, sw, ctl], [lan, mac]);
    for (const f of [
      faces([{ name: "iLO", label: "Mgmt" }]), faces([mgmt, mgmt]),
      faces([{ ...mgmt, pinned: "eno1" }]), faces([{ ...mgmt, interface: "eno1" }]),
      faces([{ ...mgmt, kind: "console" }]), faces([mgmt], { gear: "other" }),
    ]) {
      const card = serverCards(t, details, true, f).panels.get(host.id)!;
      expect(serverPlug(card, [mac], 318, 220)).toBeUndefined();
    }
    expect(serverCards(t, details, false, panel).panels.get(host.id)?.jacks).toEqual([]);
    t.links.push(link("other", end("ctl", ""), end("sw", "Port 5")));
    expect(serverCards(t, details, true, panel).panels.get(host.id)?.jacks.some((j) => j.management)).toBe(false);
  });
});

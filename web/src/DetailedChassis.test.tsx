import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceKind, Ports } from "./api";
import type { FaceProps } from "./RackFace";
import { gearPreset, isGear, makeLibrary, type Gear } from "./gear";
import { GearFace } from "./GearFace";
import { kindForDevice, presetFor } from "./hardware";
import { chassisSize, detailedChassis } from "./DetailedChassis";

function fixture(kind: DeviceKind, model: string, names: string[], shelf = false): FaceProps {
  const hardware = kindForDevice(kind);
  const live: Ports = {
    device_id: "example", kind, name: "Example", faceplate: null, unattached: [],
    ports: names.map(name => ({ name, display: name, physical: true, source: "example", oper_up: false, links: [] })).reverse(),
  };
  return {
    node: { id: live.device_id, kind, name: live.name, status: "up", present: true, sources: [], source: "example", ports: names.length, position: null, model },
    live, item: { id: 8, device_id: live.device_id, kind: hardware, position: 1, height: 1, rack_id: 1, shelf_id: shelf ? 7 : undefined },
    preset: presetFor(hardware, "", 1), narrow: false, widthPx: 450, heightPx: 44,
  };
}

function network(gateway: boolean) {
  const names = Array.from({ length: gateway ? 11 : 16 }, (_, i) => "Port " + (i + 1));
  const props = fixture(gateway ? "router" : "switch", gateway ? "UDM-Pro" : "JGS516PE", names);
  const gear = gateway ? "ubiquiti-udm-pro" : undefined;
  const groups = (gateway ? [[0, 8], [8, 9], [9, 11]] : [[0, 8], [8, 16]]).map(([start = 0, end = 0]) => {
    const type = gateway && start === 9 ? "sfp+" : "rj45";
    const ports = names.slice(start, end).map((name, i) => ({
      slot: start + i, number: start + i + 1, row: gateway && start === 8 ? 1 : i % 2, col: Math.floor(i / 2),
      label: String(start + i + 1), interface: name, kind: type, socket: type === "sfp+" ? "s" + (i + 1) : "p" + (start + i + 1),
    }));
    return { type, rows: 2, cols: Math.ceil((end - start) / 2), ports };
  });
  props.live!.faceplate = { source: gear ? "gear" : "rule", approximate: false, height_u: 1, match: null, groups, layout: null, extra: [], gear };
  if (gear) {
    const g: Gear = {
      id: gear, brand: "Ubiquiti", model: "UDM-Pro", u: 1, mount: "rack19", category: "network", kind: "router",
      faces: { front: { checked: true, lines: [groups.map(b => ({
        ...b, ports: b.ports.map(s => ({ ...s, key: s.socket, type: s.kind })),
      }))] } },
    };
    props.item.gear = gear;
    props.preset = gearPreset(g, undefined, makeLibrary([g], []));
  }
  return props;
}

const draw = (props: FaceProps, rear = false) => renderToStaticMarkup(detailedChassis(props, rear));
const anchors = (markup: string) => [...markup.matchAll(/data-pk="8:([^"]+)"/g)].map(m => m[1]);

describe("model-specific chassis", () => {
  it("only identifies the DL360p 8 SFF front when the cage is known, independently of its copper adapter", () => {
    const host = fixture("server", "ProLiant DL360p Gen8", ["eno1", "eno2", "eno3", "eno4"]);
    expect(draw(host)).toBe("");
    expect(anchors(draw(host, true))).toEqual(["eno4", "eno3", "eno2", "eno1", "bmc"]);
    host.item.model = "HP ProLiant DL360p Gen8 (8 SFF)";
    expect(draw(host)).toContain("8 SFF");
    expect(anchors(draw(host))).toEqual([]);
    host.mgmt = { kind: "iLO", name: "Management", on: true };
    expect(draw(host, true)).toContain("Management");
    host.live!.ports[1]!.kind = "sfp+";
    expect(draw(host, true)).toBe("");
    expect(draw(host)).toContain("8 SFF");
    host.item.model = "DL360 Gen10";
    expect(draw(host)).toBe("");
  });

  it("keeps the NAS and Pop jacks at the back and the fronts free of clickable ports", () => {
    const nas = fixture("nas", "DS918+", ["eth0", "eth1"], true);
    expect(chassisSize(nas)).toEqual({ width: 199, height: 166 });
    expect(draw(nas)).toContain("DISK 4");
    expect(anchors(draw(nas))).toEqual([]);
    expect(anchors(draw(nas, true))).toEqual(["eth0", "eth1"]);
    const pop = fixture("router", "Freebox Server Pop", ["Port1", "Port2", "Port3"], true);
    expect(chassisSize(pop)).toEqual({ width: 161, height: 40 });
    expect(anchors(draw(pop))).toEqual([]);
    expect(anchors(draw(pop, true))).toEqual(["Port1", "Port2", "Port3"]);
    nas.node!.model = "DS920+";
    expect(draw(nas)).toBe("");
    pop.live!.ports.pop();
    expect(draw(pop, true)).toBe("");
  });

  it("keeps UDM-Pro socket keys, saved aliases, WAN and both SFP+ cages without replacing rear power", () => {
    const props = network(true);
    const markup = draw(props);
    expect(markup).toContain("UDM-Pro");
    expect(anchors(markup)).toEqual(props.live!.ports.map(p => p.name).reverse());
    expect(markup.match(/class="pt sfp/g)).toHaveLength(2);
    expect(draw(props, true)).toBe("");
    props.plugs = new Map([["s1", "#1256ba"], ["nic", "#654abc"]]);
    expect(anchors(draw(props))).toContain("s1");
    expect(anchors(draw(props)).filter(k => k === "Port 10")).toHaveLength(1);
    expect(anchors(draw(props))).toContain("nic");
    expect(draw(props)).toContain("--cc:#1256ba");
    if (!isGear(props.preset)) throw new Error("expected gateway gear");
    const { gear, faces } = props.preset;
    const native = renderToStaticMarkup(<GearFace gear={gear} side={faces.front!} lib={makeLibrary([gear], [])}
      itemId={props.item.id} w={props.widthPx} h={props.heightPx} live={props.live} plugs={props.plugs} />);
    expect(anchors(draw(props)).sort()).toEqual(anchors(native).sort());
    expect(anchors(draw({ ...props, live: undefined, plugs: undefined }))).toEqual(["p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8", "p9", "s1", "s2"]);
  });

  it("sizes shelf hardware by the unit pitch, clipping neither the desktop nor the shelf", () => {
    const nas = fixture("nas", "DS918+", ["eth0", "eth1"], true);
    nas.item.height = 4;
    for (const pitch of [30, 45]) {
      nas.heightPx = 4 * pitch - 7;
      const markup = draw(nas);
      expect(markup).toContain(`width:${199 * (pitch / 44.45)}px`);
      expect(markup).toContain(`height:${166 * (pitch / 44.45)}px`);
      expect(draw({ ...nas, widthPx: 99.5 })).toContain("width:99.5px;height:83px");
    }
  });

  it("uses an explicitly identified gateway on a plain rack item and protects variants", () => {
    const props = network(true);
    props.preset = presetFor("router", "unifi-udm-pro", 1);
    props.item.gear = "";
    props.item.preset = "unifi-udm-pro";
    expect(anchors(draw(props))).toHaveLength(11);
    props.live!.faceplate!.gear = "ubiquiti-udm-pro-max";
    expect(draw(props)).toBe("");
    const sw = network(false);
    sw.live!.ports[0]!.kind = "sfp";
    expect(draw(sw)).toBe("");
  });

  it("uses the assigned interface on plain rack items, including a pinned or reordered port", () => {
    const props = network(false);
    const slots = props.live!.faceplate!.groups[0]!.ports;
    slots[0]!.interface = "Port 2";
    slots[1]!.interface = "Port 1";
    slots.reverse();
    const port = props.live!.ports.find(p => p.name === "Port 2")!;
    port.oper_up = true;
    port.poe_watts = 4;
    const markup = draw(props);
    expect(anchors(markup).slice(0, 2)).toEqual(["Port 2", "Port 1"]);
    expect(anchors(markup)).toHaveLength(16);
    expect(markup).toContain("JGS516PE");
    expect(markup).toContain("#ffe661");
    expect(markup).toContain("#35e07f");
    props.node!.no_data = { source: "example", since: "2025-01-01" };
    expect(draw(props)).not.toContain("#35e07f");
    expect(draw(props)).not.toContain("st-up");
    slots[0]!.interface = "Port 2";
    expect(draw(props)).toBe("");
  });

  it("never overwrites manual layouts, another gear model or an explicit preset", () => {
    const props = network(true);
    props.live!.faceplate!.override = { device_id: "example", updated_at: "", layout: { model: "Test", height_u: 1, groups: [] } };
    expect(draw(props)).toBe("");
    const sw = network(false);
    sw.item.gear = "my/other";
    expect(draw(sw)).toBe("");
    const nas = fixture("nas", "DS918+", ["eth0", "eth1"], true);
    nas.item.preset = "generic-nas-4u";
    expect(draw(nas)).toBe("");
    nas.item.preset = "";
    nas.live!.device_id = "another";
    expect(draw(nas)).toBe("");
  });
});

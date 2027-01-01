import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceDetail, Ports } from "../api";
import { gearPortText, gearPreset, makeLibrary, socketFor, type Gear, type GearSide } from "../gear";
import { deviceDrawing, modelViews } from "../HardwareViews";
import { portOn } from "../rackView";
import { planFor, rackDrawing } from "./catalogue";
import { compactFront } from "./compact";
import { HEAD_H, plugInto, type Front } from "../front";

function face(keys: string): GearSide {
  const ports = keys.split(" ").map((key, col) => ({
    key, label: key === "bmc" ? "iLO" : key.slice(1), col, row: 0,
    type: /^(p|bmc)/.test(key) ? "rj45" : key.startsWith("u") ? "usb-a" : "dc",
  }));
  return { checked: true, lines: [[{ rows: 1, cols: ports.length, ports }]] };
}

const ports = Array.from({ length: 16 }, (_, i) => "p" + (i + 1)).join(" ");
const models: Gear[] = [
  { id: "netgear-jgs516pe", brand: "NETGEAR", model: "JGS516PE", category: "network", kind: "switch", u: 1,
    mount: "rack19", mm: [328, 169, 43], faces: { front: face(ports), rear: face("in1") } },
  { id: "free-freebox-pop", brand: "Freebox", model: "FBXGW8-R1", category: "network", kind: "router", u: 0,
    mount: "desk", mm: [161, 161, 40], faces: { rear: face("in1 p1 p2 p3 u1") } },
  { id: "synology-ds918-plus", brand: "Synology", model: "DS918+", category: "storage", kind: "storage", u: 0,
    mount: "desk", mm: [199, 223, 166], faces: { front: face("u1"), rear: face("p1 p2 x1 in1 u2") } },
  { id: "hpe-dl360p-gen8", brand: "HPE", model: "ProLiant DL360p Gen8 (8 SFF)", category: "servers", kind: "server", u: 1,
    mount: "rack19", mm: [434.7, 698.5, 43.2], faces: { front: face("u1 u2"), rear: face("p1 p2 p3 p4 v1 c1 bmc u3 u4 u5 u6 in2 in1") } },
];
const lib = makeLibrary(models, []);
const rack = { id: 8, rack_id: 1, position: 1, height: 1 };
const bounds = { widthPx: 640, heightPx: 59, narrow: false };
const anchors = (html: string) => [...html.matchAll(/data-pk="8:([^"]+)"/g)].map(m => m[1]!);

describe("choosing a detailed chassis", () => {
  it.each(models)("places every socket once on the right face of $id, even without a collector", g => {
    const preset = gearPreset(g, undefined, lib);
    expect(modelViews(preset, false)).toEqual(["front", "rear"]);
    for (const side of ["front", "rear"] as const) {
      const expected = g.faces[side]?.lines.flat().flatMap(b => b.ports.map(s => s.key)) ?? [];
      const item = { ...rack, gear: g.id, kind: g.kind };
      const html = renderToStaticMarkup(rackDrawing({ ...bounds, item, preset }, side));
      expect(html).toContain('data-gear="' + g.id + '"');
      expect(anchors(html).sort()).toEqual(expected.sort());
      const plan = planFor(preset, side)!;
      for (const h of plan.holes) {
        expect(h.x >= 0 && h.y >= 0 && h.x + h.w <= plan.w && h.y + h.h <= plan.h).toBe(true);
      }
    }
  });

  it("shows the Pop rear in the picker and a plain front in the rack", () => {
    const g = models[1]!, preset = gearPreset(g, undefined, lib);
    const thumbnail = { ...preset, faces: { front: g.faces.rear } };
    expect(planFor(thumbnail, "front")!.holes).toEqual(planFor(preset, "rear")!.holes);
    expect(planFor(preset, "front")!.holes).toEqual([]);
  });

  it("uses the chosen switch and the same pinned port in the rack, inspector and map", () => {
    const gear = "netgear-jgs516pe";
    const device = { id: "sw", kind: "switch", model: "USL16LP" } as DeviceDetail;
    const live = { device_id: "sw", kind: "switch", ports: [{ name: "uplink", physical: true, links: [] }],
      faceplate: { gear, override: { model: gear }, groups: [{ ports: [{ socket: "p3", interface: "uplink" }] }] },
    } as unknown as Ports;
    const drawing = deviceDrawing(device, live, undefined, lib)!;
    const inspector = renderToStaticMarkup(rackDrawing({ ...bounds, ...drawing }, "front"));
    expect(inspector).toContain("ProSAFE JGS516PE");
    expect(inspector).toContain('data-socket="p3" data-interface="uplink"');
    expect(anchors(inspector)).toEqual([]);
    const item = { ...drawing.item, ...rack };
    const plugs = new Map([["p3", "#db8844"]]);
    const html = renderToStaticMarkup(rackDrawing({ ...bounds, ...drawing, item, plugs }, "front"));
    expect(anchors(html).sort()).toEqual([...ports.split(" "), "uplink"].sort());
    expect(html).toContain("#db8844");
    // The rack ears move the switch and its sockets together, without scaling the PoE outline.
    const mounted = planFor(gearPreset(models[0]!, undefined, lib), "front", false, { item })!;
    const offset = (mounted.w - 328) / 2;
    expect(mounted.holes.filter(h => h.x >= offset + 158 && h.x + h.w <= offset + 219.5)).toHaveLength(8);
    live.ports[0]!.oper_up = true;
    const stale = { ...drawing.node!, no_data: { source: "example", since: "2025-01-01" } };
    const previous = renderToStaticMarkup(rackDrawing({ ...bounds, ...drawing, item, plugs, node: stale }, "front"));
    expect(anchors(previous)).toEqual(anchors(html));
    expect(previous).not.toContain("#5cea91");
    expect(previous).not.toContain("#35e07f");
    const base = { w: 480, h: 60, ports: [{ name: "uplink" }] } as Front;
    const mapped = compactFront(base, live, lib)!;
    expect(mapped.artwork?.plan.holes).toEqual(planFor(gearPreset(models[0]!, undefined, lib), "front")!.holes);
    expect(mapped.ports[0]?.name).toBe("uplink");
    live.faceplate!.override!.layout = { model: "Own layout", height_u: 1, groups: [] };
    expect(deviceDrawing(device, live, undefined, lib)).toBeUndefined();
    expect(compactFront(base, live, lib)).toBe(base);
    expect(rackDrawing({ ...bounds, ...drawing, item }, "front")).toBeNull();
  });

  it("leaves room for the name when the rear drawing is narrower than a card", () => {
    const live = { faceplate: { gear: models[1]!.id, groups: [{ ports: [{ socket: "p1", interface: "lan" }] }] } } as Ports;
    const base = { w: 330, h: 52, ports: [{ name: "lan" }] } as Front;
    const front = compactFront(base, live, lib)!;
    expect([front.w, front.h]).toEqual([230, 52]);
    const plan = front.artwork!.plan;
    const hole = plan.holes.find(s => s.socket.key === "p1")!;
    const k = base.h / plan.h;
    expect(front.ports[0]!.x).toBeCloseTo((230 - plan.w * k) / 2 + hole.x * k);
  });

  it.each([
    [520, 418, 56], // room on the sides
    [330, 330, 45], // room above and below
    [230, 230, 31],
  ])("fits the map card to the drawing in %i px and keeps both cable ends on their sockets", (room, w, h) => {
    const pair = ["p3", "p4"];
    const ports = pair.map(socket => ({ socket, interface: socket }));
    const live = { faceplate: { gear: models[0]!.id, groups: [{ ports }] } } as Ports;
    const base = { w: room, h: 56, ports: pair.map(name => ({ name })) } as Front;
    const front = compactFront(base, live, lib)!;
    expect([front.w, front.h]).toEqual([w, h]);
    const plan = front.artwork!.plan;
    const k = Math.min(room / plan.w, base.h / plan.h);
    expect(front.ports.map(p => p.name)).toEqual(pair);
    for (const port of front.ports) {
      const hole = plan.holes.find(s => s.socket.key === port.name)!;
      expect(port.w).toBeCloseTo(hole.w * k);
      expect(port.h).toBeCloseTo(hole.h * k);
      const x = (w - plan.w * k) / 2 + (hole.x + hole.w / 2) * k;
      const y = HEAD_H + (h - plan.h * k) / 2 + hole.y * k;
      for (const side of ["top", "bottom"] as const) {
        const path = plugInto(front, [port.name!], side, 100)!.path;
        expect(path.at(-1)!.x).toBeCloseTo(x);
        expect(path.at(-1)!.y).toBeGreaterThan(y);
        expect(path.at(-1)!.y).toBeLessThan(y + hole.h * k);
      }
    }
  });

  it("keeps the previous NetBox management cable on iLO, apart from the reversed LAN bank", () => {
    const g = models[3]!, preset = gearPreset(g, undefined, lib);
    const item = { ...rack, gear: g.id, kind: g.kind };
    const plugs = new Map([["m1", "#c89aff"]]);
    const html = renderToStaticMarkup(rackDrawing({ ...bounds, item, preset, plugs }, "rear"));
    expect(anchors(html).filter(k => /^(p|m|bmc)/.test(k))).toEqual(["p4", "p3", "p2", "p1", "m1", "bmc"]);
    expect(html).toContain("#c89aff");
    expect(gearPortText(preset, "m1")).toBe("iLO");
    expect(portOn("rear", { item: 8, port: "m1" }, item, preset)).toBe(true);
    expect(socketFor("m1", preset.faces, undefined, "another-model")).toBeUndefined();
    expect(socketFor("m1", { rear: face("m1 bmc") }, undefined, g.id)).toBe("m1");
  });
});

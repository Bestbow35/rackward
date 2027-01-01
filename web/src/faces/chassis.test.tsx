import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceDetail, Ports } from "../api";
import { gearPortText, gearPreset, makeLibrary, socketFor, type Gear, type GearSide } from "../gear";
import { deviceDrawing, modelViews } from "../HardwareViews";
import { portOn } from "../rackView";
import { planFor, rackDrawing } from "./catalogue";
import { compactFront } from "./compact";
import type { Front } from "../front";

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

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceDetail, Ports, RackItem } from "./api";
import { gearPreset, makeLibrary, type Gear, type GearSide } from "./gear";
import { presets } from "./hardware";
import { deviceDrawing, HardwareViews, modelViews } from "./HardwareViews";
import { setCatalogForTest } from "./i18n";
import fr from "./locales/fr.json";
import de from "./locales/de.json";

const face: GearSide = { checked: true, lines: [[{ cols: 1, rows: 1, ports: [
  { type: "rj45", key: "p1", label: "1", row: 0, col: 0 },
] }]] };
const gear: Gear = { id: "my/router", kind: "router", mount: "desk", u: 0, brand: "Example", model: "R1",
  category: "network", faces: { side: face } };
const lib = makeLibrary([gear], []);
const device = { id: "r", name: "router", kind: "router", present: true, status: "up" } as DeviceDetail;
const live = { device_id: device.id, ports: [{ name: "eth0", physical: true, links: [] }], faceplate: {
  gear: gear.id, groups: [{ ports: [{ interface: "eth0", socket: "p1" }] }],
} } as unknown as Ports;

describe("hardware outside the map", () => {
  it("uses the only declared side, keeps live controls and never registers a cable target", () => {
    const drawing = deviceDrawing(device, live, undefined, lib)!;
    expect(modelViews(drawing.preset, false)).toEqual(["side"]);
    const html = renderToStaticMarkup(<HardwareViews {...drawing} selected="eth0" onSelect={() => {}}>ports</HardwareViews>);
    expect(html).toContain("gf-hole");
    expect(html).toContain('role="button"');
    expect(html).toContain('tabindex="0"');
    expect(html).not.toContain("data-pk");
    expect(html).not.toContain("hw-ear");
  });

  it("prefers an explicit layout and never draws stale records, guests or controllers", () => {
    const drawing = (d: DeviceDetail, p = live) => deviceDrawing(d, p, undefined, lib);
    expect(drawing(device, { ...live, faceplate: { ...live.faceplate!, override: { layout: {} } } } as Ports)).toBeUndefined();
    expect(drawing(device, { ...live, device_id: "other" })).toBeUndefined();
    expect(drawing({ ...device, guest_kind: "vm" })).toBeUndefined();
    expect(drawing({ ...device, bmc_of: { name: "host" } })).toBeUndefined();
  });

  it("uses a mounted preset only on its own device, without changing its placement", () => {
    const item: RackItem = { id: 8, device_id: device.id, kind: "server", rack_id: 2, position: 4, height: 2, preset: "generic-server-2u" };
    const drawing = deviceDrawing(device, undefined, item, lib)!;
    expect(drawing.preset.id).toBe(item.preset);
    expect(drawing.item.id).toBe(0);
    expect(item.id).toBe(8);
    expect(deviceDrawing({ ...device, id: "next" }, undefined, item, lib)).toBeUndefined();
  });

  it("offers a view for each simple preset and exposes only declared sides on a library model", () => {
    for (const p of presets) expect(modelViews(p, false)).toContain("front");
    expect(modelViews(gearPreset({ ...gear, faces: { rear: face } }, undefined, lib), false)).toEqual(["rear"]);
  });

  it("preserves the full socket bank of a dense switch inside its scroll area", () => {
    const wide = { ...face, lines: [[{ ...face.lines[0]![0]!, cols: 96 }]] };
    const preset = gearPreset({ ...gear, mount: "rack19", faces: { front: wide } }, undefined, lib);
    const item = { id: 1, rack_id: 1, position: 1, kind: gear.kind, height: 1 };
    const html = renderToStaticMarkup(<HardwareViews preset={preset} item={item} />);
    expect(html).toContain('class="hardware-preview" style="width:600px');
    expect(Number(/hardware-face" style="width:(\d+)/.exec(html)?.[1])).toBeGreaterThan(600);
  });

  it("labels the faces and the original port panel in both translations", () => {
    const preset = gearPreset({ ...gear, faces: { front: face, rear: face, side: face } }, undefined, lib);
    const item = { id: 1, rack_id: 1, position: 1, kind: gear.kind, height: 1 };
    try {
      for (const lang of [de, fr]) {
        setCatalogForTest(lang);
        const html = renderToStaticMarkup(<HardwareViews preset={preset} item={item}>ports</HardwareViews>);
        for (const key of ["Front", "Rear", "Side", "Network ports"] as const) expect(html).toContain(lang[key]);
        expect(html).not.toContain("data-pk");
      }
    } finally { setCatalogForTest({}); }
  });
});

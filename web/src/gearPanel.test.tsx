// The drawn front of an industrial switch (decision 0195).
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { Ports } from "./api";
import { makeLibrary, type Gear, type GearPart, type Panel, type Socket } from "./gear";
import { cells, GearPanel, plainPanel, platesOf, platesSize } from "./GearPanel";

const jack = (key: string, row: number, col = 0): Socket => ({ key, label: key.slice(1), type: "rj45", row, col });
const panel: Panel = { color: "#b2b2a8", sockets: [{ of: ["p1", "p2", "p3", "p4"], at: [10, 20], size: [28, 30], cols: 2, turn: "out", lamps: [[5, 25], [45, 25], [5, 40], [45, 40]] }], marks: [{ draw: "text", at: [50, 5], text: "MODEL" }] };
const g = {
  id: "a", brand: "X", model: "A", kind: "switch", mm: [90, 130, 150], panel, slots: [{ id: "exp", name: "Module", type: "x" }],
  faces: { front: { checked: true, lines: [[{ rows: 2, cols: 2, ports: [jack("p1", 0), jack("p2", 0, 1), jack("p3", 1), jack("p4", 1, 1)] }, { rows: 1, cols: 1, slot: "exp", ports: [] }]] } },
} as unknown as Gear;
const module = { id: "m", name: "1783-M2 (2× 1G)", fits: "x", mm: [52, 130, 150], block: { rows: 2, cols: 1, ports: [jack("p1", 0), jack("p2", 1)] } } as unknown as GearPart;
const lib = makeLibrary([g], [module]);
const draw = (live?: Ports, extra: Partial<Parameters<typeof GearPanel>[0]> = {}) => renderToStaticMarkup(<GearPanel gear={g} lib={lib} parts={{ exp: "m" }} itemId={7} w={900} h={300} live={live} {...extra} />);

describe("a panel", () => {
  it("places the sockets of a frame row by row, latches outward", () => {
    expect(cells(panel.sockets[0]!).map((c) => [c.key, c.x, c.y, c.turn])).toEqual([["p1", 10, 20, "left"], ["p2", 24, 20, "right"], ["p3", 10, 35, "left"], ["p4", 24, 35, "right"]]);
  });
  it("has the module beside the switch, on a plain plate when nobody drew it", () => {
    const plates = platesOf(g, { exp: "m" }, lib);
    expect(plates.map((p) => [p.x, p.w, p.slot])).toEqual([[0, 90, undefined], [90, 52, "exp"]]);
    expect(platesSize(plates)).toEqual([142, 150]);
    const plain = plainPanel(module, panel)!;
    expect(plain.sockets.flatMap((s) => s.of)).toEqual(["p1", "p2"]);
    for (const s of plain.sockets) expect(s.at[0] + s.size[0]).toBeLessThan(52);
    expect(platesOf({ ...g, panel: undefined }, undefined, lib)).toEqual([]);
  });
  it("draws every socket where cables find it, in proportion", () => {
    const html = draw();
    for (const key of ["p1", "p2", "p3", "p4", "exp.p1", "exp.p2"]) expect(html).toContain(`data-pk="7:${key}"`);
    expect(html).toContain("width:284px;height:300px");
    expect(html).not.toContain("gp-lamp");
  });
  it("lights the lamp of a port with a link, and only a live port can be chosen on its page", () => {
    const live = { ports: [{ name: "Gi1/3", oper_up: true, speed_mbps: 1000, links: [] }], faceplate: { groups: [{ ports: [{ socket: "p3", interface: "Gi1/3" }] }] } } as unknown as Ports;
    const html = draw(live, { keys: true, onPort: () => {} });
    expect(html.match(/gp-lamp round/g)).toHaveLength(1);
    expect(html).toContain('data-pk="7:Gi1/3"');
    expect(html.match(/role="button"/g)).toHaveLength(1);
  });
});

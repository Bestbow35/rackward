import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { Ports } from "../api";
import type { Front } from "../front";
import { gearPreset, makeLibrary, type Gear } from "../gear";
import { RackFace, ShelfThing, type FaceProps } from "../RackFace";
import { planFor, rackDrawing } from "./catalogue";
import { compactFront } from "./compact";

const sockets = Array.from({ length: 8 }, (_, i) => ({
  key: "s" + (i + 1), type: "sfp+", label: String(i + 1), row: i % 2, col: Math.floor(i / 2),
}));
const gear: Gear = {
  id: "ubiquiti-usw-aggregation", brand: "Ubiquiti", model: "USW-Aggregation", category: "network",
  kind: "switch", u: 1, mount: "rack19", mm: [442, 120, 43.7],
  faces: { front: { checked: true, lines: [[{ rows: 2, cols: 4, ports: sockets }]] } },
};
const lib = makeLibrary([gear], []);
const preset = gearPreset(gear, undefined, lib);
const live = {
  device_id: "agg", ports: [{ name: "uplink", physical: true, oper_up: true, links: [] }],
  faceplate: { gear: gear.id, groups: [{ ports: [{ socket: "s3", interface: "uplink" }] }] },
} as unknown as Ports;
const props: FaceProps = {
  preset, live, narrow: false, widthPx: 520, heightPx: 52,
  item: { id: 7, device_id: "agg", rack_id: 1, position: 2, height: 1, kind: "switch" },
  selected: "uplink", onPort: () => {},
};
const base: Front = {
  w: 520, h: 52, rack: true, screen: true, finish: "silver", light: true, pitch: 21, up: 1,
  ports: [{ name: "uplink", title: "SFP+ 3", num: "3", sfp: true, x: 8, y: 7, w: 15, h: 11,
    flip: false, under: true, over: false, poe: false }],
};

describe("catalogue faces", () => {
  it.each([
    { id: "generic-patch-24", count: 24, u: 1 },
    { id: "deskpi-patch-12-10in", count: 12, u: 0.5 },
  ])("labels $id and its socket tips without changing the catalogue or cable keys", ({ id, count, u }) => {
    const ports = Array.from({ length: count }, (_, col) => ({
      key: String(col + 1), type: "rj45", role: "patch", label: String(col + 1), row: 0, col,
    }));
    const g: Gear = {
      id, brand: "Generic", model: "Panel", category: "cabling", kind: "patch", u, mount: count === 12 ? "rack10" : "rack19",
      faces: { front: { checked: true, lines: [[{ rows: 1, cols: count, ports }]] } },
    };
    const panel = gearPreset(g, undefined, makeLibrary([g], []));
    const draw = (panel_id?: string) => renderToStaticMarkup(
      <RackFace {...props} preset={panel} live={undefined} item={{ ...props.item, kind: "patch", device_id: undefined, panel_id }} />,
    );
    const original = draw();
    for (const prefix of ["A", "AA"]) {
      const html = draw(prefix);
      // Two screws per ear and the ID halfway down the left one, including half-unit panels.
      expect(html.match(/class="gear-mount"/g)).toHaveLength(4);
      expect(html).toContain(`class="gear-panel-id" transform="translate(0 ${u * 44.45 / 2})"`);
      expect(html).toContain(`>${prefix}</text>`);
      expect(html).toContain(`<title>${prefix}7 · RJ45</title>`);
      for (const { key } of ports) {
        expect(html).toContain(`>${prefix}${key}</text>`);
        expect(html).toContain(`data-pk="7:${key}"`);
      }
    }
    expect(draw("")).toBe(original);
    expect(draw()).toBe(original);
    expect(original).toContain(`>${count}</text>`);
  });

  it("only turns a face on a shelf, keeping the live target and saved jack on the drawing", () => {
    const plugs = new Map([["s3", "#66bbcc"]]);
    const draw = (orientation?: "vertical" | "horizontal", shelf_id = 4) =>
      renderToStaticMarkup(<ShelfThing {...props} plugs={plugs} item={{ ...props.item, shelf_id, orientation }} />);
    const normal = draw();
    expect(draw("horizontal")).toBe(normal);
    expect(draw("vertical", 0)).toBe(normal);
    const turned = draw("vertical");
    expect(turned).toContain("rotate(-90deg)");
    expect(turned).toContain(normal);
    expect(turned.match(/data-pk="7:uplink"/g)).toHaveLength(1);
    expect(turned.match(/data-pk="7:s3"/g)).toHaveLength(1);
  });

  it("lays a portrait case flat with opposite turns as viewed from the front and back", () => {
    const tall: Gear = { ...gear, id: "my/tower", own: true, mount: "desk", mm: [90, 160, 240] };
    const device = gearPreset(tall, undefined, makeLibrary([tall], []));
    const draw = (rear: boolean) => renderToStaticMarkup(
      <ShelfThing preset={device} widthPx={240} heightPx={90} rear={rear}
        item={{ ...props.item, shelf_id: 4, orientation: "horizontal" }} />,
    );
    expect(draw(false)).toContain("rotate(90deg) scale(1)");
    expect(draw(true)).toContain("rotate(-90deg) scale(1)");
  });

  it("uses the same two rows of four cages in both drawings, with the live cable on the third cage", () => {
    const detail = planFor(preset, "front")!;
    expect(detail.holes.map(h => h.socket.key)).toEqual(sockets.map(s => s.key));
    const compact = compactFront(base, live, lib)!;
    expect(compact.artwork?.plan.holes).toEqual(detail.holes);
    const [first, second, third] = detail.holes;
    expect(first!.x).toBe(second!.x);
    expect(second!.y).toBeGreaterThan(first!.y);
    expect(third!.x).toBeGreaterThan(first!.x);
    expect(third!.y).toBe(first!.y);
    const k = Math.min(base.w / detail.w, base.h / detail.h);
    const [port] = compact.ports;
    expect(port!.name).toBe("uplink");
    expect(port!.x + port!.w / 2).toBeCloseTo((compact.w - detail.w * k) / 2 + (third!.x + third!.w / 2) * k);
    expect(port!.y + port!.h / 2).toBeCloseTo((compact.h - detail.h * k) / 2 + (third!.y + third!.h / 2) * k);
  });

  it("keeps a saved rack socket and its live alias unique, with no rack targets in the inspector", () => {
    const plugs = new Map([["s3", "#66bbcc"]]);
    const rack = renderToStaticMarkup(<RackFace {...props} plugs={plugs} />);
    const targets = [...rack.matchAll(/data-pk="([^"]+)"/g)].map(m => m[1]);
    expect(targets.sort()).toEqual([...sockets.map(s => "7:" + s.key), "7:uplink"].sort());
    const inspector = renderToStaticMarkup(<RackFace {...props} item={{ ...props.item, id: 0 }} plugs={plugs} />);
    expect(inspector).not.toContain("data-pk");
    expect(inspector).toContain('data-interface="uplink"');
    expect(inspector).toContain('aria-pressed="true"');
    expect(inspector.match(/role="button"/g)).toHaveLength(1);
  });

  it("respects a custom layout, unplaced interfaces and an inventory left over from another device", () => {
    const custom = { ...live, faceplate: { ...live.faceplate!, override: { layout: {} } } } as Ports;
    expect(compactFront(base, custom, lib)).toBe(base);
    expect(rackDrawing({ ...props, live: custom }, "front")).toBeNull();
    expect(rackDrawing({ ...props, live: { ...live, device_id: "other" } }, "front")).toBeNull();
    const extra = { ...live, faceplate: { ...live.faceplate!, extra: ["eth9"] } };
    expect(compactFront(base, extra, lib)).toBe(base);
  });

  it("draws the UCTRONICS trays only for the UCTRONICS rack", () => {
    const shelf = (id: string, brand: string) => {
      const g: Gear = { id, brand, model: id, category: "boards", kind: "shelf", u: 1, mount: "rack19", faces: {} };
      const p = gearPreset(g, undefined, makeLibrary([g], []));
      return renderToStaticMarkup(<RackFace {...props} preset={p} live={undefined} item={{ ...props.item, device_id: undefined, kind: "shelf" }} />);
    };
    expect(shelf("uctronics-pi-rack-1u", "UCTRONICS")).toContain("UCTRONICS</text>");
    expect(shelf("racknex-um-sbc-202", "Racknex")).not.toContain("UCTRONICS");
  });

  it("draws the DS1019+ with five trays and its rear sockets, and leaves the DS920+ at four", () => {
    const nas = (id: string, model: string, width: number, bays: number) => {
      const one = (key: string, type: string, label: string) => ({ key, type, label, row: 0, col: 0 });
      const rear = [one("p1", "rj45", "1"), one("p2", "rj45", "2"), one("x1", "esata", "eSATA"), one("in1", "dc", "DC"), one("u2", "usb-a", "USB")];
      const g: Gear = {
        id, brand: "Synology", model, category: "storage", kind: "storage", u: 0, mount: "desk", mm: [width, 223, 166],
        bays: [{ id: "std", name: "", sets: [{ side: "front", size: "3.5", count: bays }] }],
        faces: {
          front: { checked: true, lines: [[{ rows: 1, cols: 1, ports: [one("u1", "usb-a", "USB")] }]] },
          rear: { checked: true, lines: [[{ rows: 1, cols: 5, ports: rear }]] },
        },
      };
      const p = gearPreset(g, undefined, makeLibrary([g], []));
      return { front: planFor(p, "front")!, rear: planFor(p, "rear")! };
    };
    const five = nas("synology-ds1019-plus", "DS1019+", 230, 5), four = nas("synology-ds920-plus", "DS920+", 199, 4);
    expect(renderToStaticMarkup(<svg>{five.front.art}</svg>)).toContain("DISK 5");
    expect(renderToStaticMarkup(<svg>{four.front.art}</svg>)).not.toContain("DISK 5");
    expect(five.front.holes.map(h => h.socket.key)).toEqual(["u1"]);
    for (const { rear } of [five, four]) {
      expect(rear.holes.map(h => h.socket.key).sort()).toEqual(["in1", "p1", "p2", "u2", "x1"]);
      const lan = (k: string) => rear.holes.find(h => h.socket.key === k)!;
      expect(lan("p1").x).toBeLessThan(lan("p2").x);
      for (const h of rear.holes) expect(h.x + h.w).toBeLessThan(rear.w);
    }
  });

  it("falls back when the model gains a socket that the drawing cannot position", () => {
    const more = [...sockets, { ...sockets[0]!, key: "s9", label: "9", col: 4 }];
    const changed = { ...gear, faces: { front: { checked: true, lines: [[{ rows: 2, cols: 5, ports: more }]] } } };
    expect(planFor(gearPreset(changed, undefined, lib), "front")).toBeUndefined();
  });
});

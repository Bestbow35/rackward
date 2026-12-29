import { describe, expect, it } from "vitest";

import { routeCables, type Cable, type Point, type Route } from "./cableRoutes";
import type { Box } from "./snap";
import { passes, squareCables } from "./squareCables";

const switchAt = (x: number, y: number): Box => ({ x, y, w: 520, h: 95 });
const card = (x: number, y: number): Box => ({ x, y, w: 230, h: 100 });
const plug = (edge: number) => ({ bottom: { edge, path: [{ x: edge, y: 80 }] }, top: { edge, path: [{ x: edge, y: 20 }] } });
/** A cable from a port of the switch "sw", whichever end is written first. */
const cable = (to: string, port: number, x: Partial<Cable> = {}): Cable => ({ id: `${port}`.padStart(2, "0"), source: "sw", target: to, offset: 0, aLabel: `Port ${port}`, bLabel: "", midLabel: "", aPlug: plug(20 + port * 17), ...x });
const path = (r: Route | undefined): Point[] => [...r!.path.matchAll(/[MLQ] (-?[\d.]+),(-?[\d.]+)/g)].map((m) => ({ x: Number(m[1]), y: Number(m[2]) }));
/** What is wrong with a way: a slanted stretch, or one behind a device. */
const faults = (boxes: Map<string, Box>, c: Cable, ps: Point[]) =>
  ps.slice(1).flatMap((q, i) => {
    const p = ps[i]!;
    if (Math.abs(p.x - q.x) > 0.6 && Math.abs(p.y - q.y) > 0.6) return [`${c.id} is slanted at ${p.x},${p.y}`];
    return [...boxes].filter(([id, b]) => passes(b, p, q, id === c.source || id === c.target ? -2 : -1)).map(([id]) => `${c.id} runs behind ${id}`);
  });
const check = (boxes: Map<string, Box>, cs: Cable[], bundleCables = true) => {
  const { lines } = squareCables(boxes, cs, bundleCables);
  return cs.flatMap((c) => faults(boxes, c, lines.get(c.id)!));
};

describe("squareCables", () => {
  // Cameras in a column beside and above their switch, one of them about level with it.
  const column = () => new Map([["sw", switchAt(0, 800)], ...[400, 510, 620, 730, 840].map((y, i) => [`cam${i}`, card(1000, y)] as [string, Box])]);
  const five = () => [22, 15, 19, 21, 16].map((p, i) => cable(`cam${i}`, p));

  it("bundles the cables to devices in a column, with a branch into the side of each", () => {
    const boxes = column();
    const r = routeCables(boxes, five());
    const bundle = r.get("22")!.bundle!;
    expect(new Set([...r.values()].map((x) => x.bundle))).toEqual(new Set([bundle]));
    expect([...bundle.ids].sort()).toEqual(["15", "16", "19", "21", "22"]);
    expect(bundle.chip).toBeDefined();
    for (const c of five()) {
      const ps = path(r.get(c.id));
      expect(ps[0]).toEqual({ x: c.aPlug!.top.edge, y: 800 }); // out of the top: they are up there
      expect(ps.at(-1)).toEqual({ x: 1000, y: boxes.get(c.target)!.y + 30 }); // beside its name
    }
    expect(check(boxes, five())).toEqual([]);
  });

  it("keeps every cable and socket traceable when bundles are off", () => {
    const boxes = column();
    const cs = five();
    const original = routeCables(boxes, cs);
    const routes = routeCables(boxes, cs, true, false);
    const { lines, shared, bundles } = squareCables(boxes, cs, false);
    expect(routes.size).toBe(cs.length);
    expect(shared.size).toBe(0);
    expect(bundles).toEqual([]);
    // Distinct approaches to the column, even where the cards are aligned exactly.
    expect(new Set(cs.map((c) => lines.get(c.id)!.at(-2)!.x)).size).toBe(cs.length);
    for (const c of cs) {
      const ps = lines.get(c.id)!;
      expect(routes.get(c.id)!.bundle).toBeUndefined();
      expect(ps[0]!.x).toBe(c.aPlug!.top.edge);
      expect(ps.at(-1)).toEqual({ x: 1000, y: boxes.get(c.target)!.y + 30 });
      expect(faults(boxes, c, ps)).toEqual([]);
    }
    expect(routeCables(boxes, cs, true, true)).toEqual(original);
  });

  it("leaves straight lines and cables ineligible for bundles alone", () => {
    const boxes = column();
    const cs = five();
    expect(routeCables(boxes, cs, false, false)).toEqual(routeCables(boxes, cs, false));
    const backbone = cs.map((c) => ({ ...c, backbone: true }));
    expect(routeCables(boxes, backbone, true, false)).toEqual(routeCables(boxes, backbone));
    expect(routeCables(boxes, cs.slice(0, 1), true, false)).toEqual(routeCables(boxes, cs.slice(0, 1)));
  });

  it("goes the same way whichever end is the source", () => {
    const cs = five();
    const turned = cs.map((c): Cable => ({ ...c, source: c.target, target: c.source, aPlug: undefined, bPlug: c.aPlug, aLabel: "", bLabel: c.aLabel }));
    const [there, back] = [squareCables(column(), cs).lines, squareCables(column(), turned).lines];
    for (const c of cs) expect(back.get(c.id)).toEqual([...there.get(c.id)!].reverse());
  });

  it("bundles by where devices stand: not the one pulled out of the line", () => {
    const boxes = column();
    boxes.set("cam2", card(700, 300));
    const r = routeCables(boxes, five());
    expect(r.get("19")!.bundle).toBeUndefined();
    expect(r.get("22")!.bundle!.ids).toHaveLength(4);
    expect(check(boxes, five())).toEqual([]);
  });

  it("bundles a row into the devices' tops, and a grid beside its columns", () => {
    const row = new Map([["sw", switchAt(0, 0)], ...[0, 1, 2, 3].map((i) => [`d${i}`, card(i * 256, 400)] as [string, Box])]);
    const cs = [0, 1, 2, 3].map((i) => cable(`d${i}`, i + 1));
    const r = routeCables(row, cs);
    expect(new Set(cs.map((c) => r.get(c.id)!.bundle?.id)).size).toBe(1);
    expect(cs.map((c) => path(r.get(c.id)).at(-1))).toEqual([0, 1, 2, 3].map((i) => ({ x: i * 256 + 115, y: 400 })));

    // One of them shows its sockets: the bundle's cable goes on into its own, from above and from below.
    for (const [boxes, side] of [[row, "top"], [new Map([...row, ["sw", switchAt(0, 800)]]), "bottom"]] as const) {
      const into = { bottom: { edge: 40, path: [{ x: 40, y: 100 }, { x: 40, y: 16 }] }, top: { edge: 190, path: [{ x: 190, y: 0 }, { x: 190, y: 16 }] } };
      for (const turn of [false, true]) {
        const mixed = cs.map((c, i): Cable => (i !== 2 ? c : turn ? { ...c, source: c.target, target: c.source, aPlug: into, bPlug: c.aPlug } : { ...c, bPlug: into }));
        const { lines, bundles, plugged } = squareCables(boxes, mixed);
        expect(bundles[0]!.ids).toHaveLength(4);
        const end = lines.get("03")!.at(turn ? 0 : -1)!;
        expect(end).toEqual({ x: 512 + into[side].edge, y: side === "top" ? 400 : 500 });
        expect((turn ? plugged.get("03")!.a : plugged.get("03")!.b)!.lines.at(-1)).toEqual(into[side].path.map((p) => ({ x: 512 + p.x, y: 400 + p.y })));
        expect(plugged.get("02")!.b).toBeUndefined();
        const separate = squareCables(boxes, mixed, false);
        expect(separate.bundles).toEqual([]);
        expect(separate.lines.get("03")!.at(turn ? 0 : -1)).toEqual(end);
        expect(separate.plugged.get("03")).toEqual(plugged.get("03"));
        expect(check(boxes, mixed)).toEqual([]);
      }
    }

    // As Line up sets them: rows 16 px apart, too close for cables between them.
    const grid = new Map([["sw", switchAt(0, 0)], ...[0, 1, 2, 3, 4, 5, 6, 7].map((i) => [`d${i}`, card((i % 3) * 254, 400 + Math.floor(i / 3) * 116)] as [string, Box])]);
    const all = [0, 1, 2, 3, 4, 5, 6, 7].map((i) => cable(`d${i}`, i + 1));
    expect(routeCables(grid, all).get("01")!.bundle!.ids).toHaveLength(8);
    expect(check(grid, all)).toEqual([]);
    expect(squareCables(grid, all, false).bundles).toEqual([]);
    expect(check(grid, all, false)).toEqual([]);
  });

  // Two access points, two clients, then a short row offset from the first.
  // The lower row detours past the upper one, right beside its bundle.
  const staggered = () => {
    const boxes = new Map<string, Box>([["sw", switchAt(220, 0)], ["ap-a", card(0, 330)], ["ap-b", card(270, 330)]]);
    for (const [id, x, y] of [["a", 561, 330], ["b", 760, 330], ["c", 540, 390], ["d", 740, 390]] as const) {
      boxes.set(id, { x, y, w: 142, h: 36 });
    }
    const cs = ["ap-a", "ap-b", "a", "b", "c", "d"].map((id, i) => cable(id, i + 1, {
      aPlug: plug([283, 293, 325, 356, 304, 335][i]!),
      ...(id === "a" ? { apart: true, midLabel: "down" } : {}),
    }));
    return { boxes, cs };
  };

  it.each([false, true])("shares the trunk of touching row bundles and keeps every socket (reversed %s)", (flip) => {
    const { boxes, cs } = staggered();
    if (flip) {
      // Equal heights keep the row aligned when the map is mirrored.
      boxes.get("ap-a")!.h = boxes.get("ap-b")!.h = 36;
      for (const b of boxes.values()) b.y = -b.y - b.h;
      for (const c of cs) [c.source, c.target, c.aPlug, c.bPlug] = [c.target, c.source, c.bPlug, c.aPlug];
    }
    const r = routeCables(boxes, cs);
    const group = r.get("01")!.bundle!;
    expect(group.ids.slice().sort()).toEqual(cs.map((c) => c.id));
    expect(new Set([...r.values()].map((v) => v.bundle))).toEqual(new Set([group]));
    const lines = squareCables(boxes, cs).lines;
    const trunkXs = cs.map((c) => {
      const ps = lines.get(c.id)!;
      const start = flip ? ps.at(-1)! : ps[0]!;
      expect(start.x).toBe(220 + (flip ? c.bPlug : c.aPlug)!.bottom.edge);
      const y = flip ? -200 : 200;
      return ps.find((p, i) => i && (p.y - y) * (ps[i - 1]!.y - y) < 0)!.x;
    });
    expect(new Set(trunkXs).size).toBe(1);
    expect(group.chip?.x).toBe(trunkXs[0]);
    expect(Math.abs(group.chip!.y)).toBeGreaterThan(140);
    expect(Math.abs(group.chip!.y)).toBeLessThan(300);
    expect(r.get("03")!.miniMid).toBe(true);
    expect(Math.abs(r.get("03")!.mid.y)).toBeGreaterThan(300);
    expect(check(boxes, cs)).toEqual([]);
    expect(squareCables(boxes, cs, false).bundles).toHaveLength(0);
    expect(check(boxes, cs, false)).toEqual([]);
  });

  it("leaves rows with room between their trunks independent", () => {
    const { boxes, cs } = staggered();
    cs[4]!.aPlug = plug(448);
    cs[5]!.aPlug = plug(478);
    expect(squareCables(boxes, cs).bundles.map((b) => b.ids.length).sort()).toEqual([2, 4]);
    expect(check(boxes, cs)).toEqual([]);
  });

  it("leaves cables between switches out of a bundle", () => {
    const boxes = column();
    const cs = five().map((c, i) => (i === 1 ? { ...c, backbone: true } : c));
    expect(routeCables(boxes, cs).get("15")!.bundle).toBeUndefined();
  });

  it("moves out of the way of a device, alone or in a bundle", () => {
    const boxes = column();
    const before = squareCables(boxes, five()).lines.get("22")!;
    const lane = before.find((p, i) => i > 0 && p.y === before[i - 1]!.y)!;
    boxes.set("there", card(650, lane.y - 50));
    expect(check(boxes, five())).toEqual([]);
    expect(routeCables(boxes, five()).get("22")!.bundle!.ids).toHaveLength(5);

    const two = new Map([["sw", switchAt(0, 0)], ["there", card(120, 300)], ["d", card(100, 700)]]);
    expect(check(two, [cable("d", 5)])).toEqual([]);
  });

  it("marks one that is down on its own branch", () => {
    const boxes = column();
    const r = routeCables(boxes, five().map((c) => (c.id === "21" ? { ...c, midLabel: "down", apart: true } : c)));
    const it = r.get("21")!;
    expect([it.miniMid, it.tightMid]).toEqual([true, false]);
    expect(it.mid.y).toBe(boxes.get("cam3")!.y + 30);
    expect(it.mid.x).toBeGreaterThan(950);
  });

  it("never slants a cable or runs it behind a device, wherever they stand", () => {
    let seed = 7;
    const rnd = () => ((seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648);
    const wrong: string[] = [];
    for (let map = 0; map < 40; map++) {
      const boxes = new Map<string, Box>();
      const put = (id: string, w: number, h: number) => {
        for (let i = 0; i < 200; i++) {
          const b = { x: Math.round(rnd() * 180) * 13, y: Math.round(rnd() * 140) * 13, w, h };
          if ([...boxes.values()].some((o) => o.x < b.x + w + 30 && b.x < o.x + o.w + 30 && o.y < b.y + h + 30 && b.y < o.y + o.h + 30)) continue;
          return void boxes.set(id, b);
        }
      };
      put("sw", 520, 95);
      for (let i = 0; i < 14; i++) put(`d${i}`, i % 3 ? 230 : 160, i % 3 ? 100 : 35);
      const cs = [...boxes.keys()].slice(1).map((id, i) => cable(id, i + 1));
      wrong.push(...check(boxes, cs).map((f) => `map ${map}: ${f}`));
      wrong.push(...check(boxes, cs, false).map((f) => `separate map ${map}: ${f}`));
    }
    expect(wrong).toEqual([]);
  });
});

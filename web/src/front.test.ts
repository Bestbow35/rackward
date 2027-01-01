import { describe, expect, it } from "vitest";

import type { Block, PortDTO, Ports } from "./api";
import { speedColor } from "./cables";
import { type Front, frontOf, frontRooms, HEAD_H, plugInto, RACK_W } from "./front";
import { NODE_H, NODE_W } from "./layout";

const port = (n: number, x: Partial<PortDTO> = {}) => ({ name: `Port ${n}`, kind: "rj45", oper_up: false, physical: true, links: [], ...x }) as unknown as PortDTO;
const block = (rows: number, cols: number, from = 1, type = "rj45", x: Partial<Block> = {}): Block => ({
  type,
  rows,
  cols,
  ports: Array.from({ length: rows * cols }, (_, i) => ({ slot: from + i, number: from + i, row: i % rows, col: Math.floor(i / rows), label: `${from + i}`, kind: type, interface: `Port ${from + i}` })),
  ...x,
});
const device = (groups: Block[], ports: PortDTO[]) => ({ device_id: "d", name: "sw-core-01", kind: "switch", unattached: [], ports, faceplate: { groups, extra: [], look: "silver" } }) as unknown as Ports;
const many = (n: number) => Array.from({ length: n }, (_, i) => port(i + 1));

function expectClearPaths(front: Front) {
  for (const p of front.ports) for (const side of ["top", "bottom"] as const) {
    const { path } = plugInto(front, [p.name!], side, front.w - 24)!;
    const end = path.at(-1)!;
    expect(end.x).toBeCloseTo(p.x + p.w / 2);
    expect(end.y).toBeGreaterThan(HEAD_H + p.y);
    expect(end.y).toBeLessThan(HEAD_H + p.y + p.h);
    for (const [i, a] of path.slice(0, -1).entries()) {
      const b = path[i + 1]!;
      const hit = front.ports.find((q) => q !== p &&
        Math.min(a.x, b.x) < q.x + q.w && Math.max(a.x, b.x) > q.x &&
        Math.min(a.y, b.y) < HEAD_H + q.y + q.h && Math.max(a.y, b.y) > HEAD_H + q.y);
      expect(hit, `${p.name} from ${side}`).toBeUndefined();
    }
  }
}

describe("frontOf", () => {
  it("distinguishes UniFi port numbers on generic fronts and single extra sockets", () => {
    const generic = device([], many(8));
    expect(frontOf(generic)!.ports.map((p) => p.num)).toEqual(["1", "2", "3", "4", "5", "6", "7", "8"]);
    const d = device([block(1, 1, 1, "rj45", { label: "WAN" })], [port(1), port(31)]);
    d.faceplate!.extra = ["Port 31"];
    expect(frontOf(d)!.ports.map((p) => p.num)).toEqual(["WAN", "+31"]);
    expect(frontOf(d)!.ports[1]!.name).toBe("Port 31");
  });

  it("fits any front, with no port on another", () => {
    for (const d of [
      device([block(1, 5)], many(5)),
      device([block(1, 24, 1, "rj45", { cluster_cols: 8 }), block(1, 2, 25, "sfp+")], many(26)),
      device([block(2, 24, 1, "rj45", { cluster_cols: 6 }), block(2, 2, 49, "sfp+", { gap: 1 })], many(52)),
      device([block(2, 12), block(2, 12, 25, "rj45", { break: true })], many(48)),
    ]) {
      const f = frontOf(d)!;
      expect(f.ports).toHaveLength(d.ports.length);
      expect(f.w).toBeLessThanOrEqual(RACK_W);
      expect(HEAD_H + f.h).toBeLessThanOrEqual(NODE_H + 10);
      for (const [i, p] of f.ports.entries()) {
        expect(p.w).toBeGreaterThan(3);
        expect(p.h).toBeGreaterThan(3);
        expect(p.x + p.w).toBeLessThanOrEqual(f.w + 0.1);
        expect(p.y + p.h).toBeLessThanOrEqual(f.h + 0.1);
        for (const q of f.ports.slice(i + 1)) expect(p.x + p.w <= q.x || q.x + q.w <= p.x || p.y + p.h <= q.y || q.y + q.h <= p.y).toBe(true);
      }
    }
  });

  it.each([
    { model: "UDM", groups: [block(4, 1), block(1, 1, 5, "rj45", { break: true })], sfp: false },
    { model: "UDR", groups: [block(2, 1), block(2, 1, 3, "rj45", { break: true }), block(1, 1, 5, "rj45", { break: true })], sfp: false },
    { model: "UDR7", groups: [block(4, 1), block(1, 1, 5, "sfp+", { break: true })], sfp: true },
    { model: "UDR-5G-Max", groups: [block(1, 1), block(3, 1, 2, "rj45", { break: true }), block(1, 1, 5, "sfp+", { break: true })], sfp: true },
  ])("reads the $model column as one numbered row on the map only", ({ groups, sfp }) => {
    const d = device(groups, many(5));
    d.faceplate!.look = "white desk center";
    const original = structuredClone(groups);
    const f = frontOf({ ...d, kind: "router" })!;
    expect(groups).toEqual(original);
    expect(f.ports.map((p) => p.num)).toEqual(["1", "2", "3", "4", "5"]);
    expect(f.ports.map((p) => p.name)).toEqual(d.ports.map((p) => p.name));
    expect(f.ports.map((p) => p.sfp)).toEqual([false, false, false, false, sfp]);
    expect(f.ports.every((p) => p.y === f.ports[0]!.y && !p.under && !p.over && !p.flip)).toBe(true);
    for (const [i, p] of f.ports.slice(1).entries()) expect(p.x).toBeGreaterThan(f.ports[i]!.x + f.ports[i]!.w);
    expect(HEAD_H + f.h).toBeLessThanOrEqual(NODE_H + 10);
    expectClearPaths(f);
  });

  it("keeps a switch's single column vertical", () => {
    const d = device([block(4, 1), block(1, 1, 5, "rj45", { break: true })], many(5));
    d.faceplate!.look = "white desk center";
    const f = frontOf(d)!;
    expect(f.ports.every((p) => p.x === f.ports[0]!.x)).toBe(true);
    for (const [i, p] of f.ports.slice(1).entries()) expect(p.y).toBeGreaterThan(f.ports[i]!.y + f.ports[i]!.h);
  });

  it("gives a port in use its cable's color", () => {
    const f = frontOf(device([block(1, 3)], [port(1, { oper_up: true, speed_mbps: 1000 }), port(2, { speed_mbps: 1000 }), port(3, { oper_up: true })]))!;
    expect(f.ports[0]!.color).toBe(speedColor(1000));
    expect(f.ports[1]!.color).toBeUndefined();
    expect(f.ports[2]!.color).toBeDefined();
    expect(f.up).toBe(2);
    expect(f.finish).toBe("silver");
  });

  it("draws the ports it knows without a front, and nothing without ports", () => {
    expect(frontOf({ ...device([], many(8)), faceplate: null })!.ports).toHaveLength(8);
    expect(frontOf(device([], []))).toBeNull();
  });
});

describe("plugInto", () => {
  const f = frontOf(device([block(2, 12)], many(24)))!;
  const mid = (n: number) => f.ports[n - 1]!.x + f.ports[n - 1]!.w / 2;
  it("goes from the edge into the right socket, from below and from above", () => {
    for (const n of [1, 2, 23, 24])
      for (const side of ["top", "bottom"] as const) {
        const p = plugInto(f, [`Port ${n}`], side, 100)!;
        const [first, last] = [p.path[0]!, p.path.at(-1)!];
        expect(first).toEqual({ x: p.edge, y: side === "top" ? 0 : HEAD_H + f.h });
        const s = f.ports[n - 1]!;
        expect(last.x).toBeCloseTo(mid(n));
        expect(last.y).toBeGreaterThan(HEAD_H + s.y);
        expect(last.y).toBeLessThan(HEAD_H + s.y + s.h);
      }
  });
  it("comes down past the name, not over it", () => {
    expect(plugInto(f, ["Port 1"], "top", 150)!.edge).toBeGreaterThanOrEqual(150);
  });
  it("passes between paired SFP cages and around the offset sockets of a split panel", () => {
    const paired = device([block(2, 4, 1, "sfp+")], many(8));
    const split = device([
      block(1, 4), block(1, 4, 5), block(1, 4, 9), block(1, 4, 13), block(1, 1, 17, "sfp+"),
      block(1, 1, 18, "rj45", { break: true }), block(1, 1, 19), block(1, 1, 20, "sfp+"),
    ], many(20));
    split.faceplate!.look = "white desk right";
    for (const d of [paired, split]) for (const width of [undefined, NODE_W]) {
      const front = frontOf(d, width)!;
      expectClearPaths(front);
    }
  });
  it.each(["top", "bottom"] as const)("connects both rows of a LAG entering from the %s", (side) => {
    const ports = many(8).map((p, i) => i < 2 ? { ...p, bond_parent: "LAG 1" } : p);
    const data = device([block(2, 4)], ports);
    const narrow = frontOf(data)!;
    expect(plugInto(narrow, ["LAG 1"], side, 0)!.more).toHaveLength(1);
    data.faceplate!.look = "silver center";
    const front = frontOf(data)!;
    for (const text of [0, front.w - 24]) {
      const plug = plugInto(front, ["LAG 1", "LAG 1"], side, text)!;
      expect(plug.more).toHaveLength(1);
      const lines = [plug.path, ...plug.more!];
      expect(lines[0]!.slice(0, -2)).toEqual(lines[1]!.slice(0, -2));
      const split = lines[0]!.at(-3)!;
      expect(split.y).toBeCloseTo((lines[0]!.at(-1)!.y + lines[1]!.at(-1)!.y) / 2);
      expect(split.x).toBeLessThan(front.ports[0]!.x);
      for (const [i, line] of lines.entries()) {
        const p = front.ports[i]!;
        const tip = line.at(-1)!;
        expect(tip.x).toBeCloseTo(p.x + p.w / 2);
        expect(tip.y).toBeGreaterThan(HEAD_H + p.y);
        expect(tip.y).toBeLessThan(HEAD_H + p.y + p.h);
        expect(line[0]).toEqual(plug.path[0]);
        for (const [j, a] of line.slice(0, -1).entries()) {
          const b = line[j + 1]!;
          const hit = front.ports.find((q) => q !== p &&
            Math.min(a.x, b.x) < q.x + q.w && Math.max(a.x, b.x) > q.x &&
            Math.min(a.y, b.y) < HEAD_H + q.y + q.h && Math.max(a.y, b.y) > HEAD_H + q.y);
          expect(hit).toBeUndefined();
        }
      }
    }
  });

  it.each(["top", "bottom"] as const)("keeps adjacent middle-column LAGs separate from the %s", (side) => {
    const data = device([block(2, 4)], many(8).map((p, i) => ({
      ...p, bond_parent: i === 2 || i === 3 ? "LAG A" : i === 4 || i === 5 ? "LAG B" : undefined,
    })));
    const front = frontOf(data)!;
    const groups = ["LAG A", "LAG B"].map((n) => plugInto(front, [n], side, 0)!);
    for (const [j, plug] of groups.entries()) {
      expect(plug.more).toHaveLength(1);
      const lines = [plug.path, ...plug.more!];
      expect(lines[0]![1]).toEqual(lines[1]![1]);
      for (const [i, line] of lines.entries()) {
        const port = front.ports[2 + j * 2 + i]!;
        const tip = line.at(-1)!;
        expect(tip.x).toBeCloseTo(port.x + port.w / 2);
        expect(tip.y).toBeCloseTo(HEAD_H + port.y + port.h / 2);
        for (const [k, a] of line.slice(0, -1).entries()) {
          const b = line[k + 1]!;
          expect(front.ports.some((q) => q !== port &&
            Math.min(a.x, b.x) < q.x + q.w && Math.max(a.x, b.x) > q.x &&
            Math.min(a.y, b.y) < HEAD_H + q.y + q.h && Math.max(a.y, b.y) > HEAD_H + q.y)).toBe(false);
        }
      }
    }
    const xs = (plug: typeof groups[number]) => [plug.path, ...plug.more!].flatMap((line) => line.map((p) => p.x));
    expect(Math.max(...xs(groups[0]!))).toBeLessThan(Math.min(...xs(groups[1]!)));
  });

  it("plugs in every cable of a bond, and none it doesn't know", () => {
    expect(plugInto(frontOf(device([block(1, 8)], many(8)))!, ["Port 3", "Port 4"], "bottom", 100)!.more).toHaveLength(1);
    expect(plugInto(f, ["Port 99"], "bottom", 100)).toBeNull();
  });
  it("puts the cables of a bond in its ports when only the bond is known", () => {
    const bonded = frontOf(device([block(1, 8)], many(8).map((p, i) => (i === 2 || i === 3 ? { ...p, bond_parent: "trunk1" } : p))))!;
    const want = plugInto(bonded, ["Port 3", "Port 4"], "bottom", 100);
    expect(want!.more).toHaveLength(1);
    expect(plugInto(bonded, ["trunk1", "trunk1"], "bottom", 100)).toEqual(want); // one name for each cable
    expect(plugInto(bonded, ["trunk2"], "bottom", 100)).toBeNull();
  });
});

describe("frontRooms", () => {
  const card = (x: number, y = 0) => ({ x, y, w: NODE_W, h: NODE_H });
  const over = (a: { x: number; w: number }, b: { x: number; w: number }) => a.x < b.x + b.w && b.x < a.x + a.w;
  it("is whole and centered on its card's place where nothing is beside it", () => {
    expect(frontRooms(new Map([["a", card(100)], ["b", card(100, 200)]]), new Map([["a", RACK_W]])).get("a")).toEqual({ x: 100 - (RACK_W - NODE_W) / 2, w: RACK_W });
  });
  it("moves aside for a card on one side", () => {
    const r = frontRooms(new Map([["a", card(0)], ["b", card(274)]]), new Map([["a", RACK_W]])).get("a")!;
    expect(r.w).toBe(RACK_W);
    expect(r.x + r.w).toBeLessThan(274);
  });
  it("never lies over a card or another front", () => {
    for (const gap of [240, 274, 300, 420, 560]) {
      const cards = new Map(["a", "b", "c", "d"].map((id, i) => [id, card(i * gap)]));
      const rooms = frontRooms(cards, new Map([["a", RACK_W], ["b", RACK_W], ["c", RACK_W]]));
      const all = [...cards].map(([id, b]) => rooms.get(id) ?? b);
      all.forEach((a, i) => all.slice(i + 1).forEach((b) => expect(over(a, b)).toBe(false)));
    }
  });
});

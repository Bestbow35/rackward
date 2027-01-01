// The real front of a switch on the map (decision 0195).
import { describe, expect, it } from "vitest";
import type { MapZone, Ports } from "./api";
import { speedColor } from "./cables";
import { HEAD_H, type Front } from "./front";
import { makeLibrary, sockets, isNetwork, withParts, type Gear, type GearLibrary, type GearPart, type Parts, type Socket } from "./gear";
import { NODE_H, NODE_W } from "./layout";
import { otherFrames } from "./mapZones";
import { faceOf, fullSize, panelFront, panelPlug, panelRooms } from "./panelFront";
import type { Box } from "./snap";
import { squareCables } from "./squareCables";

const jacks = (from: number, n: number, cols = 1, type = "rj45", k = "p"): Socket[] => Array.from({ length: n }, (_, i) => ({ key: `${k}${from + i}`, label: `${from + i}`, type, row: Math.floor(i / cols), col: i % cols }));
const keys = (s: Socket[]) => s.map((x) => x.key);
const [duo, solo, fiber, power] = [jacks(1, 8, 2), jacks(9, 4), jacks(1, 2, 1, "sfp", "s"), jacks(1, 1, 1, "dc", "in")];
/** Two columns back to back, one column beside them, fiber below, and a module: what the real ones are made of. */
const g = {
  id: "a", brand: "X", model: "A", kind: "switch", mm: [90, 130, 150], slots: [{ id: "exp", name: "Module", type: "x" }],
  panel: {
    color: "#b2b2a8",
    sockets: [
      { of: keys(duo), at: [13, 13], size: [26, 60], cols: 2, turn: "out" },
      { of: keys(solo), at: [48, 13], size: [14, 60], turn: "left" },
      { of: keys(fiber), at: [28, 80], size: [10, 30] },
      { of: keys(power), at: [70, 20], size: [12, 20] },
    ],
  },
  faces: { front: { checked: true, lines: [[...[duo, solo, fiber, power].map((ports) => ({ rows: 1, cols: 1, ports })), { rows: 1, cols: 1, slot: "exp", ports: [] }]] } },
} as unknown as Gear;
const module = { id: "m", name: "M8", fits: "x", mm: [52, 130, 150], block: { rows: 8, cols: 1, ports: jacks(1, 8) }, panel: { color: "#b2b2a8", sockets: [{ of: keys(jacks(1, 8)), at: [20, 13], size: [14, 120], turn: "left" }] } } as unknown as GearPart;
const library = makeLibrary([g], [module]);

/** That switch, with a cable in every port for which `linked` says so. */
function live(gear: Gear, lib: GearLibrary, parts?: Parts, linked = (_: number) => true, more = {}): Ports {
  const all = sockets({ front: withParts(gear, parts, lib).front }).filter(isNetwork);
  return {
    kind: "switch",
    ports: all.map((s, i) => ({ name: `if-${s.key}`, kind: s.type, physical: true, oper_up: linked(i), speed_mbps: 1000, links: [], ...more })),
    faceplate: { gear: gear.id, drawn: true, extra: [], groups: [{ ports: all.map((s) => ({ socket: s.key, interface: `if-${s.key}` })) }], override: { parts } },
  } as unknown as Ports;
}
const full = (p: Ports, lib = library) => {
  const face = faceOf(p, lib)!;
  return panelFront(face, fullSize(face).w, fullSize(face).h)!;
};

/** Every cable ends in its own socket, crosses no other one, and leaves the card at a place of its own. */
function expectClear(f: Front) {
  for (const side of ["bottom", "top"] as const) {
    const edges: number[] = [];
    for (const p of f.ports) {
      const plug = panelPlug(f, [p.name!], side, 90)!;
      edges.push(plug.edge);
      expect(plug.path[0]).toEqual({ x: plug.edge, y: side === "top" ? 0 : HEAD_H + f.h });
      const end = plug.path.at(-1)!;
      expect(end.x > p.x && end.x < p.x + p.w && end.y > HEAD_H + p.y && end.y < HEAD_H + p.y + p.h).toBe(true);
      for (const [i, a] of plug.path.slice(0, -1).entries()) {
        const b = plug.path[i + 1]!;
        for (const v of [a, b]) expect(v.x >= 0 && v.x <= f.w).toBe(true);
        const hit = f.ports.find((q) => q !== p && Math.min(a.x, b.x) < q.x + q.w - 0.01 && Math.max(a.x, b.x) > q.x + 0.01 && Math.min(a.y, b.y) < HEAD_H + q.y + q.h - 0.01 && Math.max(a.y, b.y) > HEAD_H + q.y + 0.01);
        expect(hit?.name, `${p.name} from the ${side}`).toBeUndefined();
      }
    }
    edges.sort((a, b) => a - b);
    for (const [i, e] of edges.slice(1).entries()) expect(e - edges[i]!).toBeGreaterThan(1);
  }
}

describe("a real front on the map", () => {
  it("is the panel in proportion, every port at its socket and in its cable's color", () => {
    const f = full(live(g, library, { exp: "m" }, (i) => i < 3));
    expect(f.w).toBeGreaterThanOrEqual(NODE_W);
    expect(f.ports).toHaveLength(22);
    expect(f.up).toBe(3);
    const at = (n: string) => f.ports.find((p) => p.name === n)!;
    const { k, x, y } = f.panel!;
    expect([(at("if-p1").x - x) / k, (at("if-p1").y - y) / k]).toEqual([expect.closeTo(13), expect.closeTo(13)]);
    expect((at("if-exp.p1").x - x) / k).toBeCloseTo(90 + 20);
    expect(at("if-p1").color).toBe(speedColor(1000));
    expect(at("if-p9").color).toBeUndefined();
  });
  it("is only for a model that has one, and not over a layout of the user's own", () => {
    const p = live(g, library);
    expect(faceOf({ ...p, faceplate: { ...p.faceplate!, drawn: undefined } }, library)).toBeNull();
    expect(faceOf(p, makeLibrary([], []))).toBeNull(); // the library isn't there yet
    expect(faceOf(undefined, library)).toBeNull();
  });
  it("leads every cable beside the sockets, not over them", () => {
    for (const parts of [undefined, { exp: "m" }]) expectClear(full(live(g, library, parts)));
  });
  it("gives the cables of a column lanes that don't cross", () => {
    const f = full(live(g, library));
    const column = ["p1", "p3", "p5", "p7"].map((k) => f.ports.find((p) => p.name === `if-${k}`)!);
    const out = (side: "bottom" | "top") => column.map((p) => p.lanes![side].x);
    expect(out("bottom")).toEqual([...out("bottom")].sort((a, b) => a - b)); // the lowest socket's is the nearest
    expect(out("top")).toEqual([...out("top")].sort((a, b) => b - a));
    expect(new Set(out("bottom")).size).toBe(4);
  });
  it("brings the cables of a bond out as one", () => {
    const p = live(g, library);
    p.ports[0]!.bond_parent = p.ports[2]!.bond_parent = "trunk1";
    const f = full(p);
    for (const side of ["bottom", "top"] as const) {
      const plug = panelPlug(f, ["trunk1"], side, 90)!;
      expect(plug.more).toHaveLength(1);
      expect(plug.more![0]![0]!.x).toBe(plug.edge);
    }
    expect(panelPlug(f, ["nowhere"], "bottom", 90)).toBeNull();
  });
});

describe("the room for it", () => {
  const face = faceOf(live(g, library), library)!;
  const card = (x: number, y: number, h = NODE_H): Box => ({ x, y, w: NODE_W, h });
  const room = (cards: Record<string, Box>, faces = ["a"]) => panelRooms(new Map(Object.entries(cards)), new Map(faces.map((id) => [id, face])), new Map());
  it("is as big as it wants where nothing is below it, and smaller above a card", () => {
    expect(room({ a: card(0, 0), b: card(400, 120) }).get("a")).toEqual(fullSize(face));
    const tight = room({ a: card(0, 0), b: card(40, 200) }).get("a")!;
    expect(tight.h).toBeLessThan(200);
    const f = panelFront(face, tight.w, tight.h)!;
    expect(HEAD_H + f.h).toBeLessThanOrEqual(200 - 20);
    expect(f.panel!.k).toBeLessThan(1);
  });
  it("doesn't grow over the frame of a zone it isn't in", () => {
    const zone = (id: string, y: number, members: string[], parent?: string): MapZone => ({ id, name: id, color: "blue", x: 0, y, w: 500, h: 300, locked: false, members, parent });
    const cards = new Map([["a", card(20, 0)], ["b", card(260, 320)]]);
    const front = (zones: MapZone[]) => panelRooms(cards, new Map([["a", face]]), new Map(), otherFrames(zones, cards)).get("a");
    const full = fullSize(face);
    expect(front([zone("rack", 180, ["b"])])!.h).toBeLessThanOrEqual(180 - 20);
    expect(front([zone("rack", 180, ["b"]), zone("shelf", -68, ["a"])])!.h).toBeLessThanOrEqual(180 - 20); // from its own zone
    expect(front([zone("room", -68, ["a"]), zone("rack", 180, ["b"], "room")])!.h).toBeLessThanOrEqual(180 - 20); // nor over one nested beside it
    expect(front([zone("room", -68, []), zone("rack", -68, ["a", "b"], "room")])).toEqual(full); // the zones it is in don't count
    expect(front([zone("rack", -30, ["b"])])).toEqual(full); // it stands on that one already
    expect(front([zone("rack", 130, ["b"])])).toBeUndefined(); // an ordinary card
    cards.set("b", card(260, 248)); // the frame reaches up to where its header needs it
    expect(front([zone("rack", 400, ["b"])])!.h).toBeLessThanOrEqual(180 - 20);
  });
  it("fits between two rows of a map that was tidied up before", () => {
    expect(room({ a: card(0, 0), b: card(0, NODE_H + 80) }).has("a")).toBe(true);
  });
  it("leaves an ordinary card where there is none", () => {
    expect(room({ a: card(0, 0), b: card(0, 130) }).size).toBe(0);
    expect(panelFront(face, NODE_W, 110)).toBeNull();
  });
  it("leaves enough between two cards for a cable from one into the other", () => {
    const f = room({ a: card(0, 0), b: card(0, 234) }).get("a")!;
    const boxes = new Map([["a", card(0, 0, f.h)], ["b", card(0, 234, 200)]]);
    const plug = (at: number) => ({ edge: 100, path: [{ x: 100, y: at }] });
    const c = { id: "c", source: "a", target: "b", offset: 0, aLabel: "", bLabel: "", midLabel: "", backbone: true, aPlug: { bottom: plug(f.h), top: plug(0) }, bPlug: { bottom: plug(200), top: plug(0) } };
    const line = squareCables(boxes, [c]).lines.get("c")!;
    for (const p of line) expect(p.y >= f.h && p.y <= 234).toBe(true); // down between them, not around
  });
});

import { describe, expect, it } from "vitest";

import type { TopoNode } from "./api";
import {
  dropRules,
  groupPositions,
  groupSize,
  gridPositions,
  keepSide,
  nearestFree,
  NODE_H,
  NODE_W,
  placeNew,
  placeOnAir,
  sideCorner,
  sideOf,
  strayMembers,
  makeRoom, spanOf, type Space,
  treeLayout,
  wholeGroups,
  wholeWiFiOf,
  type Drop,
  type Join,
} from "./layout";

const node = (id: string, kind: string): TopoNode => ({ id, kind, name: id }) as TopoNode;
const join = (a: string, b: string): Join => ({ a: { device_id: a }, b: { device_id: b } });

/** A router, a switch, two access points and a second switch, with devices on the access points. */
function lab(onAP1: number, onAP2 = 3) {
  const nodes = [node("rt", "router"), node("sw", "switch"), node("ap1", "ap"), node("ap2", "ap"), node("sw2", "switch")];
  const links = [join("rt", "sw"), join("sw", "ap1"), join("sw", "ap2"), join("sw", "sw2")];
  for (let i = 0; i < onAP1; i++) (nodes.push(node(`c${i}`, "client")), links.push(join("ap1", `c${i}`)));
  for (let i = 0; i < onAP2; i++) (nodes.push(node(`d${i}`, "client")), links.push(join("ap2", `d${i}`)));
  for (let i = 0; i < 5; i++) (nodes.push(node(`e${i}`, "client")), links.push(join("sw2", `e${i}`)));
  return { nodes, links };
}

/** Pairs that cover each other: a client (c0, d1, e2) is a pill, the rest are cards. */
const overlapping = (ps: Map<string, { x: number; y: number }>) => {
  const all = [...ps.entries()];
  const h = (id: string) => (/^[cde]\d/.test(id) ? 38 : NODE_H);
  let n = 0;
  for (let i = 0; i < all.length; i++)
    for (let j = i + 1; j < all.length; j++)
      if (Math.abs(all[i]![1].x - all[j]![1].x) < NODE_W && all[i]![1].y < all[j]![1].y + h(all[j]![0]) && all[j]![1].y < all[i]![1].y + h(all[i]![0])) n++;
  return n;
};

describe("treeLayout", () => {
  it("stands an access point's devices in one column under it", () => {
    const { nodes, links } = lab(5);
    const p = treeLayout(nodes, links);
    const ap = p.get("ap2")!;
    const xs = new Set(["d0", "d1", "d2"].map((id) => p.get(id)!.x));
    expect(xs.size).toBe(1);
    expect(Math.abs([...xs][0]! - ap.x)).toBeLessThan(NODE_W / 2);
    const ys = ["d0", "d1", "d2"].map((id) => p.get(id)!.y);
    expect(ys).toEqual([...ys].sort((a, b) => a - b));
    expect(ys[0]).toBeGreaterThan(ap.y);
  });

  it("starts a second column only past eight, and nothing overlaps", () => {
    const { nodes, links } = lab(11);
    const p = treeLayout(nodes, links);
    const cols = new Set(Array.from({ length: 11 }, (_, i) => p.get(`c${i}`)!.x));
    expect(cols.size).toBe(2);
    expect(lab(8).nodes.length).toBeGreaterThan(0);
    const eight = treeLayout(lab(8).nodes, lab(8).links);
    expect(new Set(Array.from({ length: 8 }, (_, i) => eight.get(`c${i}`)!.x)).size).toBe(1);
    expect(overlapping(p)).toBe(0);
  });

  it("stacks a switch's clients in one column, and its short cards three to a column", () => {
    const { nodes, links } = lab(2);
    for (let i = 0; i < 4; i++) (nodes.push(node(`x${i}`, "other")), links.push(join("sw2", `x${i}`)));
    const p = treeLayout(nodes, links);
    expect(new Set(Array.from({ length: 5 }, (_, i) => p.get(`e${i}`)!.x)).size).toBe(1);
    expect(new Set(Array.from({ length: 4 }, (_, i) => p.get(`x${i}`)!.x)).size).toBe(2);
    expect(overlapping(p)).toBe(0);
  });

  it("gives a card with a list its own column and puts nothing under it", () => {
    const { nodes, links } = lab(2);
    nodes.push(node("pve", "server"), node("cam", "other"));
    links.push(join("sw", "pve"), join("sw", "cam"));
    const p = treeLayout(nodes, links, (id) => (id === "pve" ? 300 : 0));
    const at = p.get("pve")!;
    const under = [...p].filter(([id, q]) => id !== "pve" && Math.abs(q.x - at.x) < NODE_W && q.y > at.y && q.y < at.y + NODE_H + 300);
    expect(under).toEqual([]);
  });

  it("stands a few unlinked devices beside the router, and many in a grid after the rest", () => {
    const few = lab(2);
    few.nodes.push(node("ups", "other"), node("pdu", "other"));
    const p = treeLayout(few.nodes, few.links);
    const right = Math.max(...[...p].filter(([id]) => !["ups", "pdu"].includes(id)).map(([, q]) => q.x));
    expect(p.get("ups")!.y).toBe(p.get("rt")!.y);
    expect(p.get("ups")!.x).toBeLessThanOrEqual(right);
    expect(overlapping(p)).toBe(0);
    const many = lab(2);
    for (let i = 0; i < 9; i++) many.nodes.push(node(`u${i}`, "other"));
    expect(overlapping(treeLayout(many.nodes, many.links))).toBe(0);
  });

  it("sorts names naturally", () => {
    const { nodes, links } = lab(11);
    const p = treeLayout(nodes, links);
    // c2 stands above c10 in the column
    expect(p.get("c2")!.y).toBeLessThan(p.get("c10")!.y);
  });
});

describe("devices without a known cable", () => {
  it("don't lie under a taller one above them, like a Docker host with its containers", () => {
    const nodes = [node("rt", "router"), node("sw", "switch"), node("docker", "server"), node("x1", "other"), node("x2", "other"), node("x3", "other")];
    const extra = (id: string) => (id === "docker" ? 150 : 0);
    const p = treeLayout(nodes, [join("rt", "sw")], extra);
    const d = p.get("docker")!;
    for (const id of ["x1", "x2", "x3"]) {
      const at = p.get(id)!;
      expect(at.x !== d.x || at.y >= d.y + NODE_H + 150, id).toBe(true);
    }
  });
});

describe("placeNew", () => {
  it("puts a new device at the bottom of its access point's column", () => {
    const { nodes, links } = lab(5);
    const placed = treeLayout(nodes, links);
    const more = [...nodes, node("new", "client")];
    const p = placeNew(more, [...links, join("ap2", "new")], placed).get("new")!;
    const ap = placed.get("ap2")!;
    const lowest = Math.max(...["d0", "d1", "d2"].map((id) => placed.get(id)!.y));
    expect(p.x).toBe(placed.get("d0")!.x);
    expect(Math.abs(p.x - ap.x)).toBeLessThan(NODE_W / 2);
    expect(p.y).toBeGreaterThan(lowest);
    expect(p.y - lowest).toBeLessThan(NODE_H); // right under the last one
  });

  it("never moves what is placed", () => {
    const { nodes, links } = lab(3);
    const placed = treeLayout(nodes, links);
    expect(placeNew(nodes, links, placed).size).toBe(0);
  });
});

describe("gridPositions", () => {
  const box = (id: string, x: number, y: number, w = NODE_W, h = NODE_H) => ({ id, x, y, w, h });
  const six = [box("a", 0, 0), box("b", 10, 5), box("c", 20, 9), box("d", 30, 4), box("e", 40, 2), box("f", 50, 1)];

  it("makes N columns and grows downward without limit", () => {
    const p = gridPositions(six, { by: "columns", count: 3, gapX: 10, gapY: 6 });
    const xs = new Set([...p.values()].map((q) => q.x));
    const ys = new Set([...p.values()].map((q) => q.y));
    expect(xs.size).toBe(3);
    expect(ys.size).toBe(2);
    const more = gridPositions([...six, box("g", 60, 0), box("h", 70, 0), box("i", 80, 0)], { by: "columns", count: 3, gapX: 10, gapY: 6 });
    expect(new Set([...more.values()].map((q) => q.x)).size).toBe(3);
    expect(new Set([...more.values()].map((q) => q.y)).size).toBe(3);
  });

  it("makes N rows and grows sideways without limit", () => {
    const p = gridPositions(six, { by: "rows", count: 2, gapX: 10, gapY: 6 });
    expect(new Set([...p.values()].map((q) => q.y)).size).toBe(2);
    expect(new Set([...p.values()].map((q) => q.x)).size).toBe(3);
    const more = gridPositions([...six, box("g", 60, 0), box("h", 70, 0)], { by: "rows", count: 2, gapX: 10, gapY: 6 });
    expect(new Set([...more.values()].map((q) => q.x)).size).toBe(4);
  });

  it("one row and one column are the extremes", () => {
    const row = gridPositions(six, { by: "rows", count: 1, gapX: 10, gapY: 6 });
    expect(new Set([...row.values()].map((q) => q.y)).size).toBe(1);
    const col = gridPositions(six, { by: "columns", count: 1, gapX: 10, gapY: 6 });
    expect(new Set([...col.values()].map((q) => q.x)).size).toBe(1);
  });

  it("uses the spacing asked for, in each direction on its own", () => {
    const p = gridPositions([box("a", 0, 0), box("b", 0, 0), box("c", 0, 0), box("d", 0, 0)], { by: "columns", count: 2, gapX: 30, gapY: 7 });
    const at = (id: string) => p.get(id)!;
    expect(at("b").x - at("a").x).toBe(NODE_W + 30);
    expect(at("c").y - at("a").y).toBe(NODE_H + 7);
    const tight = gridPositions([box("a", 0, 0), box("b", 0, 0)], { by: "rows", count: 1, gapX: 0, gapY: 0 });
    expect(tight.get("b")!.x - tight.get("a")!.x).toBe(NODE_W);
  });

  it("sizes a column by its widest card and a row by its tallest", () => {
    const p = gridPositions([box("a", 0, 0, 200, 300), box("b", 0, 0, 200, 80), box("c", 0, 0, 200, 80), box("d", 0, 0, 200, 80)], { by: "columns", count: 2, gapX: 0, gapY: 10 });
    // a and b share row 0 (300 tall): c and d start below it, not below b
    expect(p.get("c")!.y).toBe(310);
    expect(p.get("d")!.y).toBe(310);
  });

  it("starts at the top-left of where they were and never asks for more rows than devices", () => {
    const p = gridPositions([box("a", 500, 400), box("b", 900, 100)], { by: "columns", count: 9, gapX: 24, gapY: 16 });
    expect(Math.min(...[...p.values()].map((q) => q.x))).toBe(500);
    expect(Math.min(...[...p.values()].map((q) => q.y))).toBe(100);
    expect(new Set([...p.values()].map((q) => q.y)).size).toBe(1);
  });
});

describe("groupPositions", () => {
  const pill = (id: string, name = id, w = 200, h = 34) => ({ id, name, w, h });
  const grid = { by: "columns" as const, count: 2, gapX: 10, gapY: 6 };
  const at = { x: 100, y: 500 };

  it("sets an access point's devices out by name from the Wi-Fi group's corner, wherever they stand", () => {
    const p = groupPositions([pill("x", "phone-10"), pill("y", "phone-2"), pill("z", "phone-1")], grid, at);
    expect(p.get("z")).toEqual({ x: 100, y: 500 }); // phone-1
    expect(p.get("y")).toEqual({ x: 310, y: 500 }); // phone-2
    expect(p.get("x")).toEqual({ x: 100, y: 540 }); // phone-10: natural order, next row
  });

  it("slots a newcomer in by name and closes the gap when one leaves", () => {
    const three = groupPositions([pill("a", "cam"), pill("c", "tv"), pill("d", "watch")], grid, at);
    const four = groupPositions([pill("a", "cam"), pill("b", "phone"), pill("c", "tv"), pill("d", "watch")], grid, at);
    expect(four.get("b")).toEqual(three.get("c")); // phone takes tv's place, tv moves on
    expect(four.get("c")).toEqual(three.get("d"));
    const left = groupPositions([pill("a", "cam"), pill("d", "watch")], grid, at);
    expect(left.get("d")).toEqual(three.get("c")); // tv left: watch moves up
  });

  it("fills rows as Line up does, and grows as far as it needs", () => {
    const p = groupPositions(["a", "b", "c", "d", "e"].map((x) => pill(x)), { by: "rows", count: 2, gapX: 0, gapY: 0 }, at);
    expect(new Set([...p.values()].map((q) => q.y)).size).toBe(2);
    expect(new Set([...p.values()].map((q) => q.x)).size).toBe(3);
  });

  it("is the same grid Line up makes, at the same corner", () => {
    const items = [pill("a"), pill("b"), pill("c")];
    const lined = gridPositions(items.map((i, n) => ({ ...i, x: at.x + n, y: at.y })), grid);
    const kept = groupPositions(items, grid, at);
    for (const i of items) expect(kept.get(i.id)).toEqual(lined.get(i.id));
  });

  it("an empty Wi-Fi group places nothing", () => {
    expect(groupPositions([], grid, at).size).toBe(0);
  });
});

describe("groupSize", () => {
  const cell = { w: 200, h: 35 };
  it("is the grid its devices fill", () => {
    // 12 devices in 2 columns: 6 rows
    expect(groupSize(12, { by: "columns", count: 2, gapX: 24, gapY: 16 }, cell)).toEqual({ w: 424, h: 6 * 35 + 5 * 16 });
    // 5 devices in 2 rows: 3 columns
    expect(groupSize(5, { by: "rows", count: 2, gapX: 10, gapY: 0 }, cell)).toEqual({ w: 3 * 200 + 2 * 10, h: 70 });
  });
  it("never more columns or rows than devices, and an empty Wi-Fi group still takes a cell", () => {
    expect(groupSize(2, { by: "columns", count: 4, gapX: 24, gapY: 16 }, cell)).toEqual({ w: 424, h: 35 });
    expect(groupSize(0, { by: "columns", count: 3, gapX: 24, gapY: 16 }, cell)).toEqual({ w: 200, h: 35 });
  });
});

describe("nearestFree", () => {
  const ap = { x: 1000, y: 300, w: NODE_W, h: NODE_H };
  const clear = (a: { x: number; y: number; w: number; h: number }, b: typeof a) => a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;
  it("puts a block just below its access point, centred, on an empty map", () => {
    const s = nearestFree(ap, 424, 100, [ap]);
    expect(s.x + s.w / 2).toBe(ap.x + ap.w / 2);
    // 50 px below it, to within the search's 40 px step
    expect(s.y).toBeGreaterThanOrEqual(ap.y + ap.h + 50);
    expect(s.y).toBeLessThan(ap.y + ap.h + 90);
  });
  it("keeps clear of what is already there", () => {
    const under = { x: 950, y: 420, w: 300, h: 200 };
    const s = nearestFree(ap, 424, 100, [ap, under]);
    expect(clear(s, under)).toBe(true);
    expect(clear(s, ap)).toBe(true);
  });
});

describe("dropRules", () => {
  const p = (x: number, y: number) => ({ x, y });
  // ap1 at (0, 0) has a Wi-Fi group of phone-a and phone-b; tablet is on ap1 but taken out; cam is cabled.
  const base = (): Drop => ({
    dragged: new Map(),
    carried: new Map(),
    pinned: new Set(["tablet"]),
    members: new Map([
      ["phone-a", "ap1"],
      ["phone-b", "ap1"],
    ]),
    groups: new Map([["ap1", p(0, 0)]]),
  });

  it("saves a device that isn't in a Wi-Fi group where it was dropped", () => {
    const d = base();
    d.dragged.set("cam", p(10, 20));
    expect(dropRules(d)).toEqual({ saves: new Map([["cam", p(10, 20)]]), moved: [], takeOut: [] });
  });

  it("carry: the access point's place is saved; its pinned Wi-Fi devices go along and are saved, the rest aren't", () => {
    const d = base();
    d.dragged.set("ap1", p(100, 0));
    d.carried.set("tablet", { ap: "ap1", at: p(140, 120) });
    d.carried.set("laptop", { ap: "ap1", at: p(100, 120) }); // in the usual block: placed under ap1 again
    d.carried.set("phone-a", { ap: "ap1", at: p(80, 200) }); // in the group: it goes with ap1
    d.carried.set("phone-b", { ap: "ap1", at: p(300, 200) });
    const r = dropRules(d);
    expect(r.saves).toEqual(
      new Map([
        ["ap1", p(100, 0)],
        ["tablet", p(140, 120)],
      ]),
    );
    expect(r.moved).toEqual([]);
    expect(r.takeOut).toEqual([]);
  });

  it("carry: a Wi-Fi group's devices dragged along with their access point aren't saved", () => {
    const d = base();
    d.dragged.set("ap1", p(100, 0)).set("phone-a", p(80, 200)).set("phone-b", p(300, 200));
    expect(dropRules(d)).toEqual({ saves: new Map([["ap1", p(100, 0)]]), moved: [], takeOut: [] });
  });

  it("move the group: all its devices dragged together save its new corner relative to the access point, rounded", () => {
    const d = base();
    d.groups.set("ap1", p(10, 5));
    d.dragged.set("phone-a", p(-40.4, 130.6)).set("phone-b", p(170, 130.6)).set("cam", p(1, 2));
    expect(dropRules(d)).toEqual({ saves: new Map([["cam", p(1, 2)]]), moved: [{ ap: "ap1", dx: -50, dy: 126 }], takeOut: [] });
  });

  it("remove some: part of a Wi-Fi group dragged is to be asked about, and saved where it was dropped meanwhile", () => {
    const d = base();
    d.dragged.set("phone-b", p(500, 500));
    expect(dropRules(d)).toEqual({ saves: new Map([["phone-b", p(500, 500)]]), moved: [], takeOut: [{ ap: "ap1", ids: ["phone-b"] }] });
  });

  it("each access point's Wi-Fi group is decided on its own", () => {
    const d = base();
    d.members.set("tv", "ap2").set("speaker", "ap2");
    d.groups.set("ap2", p(400, 0));
    d.dragged.set("phone-a", p(0, 200)).set("tv", p(400, 300)).set("speaker", p(600, 300));
    const r = dropRules(d);
    expect(r.saves).toEqual(new Map([["phone-a", p(0, 200)]]));
    expect(r.moved).toEqual([{ ap: "ap2", dx: 0, dy: 300 }]);
    expect(r.takeOut).toEqual([{ ap: "ap1", ids: ["phone-a"] }]);
  });

  it("a device whose access point isn't on the map now (no place known) is put back, not saved", () => {
    const d = base();
    d.groups.delete("ap1");
    d.dragged.set("phone-a", p(9, 9));
    expect(dropRules(d)).toEqual({ saves: new Map(), moved: [], takeOut: [] });
  });
});

describe("wholeWiFiOf", () => {
  // ap1 has phone-a, phone-b and tablet (taken out of its group); ap2 has tv.
  const apOf = new Map([
    ["phone-a", "ap1"],
    ["phone-b", "ap1"],
    ["tablet", "ap1"],
    ["tv", "ap2"],
  ]);
  const ofAP = (ap: string) => (ap === "ap1" ? ["phone-a", "phone-b"] : ap === "ap2" ? ["tv"] : []);

  it("is the access point when every one of its Wi-Fi devices is picked, in any order", () => {
    expect(wholeWiFiOf(["phone-b", "phone-a"], apOf, ofAP)).toBe("ap1");
    expect(wholeWiFiOf(["tv"], apOf, ofAP)).toBe("ap2");
  });

  it("is none for some of them, one taken out besides, another access point's, a cabled device, or nothing", () => {
    expect(wholeWiFiOf(["phone-a"], apOf, ofAP)).toBeNull();
    expect(wholeWiFiOf(["phone-a", "phone-b", "tablet"], apOf, ofAP)).toBeNull();
    expect(wholeWiFiOf(["phone-a", "phone-b", "tv"], apOf, ofAP)).toBeNull();
    expect(wholeWiFiOf(["phone-a", "phone-b", "cam"], apOf, ofAP)).toBeNull();
    expect(wholeWiFiOf(["cam", "phone-a", "phone-b"], apOf, ofAP)).toBeNull();
    expect(wholeWiFiOf([], apOf, ofAP)).toBeNull();
  });
});

describe("wholeGroups", () => {
  // ap1's Wi-Fi group is phone-a, phone-b and tv; ap2's is laptop alone. sw and nas are cabled.
  const members = new Map([
    ["phone-a", "ap1"],
    ["phone-b", "ap1"],
    ["tv", "ap1"],
    ["laptop", "ap2"],
  ]);
  const set = (...ids: string[]) => new Set(ids);

  it("picking one device of a Wi-Fi group picks the whole group", () => {
    expect(wholeGroups(set("sw"), set("sw", "phone-b"), members)).toEqual(set("sw", "phone-a", "phone-b", "tv"));
    expect(wholeGroups(set(), set("laptop"), members)).toEqual(set("laptop"));
  });

  it("a box over part of a group picks the whole group", () => {
    expect(wholeGroups(set(), set("nas", "tv", "phone-a"), members)).toEqual(set("nas", "tv", "phone-a", "phone-b"));
  });

  it("dropping one device of a picked group drops the whole group, and nothing else", () => {
    expect(wholeGroups(set("sw", "phone-a", "phone-b", "tv"), set("sw", "phone-a", "tv"), members)).toEqual(set("sw"));
  });

  it("leaves picks without Wi-Fi group devices as they are", () => {
    expect(wholeGroups(set("sw"), set("sw", "nas"), members)).toEqual(set("sw", "nas"));
    expect(wholeGroups(set("sw", "nas"), set("nas"), members)).toEqual(set("nas"));
  });

  it("each group on its own: dropping one doesn't touch another that is picked", () => {
    expect(wholeGroups(set("phone-a", "phone-b", "tv", "laptop"), set("phone-a", "phone-b", "laptop"), members)).toEqual(set("laptop"));
  });
});

describe("strayMembers", () => {
  const groups = [
    { ap_id: "ap1", out: ["tablet"] },
    { ap_id: "ap2", out: [] },
  ];

  it("lists devices with a place of their own on an access point with a Wi-Fi group that aren't taken out", () => {
    const pinned = [
      { id: "phone-a", ap: "ap1" }, // lined up before 0062: out of the grid, not listed
      { id: "tablet", ap: "ap1" }, // taken out properly
      { id: "tv", ap: "ap2" },
      { id: "laptop", ap: "ap3" }, // no Wi-Fi group on ap3: an ordinary placed device
    ];
    expect(strayMembers(pinned, groups)).toEqual([
      { ap: "ap1", ids: ["phone-a"] },
      { ap: "ap2", ids: ["tv"] },
    ]);
  });

  it("is nothing when every placed device is accounted for", () => {
    expect(strayMembers([{ id: "tablet", ap: "ap1" }], groups)).toEqual([]);
    expect(strayMembers([], groups)).toEqual([]);
  });
});

describe("sides of an access point", () => {
  const ap = { x: 0, y: 0, w: 200, h: 80 };
  const size = { w: 400, h: 100 };

  it("puts a block centred on each side, the gap away", () => {
    expect(sideCorner("below", ap, size)).toEqual({ x: -100, y: 130 });
    expect(sideCorner("above", ap, size)).toEqual({ x: -100, y: -150 });
    expect(sideCorner("left", ap, size)).toEqual({ x: -450, y: -10 });
    expect(sideCorner("right", ap, size)).toEqual({ x: 250, y: -10 });
  });

  it("tells each of those sides back", () => {
    for (const side of ["below", "above", "left", "right"] as const) {
      expect(sideOf(ap, { ...sideCorner(side, ap, size), ...size })).toBe(side);
    }
  });

  it("goes by the gap, not the centres: a wide block just under the access point is below it", () => {
    expect(sideOf(ap, { x: 150, y: 90, w: 900, h: 40 })).toBe("below");
    expect(sideOf(ap, { x: -700, y: -60, w: 400, h: 300 })).toBe("left");
  });

  it("keeps the edge facing the access point where it was as the block changes size", () => {
    const was = { x: -100, y: 130, w: 400, h: 100 };
    const now = { w: 200, h: 300 };
    expect(keepSide("below", was, now)).toEqual({ x: 0, y: 130 }); // top's middle stays
    expect(keepSide("above", was, now)).toEqual({ x: 0, y: -70 }); // bottom stays at 230
    expect(keepSide("left", was, now)).toEqual({ x: 100, y: 30 }); // right edge stays at 300
    expect(keepSide("right", was, now)).toEqual({ x: -100, y: 30 }); // left edge stays at -100
  });
});

describe("treeLayout on a large network", () => {
  // A router, a core switch and n access switches with an access point and a client each.
  const wide = (n: number) => {
    const ids = Array.from({ length: n }, (_, i) => i);
    return {
      nodes: [node("rt", "router"), node("core", "switch"), ...ids.flatMap((i) => [node(`s${i}`, "switch"), node(`a${i}`, "ap"), node(`c${i}`, "client")])],
      links: [join("rt", "core"), ...ids.flatMap((i) => [join("core", `s${i}`), join(`s${i}`, `a${i}`), join(`s${i}`, `c${i}`)])],
    };
  };
  const size = (ps: Map<string, { x: number; y: number }>) => {
    const xs = [...ps.values()].map((p) => p.x);
    const ys = [...ps.values()].map((p) => p.y);
    return { w: Math.max(...xs) - Math.min(...xs) + NODE_W, h: Math.max(...ys) - Math.min(...ys) + NODE_H };
  };
  it("keeps one row while it is no wider than eight columns", () => {
    const { nodes, links } = wide(4);
    const ps = treeLayout(nodes, links);
    expect(new Set([0, 1, 2, 3].map((i) => ps.get(`s${i}`)!.y)).size).toBe(1);
  });
  it("goes on in more rows past that, and nothing overlaps", () => {
    const { nodes, links } = wide(14);
    const ps = treeLayout(nodes, links);
    expect(new Set(nodes.filter((n) => n.id.startsWith("s")).map((n) => ps.get(n.id)!.y)).size).toBeGreaterThan(1);
    const { w, h } = size(ps);
    expect(w / h).toBeLessThan(3); // one row would be 28 columns, about 17 to 1
    const at = [...ps.values()];
    for (const [i, a] of at.entries()) for (const b of at.slice(i + 1)) expect(Math.abs(a.x - b.x) >= NODE_W - 30 || Math.abs(a.y - b.y) >= 46).toBe(true);
  });

  it("moves what a card grew over out of its way, and what that covers", () => {
    const box = (x: number, y: number, w = 230, h = 100): Space => ({ x, y, w, h });
    const all: [string, Space][] = [["pve", box(0, 0, 400, 300)], ["nas", box(280, 0)], ["ws", box(530, 0)], ["ilo", box(0, 200)], ["far", box(0, 900)], ["under", box(20, 50)]];
    const to = makeRoom(new Map(all), "pve", box(0, 0, 230, 150));
    expect(Object.fromEntries(to)).toEqual({ nas: { x: 424, y: 0 }, ws: { x: 678, y: 0 }, ilo: { x: 0, y: 324 } });
    expect(makeRoom(new Map(all), "pve", box(0, 0, 400, 300)).size).toBe(0); // it didn't grow
  });

  it("gives a card that was made wider the columns it needs", () => {
    expect([230, 246, 250, 520, 521].map(spanOf)).toEqual([1, 1, 2, 2, 3]);
    const nodes = [node("sw", "switch"), node("a", "server"), node("big", "server"), node("z", "server")];
    const ps = treeLayout(nodes, [join("sw", "a"), join("sw", "big"), join("sw", "z")], () => 200, (id) => (id === "big" ? spanOf(700) : 1));
    const x = (id: string) => ps.get(id)!.x;
    const mid = x("big") + NODE_W / 2; // it reaches 350 to each side of that
    expect(mid - 350).toBeGreaterThan(x("a") + NODE_W);
    expect(mid + 350).toBeLessThan(x("z"));
  });

  it("puts a second row where its cables pass between the devices above, also under wide fronts", () => {
    for (const span of [() => 1, (id: string) => (id === "sw" || id === "big" ? 2 : 1)]) {
      const nodes = [node("rt", "router"), node("sw", "switch"), node("big", "switch"), node("lite", "switch")];
      const links = [join("rt", "sw"), join("sw", "big"), join("sw", "lite")];
      for (const s of ["big", "lite"]) for (let i = 0; i < 7; i++) (nodes.push(node(`${s}${i}`, "ap")), links.push(join(s, `${s}${i}`)));
      for (let i = 0; i < 6; i++) (nodes.push(node(`cam${i}`, "other")), links.push(join("sw", `cam${i}`)));
      for (let i = 0; i < 6; i++) (nodes.push(node(`c${i}`, "client")), links.push(join("sw", `c${i}`)));
      const ps = treeLayout(nodes, links, () => 0, span);
      const c = ps.get("c0")!;
      const way = c.x - 16;
      const above = nodes.filter((n) => n.kind !== "client" && ps.get(n.id)!.y > ps.get("sw")!.y && ps.get(n.id)!.y < c.y);
      expect(above.length).toBeGreaterThan(5); // it is a second row
      for (const n of above) {
        const side = span(n.id) > 1 ? 145 : 0;
        const x = ps.get(n.id)!.x;
        expect(way > x - side && way < x + NODE_W + side, `${n.id} is over the cable`).toBe(false);
      }
    }
  });
});

it("sets an access point's Wi-Fi devices out clear of the zones it isn't in", () => {
  const ap = { x: 0, y: 0, w: NODE_W, h: NODE_H };
  const devices = [1, 2, 3].map((n) => ({ id: `phone${n}`, ap: "ap", name: `phone${n}` }));
  const zone = { x: -100, y: NODE_H + 20, w: 600, h: 400 }; // right under it, with no card in the way
  const onZone = (ps: Map<string, { x: number; y: number }>) => [...ps.values()].some((p) => p.x < zone.x + zone.w && p.x > zone.x - NODE_W && p.y < zone.y + zone.h && p.y > zone.y - 30);
  expect(onZone(placeOnAir(devices, new Map([["ap", ap]]), new Map()))).toBe(true);
  const clear = placeOnAir(devices, new Map([["ap", ap]]), new Map(), (id) => (id === "ap" ? [zone] : []));
  expect(clear.size).toBe(3);
  expect(onZone(clear)).toBe(false);
});

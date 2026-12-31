// The numbers and names on a drawn front on the map (decision 0195).
import { describe, expect, it } from "vitest";
import type { Panel, Socket } from "./gear";
import { bankOf, LARGE, meet, panelLabels, plainMarks, SMALL, type Label, type Spot } from "./panelLabels";
import type { Box } from "./snap";

/** Columns of sockets on one plate, `size` px each. */
function plate(cols: { x: number; from: number; n: number; type?: string; iface?: string }[], cabled: number[] = [], size = 15): Spot[] {
  return cols.flatMap(({ x, from, n, type = "rj45", iface = "GigabitEthernet1/" }, frame) =>
    Array.from({ length: n }, (_, i): Spot => ({
      x, y: 20 + i * size, w: size, h: size, plate: 0, frame, away: 1, cabled: cabled.includes(from + i), iface: `${iface}${from + i}`,
      socket: { key: `p${from + i}`, label: `${from + i}`, type, row: i, col: 0 } as Socket,
    })),
  );
}
const whole: Box[] = [{ x: 0, y: 0, w: 120, h: 170 }];
/** Its cable goes down on its left. */
const cable = (s: Spot): Box[] => [{ x: s.x - 4, y: s.y + s.h / 2, w: 3, h: 170 - s.y }, { x: s.x - 4, y: s.y + s.h / 2 - 1.5, w: s.w / 2 + 4, h: 3 }];
const numbers = (ls: Label[]) => ls.filter((l) => l.look !== "head");
const texts = (ls: Label[]) => numbers(ls).map((l) => Number(l.text)).sort((a, b) => a - b);

describe("the numbers on a drawn front", () => {
  it("are beside the sockets, on the side without the cables, those in use in a tag", () => {
    const spots = plate([{ x: 50, from: 3, n: 8 }], [4, 7]);
    const cables = spots.filter((s) => s.cabled).flatMap(cable);
    const ls = panelLabels(spots, whole, [], cables);
    expect(texts(ls)).toEqual([3, 4, 5, 6, 7, 8, 9, 10]);
    for (const l of numbers(ls)) {
      expect(l.x).toBeGreaterThan(65);
      expect(l.size).toBe(LARGE);
      expect(l.look).toBe(l.spot!.cabled ? "tag" : "num");
      expect(cables.some((c) => meet(c, l))).toBe(false);
    }
  });
  it("are never nearer to another socket than to their own", () => {
    const spots = plate([{ x: 30, from: 1, n: 4 }, { x: 45, from: 5, n: 4 }], [1, 2, 3, 4]);
    const ls = panelLabels(spots, whole, [], spots.filter((s) => s.cabled).flatMap(cable));
    expect(texts(ls)).toEqual([1, 2, 3, 4, 5, 6, 7, 8]);
    for (const l of numbers(ls)) {
      const far = (s: Spot) => Math.hypot(s.x + s.w / 2 - l.x - l.w / 2, s.y + s.h / 2 - l.y - l.h / 2);
      expect([...spots].sort((a, b) => far(a) - far(b))[0]!.socket!.label).toBe(l.text);
    }
  });
  it("are in the empty sockets where the cables take the room beside them", () => {
    const spots = plate([{ x: 30, from: 1, n: 4 }], [1]);
    const all = [{ x: 0, y: 0, w: 28, h: 170 }, { x: 47, y: 0, w: 73, h: 170 }];
    const ls = panelLabels(spots, whole, [], all);
    expect(ls.filter((l) => l.look === "in").map((l) => l.text)).toEqual(["2", "3", "4"]);
    expect(ls.find((l) => l.text === "1")!.look).toBe("tag");
  });
  it("are only at the cables when a front is too small for all of them", () => {
    const spots = plate([{ x: 12, from: 9, n: 8 }], [10, 12], 5.8);
    const ls = panelLabels(spots, [{ x: 10, y: 0, w: 10, h: 80 }], [], []);
    expect(texts(ls)).toEqual([10, 12]);
    for (const l of numbers(ls)) expect(l.size).toBeGreaterThanOrEqual(SMALL);
  });
});

describe("the names on it", () => {
  it("tells two banks with the same numbers apart", () => {
    expect(["GigabitEthernet1/6", "Gi2/6", "FastEthernet1/1", "Te1/0/3", "port7", "MGMT", undefined].map(bankOf)).toEqual(["Gi1", "Gi2", "Fa1", "Te1/0", "", "", ""]);
    const spots = [...plate([{ x: 30, from: 1, n: 4 }]), ...plate([{ x: 80, from: 1, n: 4, iface: "GigabitEthernet2/" }]).map((s) => ({ ...s, frame: 1 }))];
    const heads = panelLabels(spots, whole, [], []).filter((l) => l.look === "head");
    expect(heads.map((h) => h.text)).toEqual(["Gi1", "Gi2"]);
    for (const h of heads) expect(h.y + h.h).toBeLessThan(20);
  });
  it("names a bank once, and the next one below it only when it is another", () => {
    const below = (iface: string) => [...plate([{ x: 30, from: 1, n: 2 }]), ...plate([{ x: 30, from: 3, n: 2, iface }]).map((s) => ({ ...s, frame: 1, y: s.y + 60 }))];
    const heads = (iface: string) => panelLabels(below(iface), whole, [], []).filter((l) => l.look === "head").map((l) => l.text);
    expect(heads("GigabitEthernet1/")).toEqual(["Gi1"]);
    expect(heads("FastEthernet1/")).toEqual(["Gi1", "Fa1"]);
  });
  it("marks a management port, even without room for its name", () => {
    const [s] = plate([{ x: 50, from: 1, n: 1 }]);
    const m = { ...s!, iface: "MGMT", socket: { ...s!.socket!, label: "MGMT", role: "mgmt" } };
    expect(panelLabels([m], whole, [], [])).toMatchObject([{ look: "mgmt", text: "MGMT" }]);
    expect(panelLabels([m], [{ x: 49, y: 19, w: 17, h: 17 }], [], [])).toMatchObject([{ look: "mgmt", text: "" }]);
  });
});

describe("the panel under them", () => {
  const panel = {
    color: "#b2b2a8", sockets: [],
    marks: [
      { draw: "text", at: [40, 5], text: "MODEL", size: [20, 4], bold: true },
      { draw: "text", at: [40, 50], text: "DC +" },
      { draw: "led", at: [10, 10] },
      { draw: "bolt", at: [5, 5], size: [6, 6] },
      { draw: "cover", at: [10, 20], size: [15, 15], points: [[12, 22]] },
      { draw: "terminal", at: [60, 20], size: [10, 30], poles: 6 },
    ],
  } as unknown as Panel;
  it("keeps the shapes and the model's name, without screws, lamps and small print", () => {
    expect(plainMarks(panel, 1, []).map((m) => m.draw)).toEqual(["text", "cover", "terminal"]);
    expect(plainMarks(panel, 1, [])[1]!.points).toBeUndefined();
  });
  it("leaves the name out where a number needs its place, or when it is too small to read", () => {
    expect(plainMarks(panel, 1, [{ x: 35, y: 2, w: 8, h: 8 }]).map((m) => m.draw)).toEqual(["cover", "terminal"]);
    expect(plainMarks(panel, 0.4, []).map((m) => m.draw)).toEqual(["cover", "terminal"]);
  });
});

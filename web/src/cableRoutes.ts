// Where map cables meet their devices and where their port labels sit. A cable
// aims at the middle of the other device's summary (the top of a card with a
// long list under it). Cables that would leave
// one side of a device close together are spread along that side, and a label
// that would still cover another (or a device) slides out along its cable.

import type { Box } from "./snap";

export type Point = { x: number; y: number };

export interface Cable {
  id: string;
  source: string;
  target: string;
  offset: number; // px sideways, for parallel cables between one pair
  aLabel: string;
  bLabel: string;
  midLabel: string; // what's written on the middle, if anything
}

/** The two ends of a drawn cable and where each end's port label goes. */
export interface Route {
  a: Point;
  b: Point;
  la: Point;
  lb: Point;
}

type Side = "top" | "bottom" | "left" | "right";

// Room between neighbouring cables on a side: a label's height where they
// leave sideways, more where they leave up or down since labels are wide.
const GAP: Record<Side, number> = { left: 24, right: 24, top: 34, bottom: 34 };
const CORNER = 8; // spread cables keep off the rounded corners
const LABEL_IN = 38; // how far along the cable a label starts
const LABEL_H = 17;
const labelW = (text: string) => text.length * 6.1 + 14; // 10px monospace and padding

const SUMMARY_H = 96; // a card without details

/** The point of a device that its cables aim at. */
export const anchor = (b: Box): Point => ({ x: b.x + b.w / 2, y: b.y + Math.min(b.h, SUMMARY_H) / 2 });

/** Where the ray from `from` (inside the box) toward `to` leaves the box. */
export function exit(box: Box, from: Point, to: Point): Point {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  let t = 1;
  if (dx > 0) t = Math.min(t, (box.x + box.w - from.x) / dx);
  if (dx < 0) t = Math.min(t, (box.x - from.x) / dx);
  if (dy > 0) t = Math.min(t, (box.y + box.h - from.y) / dy);
  if (dy < 0) t = Math.min(t, (box.y - from.y) / dy);
  t = Math.max(0, t);
  return { x: from.x + dx * t, y: from.y + dy * t };
}

function sideOf(box: Box, p: Point): Side {
  const d: [Side, number][] = [
    ["left", Math.abs(p.x - box.x)],
    ["right", Math.abs(p.x - box.x - box.w)],
    ["top", Math.abs(p.y - box.y)],
    ["bottom", Math.abs(p.y - box.y - box.h)],
  ];
  return d.reduce((best, x) => (x[1] < best[1] ? x : best))[0];
}

/** Moves sorted positions as little as possible so neighbours are `gap` apart
 * (less if they can't be) within lo..hi. */
function spread(want: number[], gap: number, lo: number, hi: number): number[] {
  const n = want.length;
  if (n < 2) return want;
  const g = Math.min(gap, Math.max(0, hi - lo) / (n - 1));
  // Fit want[i] - i·g to a rising sequence, pooling neighbours that cross.
  const pools: { sum: number; n: number }[] = [];
  want.forEach((v, i) => {
    let p = { sum: v - i * g, n: 1 };
    for (let q = pools[pools.length - 1]; q && q.sum / q.n > p.sum / p.n; q = pools[pools.length - 1]) {
      pools.pop();
      p = { sum: q.sum + p.sum, n: q.n + p.n };
    }
    pools.push(p);
  });
  let i = 0;
  return pools.flatMap((p) => {
    const base = Math.min(Math.max(p.sum / p.n, lo), hi - (n - 1) * g);
    return Array.from({ length: p.n }, () => base + g * i++);
  });
}

const rect = (at: Point, w: number, h: number): Box => ({ x: at.x - w / 2, y: at.y - h / 2, w, h });
const covers = (a: Box, b: Box) => a.x < b.x + b.w + 2 && b.x < a.x + a.w + 2 && a.y < b.y + b.h + 2 && b.y < a.y + a.h + 2;

/** Routes every cable whose two devices are in `boxes`. */
export function routeCables(boxes: Map<string, Box>, cables: Cable[]): Map<string, Route> {
  const drawn = cables.filter((c) => boxes.has(c.source) && boxes.has(c.target)).sort((x, y) => x.id.localeCompare(y.id));
  const ends = new Map<string, { a: Point; b: Point }>();
  const sides = new Map<string, { box: Box; side: Side; at: Point[] }>(); // the ends sharing a side
  for (const c of drawn) {
    const s = boxes.get(c.source)!;
    const t = boxes.get(c.target)!;
    const sc = anchor(s);
    const tc = anchor(t);
    const len = Math.hypot(tc.x - sc.x, tc.y - sc.y) || 1;
    const nx = (-(tc.y - sc.y) / len) * c.offset;
    const ny = ((tc.x - sc.x) / len) * c.offset;
    const so = { x: sc.x + nx, y: sc.y + ny };
    const to = { x: tc.x + nx, y: tc.y + ny };
    const e = { a: exit(s, so, to), b: exit(t, to, so) };
    ends.set(c.id, e);
    for (const [device, box, p] of [
      [c.source, s, e.a],
      [c.target, t, e.b],
    ] as const) {
      const side = sideOf(box, p);
      const key = `${device} ${side}`;
      const group = sides.get(key);
      if (group) group.at.push(p);
      else sides.set(key, { box, side, at: [p] });
    }
  }
  for (const { box, side, at } of sides.values()) {
    const k = side === "left" || side === "right" ? "y" : "x";
    const size = k === "y" ? box.h : box.w;
    at.sort((p, q) => p[k] - q[k]);
    const to = spread(
      at.map((p) => p[k]),
      GAP[side],
      box[k] + CORNER,
      box[k] + size - CORNER,
    );
    at.forEach((p, i) => (p[k] = to[i]!)); // the points are the ones in `ends`
  }

  const taken: Box[] = [];
  for (const c of drawn) {
    const { a, b } = ends.get(c.id)!;
    if (c.midLabel && Math.hypot(b.x - a.x, b.y - a.y) > 150) taken.push(rect({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, labelW(c.midLabel), LABEL_H));
  }
  const devices = [...boxes.values()];
  const place = (from: Point, to: Point, text: string): Point => {
    const len = Math.hypot(to.x - from.x, to.y - from.y) || 1;
    const along = (d: number) => ({ x: from.x + ((to.x - from.x) * d) / len, y: from.y + ((to.y - from.y) * d) / len });
    const first = Math.min(LABEL_IN, len / 3);
    if (!text) return along(first);
    const w = labelW(text);
    // The first spot clear of labels and devices; failing that, of labels. It
    // stays on its own half of the cable.
    let second: Point | undefined;
    for (let d = first; d <= Math.max(first, len / 2); d += 6) {
      const r = rect(along(d), w, LABEL_H);
      if (taken.some((o) => covers(r, o))) continue;
      if (!devices.some((o) => covers(r, o))) {
        taken.push(r);
        return along(d);
      }
      second ??= along(d);
    }
    const p = second ?? along(first);
    taken.push(rect(p, w, LABEL_H));
    return p;
  };

  return new Map(
    drawn.map((c) => {
      const { a, b } = ends.get(c.id)!;
      return [c.id, { a, b, la: place(a, b, c.aLabel), lb: place(b, a, c.bLabel) }];
    }),
  );
}

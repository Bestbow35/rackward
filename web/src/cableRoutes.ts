// Where map cables run and where their port labels sit (decision 0112).
//
// A cable to a device further down leaves the bottom of the upper one, runs
// across in a lane of its own and comes down on the lower one, with rounded
// corners. It goes in at the side of a client, or of a card with another one
// above it, so columns of devices read as columns and nothing is crossed on
// the way down. Devices beside each other get a straight cable, and so does
// everything when square corners are switched off: it aims at the middle of the
// other device's summary (the top of a card with a long list under it), and
// those that would leave one side close together are spread along that side.
//
// A label that would cover another, a device or some other cable slides out
// along its own cable. Lanes are far enough apart for a label on each.

import type { Plug } from "./front";
import type { Box } from "./snap";

export type Point = { x: number; y: number };

/** What is drawn of a cable over a device's front. */
export interface InFront {
  lines: Point[][];
  num?: Plug["num"];
}

/** A cable's way into its socket, from below the device and from above it. */
export interface Plugs {
  bottom: Plug;
  top: Plug;
}

export interface Cable {
  id: string;
  source: string;
  target: string;
  offset: number; // px sideways, for parallel cables between one pair
  aLabel: string;
  bLabel: string;
  midLabel: string; // what's written on the middle, if anything
  aSaid?: boolean; // the device at the other end already shows this label
  bSaid?: boolean;
  apart?: boolean; // on a way of its own, not one shared with others that go in beside it (it is down)
  aPlug?: Plugs; // the socket this end goes into, on a device drawn as its front
  bPlug?: Plugs;
}

/** A drawn cable, and where its labels go. */
export interface Route {
  path: string; // SVG, from the source to the target
  mid: Point; // its middle: speed, "down", the card with both ends
  long: number; // px end to end
  la: Point; // each end's port label
  lb: Point;
  tightA?: boolean; // no clear spot for it, or said elsewhere: shown only when the cable is lit
  tightB?: boolean;
  tightMid?: boolean;
  miniMid?: boolean; // there is room for a small mark, not for the words
  pa?: InFront; // each end's last stretch, over the device and into its socket
  pb?: InFront;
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

/** Whether the line from p to q passes through a box, or within `by` of it. */
function passes(b: Box, p: Point, q: Point, by: number): boolean {
  let from = 0;
  let to = 1;
  for (const [at, d, lo, hi] of [
    [p.x, q.x - p.x, b.x - by, b.x + b.w + by],
    [p.y, q.y - p.y, b.y - by, b.y + b.h + by],
  ] as const) {
    if (d === 0) {
      if (at <= lo || at >= hi) return false;
      continue;
    }
    from = Math.max(from, Math.min((lo - at) / d, (hi - at) / d));
    to = Math.min(to, Math.max((lo - at) / d, (hi - at) / d));
  }
  return from < to;
}

const LANE_FROM = 28; // the first lane's distance from the upper device
const LANE = 13; // and between lanes: half a label and half a cable, with air between them
const LANE_NEAR = 10; // the least a lane keeps off the devices above and below it
const PORT_GAP = 26; // between cables leaving the bottom of a device
const BESIDE = 16; // how far off a column its cable comes down
const PILL = 50; // anything shorter is a client's pill
const CLEAR = 30; // less room than this between two devices: a straight cable
const BEND = 9;

/** The lines through `ps` with rounded corners, as an SVG path. */
function rounded(ps: Point[]): string {
  const toward = (p: Point, q: Point, by: number) => {
    const l = Math.hypot(q.x - p.x, q.y - p.y) || 1;
    return `${p.x + ((q.x - p.x) * by) / l},${p.y + ((q.y - p.y) * by) / l}`;
  };
  let d = `M ${ps[0]!.x},${ps[0]!.y}`;
  for (let i = 1; i < ps.length - 1; i++) {
    const [p, q, n] = [ps[i - 1]!, ps[i]!, ps[i + 1]!];
    const r = (o: Point) => Math.min(BEND, Math.hypot(o.x - q.x, o.y - q.y) / 2);
    d += ` L ${toward(q, p, r(p))} Q ${q.x},${q.y} ${toward(q, n, r(n))}`;
  }
  const end = ps[ps.length - 1]!;
  return `${d} L ${end.x},${end.y}`;
}

const lengthOf = (ps: Point[]) => ps.slice(1).reduce((s, p, i) => s + Math.hypot(p.x - ps[i]!.x, p.y - ps[i]!.y), 0);

/** The point `d` along the lines through `ps`. */
function along(ps: Point[], d: number): Point {
  for (let i = 1; i < ps.length; i++) {
    const [p, q] = [ps[i - 1]!, ps[i]!];
    const l = Math.hypot(q.x - p.x, q.y - p.y);
    if (d <= l || i === ps.length - 1) {
      const k = l ? Math.min(1, d / l) : 0;
      return { x: p.x + (q.x - p.x) * k, y: p.y + (q.y - p.y) * k };
    }
    d -= l;
  }
  return ps[0]!;
}

/** The middle of the longest stretch: a square cable's lane, a straight one's
 * middle. Or the nearest spot to it that is `clear`, there or else on the next longest. */
function middle(ps: Point[], clear: (at: Point) => boolean): { at: Point; tight: boolean } {
  const parts = ps.slice(1).map((q, i) => ({ p: ps[i]!, q, l: Math.hypot(q.x - ps[i]!.x, q.y - ps[i]!.y) }));
  parts.sort((a, b) => b.l - a.l);
  const on = ({ p, q }: { p: Point; q: Point }, k: number) => ({ x: p.x + (q.x - p.x) * k, y: p.y + (q.y - p.y) * k });
  for (const part of parts) {
    for (let d = 0; d <= part.l * 0.4; d += 8)
      for (const k of [0.5 + d / (part.l || 1), 0.5 - d / (part.l || 1)]) if (clear(on(part, k))) return { at: on(part, k), tight: false };
  }
  return { at: parts[0] ? on(parts[0], 0.5) : ps[0]!, tight: true };
}

/** Cables with square corners, as points from source to target; those between devices beside each other are left out. */
function squareCables(boxes: Map<string, Box>, cables: Cable[], plugged: Map<string, { a?: InFront; b?: InFront }>): Map<string, Point[]> {
  const all = [...boxes.values()];
  const out = new Map<string, Point[]>();
  interface Run {
    c: Cable;
    lo: Box;
    flip: boolean; // the source is the lower one
    side: -1 | 0 | 1; // it goes in at the left or right side; 0 = at the top
    x: number; // where it comes down
    start?: number; // where it leaves, when its socket is known
    fixed: boolean; // it comes down over its socket
  }
  const from = new Map<string, { up: Box; runs: Run[] }>();
  const into = new Map<string, Run[]>(); // the ones coming down on a device's top
  for (const c of cables) {
    const s = boxes.get(c.source)!;
    const t = boxes.get(c.target)!;
    const flip = s.y > t.y;
    const [up, lo] = flip ? [t, s] : [s, t];
    const foot = up.y + up.h;
    if (lo.y - foot < CLEAR) continue;
    const others = all.filter((b) => b !== up && b !== lo);
    const crossed = (x: number, to: number) => others.filter((b) => b.x < x && b.x + b.w > x && b.y + b.h > foot + LANE_FROM && b.y < to).length;
    const top = lo.x + lo.w / 2;
    const left = lo.x - BESIDE;
    const right = lo.x + lo.w + BESIDE;
    const beside = lo.h < PILL || crossed(top, lo.y) > 0;
    const side = !beside ? 0 : crossed(left, lo.y) <= crossed(right, lo.y) ? -1 : 1;
    const out = (flip ? c.bPlug : c.aPlug)?.bottom;
    const into_ = side === 0 ? (flip ? c.aPlug : c.bPlug)?.top : undefined;
    const run: Run = {
      c, lo, flip, side,
      x: into_ ? lo.x + into_.edge : (side === 0 ? top : side < 0 ? left : right) + c.offset * (side === 0 ? 1 : 0.4) + (c.apart ? side * APART : 0),
      start: out && up.x + out.edge,
      fixed: !!into_,
    };
    const over = (b: Box, p?: Plug): InFront | undefined =>
      p && {
        lines: [...(p.more ?? []), p.path].map((l) => l.map((q) => ({ x: b.x + q.x, y: b.y + q.y }))),
        num: p.num && { ...p.num, x: b.x + p.num.x, y: b.y + p.num.y },
      };
    const [ends, starts] = [over(lo, into_), over(up, out)];
    plugged.set(c.id, flip ? { a: ends, b: starts } : { a: starts, b: ends });
    const [upID, loID] = flip ? [c.target, c.source] : [c.source, c.target];
    const g = from.get(upID);
    if (g) g.runs.push(run);
    else from.set(upID, { up, runs: [run] });
    if (side === 0) into.set(loID, [...(into.get(loID) ?? []), run]);
  }
  // Cables from several devices onto one don't end on the same spot.
  for (const [id, runs] of into) {
    if (runs.some((r) => r.fixed)) continue;
    const b = boxes.get(id)!;
    // Straight down from its socket where that is over the device.
    if (runs.length < 2) {
      const s = runs[0]!.start;
      if (s !== undefined && s > b.x + 20 && s < b.x + b.w - 20) runs[0]!.x = s;
      continue;
    }
    const startX = (r: Run) => r.start ?? (r.flip ? boxes.get(r.c.target)! : boxes.get(r.c.source)!).x;
    runs.sort((p, q) => startX(p) - startX(q) || p.c.offset - q.c.offset);
    const gap = Math.min(PORT_GAP, (b.w - 40) / (runs.length - 1));
    runs.forEach((r, i) => (r.x = b.x + b.w / 2 + (i - (runs.length - 1) / 2) * gap));
  }
  const entry = (r: Run) => (r.side === 0 ? r.lo.y : r.lo.y + Math.min(r.lo.h, 60) / 2);
  for (const { up, runs } of from.values()) {
    const foot = up.y + up.h;
    const middle = up.x + up.w / 2;
    // Cables that come down in the same place (a column of clients) share a way there.
    const xs = [...new Set(runs.map((r) => Math.round(r.x)))].sort((p, q) => p - q);
    const gap = Math.min(PORT_GAP, (up.w - 40) / Math.max(1, xs.length - 1));
    const start = new Map(xs.map((x, i) => [x, middle + (i - (xs.length - 1) / 2) * gap]));
    const startOf = (r: Run) => r.start ?? start.get(Math.round(r.x))!;
    // A lane for each place they come down, unless that is straight below.
    const ways = xs
      .map((x) => {
        const mine = runs.filter((r) => Math.round(r.x) === x);
        const from = mine.map(startOf);
        const [l, r] = [Math.min(x, ...from), Math.max(x, ...from)];
        // Above where its own cables go in, and above the devices of these cables that it passes over.
        const room = Math.min(...mine.map(entry), ...runs.filter((m) => m.lo.x < r && m.lo.x + m.lo.w > l).map((m) => m.lo.y)) - foot - LANE_NEAR;
        return { x, from, l, r, room };
      })
      .filter((w) => w.r - w.l >= 3)
      .sort((p, q) => q.r - q.l - (p.r - p.l) || p.x - q.x);
    type Way = (typeof ways)[number];
    // How often two cross with `p` in the lane nearer the device: its own way down against the other's lane, and back.
    const crossings = (p: Way, q: Way) => (p.x > q.l && p.x < q.r ? 1 : 0) + q.from.filter((f) => f > p.l && f < p.r).length;
    for (let pass = 0, moved = true; moved && pass < ways.length; pass++) {
      moved = false;
      for (let i = 1; i < ways.length; i++) {
        const [p, q] = [ways[i - 1]!, ways[i]!];
        if (crossings(q, p) < crossings(p, q)) ([ways[i - 1], ways[i]] = [q, p]), (moved = true);
      }
    }
    // Those that don't meet share a lane.
    const nth: number[] = [];
    ways.forEach((w, i) => nth.push(Math.max(-1, ...ways.slice(0, i).map((o, k) => (o.l < w.r + 8 && o.r > w.l - 8 ? nth[k]! : -1))) + 1));
    const rooms = ways.map((w, i) => ({ y: w.room, i: nth[i]! }));
    const first = Math.min(LANE_FROM, Math.max(LANE_NEAR, Math.min(...rooms.map((r) => r.y - r.i * LANE))), (Math.min(...rooms.map((r) => r.y)) + LANE_NEAR) / 2);
    const step = Math.min(LANE, ...rooms.filter((r) => r.i > 0).map((r) => Math.max(0, r.y - first) / r.i));
    const lane = new Map(ways.map((w, i) => [w.x, foot + first + nth[i]! * step]));
    for (const r of runs) {
      const k = Math.round(r.x);
      const y = lane.get(k) ?? foot + LANE_FROM;
      const a = { x: startOf(r), y: foot };
      const end = r.side === 0 ? { x: r.x, y: r.lo.y } : { x: r.side < 0 ? r.lo.x : r.lo.x + r.lo.w, y: entry(r) };
      const ps =
        Math.abs(a.x - r.x) < 3
          ? r.side === 0 ? [{ x: r.x, y: foot }, end] : [{ x: r.x, y: foot }, { x: r.x, y: end.y }, end]
          : [a, { x: a.x, y }, { x: r.x, y }, ...(r.side === 0 ? [] : [{ x: r.x, y: end.y }]), end];
      out.set(r.c.id, r.flip ? ps.reverse() : ps);
    }
  }
  return out;
}

/** Straight cables, spread along the sides they share. */
function straightCables(boxes: Map<string, Box>, cables: Cable[]): Map<string, Point[]> {
  const out = new Map<string, Point[]>();
  const sides = new Map<string, { box: Box; side: Side; at: Point[] }>(); // the ends sharing a side
  for (const c of cables) {
    const s = boxes.get(c.source)!;
    const t = boxes.get(c.target)!;
    const sc = anchor(s);
    const tc = anchor(t);
    const len = Math.hypot(tc.x - sc.x, tc.y - sc.y) || 1;
    const nx = (-(tc.y - sc.y) / len) * c.offset;
    const ny = ((tc.x - sc.x) / len) * c.offset;
    const so = { x: sc.x + nx, y: sc.y + ny };
    const to = { x: tc.x + nx, y: tc.y + ny };
    const ps = [exit(s, so, to), exit(t, to, so)];
    out.set(c.id, ps);
    for (const [device, box, p] of [
      [c.source, s, ps[0]!],
      [c.target, t, ps[1]!],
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
    at.forEach((p, i) => (p[k] = to[i]!)); // the points are the ones in `out`
  }
  return out;
}

const APART = 7;
const MARK = 11; // across, the mark on a cable that is down (.edge-mid.mini)
const CABLE_AIR = 2; // between a label and the middle of a cable that isn't its own
const LABEL_FAR = 240; // a label goes no further along its cable than this

/** Routes every cable whose two devices are in `boxes`. */
export function routeCables(boxes: Map<string, Box>, cables: Cable[], square = true): Map<string, Route> {
  const plugged = new Map<string, { a?: InFront; b?: InFront }>();
  const drawn = cables.filter((c) => boxes.has(c.source) && boxes.has(c.target)).sort((x, y) => x.id.localeCompare(y.id));
  const lines = square ? squareCables(boxes, drawn, plugged) : new Map<string, Point[]>();
  for (const [id, ps] of straightCables(boxes, drawn.filter((c) => !lines.has(c.id)))) lines.set(id, ps);

  const devices = [...boxes.values()];
  const others = drawn.map((c) => {
    const ps = lines.get(c.id)!;
    const [xs, ys] = [ps.map((p) => p.x), ps.map((p) => p.y)];
    const [x, y] = [Math.min(...xs), Math.min(...ys)];
    return { id: c.id, ps, box: { x, y, w: Math.max(...xs) - x, h: Math.max(...ys) - y } };
  });
  // from: leave out the cables that start on this very spot, a column of clients sharing a way.
  const onAnother = (id: string, r: Box, from?: Point, among = others) => among.some((o) => o.id !== id && !(from && [o.ps[0]!, o.ps[o.ps.length - 1]!].some((p) => Math.hypot(p.x - from.x, p.y - from.y) < 1)) && covers(r, o.box) && o.ps.some((q, i) => i > 0 && passes(r, o.ps[i - 1]!, q, CABLE_AIR)));

  const taken: Box[] = [];
  // The first spot clear of labels, devices and other cables, on its own half of the cable.
  const place = (id: string, ps: Point[], text: string, said?: boolean): { at: Point; tight: boolean } => {
    const long = lengthOf(ps);
    const first = Math.min(ps.length > 2 ? LANE_FROM / 2 : LABEL_IN, long / 3);
    if (!text || said) return { at: along(ps, first), tight: !!said };
    const w = labelW(text);
    const spots: number[] = [];
    for (let d = first; d <= Math.max(first, Math.min(LABEL_FAR, long / 2)); d += 6) spots.push(d);
    for (let d = first - 3; d >= LABEL_H / 2 + 3; d -= 3) spots.push(d); // else closer to its device
    // Only what is near the stretch it can sit on.
    const tried = spots.map((d) => along(ps, d));
    const [xs, ys] = [tried.map((p) => p.x), tried.map((p) => p.y)];
    const [x, y] = [Math.min(...xs) - w / 2, Math.min(...ys) - LABEL_H / 2];
    const reach = { x, y, w: Math.max(...xs) + w / 2 - x, h: Math.max(...ys) + LABEL_H / 2 - y };
    const solid = [...devices, ...taken].filter((o) => covers(reach, o));
    const near = others.filter((o) => covers(reach, o.box));
    // Second best: clear, but over a corner of its cable, or on the way it shares with others.
    let turn: { at: Point; r: Box } | undefined;
    let shared: { at: Point; r: Box } | undefined;
    for (const at of tried) {
      const r = rect(at, w, LABEL_H);
      if (solid.some((o) => covers(r, o))) continue;
      if (onAnother(id, r, undefined, near)) {
        if (!shared && !onAnother(id, r, ps[0], near)) shared = { at, r };
        continue;
      }
      if (ps.slice(1, -1).some((c) => covers(r, { ...c, w: 0, h: 0 }))) {
        turn ??= { at, r };
        continue;
      }
      taken.push(r);
      return { at, tight: false };
    }
    const next = turn ?? shared;
    if (next) taken.push(next.r);
    return { at: next?.at ?? along(ps, first), tight: !next };
  };
  // The shortest cable first: it has the fewest spots to choose from.
  const labels = new Map(
    drawn
      .map((c) => ({ c, ps: lines.get(c.id)! }))
      .sort((p, q) => lengthOf(p.ps) - lengthOf(q.ps))
      .map(({ c, ps }) => [c.id, [place(c.id, ps, c.aLabel, c.aSaid), place(c.id, [...ps].reverse(), c.bLabel, c.bSaid)]] as const),
  );

  // What is written on the middle goes last: it can sit anywhere along there.
  const mids = new Map<string, { at: Point; tight: boolean; mini?: boolean }>();
  for (const c of drawn) {
    const ps = lines.get(c.id)!;
    const clear = (r: Box) => !(onAnother(c.id, r) || taken.some((o) => covers(r, o)) || devices.some((o) => covers(r, o)));
    const box = (at: Point) => rect(at, labelW(c.midLabel), LABEL_H);
    let m: { at: Point; tight: boolean; mini?: boolean } = middle(ps, (p) => !c.midLabel || clear(box(p)));
    // What is down is always said: with a mark where the words don't fit.
    if (m.tight && c.apart) m = { ...middle(ps, (p) => clear(rect(p, MARK, MARK))), tight: false, mini: true };
    mids.set(c.id, m);
    if (c.midLabel && !m.tight && lengthOf(ps) > 150) taken.push(box(m.at));
  }

  return new Map(
    drawn.map((c) => {
      const ps = lines.get(c.id)!;
      const [a, b] = labels.get(c.id)! as [{ at: Point; tight: boolean }, { at: Point; tight: boolean }];
      return [c.id, { path: rounded(ps), mid: mids.get(c.id)!.at, tightMid: mids.get(c.id)!.tight, miniMid: mids.get(c.id)!.mini, pa: plugged.get(c.id)?.a, pb: plugged.get(c.id)?.b, long: lengthOf(ps), la: a.at, lb: b.at, tightA: a.tight, tightB: b.tight }];
    }),
  );
}

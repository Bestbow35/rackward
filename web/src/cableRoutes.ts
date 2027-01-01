// Where map cables run and where their labels sit (decisions 0112, 0130).
//
// squareCables.ts says which way each cable goes: square corners, never behind
// a device, and in a bundle when the devices on a switch stand lined up. With
// square corners switched off a cable is straight: it aims at the middle of the
// other device's summary (the top of a card with a long list under it), and
// those that would leave one side close together are spread along that side.
//
// A label that would cover another, a device or some other cable slides out
// along its own cable. One in a bundle is only labelled where it is on its own.

import type { Plug } from "./front";
import type { Box } from "./snap";
import { lengthOf, passes, SLEEVE_AIR, squareCables, type Squares } from "./squareCables";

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
  backbone?: boolean; // between two routers or switches: never in a bundle
  zone?: boolean; // a zone boundary can bring many parallel lines to a short card
  aPlug?: Plugs; // the socket this end goes into, on a device drawn as its front
  bPlug?: Plugs;
}

/** Cables that run together, drawn as one with a branch to each device. */
export interface BundleRoute {
  id: string;
  on: string; // the device they come from
  ids: string[];
  path: string; // SVG, the part they share
  at: Point; // its middle
  chip?: Point; // where there is room to say how many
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
  bundle?: BundleRoute; // the one it runs in: the same object for all of its cables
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

/** The lines through `ps` from `from` to `to` along them. */
function part(ps: Point[], from: number, to: number): Point[] {
  const out = [along(ps, from)];
  let d = 0;
  for (let i = 1; i < ps.length - 1; i++) {
    d += Math.hypot(ps[i]!.x - ps[i - 1]!.x, ps[i]!.y - ps[i - 1]!.y);
    if (d > from + 0.5 && d < to - 0.5) out.push(ps[i]!);
  }
  return [...out, along(ps, to)];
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

const MARK = 11; // across, the mark on a cable that is down (.edge-mid.mini)
const CABLE_AIR = 2; // between a label and the middle of a cable that isn't its own
const LABEL_FAR = 240; // a label goes no further along its cable than this
const STUB = 14; // the first label's distance from its device on a square cable
const CHIP_FROM = 3; // a bundle of this many says how many it holds
const CHIP_W = 66;

/** Routes every cable whose two devices are in `boxes`. */
export function routeCables(boxes: Map<string, Box>, cables: Cable[], square = true, bundleCables = true): Map<string, Route> {
  const drawn = cables.filter((c) => boxes.has(c.source) && boxes.has(c.target)).sort((x, y) => x.id.localeCompare(y.id));
  const { lines, shared, bundles, plugged }: Squares = square ? squareCables(boxes, drawn, bundleCables) : { lines: straightCables(boxes, drawn), shared: new Map(), bundles: [], plugged: new Map() };

  const devices = [...boxes.values()];
  const others = drawn.map((c) => {
    const ps = lines.get(c.id)!;
    const [xs, ys] = [ps.map((p) => p.x), ps.map((p) => p.y)];
    const [x, y] = [Math.min(...xs), Math.min(...ys)];
    return { id: c.id, ps, air: shared.has(c.id) ? SLEEVE_AIR : CABLE_AIR, box: { x, y, w: Math.max(...xs) - x, h: Math.max(...ys) - y } };
  });
  // from: leave out the cables that start on this very spot, a column of clients sharing a way.
  const onAnother = (id: string, r: Box, from?: Point, among = others) => among.some((o) => o.id !== id && !(from && [o.ps[0]!, o.ps[o.ps.length - 1]!].some((p) => Math.hypot(p.x - from.x, p.y - from.y) < 1)) && covers(r, o.box) && o.ps.some((q, i) => i > 0 && passes(r, o.ps[i - 1]!, q, o.air)));

  const taken: Box[] = [];
  // The first spot clear of labels, devices and other cables, on its own half of the cable.
  const place = (id: string, ps: Point[], own: number, text: string, said?: boolean): { at: Point; tight: boolean } => {
    const long = lengthOf(ps);
    const first = Math.min(ps.length > 2 ? STUB : LABEL_IN, long / 3, own / 2);
    if (!text || said) return { at: along(ps, first), tight: !!said };
    const w = labelW(text);
    const spots: number[] = [];
    for (let d = first; d <= Math.max(first, Math.min(LABEL_FAR, long / 2, own)); d += 6) spots.push(d);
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
      .map(({ c, ps }) => {
        const own = shared.get(c.id) ?? { from: Infinity, to: -Infinity };
        return [c.id, [place(c.id, ps, own.from, c.aLabel, c.aSaid), place(c.id, [...ps].reverse(), lengthOf(ps) - own.to, c.bLabel, c.bSaid)]] as const;
      }),
  );

  // What is written on the middle goes last: it can sit anywhere along there.
  const mids = new Map<string, { at: Point; tight: boolean; mini?: boolean }>();
  for (const c of drawn) {
    const ps = lines.get(c.id)!;
    const clear = (r: Box) => !(onAnother(c.id, r) || taken.some((o) => covers(r, o)) || devices.some((o) => covers(r, o)));
    const box = (at: Point) => rect(at, labelW(c.midLabel), LABEL_H);
    const own = shared.get(c.id);
    let m: { at: Point; tight: boolean; mini?: boolean } = own ? { ...middle(ps, () => true), tight: !!c.midLabel } : middle(ps, (p) => !c.midLabel || clear(box(p)));
    // What is down is always said: with a mark where the words don't fit, in a bundle on its own branch.
    if (m.tight && c.apart) {
      const branch = own && (bundles.find((b) => b.ids.includes(c.id))!.on === c.source ? part(ps, own.to, lengthOf(ps)) : part(ps, 0, own.from));
      m = branch ? { at: middle(branch, () => true).at, tight: false, mini: true } : { ...middle(ps, (p) => clear(rect(p, MARK, MARK))), tight: false, mini: true };
    }
    mids.set(c.id, m);
    if (c.midLabel && !m.tight && lengthOf(ps) > 150) taken.push(box(m.at));
  }

  const inBundle = new Map<string, BundleRoute>();
  for (const b of bundles) {
    // What each shares, less the bend at either end: there it is still on its own.
    const parts = b.ids.map((id) => part(lines.get(id)!, shared.get(id)!.from + BEND, shared.get(id)!.to - BEND)).filter((_, i) => shared.get(b.ids[i]!)!.to - shared.get(b.ids[i]!)!.from > 3 * BEND);
    if (b.across && b.across[1].x - b.across[0].x > 3 * BEND) parts.push(part(b.across, BEND, lengthOf(b.across) - BEND));
    if (parts.length < 2) continue;
    const trunk = b.stem ?? parts.reduce((m, ps) => (lengthOf(ps) > lengthOf(m) ? ps : m));
    const room = (r: Box) => !taken.some((o) => covers(r, o)) && !devices.some((o) => covers(r, o)) && !others.some((o) => !b.ids.includes(o.id) && covers(r, o.box) && o.ps.some((q, i) => i > 0 && passes(r, o.ps[i - 1]!, q, 0)));
    const chip = b.ids.length >= CHIP_FROM ? middle(trunk, (p) => room(rect(p, CHIP_W, LABEL_H))) : undefined;
    if (chip && !chip.tight) taken.push(rect(chip.at, CHIP_W, LABEL_H));
    const r: BundleRoute = { id: b.id, on: b.on, ids: b.ids, path: [...new Set(parts.map(rounded))].join(" "), at: chip?.at ?? middle(trunk, () => true).at, chip: chip && !chip.tight ? chip.at : undefined };
    for (const id of b.ids) inBundle.set(id, r);
  }

  return new Map(
    drawn.map((c) => {
      const ps = lines.get(c.id)!;
      const [a, b] = labels.get(c.id)! as [{ at: Point; tight: boolean }, { at: Point; tight: boolean }];
      return [c.id, { path: rounded(ps), mid: mids.get(c.id)!.at, tightMid: mids.get(c.id)!.tight, miniMid: mids.get(c.id)!.mini, pa: plugged.get(c.id)?.a, pb: plugged.get(c.id)?.b, long: lengthOf(ps), la: a.at, lb: b.at, tightA: a.tight, tightB: b.tight, bundle: inBundle.get(c.id) }];
    }),
  );
}

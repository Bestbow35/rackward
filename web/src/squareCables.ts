// Cables with square corners (decisions 0112, 0130): which way each one goes.
// cableRoutes.ts puts the labels on them.
//
// A cable leaves its device below or above, runs across in a lane of its own
// and goes in at the top, the bottom or the side of the other device. Devices
// on one switch that stand lined up, in a column or a row, share a bundle: their
// cables join it beside the switch and each leaves it again at its own device.
// A cable that would run behind a device goes around it.
//
// Everything here is worked out for cables going down; for those going up the
// map is turned upside down first, and the result turned back.

import type { Plug } from "./front";
import type { Box } from "./snap";
import type { Cable, InFront, Point } from "./cableRoutes";

/** Cables that run together. */
export interface Bundle {
  id: string;
  on: string; // the device they come from
  ids: string[]; // the cables, as they leave it
  stem?: [Point, Point]; // common to several rows, before they branch off
  across?: [Point, Point]; // its lane, all of it, when there is one
}

export interface Squares {
  lines: Map<string, Point[]>; // corners, from source to target
  /** Of a cable in a bundle: where it joins it and where it leaves it, in px along its line from the source. */
  shared: Map<string, { from: number; to: number }>;
  bundles: Bundle[];
  plugged: Map<string, { a?: InFront; b?: InFront }>;
}

const LANE_FROM = 28; // the first lane's distance from the device
const LANE = 13; // and between lanes: half a label and half a cable, with air between them
export const SLEEVE_AIR = 8; // half the 12 px sleeve in styles.css plus clearance
const WIDER = 4; // and a bundle takes this much more on either side
const LANE_NEAR = 10; // the least a lane keeps off the devices above and below it
const PORT_GAP = 26; // between cables leaving a device whose sockets aren't known
const BESIDE = 16; // how far off a device a cable to its side comes down
const SPINE = 28; // and a bundle, where there is room
const PILL = 50; // anything shorter is a client's pill
const CLEAR = 30; // devices with less than this between them, up and down, are beside each other
const LINED = 14; // px out of line that still counts as lined up
const NEXT = 210; // the furthest apart two neighbours in a line are: a little more than Line up can set
const COLUMN_GAP = 20; // the least between two columns that share a bundle
const FAR_ROW = 110; // a row further away than this gets a lane of its own
const KEEP_OFF = 7; // a cable that goes around a device stays this far off it
const APART = 7;

type Turn = 1 | -1; // 1 = as it is, -1 = upside down
const turned = (b: Box, t: Turn): Box => (t === 1 ? b : { ...b, y: -(b.y + b.h) });
const back = (p: Point, t: Turn): Point => (t === 1 ? p : { x: p.x, y: -p.y });

export const lengthOf = (ps: Point[]) => ps.slice(1).reduce((s, p, i) => s + Math.hypot(p.x - ps[i]!.x, p.y - ps[i]!.y), 0);

/** Whether the line from p to q passes through a box, or within `by` of it. */
export function passes(b: Box, p: Point, q: Point, by: number): boolean {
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

/** Without corners that aren't any, and without going somewhere and straight back. */
function tidy(ps: Point[]): Point[] {
  const out: Point[] = [];
  for (const p of ps) {
    const last = out[out.length - 1];
    if (last && Math.abs(last.x - p.x) < 0.5 && Math.abs(last.y - p.y) < 0.5) continue;
    const prev = out[out.length - 2];
    if (last && prev && ((Math.abs(prev.x - last.x) < 0.5 && Math.abs(last.x - p.x) < 0.5) || (Math.abs(prev.y - last.y) < 0.5 && Math.abs(last.y - p.y) < 0.5))) out.pop();
    const now = out[out.length - 1];
    if (!now || Math.abs(now.x - p.x) >= 0.5 || Math.abs(now.y - p.y) >= 0.5) out.push(p);
  }
  return out;
}

/** One cable, seen from the device it leaves. */
interface Run {
  c: Cable;
  on: string;
  to: string;
  flip: boolean; // the device it leaves is its target
}

/** Where a cable goes in, in the turned map. */
interface Entry {
  run: Run;
  lo: Box;
  at: "top" | "side" | "under";
  x: number; // where it comes down
  y: number; // where it goes in
  side: -1 | 0 | 1;
  start?: number; // where it leaves, when its socket is known
  fixed?: boolean; // over its socket
}

/** Cables that go one way: a bundle, a column that shares a way, or one alone. */
interface Way {
  id: string;
  on: string;
  t: Turn;
  up: Box; // the device they leave, turned
  entries: Entry[];
  bundle: boolean;
  row?: { y: number; x: number }; // a row's own lane, and where it is come down to
  lane: number;
  from: number[];
  downs: number[]; // where it leaves the lane, away from the device
  ups: number[]; // and back past the device
  l: number;
  r: number;
  room: number;
  least: number;
  around?: Point[]; // instead of the plain way from the lane to where they part
}

const plugOf = (r: Run, end: "on" | "to") => ((end === "on") === r.flip ? r.c.bPlug : r.c.aPlug);
/** The height a device is gone into at its side: beside its name, whichever way up the map is. */
const entryY = (b: Box, t: Turn = 1) => (t === 1 ? b.y + Math.min(b.h, 60) / 2 : b.y + b.h - Math.min(b.h, 60) / 2);

/** Devices that stand in a line. A grid is several columns beside each other. */
interface Line {
  runs: Run[];
  as: "column" | "row" | "grid";
}

/** Devices of one switch that stand lined up, most first: columns before rows of the same length. */
function linedUp(runs: Run[], boxes: Map<string, Box>): Line[] {
  const out: Line[] = [];
  let left = runs;
  // Runs whose `key` is about the same, cut where the next one is too far along.
  const lines = (row: boolean): Line[] => {
    const b = (r: Run) => boxes.get(r.to)!;
    const key = (r: Run) => (row ? b(r).y : b(r).x);
    const along = (r: Run) => (row ? b(r).x : b(r).y);
    const size = (r: Run) => (row ? b(r).w : b(r).h);
    const sorted = [...left].sort((p, q) => key(p) - key(q) || along(p) - along(q));
    const groups: Run[][] = [];
    for (const r of sorted) {
      const g = groups[groups.length - 1];
      if (g && key(r) - key(g[0]!) <= LINED) g.push(r);
      else groups.push([r]);
    }
    return groups.flatMap((g) => {
      g.sort((p, q) => along(p) - along(q));
      const parts: Run[][] = [[g[0]!]];
      for (const [i, r] of g.entries()) {
        if (i === 0) continue;
        const was = g[i - 1]!;
        // Beside each other they aren't one below the other.
        const gap = along(r) - along(was) - size(was);
        if (r.to !== was.to && (gap > NEXT || gap < -size(was) / 2)) parts.push([r]);
        else parts[parts.length - 1]!.push(r);
      }
      return parts.map((p) => ({ runs: p, as: row ? "row" : "column" }));
    });
  };
  const grids = (columns: Line[]): Line[] => {
    const cols = columns.map(({ runs }) => ((bs) => ({ runs, l: Math.min(...bs.map((b) => b.x)), r: Math.max(...bs.map((b) => b.x + b.w)), top: Math.min(...bs.map((b) => b.y)) }))(runs.map((r) => boxes.get(r.to)!)));
    const chains: (typeof cols)[] = [];
    for (const c of cols.sort((p, q) => p.l - q.l)) {
      // Beside the last one, starting as high, with room for cables between them.
      const next = chains.find((ch) => ((last) => Math.abs(last.top - c.top) <= LINED && c.l - last.r >= COLUMN_GAP && c.l - last.r <= NEXT)(ch[ch.length - 1]!));
      if (next) next.push(c);
      else chains.push([c]);
    }
    return chains.filter((ch) => ch.length > 1 && ch.some((c) => c.runs.length > 1)).map((ch) => ({ runs: ch.flatMap((c) => c.runs), as: "grid" }));
  };
  for (;;) {
    const many = (g?: { runs: Run[] }) => (g ? new Set(g.runs.map((r) => r.to)).size : 1);
    const columns = lines(false);
    const best = [...columns, ...lines(true), ...grids(columns)].reduce<Line | undefined>((m, g) => (many(g) > many(m) ? g : m), undefined);
    if (!best) return out;
    out.push(best);
    const gone = new Set(best.runs);
    left = left.filter((r) => !gone.has(r));
  }
}

interface Seg {
  a: number; // its place across
  l: number; // and along
  r: number;
  id: string;
}

/** Routes every cable. */
export function squareCables(boxes: Map<string, Box>, cables: Cable[], bundleCables = true): Squares {
  const out: Squares = { lines: new Map(), shared: new Map(), bundles: [], plugged: new Map() };
  const degree = new Map<string, number>();
  for (const c of cables) for (const id of [c.source, c.target]) degree.set(id, (degree.get(id) ?? 0) + 1);

  // Which device each cable is seen from: the switch, for what is plugged into it; between two like it, the upper one.
  const runs = cables.map((c): Run => {
    const [s, t] = [boxes.get(c.source)!, boxes.get(c.target)!];
    const [ds, dt] = [degree.get(c.source)!, degree.get(c.target)!];
    let flip = s.y > t.y;
    if (!c.backbone && ds !== dt) flip = dt > ds;
    else if (Math.abs(s.y - t.y) < CLEAR && !c.aPlug !== !c.bPlug) flip = !c.aPlug;
    return flip ? { c, on: c.target, to: c.source, flip } : { c, on: c.source, to: c.target, flip };
  });
  const byDevice = new Map<string, Run[]>();
  for (const r of runs) byDevice.set(r.on, [...(byDevice.get(r.on) ?? []), r]);

  const all = [...boxes];
  const flat = { 1: all, [-1]: all.map(([id, b]) => [id, turned(b, -1)] as [string, Box]) } as Record<Turn, [string, Box][]>;
  const at = { 1: new Map(flat[1]), [-1]: new Map(flat[-1]) } as Record<Turn, Map<string, Box>>;
  /** How many devices a line through `ps` runs behind. */
  const behind = (ps: Point[], t: Turn, not: string[], by = 2) =>
    flat[t].filter(([id, b]) => !not.includes(id) && ps.some((q, i) => i > 0 && passes(b, ps[i - 1]!, q, by))).length;

  const ways: Way[] = [];
  const add = (id: string, on: string, t: Turn, entries: Entry[], bundle: boolean, row?: Way["row"]) =>
    ways.push({ id, on, t, up: at[t].get(on)!, entries, bundle, row, lane: 0, from: [], downs: [], ups: [], l: 0, r: 0, room: 0, least: 0 });
  const startOf = (r: Run, t: Turn) => {
    const p = plugOf(r, "on")?.[t === 1 ? "bottom" : "top"];
    return p && at[t].get(r.on)!.x + p.edge;
  };

  const separate = new Set<Run>();
  for (const [on, mine] of byDevice) {
    // --- lined up: a bundle ---
    const may = mine.filter((r) => !r.c.backbone && degree.get(r.to)! < degree.get(on)!);
    const inBundle = new Set<Run>();
    for (const g of linedUp(may, boxes)) {
      if (!bundleCables) {
        for (const r of g.runs) separate.add(r);
        continue;
      }
      const hub = boxes.get(on)!;
      const theirs = g.runs.map((r) => boxes.get(r.to)!);
      const ids = g.runs.map((r) => r.to);
      const top = Math.min(...theirs.map((b) => b.y));
      const foot = Math.max(...theirs.map((b) => b.y + b.h));
      const [lx, rx] = [Math.min(...theirs.map((b) => b.x)), Math.max(...theirs.map((b) => b.x + b.w))];
      const turns: Turn[] = top - hub.y - hub.h >= CLEAR ? [1] : hub.y - foot >= CLEAR ? [-1] : [1, -1];
      let best: { cost: number; t: Turn; entries: Entry[]; row?: Way["row"] } | undefined;
      for (const t of turns) {
        const up = at[t].get(on)!;
        const starts = g.runs.map((r) => startOf(r, t) ?? up.x + up.w / 2);
        const mean = starts.reduce((s, x) => s + x, 0) / starts.length;
        const lane = up.y + up.h + LANE_FROM;
        const low = g.runs.map((r) => at[t].get(r.to)!);
        const first = Math.min(...low.map((b) => b.y));
        const heights = low.map((b, i) => entryY(b, t) + g.runs[i]!.c.offset * 0.7);
        // Beside a column: halfway to what stands there, but not further off it than it has to be.
        const beside = (col: number[], side: -1 | 1) => {
          const edge = side < 0 ? Math.min(...col.map((i) => low[i]!.x)) : Math.max(...col.map((i) => low[i]!.x + low[i]!.w));
          const [y0, y1] = [Math.min(...col.map((i) => heights[i]!)), Math.max(...col.map((i) => heights[i]!))];
          const mine = new Set(col.map((i) => ids[i]!));
          const room = Math.min(...flat[t].filter(([id, b]) => !mine.has(id) && b.y < y1 && b.y + b.h > y0 && (side < 0 ? b.x + b.w / 2 < edge : b.x + b.w / 2 > edge)).map(([, b]) => (side < 0 ? edge - b.x - b.w : b.x - edge)));
          return { x: edge + side * Math.min(SPINE, Math.max(12, room / 2)), y0, y1 };
        };
        if (g.as === "column") {
          for (const side of [-1, 1] as const) {
            const { x, y0, y1 } = beside(low.map((_, i) => i), side);
            const way = [{ x: mean, y: lane }, { x, y: lane }, { x, y: Math.min(Math.max(lane, y0), y1) }];
            const cost = lengthOf(way) + (side < 0 ? 0 : 1) + 600 * (behind(way, t, [on]) + behind([{ x, y: y0 }, { x, y: y1 }], t, [on]));
            const entries = g.runs.map((run, i): Entry => ({ run, lo: low[i]!, at: "side", x, y: heights[i]!, side, start: startOf(run, t) }));
            if (!best || cost < best.cost) best = { cost, t, entries };
          }
          continue;
        }
        // A lane along the row, and into their tops; along the first row of a grid, and down beside each column.
        const into: { entries: Entry[]; cost: number }[] = [];
        if (g.as === "row") into.push({ cost: 0, entries: g.runs.map((run, i): Entry => {
          const socket = plugOf(run, "to")?.[t === 1 ? "top" : "bottom"]; // a server's (decision 0176)
          return { run, lo: low[i]!, at: "top", x: low[i]!.x + (socket ? socket.edge : low[i]!.w / 2 + run.c.offset), y: low[i]!.y, side: 0, start: startOf(run, t), fixed: !!socket };
        }) });
        else
          for (const side of [-1, 1] as const) {
            const cols: number[][] = [];
            low.forEach((b, i) => (i > 0 && Math.abs(b.x - low[i - 1]!.x) <= LINED ? cols[cols.length - 1]!.push(i) : cols.push([i])));
            const ways = cols.map((col) => ({ col, ...beside(col, side) }));
            into.push({
              cost: (side < 0 ? 0 : 1) + 600 * ways.reduce((s, w) => s + behind([{ x: w.x, y: w.y0 }, { x: w.x, y: w.y1 }], t, [on]), 0),
              entries: ways.flatMap((w) => w.col.map((i): Entry => ({ run: g.runs[i]!, lo: low[i]!, at: "side", x: w.x, y: heights[i]!, side, start: startOf(g.runs[i]!, t) }))),
            });
          }
        for (const { entries, cost: base } of into) {
          const downs = entries.map((e) => e.x);
          const [l, r] = [Math.min(...downs), Math.max(...downs)];
          const far = first - up.y - up.h;
          const mid = Math.min(Math.max(mean, l), r);
          // Halfway to what stands above them.
          const over = Math.min(...flat[t].filter(([id, b]) => !ids.includes(id) && b.x < r && b.x + b.w > l && b.y + b.h <= first).map(([, b]) => first - b.y - b.h));
          const row = far >= FAR_ROW || far < CLEAR || over < far ? { y: first - Math.min(SPINE, Math.max(LANE_NEAR - 2, over / 2)), x: far >= CLEAR ? mid : mean < l ? Math.min(lx - BESIDE, l) : mean > r ? Math.max(rx + BESIDE, r) : mid } : undefined;
          const y = row?.y ?? lane;
          const way = [{ x: mean, y: lane }, { x: row?.x ?? mean, y: lane }, { x: row?.x ?? mean, y }];
          const along = [{ x: Math.min(l, row?.x ?? mean), y }, { x: Math.max(r, row?.x ?? mean), y }];
          const cost = base + lengthOf(way) + lengthOf(along) + 600 * (behind(way, t, [on]) + behind(along, t, [on]));
          if (!best || cost < best.cost) best = { cost, t, entries, row };
        }
      }
      const b = best!;
      g.runs.forEach((r) => inBundle.add(r));
      const id = `b:${on}:${g.runs.map((r) => r.c.id).sort()[0]}`;
      add(id, on, b.t, b.entries, true, b.row);
    }

    // --- the others, each its own way ---
    for (const run of mine) {
      if (inBundle.has(run)) continue;
      const { c, to } = run;
      const [hub, it] = [boxes.get(on)!, boxes.get(to)!];
      const down = it.y - hub.y - hub.h >= CLEAR;
      const above = hub.y - it.y - it.h >= CLEAR;
      if (!down && !above) {
        beside(run, hub, it);
        continue;
      }
      const t: Turn = down ? 1 : -1;
      const [up, lo] = [at[t].get(on)!, at[t].get(to)!];
      const foot = up.y + up.h;
      const crossed = (x: number, y: number) => flat[t].filter(([id, b]) => id !== on && id !== to && b.x < x && b.x + b.w > x && b.y + b.h > foot + LANE_FROM && b.y < y).length;
      const top = lo.x + lo.w / 2;
      const [left, right] = [lo.x - BESIDE, lo.x + lo.w + BESIDE];
      const aside = lo.h < PILL || crossed(top, lo.y) > 0;
      const side = !aside ? 0 : crossed(left, lo.y) <= crossed(right, lo.y) ? -1 : 1;
      const into = side === 0 ? plugOf(run, "to")?.[t === 1 ? "top" : "bottom"] : undefined;
      const x = into ? lo.x + into.edge : (side === 0 ? top : side < 0 ? left : right) + c.offset * (side === 0 ? 1 : 0.4) + (c.apart ? side * APART : 0);
      add(c.id, on, t, [{ run, lo, at: side === 0 ? "top" : "side", x, y: side === 0 ? lo.y : entryY(lo, t), side, start: startOf(run, t), fixed: !!into }], false);
    }
  }

  /** Devices beside each other. */
  function beside(run: Run, hub: Box, it: Box) {
    const { c, on, to } = run;
    const right = it.x + it.w / 2 >= hub.x + hub.w / 2;
    const side = right ? -1 : 1;
    const apart = right ? it.x - hub.x - hub.w : hub.x - it.x - it.w;
    const [lo, hi] = [Math.max(hub.y, it.y) + 8, Math.min(hub.y + hub.h, it.y + it.h) - 8];
    if (!plugOf(run, "on") && lo <= hi && apart > 0) {
      // Clamping several parallel zone links to one corner hides all but
      // the last cable. Take the overflow above or below the card instead.
      const want = (entryY(hub) + entryY(it)) / 2 + c.offset;
      const y = Math.min(Math.max(want, lo), hi);
      const ps = [{ x: right ? hub.x + hub.w : hub.x, y }, { x: right ? it.x : it.x + it.w, y }];
      if ((!c.zone || !c.offset || y === want) && behind(ps, 1, [on, to]) === 0) {
        out.lines.set(c.id, run.flip ? ps.reverse() : ps);
        return;
      }
    }
    // Out below or above, whichever is shorter and free, and in at its side, or into its own socket from there.
    let best: { cost: number; t: Turn; e: Entry } | undefined;
    for (const t of [1, -1] as Turn[]) {
      const [up, low] = [at[t].get(on)!, at[t].get(to)!];
      const start = startOf(run, t);
      const socket = plugOf(run, "to")?.[t === 1 ? "bottom" : "top"];
      const x = socket ? low.x + socket.edge : (right ? low.x : low.x + low.w) + side * (Math.min(SPINE, Math.max(12, apart / 2)) + (c.apart ? APART : 0)) + c.offset * 0.4;
      const y = socket ? low.y + low.h : entryY(low, t);
      const lane = Math.max(up.y + up.h, socket ? y : 0) + LANE_FROM;
      const way = [{ x: start ?? up.x + up.w / 2, y: lane }, { x, y: lane }, { x, y }];
      const cost = lengthOf(way) + 600 * behind(way, t, [on, to]) + (t === 1 ? 0 : 1);
      if (!best || cost < best.cost) best = { cost, t, e: { run, lo: low, at: socket ? "under" : "side", x, y, side: socket ? 0 : side, start, fixed: !!socket } };
    }
    add(c.id, on, best!.t, [best!.e], false);
  }

  // Cables from several devices onto one don't end on the same spot.
  const into = new Map<string, { w: Way; e: Entry }[]>();
  for (const w of ways) for (const e of w.entries) if (e.at === "top" && !w.bundle) into.set(`${e.run.to} ${w.t}`, [...(into.get(`${e.run.to} ${w.t}`) ?? []), { w, e }]);
  for (const es of into.values()) {
    if (es.some(({ e }) => e.fixed)) continue;
    const b = es[0]!.e.lo;
    if (es.length < 2) {
      // Straight down from its socket where that is over the device.
      const { e } = es[0]!;
      if (e.start !== undefined && e.start > b.x + 20 && e.start < b.x + b.w - 20) e.x = e.start;
      continue;
    }
    const from = ({ w, e }: { w: Way; e: Entry }) => e.start ?? w.up.x;
    es.sort((p, q) => from(p) - from(q) || p.e.run.c.offset - q.e.run.c.offset);
    const gap = Math.min(PORT_GAP, (b.w - 40) / (es.length - 1));
    es.forEach(({ e }, i) => (e.x = b.x + b.w / 2 + (i - (es.length - 1) / 2) * gap));
  }

  // Without a bundle, each cable needs a distinct lane down the side
  // of the column too. Keep the nearest device in the innermost lane.
  if (separate.size) {
    const taken = new Set<string>();
    const side = ways.filter((w) => !w.bundle && w.entries[0]!.at === "side");
    const key = (w: Way) => `${w.on} ${w.t} ${Math.round(w.entries[0]!.x)}`;
    const distance = (w: Way) => Math.abs(w.entries[0]!.y - (w.up.y + w.up.h));
    for (const w of side) if (!separate.has(w.entries[0]!.run)) taken.add(key(w));
    for (const w of side.sort((a, b) => distance(a) - distance(b))) {
      const e = w.entries[0]!;
      if (!separate.has(e.run)) continue;
      for (let n = 0; n < side.length && taken.has(key(w)); n++) e.x += e.side * APART;
      taken.add(key(w));
    }
  }

  // A column of clients that aren't a bundle still shares a way there.
  const merged: Way[] = [];
  for (const w of ways) {
    const e = w.entries[0]!;
    const same = w.bundle || e.at !== "side" ? undefined : merged.find((m) => !m.bundle && m.on === w.on && m.t === w.t && m.entries[0]!.at === "side" && Math.round(m.entries[0]!.x) === Math.round(e.x));
    if (same) same.entries.push(e);
    else merged.push(w);
  }

  // --- lanes ---
  const sides = new Map<string, Way[]>();
  for (const w of merged) sides.set(`${w.on} ${w.t}`, [...(sides.get(`${w.on} ${w.t}`) ?? []), w]);
  const lanes: Seg[] = []; // taken, in the map as it is
  for (const mine of sides.values()) {
    const { up, t } = mine[0]!;
    const foot = up.y + up.h;
    // Where its socket isn't known, a way leaves by its place in the row of them.
    const aim = (w: Way) => (w.row ? w.row.x : w.entries.reduce((s, e) => s + e.x, 0) / w.entries.length);
    const order = [...mine].sort((p, q) => aim(p) - aim(q));
    const gap = Math.min(PORT_GAP, (up.w - 40) / Math.max(1, order.length - 1));
    order.forEach((w, i) => {
      const mid = up.x + up.w / 2 + (i - (order.length - 1) / 2) * gap;
      for (const e of w.entries) e.start ??= mid;
      w.from = [...new Set(w.entries.map((e) => e.start!))];
      const goes = w.row ? [{ x: w.row.x, y: w.row.y }] : w.entries.map((e) => ({ x: e.x, y: e.y }));
      // One that goes in just below the device: past there first, and back.
      const below = (y: number) => y >= foot + 2 * LANE_NEAR;
      w.downs = [...new Set(goes.filter((g) => below(g.y)).map((g) => g.x))];
      w.ups = [...new Set(goes.filter((g) => !below(g.y)).map((g) => g.x))];
      const xs = [...w.from, ...w.downs, ...w.ups];
      [w.l, w.r] = [Math.min(...xs), Math.max(...xs)];
      w.least = Math.max(0, ...w.entries.filter((e) => e.at === "under").map((e) => e.y - foot + LANE_FROM));
      // Above where its own cables go in, and above the devices it passes over.
      const low = goes.filter((g) => below(g.y)).map((g) => g.y);
      const over = flat[t].filter(([, b]) => b.x < w.r && b.x + b.w > w.l && b.y >= foot + 2 * LANE_NEAR).map(([, b]) => b.y);
      w.room = Math.min(...low, ...over) - foot - LANE_NEAR;
      if (w.row && w.row.y > foot) w.room = Math.max(w.room, w.row.y - foot); // it can be the row's own
    });
    const across = mine.filter((w) => w.r - w.l >= 3 || w.least > 0 || w.ups.length > 0).sort((p, q) => q.r - q.l - (p.r - p.l) || p.l - q.l);
    const inside = (xs: number[], w: Way) => xs.filter((x) => x > w.l && x < w.r).length;
    // How often two cross with `p` in the lane nearer the device.
    const crossings = (p: Way, q: Way) => inside(p.downs, q) + inside(q.from, p) + inside(q.ups, p);
    for (let pass = 0, moved = true; moved && pass < across.length; pass++) {
      moved = false;
      for (let i = 1; i < across.length; i++) {
        const [p, q] = [across[i - 1]!, across[i]!];
        if (crossings(q, p) < crossings(p, q)) ([across[i - 1], across[i]] = [q, p]), (moved = true);
      }
    }
    // Those that don't meet share a lane.
    const deep: number[] = []; // each one's distance from the first lane
    across.forEach((w, i) => deep.push(Math.max(0, ...across.slice(0, i).map((o, k) => (o.l < w.r + 8 && o.r > w.l - 8 ? deep[k]! + LANE + (o.bundle ? WIDER : 0) + (w.bundle ? WIDER : 0) : 0)))));
    const room = Math.min(...across.map((w) => w.room));
    const first = Math.min(LANE_FROM, Math.max(LANE_NEAR, Math.min(...across.map((w, i) => w.room - deep[i]!))), Math.max(LANE_NEAR / 2, (room + LANE_NEAR) / 2));
    const squeeze = Math.min(1, ...across.flatMap((w, i) => (deep[i]! > 0 ? [Math.max(0, w.room - first) / deep[i]!] : [])));
    for (const w of mine) w.lane = foot + first;
    across.forEach((w, i) => {
      w.lane = foot + Math.max(w.least, first + deep[i]! * squeeze);
      if (w.row && w.row.y > foot && w.row.y - w.lane < 2 * LANE) w.row.y = w.lane; // one lane is enough
      // Another device's lane may be here already.
      const free = (y: number) => !lanes.some((s) => s.id !== w.on && Math.abs(s.a - y * t) < LANE_NEAR - 1 && s.l < w.r && s.r > w.l);
      if (!free(w.lane)) {
        const other = [1, -1, 2, -2, 3, -3].map((k) => w.lane + k * LANE_NEAR).find((y) => y >= foot + LANE_NEAR && y <= foot + Math.max(w.room, LANE_FROM) && free(y));
        if (other !== undefined) w.lane = other;
      }
      lanes.push({ a: w.lane * t, l: w.l, r: w.r, id: w.on });
    });
  }

  // --- around what is in the way ---
  const across: Seg[] = []; // stretches already drawn: along x, and along y
  const down: Seg[] = [];
  const note = (ps: Point[], id: string) =>
    ps.forEach((q, i) => {
      const p = ps[i - 1];
      if (!p) return;
      if (Math.abs(p.y - q.y) < 0.5) across.push({ a: p.y, l: Math.min(p.x, q.x), r: Math.max(p.x, q.x), id });
      else down.push({ a: p.x, l: Math.min(p.y, q.y), r: Math.max(p.y, q.y), id });
    });
  const line = (w: Way, e: Entry): Point[] => {
    const start = { x: e.start!, y: w.up.y + w.up.h };
    const ends = e.at === "side" ? [{ x: e.x, y: e.y }, { x: e.side < 0 ? e.lo.x : e.lo.x + e.lo.w, y: e.y }] : [{ x: e.x, y: e.y }];
    const rowed = w.row ? [{ x: w.row.x, y: w.row.y }, { x: e.x, y: w.row.y }] : [];
    if (w.around) return tidy([start, { x: start.x, y: w.lane }, ...w.around, ...rowed, ...ends]);
    if (w.row) return tidy([start, { x: start.x, y: w.lane }, { x: w.row.x, y: w.lane }, ...rowed, ...ends]);
    const straight = Math.abs(start.x - e.x) < 3 && e.y > start.y;
    return tidy(straight ? [{ x: e.x, y: start.y }, ...ends] : [start, { x: start.x, y: w.lane }, { x: e.x, y: w.lane }, ...ends]);
  };
  const shortest = [...merged].sort((p, q) => p.r - p.l - (q.r - q.l));
  const hidden = (w: Way, ls: { e: Entry; ps: Point[] }[]) => ls.some(({ e, ps }) => behind(ps, w.t, [w.on, e.run.to]) > 0 || behind(ps.slice(1), w.t, [e.run.to], -1) > 0);
  const lines = (w: Way) => w.entries.map((e) => ({ e, ps: line(w, e) }));
  const blocked: Way[] = [];
  for (const w of shortest) {
    const ls = lines(w);
    if (hidden(w, ls)) blocked.push(w);
    else ls.forEach(({ ps }) => note(ps.map((p) => back(p, w.t)), w.id));
  }
  for (const w of blocked) {
    const e = w.entries[0]!;
    const plain = { row: w.row && { ...w.row }, lane: w.lane };
    const several = new Set(w.entries.map((x) => x.x)).size > 1; // they part in more than one place
    if (several) w.row ??= { x: e.x, y: Math.min(...w.entries.map((x) => x.lo.y)) - KEEP_OFF - 3 };
    const theirs = new Set(w.entries.map((x) => x.run.to));
    const solid = flat[w.t].map(([, b]) => b);
    // To where they part: the near end of a column's spine, a row's lane, or just off the one device.
    const ys = w.entries.map((x) => x.y);
    const goals: Point[] = w.row
      ? [{ x: Math.min(...w.entries.map((x) => x.x)), y: w.row.y }, { x: Math.max(...w.entries.map((x) => x.x)), y: w.row.y }, { x: w.row.x, y: w.row.y }]
      : e.at === "side"
        ? [...new Set([Math.min(...ys), Math.max(...ys)])].map((y) => ({ x: e.x, y }))
        : [{ x: e.x, y: e.at === "top" ? e.y - KEEP_OFF - 3 : e.y + KEEP_OFF + 3 }];
    // A device that isn't in a bundle can be gone into at its other side too.
    if (e.at === "side" && w.entries.length === 1 && !w.bundle) goals.push({ x: e.side < 0 ? e.lo.x + e.lo.w + BESIDE : e.lo.x - BESIDE, y: e.y });
    const starts = [...new Set([Math.min(...w.from), Math.max(...w.from)])];
    const busy = { across: across.map((s) => ({ ...s, a: s.a * w.t })), down: down.map((s) => (w.t === 1 ? s : { ...s, l: -s.r, r: -s.l })) };
    const near = w.up.y + w.up.h + KEEP_OFF + 3;
    const lane = [Math.max(w.lane, near), near].find((y) => w.from.every((x) => !solid.some((b) => passes(b, { x, y: w.up.y + w.up.h + 1 }, { x, y }, 1))) && !solid.some((b) => passes(b, { x: starts[0]!, y }, { x: starts[starts.length - 1]! + 0.1, y }, 1)));
    w.lane = lane ?? w.lane;
    // What the other cables of the bundle still have to go along with it, and what is in their way there.
    const extra = (g: Point) => (w.entries.length > 1 && !w.row ? behind([{ x: g.x, y: Math.min(...ys) }, { x: g.x, y: Math.max(...ys) }], w.t, [...theirs]) * 600 : 0);
    const best = around(starts.map((x) => ({ x, y: w.lane })), goals.map((g) => ({ ...g, extra: extra(g) })), solid, busy);
    if (best) {
      w.around = best.ps;
      if (w.row) w.row.x = best.goal.x;
      else if (e.at === "side" && w.entries.length === 1 && best.goal.x !== e.x) (e.side = best.goal.x < e.lo.x ? -1 : 1), (e.x = best.goal.x);
    } else (w.lane = plain.lane), (w.row = plain.row);
    const ls = lines(w);
    if (w.entries.length > 1 && hidden(w, ls)) {
      // No way that suits them all: each column its own, then each cable.
      merged.splice(merged.indexOf(w), 1);
      const parts = e.at === "side" && several ? [...new Set(w.entries.map((x) => x.x))].map((at) => w.entries.filter((x) => x.x === at)) : w.entries.map((x) => [x]);
      for (const p of parts) {
        const own: Way = { ...w, id: p.length > 1 ? `b:${w.on}:${p.map((x) => x.run.c.id).sort()[0]}` : p[0]!.run.c.id, entries: p, bundle: w.bundle && p.length > 1, row: undefined, around: undefined, lane: plain.lane, from: [...new Set(p.map((x) => x.start!))] };
        merged.push(own);
        blocked.push(own); // its turn comes in this same loop
      }
      continue;
    }
    ls.forEach(({ ps }) => note(ps.map((p) => back(p, w.t)), w.id));
  }

  // Staggered rows can take the same gap after going around a card.
  // If their sleeves touch, share the stem as far as the first row.
  // Keep the original branches and recheck the *whole* path to each port.
  const joined = new Map<Way, Bundle>();
  const stems: { root: Way; x: number; y: number }[] = [];
  const rows = merged.filter((w) => w.bundle && w.row && w.entries.every((e) => e.at === "top"));
  for (const w of rows.sort((a, b) => a.row!.y - b.row!.y)) {
    const y = w.row!.y;
    if (y - w.lane < 2 * LANE) continue;
    // A detour may meet the row at its first device, after the vertical run.
    const x = w.around ? w.around.find((p, i, ps) => p.y === w.lane && ps[i + 1]?.y === y && ps[i + 1]!.x === p.x)?.x : w.row!.x;
    if (x === undefined) continue;
    for (const s of stems) {
      const root = s.root;
      if (root.on !== w.on || root.t !== w.t || Math.abs(s.x - x) >= 2 * SLEEVE_AIR ||
          y - s.y > NEXT || s.y - w.lane < 2 * LANE) continue;
      const next = { ...w, lane: root.lane, row: { x: s.x, y }, around: undefined };
      if (behind([{ x: s.x, y: root.lane }, { x: s.x, y }], w.t, [w.on], KEEP_OFF) || hidden(next, lines(next))) continue;
      Object.assign(w, next);
      let bundle = joined.get(root);
      if (!bundle) {
        const stem: [Point, Point] = [back({ x: s.x, y: root.lane }, w.t), back({ x: s.x, y: s.y }, w.t)];
        bundle = { id: root.id, on: root.on, ids: [], stem };
        joined.set(root, bundle);
        out.bundles.push(bundle);
      }
      joined.set(w, bundle);
      break;
    }
    if (!joined.has(w)) stems.push({ root: w, x, y });
  }

  // --- the lines, and what is plugged in where ---
  for (const w of merged) {
    const foot = w.up.y + w.up.h;
    for (const e of w.entries) {
      const { run } = e;
      const ps = line(w, e);
      // Sockets nobody knows: they leave together already, as one.
      const at0 = w.from.length > 1 ? w.lane - foot : 0;
      const long = lengthOf(ps);
      const off = e.at === "side" ? Math.abs((e.side < 0 ? e.lo.x : e.lo.x + e.lo.w) - e.x) : Math.abs(e.y - (w.row?.y ?? w.lane));
      const real = ps.map((p) => back(p, w.t));
      out.lines.set(run.c.id, run.flip ? real.reverse() : real);
      if (w.bundle) out.shared.set(run.c.id, run.flip ? { from: off, to: long - at0 } : { from: at0, to: long - off });
      const [mine, theirs] = [boxes.get(run.on)!, boxes.get(run.to)!];
      const out_ = over(mine, plugOf(run, "on")?.[w.t === 1 ? "bottom" : "top"]);
      const in_ = e.fixed ? over(theirs, plugOf(run, "to")?.[(w.t === 1) === (e.at === "top") ? "top" : "bottom"]) : undefined;
      out.plugged.set(run.c.id, run.flip ? { a: in_, b: out_ } : { a: out_, b: in_ });
    }
    if (w.bundle) {
      const ids = w.entries.map((e) => e.run.c.id);
      const group = joined.get(w);
      if (group) group.ids.push(...ids);
      else out.bundles.push({ id: w.id, on: w.on, ids, across: w.row || w.around ? undefined : acrossOf(w) });
    }
  }
  return out;
}

/** A bundle's lane, from the first to the last that joins or leaves it. */
function acrossOf(w: Way): [Point, Point] {
  const xs = [...w.from, ...w.entries.map((e) => e.x)];
  return [back({ x: Math.min(...xs), y: w.lane }, w.t), back({ x: Math.max(...xs), y: w.lane }, w.t)];
}

/** A cable's last stretch, from the device's edge into its socket. */
const over = (b: Box, p?: Plug): InFront | undefined =>
  p && {
    lines: [...(p.more ?? []), p.path].map((l) => l.map((q) => ({ x: b.x + q.x, y: b.y + q.y }))),
    num: p.num && { ...p.num, x: b.x + p.num.x, y: b.y + p.num.y },
  };

const BEND = 60; // a corner costs as much as this many px
const ON_TOP = 250; // the most a stretch along another cable costs
const CROSS = 14;
const REACH = 420; // how far out of its way a cable looks

interface Goal extends Point {
  extra: number; // what ending here costs on top
}

/** The cheapest way with square corners from one of `from` to one of `goals`, clear of every box; null when there is none. */
function around(from: Point[], goals: Goal[], boxes: Box[], busy: { across: Seg[]; down: Seg[] }): { ps: Point[]; goal: Goal } | null {
  const ends = [...from, ...goals];
  const lo = { x: Math.min(...ends.map((p) => p.x)) - REACH, y: Math.min(...ends.map((p) => p.y)) - REACH };
  const hi = { x: Math.max(...ends.map((p) => p.x)) + REACH, y: Math.max(...ends.map((p) => p.y)) + REACH };
  const solid = boxes.filter((b) => b.x < hi.x && b.x + b.w > lo.x && b.y < hi.y && b.y + b.h > lo.y);
  // The lines worth going along: beside each device, with room for a second and a third cable, and where the ends are.
  const rows = (k: "x" | "y", size: (b: Box) => number) => {
    const must = new Set(ends.map((p) => p[k]));
    const at = [...must];
    for (const b of solid) for (const n of [0, 1, 2]) at.push(b[k] - KEEP_OFF * 2 - n * LANE, b[k] + size(b) + KEEP_OFF * 2 + n * LANE);
    const out: number[] = [];
    for (const v of at.filter((v) => v >= lo[k] && v <= hi[k]).sort((m, n) => m - n)) {
      const last = out[out.length - 1];
      if (last !== undefined && v - last <= 3 && !(must.has(v) && v !== last)) continue;
      out.push(v);
    }
    return out;
  };
  const xs = rows("x", (b) => b.w);
  const ys = rows("y", (b) => b.h);
  const [W, H] = [xs.length, ys.length];
  /** The first of `vs` that is over v. */
  const above = (vs: number[], v: number) => {
    let [a, b] = [0, vs.length];
    while (a < b) {
      const m = (a + b) >> 1;
      if (vs[m]! > v) b = m;
      else a = m + 1;
    }
    return a;
  };
  // What each stretch between two lines costs: from (i, j) to the right, and down.
  const right = new Float64Array(W * H);
  const down = new Float64Array(W * H);
  for (let j = 0; j < H; j++) for (let i = 0; i < W; i++) (right[j * W + i] = i + 1 < W ? xs[i + 1]! - xs[i]! : Infinity), (down[j * W + i] = j + 1 < H ? ys[j + 1]! - ys[j]! : Infinity);
  for (const b of solid) {
    const [l, r, t, f] = [b.x - KEEP_OFF, b.x + b.w + KEEP_OFF, b.y - KEEP_OFF, b.y + b.h + KEEP_OFF];
    for (let j = above(ys, t); j < H && ys[j]! < f; j++) for (let i = Math.max(0, above(xs, l) - 1); i < W && xs[i]! < r; i++) right[j * W + i] = Infinity;
    for (let i = above(xs, l); i < W && xs[i]! < r; i++) for (let j = Math.max(0, above(ys, t) - 1); j < H && ys[j]! < f; j++) down[j * W + i] = Infinity;
  }
  // Other cables: along one costs a lot, across one a little.
  const others = (segs: Seg[], as: number[], ls: number[], cell: (a: number, l: number) => number, along: Float64Array, over: Float64Array, cross: (a: number, l: number) => number) => {
    for (const s of segs) {
      for (let a = above(as, s.a - 9); a < as.length && as[a]! < s.a + 9; a++)
        for (let l = Math.max(0, above(ls, s.l) - 1); l + 1 < ls.length && ls[l]! < s.r; l++) along[cell(a, l)]! += Math.max(0, Math.min(ON_TOP, (Math.min(ls[l + 1]!, s.r) - Math.max(ls[l]!, s.l) - 1)));
      const at = above(as, s.a) - 1;
      if (at >= 0 && at + 1 < as.length) for (let l = above(ls, s.l); l < ls.length && ls[l]! < s.r; l++) over[cross(at, l)]! += CROSS;
    }
  };
  others(busy.across, ys, xs, (j, i) => j * W + i, right, down, (j, i) => j * W + i);
  others(busy.down, xs, ys, (i, j) => j * W + i, down, right, (i, j) => j * W + i);

  const cost = new Float64Array(W * H * 2).fill(Infinity);
  const prev = new Int32Array(W * H * 2).fill(-1);
  const heap: [number, number][] = [];
  const push = (f: number, k: number) => {
    let i = heap.push([f, k]) - 1;
    for (let up = (i - 1) >> 1; i > 0 && heap[up]![0] > heap[i]![0]; i = up, up = (i - 1) >> 1) [heap[up], heap[i]] = [heap[i]!, heap[up]!];
  };
  const pop = () => {
    const top = heap[0]!;
    const last = heap.pop()!;
    if (heap.length > 0) {
      heap[0] = last;
      for (let i = 0; ; ) {
        const [l, r] = [2 * i + 1, 2 * i + 2];
        let m = i;
        if (l < heap.length && heap[l]![0] < heap[m]![0]) m = l;
        if (r < heap.length && heap[r]![0] < heap[m]![0]) m = r;
        if (m === i) break;
        [heap[m], heap[i]] = [heap[i]!, heap[m]!];
        i = m;
      }
    }
    return top;
  };
  const place = (p: Point) => (above(ys, p.y) - 1) * W + above(xs, p.x) - 1;
  const at = new Map(goals.map((g) => [place(g), g]));
  const guess = (n: number) => {
    const [x, y] = [xs[n % W]!, ys[Math.floor(n / W)]!];
    return Math.min(...goals.map((g) => Math.abs(x - g.x) + Math.abs(y - g.y) + g.extra));
  };
  const starts = new Set(from.map(place));
  for (const n of starts) for (const d of [0, 1]) (cost[n * 2 + d] = 0), push(guess(n), n * 2 + d);
  // Reaching a goal is one more step, with what ending there costs.
  let best: { k: number; cost: number; goal: Goal } | undefined;
  while (heap.length > 0) {
    const [f, k] = pop();
    if (best && f >= best.cost) break;
    const [n, d] = [k >> 1, k & 1];
    if (f > cost[k]! + guess(n) + 0.01) continue; // reached cheaper since
    const goal = at.get(n);
    if (goal && (!best || cost[k]! + goal.extra < best.cost)) best = { k, cost: cost[k]! + goal.extra, goal };
    const i = n % W;
    for (const [to, by, d2] of [[n + 1, right[n]!, 0], [n - 1, i > 0 ? right[n - 1]! : Infinity, 0], [n + W, down[n]!, 1], [n - W, n >= W ? down[n - W]! : Infinity, 1]] as const) {
      if (by === Infinity) continue;
      const c = cost[k]! + by + (d2 === d || (prev[k] === -1 && starts.has(n)) ? 0 : BEND);
      const k2 = to * 2 + d2;
      if (c < cost[k2]!) (cost[k2] = c), (prev[k2] = k), push(c + guess(to), k2);
    }
  }
  if (!best) return null;
  const ps: Point[] = [];
  for (let k = best.k; k >= 0; k = prev[k]!) ps.push({ x: xs[(k >> 1) % W]!, y: ys[Math.floor((k >> 1) / W)]! });
  return { ps: tidy(ps.reverse()), goal: best.goal };
}

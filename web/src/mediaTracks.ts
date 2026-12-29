// The Media diagram drawn as straight tracks (decision 0102): each kind of title has one straight track, left to right,
// through the cards on its way. An app several kinds share is one tall card that all their tracks run through, and the
// titles it has are named inside it, on their track. The stops come from ways() (mediaCables.ts), so the tracks claim
// no more than layout()'s lines do. Pure; MediaFlowView.tsx draws it.
import { ASK_GAP, linkOf, MINI, ways, type Link } from "./mediaCables";
import type { Layout, Lane, NodeId } from "./mediaLayout";

export const TRACK_CARD = { w: 166, h: 84 };
const PITCH = 112; // between two tracks
const EXT = 10; // how much further a tall card reaches past its outer tracks, for the titles there
const TOP = 12;
const SPREAD = 1500; // what the columns spread over
const GAP_MIN = 28;
const GAP_MAX = 64;
/** A tall card's width: enough for the titles named in it. */
const TALL: Partial<Record<NodeId, number>> = { seerr: 128, prowlarr: 146, qbit: 172, dl: 156, ff: 138, subs: 138, plex: 166 };
/** Left to right. */
const COLS: NodeId[][] = [["seerr"], ["radarr", "sonarr", "lidarr", "chaptarr"], ["prowlarr"], ["qbit"], ["dl"], ["books", "movies", "tv", "music"], ["ff"], ["subs"], ["plex", "navi", "abs"]];

export interface Stop {
  id: NodeId;
  x: number;
  y: number;
  w: number;
  h: number;
  /** The kinds whose tracks run through it. */
  lanes: Lane[];
  /** Shared by several kinds: one card across their tracks. */
  tall: boolean;
  /** For a tall card: where its name sits, between two of its tracks (canvas y). */
  head?: number;
}

/** A piece of a track between two stops: working, not connected yet (and why), or next to an app that is down. */
export interface Stretch {
  lane: Lane;
  x: number;
  w: number;
  state: "ok" | "off" | "down";
  note?: string;
  /** Where the note goes, and how wide it may be: in the shared card before the gap, where its track has room, or in the
   * gap when that is wide enough. */
  noteAt?: { x: number; w: number };
}

export interface Tracks {
  w: number;
  h: number;
  rows: Lane[];
  /** A track's height on the canvas. */
  y: Record<Lane, number>;
  stops: Stop[];
  /** From a custom app down to the app it sends requests to (decision 0134). */
  link?: Link;
  /** The stops on a kind's track, in order. */
  of: Record<Lane, Stop[]>;
  /** Where a kind's track starts and ends. */
  from: Record<Lane, number>;
  to: Record<Lane, number>;
  /** The kinds named above their track in a tall card; the others below it. */
  above: (s: Stop, l: Lane) => boolean;
  /** The pieces of each track, given which cards are down. */
  stretches: (down: (id: NodeId) => boolean) => Stretch[];
}

export function tracks(plan: Layout): Tracks {
  const w8 = ways(plan);
  const { on, rows } = w8;
  const y = {} as Record<Lane, number>;
  rows.forEach((l, i) => (y[l] = TOP + EXT + i * PITCH + TRACK_CARD.h / 2));
  const mid = rows.length ? (y[rows[0]!] + y[rows.at(-1)!]) / 2 : TOP + EXT + TRACK_CARD.h / 2;
  const way = Object.fromEntries(rows.map((l) => [l, w8.stops(l, true)])) as Record<Lane, NodeId[]>;
  const lanesAt = (id: NodeId) => rows.filter((l) => way[l].includes(id));

  const cols = (on.has("seerr") ? COLS : [["ask" as NodeId], ...COLS]).map((c) => c.filter((id) => on.has(id))).filter((c) => c.length > 0);
  const width = (id: NodeId) => (lanesAt(id).length > 1 ? (TALL[id] ?? TRACK_CARD.w) : TRACK_CARD.w);
  const wide = (c: NodeId[]) => Math.max(...c.map(width));
  const sum = cols.reduce((n, c) => n + wide(c), 0);
  const gap = cols.length > 1 ? Math.max(GAP_MIN, Math.min(GAP_MAX, Math.floor((SPREAD - sum) / (cols.length - 1)))) : 0;
  const stops: Stop[] = [];
  let x = 0;
  for (const c of cols) {
    const cw = wide(c);
    for (const id of c) {
      const ls = lanesAt(id);
      const tall = ls.length > 1;
      const ys = ls.length ? ls.map((l) => y[l]) : [mid];
      const top = Math.min(...ys) - TRACK_CARD.h / 2 - (tall ? EXT : 0);
      const s: Stop = { id, x, y: top, w: cw, h: Math.max(...ys) + TRACK_CARD.h / 2 + (tall ? EXT : 0) - top, lanes: ls, tall };
      if (tall) {
        // Between movies and TV when it has both; otherwise between its middle two tracks.
        const k = ls.includes("movies") && ls.includes("tv") ? ls.indexOf("tv") : Math.ceil(ls.length / 2);
        s.head = (y[ls[k - 1]!] + y[ls[k]!]) / 2;
      }
      stops.push(s);
    }
    x += cw + gap;
  }
  // A card on no track (Plex with no folder it plays, say) sits in the middle, or below the tracks when that is taken or a
  // track would run through it.
  const hit = (a: Stop, b: Stop) => a !== b && a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
  for (const s of stops) if (!s.lanes.length && (stops.some((o) => hit(s, o)) || rows.some((l) => y[l] > s.y && y[l] < s.y + s.h))) s.y = Math.max(...stops.map((o) => o.y + o.h)) + 16;
  const at = (id: NodeId) => stops.find((s) => s.id === id)!;
  // A custom app sits above the app it sends requests to, and the rest moves down where there is no room for it.
  if (on.has("ask") && on.has("seerr")) {
    const s = at("seerr");
    stops.push({ id: "ask", x: s.x, y: s.y - ASK_GAP - MINI.h, w: s.w, h: MINI.h, lanes: [], tall: false });
    const down = Math.max(0, TOP - at("ask").y);
    for (const q of stops) {
      q.y += down;
      if (q.head !== undefined) q.head += down;
    }
    for (const l of rows) y[l] += down;
  }
  const of = Object.fromEntries(rows.map((l) => [l, way[l].map(at)])) as Record<Lane, Stop[]>;
  // A track starts at the right edge of a tall first stop (or under a card of its own), and ends the same way.
  const from = Object.fromEntries(rows.map((l) => [l, of[l].length ? (of[l][0]!.tall ? of[l][0]!.x + of[l][0]!.w : of[l][0]!.x + of[l][0]!.w / 2) : 0])) as Record<Lane, number>;
  const to = Object.fromEntries(rows.map((l) => [l, of[l].length ? (of[l].at(-1)!.tall ? of[l].at(-1)!.x : of[l].at(-1)!.x + of[l].at(-1)!.w / 2) : 0])) as Record<Lane, number>;
  const stretches = (down: (id: NodeId) => boolean): Stretch[] => {
    const out: Stretch[] = [];
    for (const l of rows) {
      const ss = of[l];
      for (let i = 1; i < ss.length; i++) {
        const a = ss[i - 1]!;
        const b = ss[i]!;
        const x0 = Math.max(from[l], i === 1 ? from[l] : a.x + a.w / 2);
        const x1 = Math.min(to[l], i === ss.length - 1 ? to[l] : b.x + b.w / 2);
        const note = w8.off(l, b.id);
        const state = note ? "off" : down(a.id) || down(b.id) ? "down" : "ok";
        const last = out.at(-1);
        if (last && last.lane === l && last.state === state && !note && !last.note) last.w = x1 - last.x;
        else if (x1 > x0) {
          const gap = b.x - (a.x + a.w);
          const noteAt = !note ? undefined : a.tall && gap < 140 ? { x: a.x + a.w / 2, w: a.w - 14 } : { x: a.x + a.w + gap / 2, w: Math.max(gap - 8, 60) };
          out.push({ lane: l, x: x0, w: x1 - x0, state, note, noteAt });
        }
      }
    }
    return out;
  };
  const h = rows.length ? y[rows.at(-1)!] + TRACK_CARD.h / 2 + EXT + 2 : TOP + TRACK_CARD.h + 2 * EXT;
  return {
    w: Math.max(TRACK_CARD.w, ...stops.map((s) => s.x + s.w)),
    h: Math.max(h, ...stops.map((s) => s.y + s.h + 2)),
    rows,
    y,
    stops,
    link: w8.has("ask-seerr") ? linkOf(at("ask"), at("seerr")) : undefined,
    of,
    from,
    to,
    above: (s, l) => s.head === undefined || y[l] < s.head,
    stretches,
  };
}

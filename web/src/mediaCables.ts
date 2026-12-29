// The Media diagram drawn as cables (decision 0102): one cable for each kind of title, the way such a title travels. The
// cables come together in the apps the kinds share (Seerr, Prowlarr, the download client, Downloads, the media server)
// and part again; FileFlows and Bazarr hang off the cables they work on. What is connected comes from layout()'s lines
// (mediaLayout.ts, decision 0094): a cable runs only where a line is, and a line that isn't connected yet is a broken
// stretch that says why. Pure; MediaFlowView.tsx draws it.
import { ARR, OWN, type Lane, type Layout, type NodeId } from "./mediaLayout";

export const CARD = { w: 154, h: 84 };
export const MINI = { w: 130, h: 50 };
const PITCH = 110; // between the rows' middles, with three or four rows
const PITCH_FEW = 156; // with one or two: room for titles above and below the shared apps
const TOP = 12;
const TAGS = 92; // at least this much room above and below the shared apps: what one says it does, and two titles
const FAN = 92; // where the cables gather into the shared apps and part again
const ROOMY = 124; // the same without FileFlows and Bazarr: the board has the room
const CORE_GAP = 26;
const PORT = 14; // between two cables in a shared app
const BEND = 92; // the widest a cable's turn is

/** Order of the rows, top to bottom: books above movies, music below TV (decisions 0098, 0100). */
export const ROWS: Lane[] = ["books", "movies", "tv", "music"];
/** The apps every kind shares, left to right; the titles they hold are listed beside them. */
export const CORE: NodeId[] = ["prowlarr", "qbit", "dl"];
const PLAYERS: NodeId[] = ["plex", "navi", "abs"];
const HELPERS: NodeId[] = ["ff", "subs"];

export interface Box {
  id: NodeId;
  x: number;
  y: number;
  w: number;
  h: number;
  /** The kinds whose cables run through it, or hang off it. */
  lanes: Lane[];
  mini?: boolean;
}

/** One stretch of a cable, between two cards, or from a cable to FileFlows or Bazarr. */
export interface Part {
  id: string;
  lane: Lane;
  from: NodeId;
  to: NodeId;
  /** Where it starts, and the path from there on (no M), so stretches join into one path. */
  a: [number, number];
  body: string;
  /** layout()'s lines it stands for: dots, a traced route and what is said about it come from them. */
  edges: string[];
  /** It isn't connected yet: why, said on it. */
  off?: string;
  /** Hanging off the cable: FileFlows or Bazarr. */
  tap?: boolean;
  /** Away from the cable to a second player: music to Plex, beside Navidrome. */
  branch?: boolean;
  /** Where its words go when it is pointed at. */
  mid: [number, number];
}

/** The short line down from a custom app's card to the app it sends requests to, left of that card's badge. */
export interface Link {
  x: number;
  y: number;
  h: number;
}
export const ASK_GAP = 26;
export const linkOf = (ask: { y: number; h: number }, to: { x: number; y: number }): Link => ({ x: to.x + 26, y: ask.y + ask.h, h: to.y - ask.y - ask.h });

export interface Cables {
  w: number;
  h: number;
  rows: Lane[];
  boxes: Box[];
  /** Each kind's stretches in order, then the ones that hang off it or branch away. */
  parts: Part[];
  /** From a custom app down to the app it sends requests to (decision 0134). */
  link?: Link;
  /** Titles held by a shared app: the kinds in these rows are listed above it, the others below. */
  above: (l: Lane) => boolean;
}

const path = (pts: [number, number][]) => pts.map(([x, y]) => `L ${x} ${y}`).join(" ");
/** From a to b: straight, then a turn of at most BEND at the end. */
function run(a: [number, number], b: [number, number], bend = BEND): string {
  if (a[1] === b[1]) return path([b]);
  const s = Math.max(a[0], b[0] - bend);
  const m = (s + b[0]) / 2;
  return `${s > a[0] ? `L ${s} ${a[1]} ` : ""}C ${m} ${a[1]} ${m} ${b[1]} ${b[0]} ${b[1]}`;
}

/** Each kind's way, from layout()'s lines: who asks, the shared apps it goes through, its folder, who works on it there and
 * where it is played. All three drawings of the diagram (decision 0102) take their stops from here. */
export function ways(plan: Layout) {
  const on = plan.on;
  const edges = new Map(plan.edges.map((e) => [e.id, e]));
  const has = (id: string) => edges.has(id);
  const rows = ROWS.filter((l) => plan.lanes.some((x) => x.id === l));
  const core = CORE.filter((id) => on.has(id));
  const via = (l: Lane): NodeId[] => {
    const a = ARR[l];
    return core.filter((id) => (id === "prowlarr" ? has(`${a}-prowlarr`) : id === "qbit" ? has(`${a}-qbit`) : has(`dl-${a}`)));
  };
  const player = (l: Lane): NodeId | undefined => (OWN[l] && on.has(OWN[l]!.node) && has(`${l}-${OWN[l]!.node}`) ? OWN[l]!.node : has(`${l}-plex`) ? "plex" : undefined);
  const asks = (l: Lane) => on.has("seerr") && has(`seerr-${ARR[l]}`);
  const tapped = (id: NodeId) => rows.filter((l) => (id === "ff" ? has(`${l}-ff`) : has(`subs-${l}`)));
  const branch = rows.filter((l) => player(l) !== "plex" && has(`${l}-plex`)); // music Plex plays too, beside Navidrome
  /** The cards on a kind's way, in order; FileFlows and Bazarr only with `helpers`. */
  const stops = (l: Lane, helpers = false): NodeId[] => [
    ...(asks(l) ? ["seerr" as NodeId] : []),
    ...(on.has(ARR[l]) ? [ARR[l]] : []),
    ...via(l),
    ...(on.has(l) ? [l] : []),
    ...(helpers ? HELPERS.filter((id) => on.has(id) && tapped(id).includes(l)) : []),
    ...(player(l) ? [player(l)!] : []),
  ];
  /** The line between two stops that isn't connected yet: why. */
  const off = (l: Lane, to: NodeId) => {
    const e = edges.get(`${ARR[l]}-${l}`);
    return to === l && e?.off ? e.label : undefined;
  };
  return { on, edges, has, rows, core, via, player, asks, tapped, branch, stops, off };
}

export function cables(plan: Layout): Cables {
  const { on, has, rows, core, via, player, asks, tapped, branch, stops: stopsOf, off: offOf } = ways(plan);
  const pitch = rows.length > 2 ? PITCH : PITCH_FEW;
  const cy = (l: Lane) => TOP + rows.indexOf(l) * pitch + CARD.h / 2;
  const middle = (ls: Lane[]) => (ls.length ? (Math.min(...ls.map(cy)) + Math.max(...ls.map(cy))) / 2 : rows.length ? (cy(rows[0]!) + cy(rows.at(-1)!)) / 2 : TOP + CARD.h / 2);

  const boxes: Box[] = [];
  const put = (id: NodeId, x: number, mid: number, lanes: Lane[], w = CARD.w, h = CARD.h, mini = false) => boxes.push({ id, x, y: mid - h / 2, w, h, lanes, mini });
  const helpers = HELPERS.filter((id) => on.has(id));
  const roomy = helpers.length === 0;
  const fan = roomy ? ROOMY : FAN;
  let x = 0;
  if (on.has("seerr")) {
    const ls = rows.filter(asks);
    put("seerr", x, middle(ls), ls, CARD.w - 20);
    // Above it, where nothing else is: a column of its own would make the diagram too wide for a laptop.
    if (on.has("ask")) put("ask", x + 2, middle(ls) - CARD.h / 2 - ASK_GAP - MINI.h / 2, [], MINI.w, MINI.h, true);
    x += CARD.w - 20 + (roomy ? 58 : 40);
  } else if (on.has("ask")) {
    put("ask", x, middle([]), [], MINI.w, MINI.h, true);
    x += MINI.w + 40;
  }
  const arrs = rows.filter((l) => on.has(ARR[l]));
  for (const l of arrs) put(ARR[l], x, cy(l), [l]);
  if (arrs.length) x += CARD.w + fan;
  const coreLanes = rows.filter((l) => via(l).length > 0);
  const coreMid = middle(coreLanes);
  const coreL = x;
  for (const id of core) {
    put(id, x, coreMid, coreLanes.filter((l) => via(l).includes(id)));
    x += CARD.w + CORE_GAP;
  }
  const coreR = core.length ? x - CORE_GAP : x;
  if (core.length) x = coreR + fan;
  const folders = rows.filter((l) => on.has(l));
  for (const l of folders) put(l, x, cy(l), [l]);
  const folderR = folders.length ? x + CARD.w : x;
  let mini = folderR + 20;
  for (const id of helpers) {
    const ls = tapped(id);
    // Between the cables it works on; beside the one cable when there is only one, on the side that has room.
    const y = ls.length > 1 ? middle(ls) : ls.length ? cy(ls[0]!) + (rows.indexOf(ls[0]!) === rows.length - 1 && rows.length > 1 ? -pitch / 2 : pitch / 2) : middle([]);
    put(id, mini, y, ls, MINI.w, MINI.h, true);
    mini += MINI.w + 10;
  }
  x = helpers.length ? mini - 10 + 64 : folderR + 140;
  const players = PLAYERS.filter((id) => on.has(id));
  for (const id of players) {
    const ls = rows.filter((l) => player(l) === id);
    const own = rows.find((l) => OWN[l]?.node === id);
    put(id, x, ls.length ? middle(ls) : own ? cy(own) : middle(rows.filter((l) => l === "movies" || l === "tv")), [...ls, ...(id === "plex" ? branch : [])]);
  }
  if (!players.length) x = folderR;
  else x += CARD.w;
  if (!boxes.length) return { w: CARD.w, h: CARD.h, rows, boxes, parts: [], above: () => true };

  // A card on no cable of its own (Plex with nothing it plays, or only music beside Navidrome) sits in the middle, or below the others when that is taken.
  const hit = (a: Box, b: Box) => a !== b && a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
  for (const b of boxes) if (boxes.some((o) => hit(b, o)) && (!b.lanes.length || PLAYERS.includes(b.id))) b.y = Math.max(...boxes.map((o) => o.y + o.h)) + 16;
  // Room for the titles above and below the shared apps, and nothing off the top.
  const mid = boxes.find((b) => CORE.includes(b.id));
  const down = Math.max(0, (mid ? TAGS - mid.y : 0), 20 - Math.min(...boxes.map((b) => b.y)));
  for (const b of boxes) b.y += down;
  const at = (id: NodeId) => boxes.find((b) => b.id === id)!;
  const port = (id: NodeId, l: Lane) => {
    const b = at(id);
    const ls = CORE.includes(id) ? coreLanes : b.lanes;
    const i = ls.indexOf(l);
    return b.y + b.h / 2 + (ls.length > 1 && i >= 0 ? (i - (ls.length - 1) / 2) * PORT : 0);
  };
  const right = (id: NodeId) => at(id).x + at(id).w;
  const coreBottom = mid ? mid.y + mid.h : 0;
  const h = Math.ceil(Math.max(...boxes.map((b) => b.y + b.h), mid ? coreBottom + TAGS : 0) + 4);
  const parts: Part[] = [];

  for (const l of rows) {
    const arr = ARR[l];
    const stops = stopsOf(l);
    for (let i = 1; i < stops.length; i++) {
      const from = stops[i - 1]!;
      const to = stops[i]!;
      const inCore = CORE.includes(from) && CORE.includes(to);
      const a: [number, number] = [right(from), port(from, l)];
      const b: [number, number] = [at(to).x, port(to, l)];
      let body: string;
      if (inCore) body = path([b]);
      else if (CORE.includes(to)) body = run(a, [coreL, b[1]]) + (b[0] > coreL ? " " + path([b]) : ""); // gather, then behind the shared cards
      else if (CORE.includes(from)) {
        const c: [number, number] = [coreR, a[1]];
        body = (a[0] < coreR ? path([c]) + " " : "") + run(c, b);
      } else body = run(a, b, PLAYERS.includes(to) && helpers.length ? b[0] - (mini - 10) - 2 : BEND);
      const ids =
        to === arr ? [`seerr-${arr}`]
        : to === "prowlarr" ? [`${arr}-prowlarr`]
        : to === "qbit" ? [`${arr}-qbit`]
        : to === "dl" ? ["qbit-dl"]
        : to === l ? [`dl-${arr}`, `${arr}-${l}`]
        : [`${l}-${to}`];
      const mine = ids.filter(has);
      const off = offOf(l, to);
      parts.push({ id: `${from}-${to}/${l}`, lane: l, from, to, a, body, edges: mine, off, mid: [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2] });
    }
    // FileFlows and Bazarr hang off the cable after its folder.
    for (const id of helpers) {
      if (!tapped(id).includes(l)) continue;
      const m = at(id);
      const y = port(l, l);
      const tx = m.x + m.w / 2;
      const up = y < m.y;
      const a: [number, number] = [tx, y];
      const e = up ? m.y : m.y + m.h;
      parts.push({ id: `${l}-${id}/${l}`, lane: l, from: l, to: id, a, body: path([[tx, e]]), edges: (id === "ff" ? [`${l}-ff`, `ff-${l}`] : [`subs-${l}`]).filter(has), tap: true, mid: [tx, (y + e) / 2] });
    }
    if (branch.includes(l) && on.has(l)) {
      const a: [number, number] = [right(l), port(l, l)];
      const b: [number, number] = [at("plex").x, port("plex", l)];
      parts.push({ id: `${l}-plex/${l}`, lane: l, from: l, to: "plex", a, body: run(a, b), edges: [`${l}-plex`], branch: true, mid: [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2] });
    }
  }
  const split = rows.includes("movies") && rows.includes("tv") ? rows.indexOf("tv") : Math.ceil(rows.length / 2);
  return { w: Math.max(x, ...boxes.map((b) => b.x + b.w)), h, rows, boxes, parts, link: has("ask-seerr") ? linkOf(at("ask"), at("seerr")) : undefined, above: (l) => rows.indexOf(l) < split };
}

/** A stretch's length, near enough for how long a dot takes along it. */
export function partLength(p: Part): number {
  let [x, y] = p.a;
  let n = 0;
  const nums = p.body.match(/-?[\d.]+/g)?.map(Number) ?? [];
  const cmds = p.body.match(/[LC]/g) ?? [];
  let k = 0;
  for (const c of cmds) {
    const take = c === "L" ? 2 : 6;
    const [nx, ny] = nums.slice(k + take - 2, k + take) as [number, number];
    n += c === "L" ? Math.hypot(nx - x, ny - y) : Math.hypot(nx - x, ny - y) * 1.12;
    [x, y] = [nx, ny];
    k += take;
  }
  return n;
}

/** The stretches of one kind that can be lit in one go: in order, none broken, and no card on them down. */
export function runs(parts: Part[], lane: Lane, works: (p: Part) => boolean): string[] {
  const out: string[] = [];
  let cur = "";
  for (const p of parts.filter((q) => q.lane === lane && !q.tap && !q.branch)) {
    if (!works(p)) {
      if (cur) out.push(cur);
      cur = "";
      continue;
    }
    cur = cur ? `${cur} L ${p.a.join(" ")} ${p.body}` : `M ${p.a.join(" ")} ${p.body}`;
  }
  if (cur) out.push(cur);
  return out;
}

/** A dot running along a stretch, for things moving on it. */
export interface CableDots {
  id: string;
  lane: Lane;
  ink: string;
  d: string;
  seconds: number;
  n: number;
  /** There and back: a search and what it finds. */
  both: boolean;
}

/** liveDots() counts what moves on each of layout()'s lines; here they run on the stretch that stands for that line. */
export function cableDots(dots: { id: string; ink: string; n: number }[], c: Cables): CableDots[] {
  const out = new Map<string, CableDots>();
  for (const d of dots) {
    const [edge, lane] = d.id.split("/") as [string, Lane];
    const p = c.parts.find((q) => q.lane === lane && q.edges.includes(edge));
    // A download is listed at the download client with how far it got: no dot between the shared cards as well.
    if (!p || p.off || (CORE.includes(p.from) && CORE.includes(p.to))) continue;
    const had = out.get(p.id);
    if (had) had.n = Math.max(had.n, d.n);
    else out.set(p.id, { id: p.id, lane, ink: d.ink, d: `M ${p.a.join(" ")} ${p.body}`, seconds: Math.max(1.6, partLength(p) / 70), n: d.n, both: edge.endsWith("-prowlarr") });
  }
  return [...out.values()];
}

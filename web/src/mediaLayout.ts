// Where the Media diagram's cards sit and how its lines run, worked out from the cards there are (decision 0094): an
// app that isn't set up has no card, no line and no gap, and the lines join what is left. Pure; mediaFlow.ts says what
// the cards show, MediaFlowView.tsx draws them.

import { tr } from "./i18n";
export type Lane = "movies" | "tv" | "music" | "books";
export type NodeId = "ask" | "seerr" | "radarr" | "sonarr" | "lidarr" | "chaptarr" | "prowlarr" | "qbit" | "dl" | Lane | "ff" | "subs" | "plex" | "navi" | "abs";
/** A line's colour: its lane's, FileFlows' green, Bazarr's violet, the media server's yellow or grey. */
export type Ink = Lane | "ff" | "subs" | "plex" | "grey";

export interface Edge {
  id: string;
  /** Corner points, in canvas pixels; the last segment carries the arrow. */
  pts: [number, number][];
  ink: Ink;
  dashed?: boolean;
  /** An arrow at both ends: a question goes out and its answer comes back. */
  both?: boolean;
  /** It can't be used yet: the label says what is missing. */
  off?: boolean;
  label: string;
  /** Where the label sits (top-left) and how wide it is. */
  at: { x: number; y: number; w: number; align?: "left" | "right" | "center" };
  /** The nodes this line joins, for lighting the route. */
  from: NodeId;
  to: NodeId;
}

export interface Layout {
  on: ReadonlySet<NodeId>;
  w: number;
  h: number;
  /** Top-left of each card, in canvas pixels. */
  pos: Partial<Record<NodeId, { x: number; y: number }>>;
  edges: Edge[];
  /** The lanes' boxes, and where each one's title is centred (in canvas pixels). */
  lanes: { id: Lane; x: number; y: number; w: number; h: number; title: { x: number; y: number } }[];
}

export const NODE = { w: 172, h: 88 };
const LANE_H = 124;
const WIDTH = 1396; // what the cards spread over
const GAP_MIN = 28; // many cards: no closer than this, the canvas gets wider instead
const GAP_MAX = 170; // few cards: no further apart than this
const SAVES = 24; // more room between the download client and its folder, for the line's label
const ASKS = 32; // between a custom app and what it sends requests to: beside the width the others spread over
const PAD = 20; // a lane's box around its first and last card
const BETWEEN = 46; // between a lane and what is next to it
const TITLE = 120; // room for a lane's title before its first card, when there is none after it

export const LANES: Lane[] = ["movies", "tv", "music", "books"];
export const ARR: Record<Lane, "radarr" | "sonarr" | "lidarr" | "chaptarr"> = { movies: "radarr", tv: "sonarr", music: "lidarr", books: "chaptarr" };
const APP: Record<Lane, string> = { movies: "Radarr", tv: "Sonarr", music: "Lidarr", books: "Chaptarr" };
/** The lanes with a player of their own at their end (decisions 0098, 0100). Seerr, FileFlows and Bazarr have nothing to do with them. */
export const OWN: Partial<Record<Lane, { node: NodeId; scans: string }>> = { music: { node: "navi", scans: tr("Navidrome scans") }, books: { node: "abs", scans: tr("Audiobookshelf scans") } };
/** Left to right. Cards in one column are above each other: the lanes' at the top and bottom, the others between. */
export const COLUMNS: NodeId[][] = [["ask"], ["seerr"], ["radarr", "sonarr", "lidarr", "chaptarr"], ["prowlarr"], ["qbit"], ["dl"], ["movies", "tv", "music", "books", "ff"], ["subs"], ["plex", "navi", "abs"]];
export const ALL: ReadonlySet<NodeId> = new Set(COLUMNS.flat());

export interface Lacks {
  /** Seerr sends its requests elsewhere. */
  requests?: boolean;
  /** It has no indexers, or none through Prowlarr. */
  indexers?: boolean;
  client?: boolean;
  /** It has no library folder. */
  folder?: boolean;
  /** No media server has a library of this kind. */
  player?: boolean;
}

export interface Wording {
  /** The indexer card is Prowlarr. FlareSolverr alone has the card, but nothing searches through it. */
  searches?: boolean;
  /** A custom app sends its requests to the app on the next card (decision 0134). */
  asks?: boolean;
  /** What Radarr and Sonarr do with a finished download: a torrent's files stay in Downloads, Usenet's don't. */
  puts?: string;
  /** The same for one lane, when it is known which download client its app uses. */
  putsIn?: Partial<Record<Lane, string>>;
  /** What the app that finds a lane's titles is called, when it isn't the one the card is named after. */
  names?: Partial<Record<Lane, string>>;
  /** The media server has a music library. */
  playsMusic?: boolean;
  /** What the media server does with the folders: "Plex scans", "they scan" when there are several. */
  scan?: string;
  /** What is known not to be connected, by lane. No line claims it. */
  lacks?: Partial<Record<Lane, Lacks>>;
}

export function layout(on: ReadonlySet<NodeId>, { searches = true, asks = true, puts = tr("copies"), putsIn = {}, names = {}, playsMusic = true, scan = tr("Plex scans"), lacks: known = {} }: Wording = {}): Layout {
  const has = (id: NodeId) => on.has(id);
  const lanes = LANES.filter((l) => has(ARR[l]) || has(l));
  // Two lanes can reach the row between them; a third can't without crossing their lines. It is then below them, and its
  // lines run up through the lower lane, beside that lane's own (decision 0098). A fourth is above, the same way down.
  const above: Lane | undefined = lanes[3];
  const below: Lane | undefined = lanes[2];
  const pair = lanes.slice(0, 2);
  const upper: Lane | undefined = pair.includes("movies") ? "movies" : pair.length === 2 ? pair.find((l) => l !== "tv") : undefined;
  const lower = pair.find((l) => l !== upper);
  const outer = (l: Lane) => l === above || l === below;
  const laneOf = (id: NodeId) => lanes.find((l) => id === l || id === ARR[l] || id === OWN[l]?.node);
  const inLane = (c: NodeId[] | undefined) => !!c && c.some((id) => has(id) && laneOf(id));

  // Across: the columns that have a card, spread over the width.
  const cols = COLUMNS.filter((c) => c.some(has) && c[0] !== "ask");
  const saves = has("qbit") && has("dl") ? SAVES : 0;
  const padL = inLane(cols[0]) ? PAD : 0;
  const padR = inLane(cols.at(-1)) ? PAD : 0;
  const gap = cols.length > 1 ? Math.min(GAP_MAX, Math.max(GAP_MIN, Math.floor((WIDTH - padL - padR - saves - cols.length * NODE.w) / (cols.length - 1)))) : 0;
  const xs = new Map<NodeId, number>();
  let x = padL;
  if (has("ask")) {
    xs.set("ask", 0);
    x = NODE.w + (cols.length ? ASKS + padL : gap);
  }
  for (const c of cols) {
    if (c[0] === "dl") x += saves;
    for (const id of c) xs.set(id, x);
    x += NODE.w + gap;
  }
  const w = Math.max(NODE.w, x - gap + padR);

  // Down: the fourth lane, the upper lane, the row between, the lower lane, and the third.
  const row = has("ask") || has("seerr") || has("prowlarr") || has("qbit") || has("dl") || has("ff") || has("subs") || has("plex");
  const upTop = above ? LANE_H + BETWEEN : 0;
  const top = upTop + (upper ? LANE_H + BETWEEN : 0); // of the row between
  const lowTop = row ? top + NODE.h + BETWEEN : top;
  const belowTop = lowTop + LANE_H + BETWEEN;
  const h = below ? belowTop + LANE_H : lower ? lowTop + LANE_H : row ? top + NODE.h : LANE_H;
  const laneY = (l: Lane) => (l === above ? 0 : l === upper ? upTop : l === below ? belowTop : lowTop);
  const bottom = top + NODE.h;

  const pos: Layout["pos"] = {};
  for (const id of xs.keys()) {
    if (!has(id)) continue;
    const l = laneOf(id);
    pos[id] = { x: xs.get(id)!, y: l ? laneY(l) + 18 : top };
  }
  const left = (id: NodeId) => xs.get(id)!;
  const right = (id: NodeId) => left(id) + NODE.w;
  const mid = (id: NodeId) => left(id) + NODE.w / 2;

  const edges: Edge[] = [];
  const titles = {} as Record<Lane, { x: number; y: number }>;
  // Between a folder and its own player there may be no room for the lane's title: it is then before the folder.
  const early = (l: Lane) => !!OWN[l] && !has(ARR[l]) && left(l) >= TITLE;
  const laneX = (l: Lane) => Math.max(0, left(has(ARR[l]) ? ARR[l] : l) - (early(l) ? TITLE : PAD));
  for (const l of lanes) {
    const arr = ARR[l];
    const y = laneY(l) + LANE_H / 2; // the lane's middle line
    const up = l === upper || l === above ? 1 : -1; // towards the row between
    const edge = up > 0 ? top : bottom; // that row's side facing the lane
    // A line from the lane arrives just short of a card, for its arrow; one from a card starts on its edge.
    const arrive = edge - 2 * up;
    const line = (id: string, from: NodeId, to: NodeId, ink: Ink, pts: [number, number][], label: string, at: Edge["at"], dashed?: boolean) =>
      edges.push({ id, from, to, ink, pts, label, at, dashed });
    const beside = l === below ? laneY(l) - 31 : l === above ? LANE_H + 15 : up > 0 ? edge - 36 : edge + 20; // a label next to a line between a lane and the row
    const shift = outer(l) ? 44 : 0; // next to the inner lane's line to the same card, on the side that has no label
    const name = names[l] ?? APP[l];
    const lacks = known[l] ?? {};
    const scans = (what: string, room: number) => (what.length * 7 + 6 <= room ? what : tr("scans")); // who does it, where it fits
    if (early(l)) titles[l] = { x: left(l) - 60, y };
    const own = OWN[l];
    if (own) {
      const ends = has(own.node);
      if (ends) {
        const room = left(own.node) - right(l);
        line(`${l}-${own.node}`, l, own.node, l, [[right(l), y], [left(own.node) - 2, y]], room > 44 ? scans(own.scans, room - 6) : "", { x: right(l) + 2, y: y - 20, w: room - 6, align: "center" });
      }
      if (l === "music" && has("plex") && playsMusic) {
        // Around Navidrome: out of the folder's side facing the media server, and along between the lanes. From below
        // the TV lane it passes that lane's own line to the media server on the right.
        const out = laneY(l) + (up > 0 ? 106 : 18);
        const side = l === below ? laneY(l) : edge;
        const gy = l === below ? side - 20 : side - 26 * up;
        const px = l === below ? mid("plex") + 50 : mid("plex");
        line("music-plex", l, "plex", "plex", [[mid(l), out], [mid(l), gy], [px, gy], [px, arrive]], scans(scan, mid("plex") - mid(l) - 24), { x: mid(l) + 8, y: gy - 19, w: mid("plex") - mid(l) - 24, align: "center" });
      }
      if (!has(arr)) titles[l] ??= { x: (ends ? right(l) + left(own.node) : 2 * right(l) + 120) / 2, y: ends ? y + 28 : y };
    }

    if (has("seerr") && has(arr) && !own && !lacks.requests)
      line("seerr-" + arr, "seerr", arr, l, [[mid("seerr"), edge], [mid("seerr"), y], [left(arr) - 1, y]], l === "movies" ? tr("movie") : tr("show"), {
        x: mid("seerr") + 6, y: y - 20, w: left(arr) - mid("seerr") - 16, align: "center",
      });
    if (has(arr)) {
      // The app's lines leave side by side, the one with the shortest way innermost, so that none crosses another:
      // search, send, grab what arrived, and outermost its own copy into its folder.
      const lines = [searches && has("prowlarr") && !lacks.indexers && "search", has("qbit") && !lacks.client && "send", has("dl") && !lacks.client && "grab", has(l) && "put"].filter(Boolean);
      const at = (what: string) => y + ((lines.length - 1) / 2 - lines.indexOf(what)) * 22 * up;
      const label = (ly: number) => (up > 0 ? ly - 20 : ly + 4); // on the line's outer side
      // The lines of the lane outside this one come through it: the texts keep clear of them.
      const next = l === lower ? below : l === upper ? above : undefined;
      const its = next && has(ARR[next]) ? (known[next] ?? {}) : undefined;
      const passing = its ? [searches && has("prowlarr") && !its.indexers && mid("prowlarr") + 44, has("qbit") && !its.client && mid("qbit") + 44, has("dl") && !its.client && mid("dl") - 44].filter((v) => v !== false) : [];
      const past = (to: number, wide: number) => Math.max(...passing.filter((v) => v < to)) + wide / 2 + 4; // the middle of a text right of them
      let a = right(arr); // where the last line turned off: beyond it there is room for a label
      if (lines.includes("search")) {
        const sy = at("search");
        a = mid("prowlarr") + shift;
        line(arr + "-prowlarr", arr, "prowlarr", l, [[right(arr) + 2, sy], [a, sy], [a, arrive]], tr("search"), { x: a - 74, y: beside, w: 64, align: "right" });
        edges.at(-1)!.both = true; // the releases found come back to the app, which picks one
      }
      if (lines.includes("send")) {
        const sy = at("send");
        const b = mid("qbit") + shift;
        line(arr + "-qbit", arr, "qbit", l, [[right(arr), sy], [b, sy], [b, arrive]], tr("sends release"), { x: Math.max((a + b) / 2, past(b, 92)) - 60, y: label(sy), w: 120, align: "center" }, true);
        a = b;
      }
      if (lines.includes("grab")) {
        const gy = at("grab");
        const b = mid("dl") - shift;
        line("dl-" + arr, "dl", arr, l, [[b, edge], [b, gy], [right(arr) + 2, gy]], tr("{name} grabs", { name }), { x: (a + b) / 2 - 60, y: label(gy), w: 120, align: "center" });
        a = b;
      }
      if (lines.includes("put")) {
        const py = at("put");
        const tight = left(l) - Math.max(a, ...passing) < 310;
        const why = lacks.client && has("qbit") ? (tight ? tr("not connected yet") : tr("not connected to the download client yet")) : lacks.folder ? tr("no folder yet") : "";
        const text = why || (putsIn[l] ?? puts);
        line(`${arr}-${l}`, arr, l, l, [[right(arr), py], [left(l) - 2, py]], text, { x: Math.max((a + left(l)) / 2, past(left(l), text.length * 7)) - 140, y: label(py), w: 280, align: "center" });
        if (why) edges.at(-1)!.off = true;
        titles[l] = { x: Math.max((a + left(l)) / 2, past(left(l), 88)), y: py + (lines.length > 2 ? 42 : 28) * up };
      }
    }
    if (has("ff") && has(l) && !own) {
      const inner = laneY(l) + (up > 0 ? 106 : 18); // the folder card's side facing FileFlows
      line(l + "-ff", l, "ff", "ff", [[left(l) + 60, inner], [left(l) + 60, arrive]], tr("new file"), { x: left(l) - 20, y: beside, w: 72, align: "right" });
      line("ff-" + l, "ff", l, "ff", [[left(l) + 112, edge], [left(l) + 112, inner + 2 * up]], tr("replace"), { x: left(l) + 120, y: beside, w: 64 });
    }
    // Bazarr's line into the folder runs inside the one to the media server.
    const aside = has("subs") && has("plex") ? 11 * up : 0;
    if (has("subs") && has(l) && !own) {
      const sy = y + aside;
      line("subs-" + l, "subs", l, "subs", [[mid("subs"), edge], [mid("subs"), sy], [right(l) + 2, sy]], tr("subtitles"), {
        x: right(l) + 4, y: up > 0 ? sy + 4 : sy - 20, w: mid("subs") - right(l) - 10, align: "center",
      });
    }
    if (has("plex") && has(l) && !own && !lacks.player) {
      const py = y - aside;
      const a = has("subs") ? mid("subs") : right(l);
      line(l + "-plex", l, "plex", "plex", [[right(l), py], [mid("plex"), py], [mid("plex"), arrive]], scans(scan, mid("plex") - a - 10), { x: a + 4, y: py - 20, w: mid("plex") - a - 10, align: "center" });
      titles[l] ??= { x: (a + mid("plex")) / 2, y: py + 28 };
    }
    titles[l] ??= { x: (laneX(l) + w) / 2, y };
  }
  // No words on it: its card says that it sends requests.
  if (has("ask") && has("seerr") && asks) edges.push({ id: "ask-seerr", from: "ask", to: "seerr", ink: "grey", pts: [[right("ask"), top + 44], [left("seerr") - 2, top + 44]], label: "", at: { x: right("ask"), y: top + 22, w: ASKS } });
  if (has("qbit") && has("dl"))
    edges.push({ id: "qbit-dl", from: "qbit", to: "dl", ink: "grey", pts: [[right("qbit"), top + 44], [left("dl") - 2, top + 44]], label: tr("saves"), at: { x: right("qbit") - 2, y: top + 22, w: left("dl") - right("qbit"), align: "center" } });

  return { on, w, h, pos, edges, lanes: lanes.map((id) => ({ id, x: laneX(id), y: laneY(id), w: w - laneX(id), h: LANE_H, title: titles[id] })) };
}

/** Every app set up. */
export const FULL = layout(ALL);

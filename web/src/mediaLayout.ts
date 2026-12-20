// Where the Media diagram's cards sit and how its lines run, worked out from the cards there are (decision 0094): an
// app that isn't set up has no card, no line and no gap, and the lines join what is left. Pure; mediaFlow.ts says what
// the cards show, MediaFlow.tsx draws them.

export type Lane = "movies" | "tv" | "music";
export type NodeId = "seerr" | "radarr" | "sonarr" | "lidarr" | "prowlarr" | "qbit" | "dl" | "movies" | "tv" | "music" | "ff" | "subs" | "plex" | "navi";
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
const PAD = 20; // a lane's box around its first and last card
const BETWEEN = 46; // between a lane and what is next to it
const TITLE = 120; // room for a lane's title before its first card, when there is none after it

export const ARR: Record<Lane, "radarr" | "sonarr" | "lidarr"> = { movies: "radarr", tv: "sonarr", music: "lidarr" };
const APP: Record<Lane, string> = { movies: "Radarr", tv: "Sonarr", music: "Lidarr" };
/** Left to right. Cards in one column are above each other: the lanes' at the top and bottom, the others between. */
export const COLUMNS: NodeId[][] = [["seerr"], ["radarr", "sonarr", "lidarr"], ["prowlarr"], ["qbit"], ["dl"], ["movies", "tv", "music", "ff"], ["subs"], ["plex", "navi"]];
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
  /** What Radarr and Sonarr do with a finished download: a torrent's files stay in Downloads, Usenet's don't. */
  puts?: string;
  /** The same for one lane, when it is known which download client its app uses. */
  putsIn?: Partial<Record<Lane, string>>;
  /** The media server has a music library. */
  playsMusic?: boolean;
  /** What the media server does with the folders: "Plex scans", "they scan" when there are several. */
  scan?: string;
  /** What is known not to be connected, by lane. No line claims it. */
  lacks?: Partial<Record<Lane, Lacks>>;
}

export function layout(on: ReadonlySet<NodeId>, { searches = true, puts = "copies", putsIn = {}, playsMusic = true, scan = "Plex scans", lacks: known = {} }: Wording = {}): Layout {
  const has = (id: NodeId) => on.has(id);
  const lanes = (["movies", "tv", "music"] as const).filter((l) => has(ARR[l]) || has(l));
  // Two lanes can reach the row between them; a third can't without crossing their lines. Music is then below them,
  // and its lines run up through the TV lane, beside that lane's own (decision 0098).
  const below: Lane | undefined = lanes.length === 3 ? "music" : undefined;
  const upper: Lane | undefined = lanes.includes("movies") ? "movies" : lanes.includes("music") && lanes.includes("tv") ? "music" : undefined;
  const lower = lanes.find((l) => l !== upper && l !== below);
  const laneOf = (id: NodeId) => lanes.find((l) => id === l || id === ARR[l] || (l === "music" && id === "navi"));
  const inLane = (c: NodeId[] | undefined) => !!c && c.some((id) => has(id) && laneOf(id));

  // Across: the columns that have a card, spread over the width.
  const cols = COLUMNS.filter((c) => c.some(has));
  const saves = has("qbit") && has("dl") ? SAVES : 0;
  const padL = inLane(cols[0]) ? PAD : 0;
  const padR = inLane(cols.at(-1)) ? PAD : 0;
  const gap = cols.length > 1 ? Math.min(GAP_MAX, Math.max(GAP_MIN, Math.floor((WIDTH - padL - padR - saves - cols.length * NODE.w) / (cols.length - 1)))) : 0;
  const xs = new Map<NodeId, number>();
  let x = padL;
  for (const c of cols) {
    if (c[0] === "dl") x += saves;
    for (const id of c) xs.set(id, x);
    x += NODE.w + gap;
  }
  const w = Math.max(NODE.w, x - gap + padR);

  // Down: the upper lane, the row between, the lower lane, and Music when it is the third.
  const row = has("seerr") || has("prowlarr") || has("qbit") || has("dl") || has("ff") || has("subs") || has("plex");
  const top = upper ? LANE_H + BETWEEN : 0; // of the row between
  const lowTop = row ? top + NODE.h + BETWEEN : top;
  const belowTop = lowTop + LANE_H + BETWEEN;
  const h = below ? belowTop + LANE_H : lower ? lowTop + LANE_H : row ? top + NODE.h : LANE_H;
  const laneY = (l: Lane) => (l === upper ? 0 : l === below ? belowTop : lowTop);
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
  // Between the Music folder and Navidrome there may be no room for the lane's title: it is then before the folder.
  const early = (l: Lane) => l === "music" && !has("lidarr") && left(l) >= TITLE;
  const laneX = (l: Lane) => Math.max(0, left(has(ARR[l]) ? ARR[l] : l) - (early(l) ? TITLE : PAD));
  for (const l of lanes) {
    const arr = ARR[l];
    const y = laneY(l) + LANE_H / 2; // the lane's middle line
    const up = l === upper ? 1 : -1; // towards the row between
    const edge = up > 0 ? top : bottom; // that row's side facing the lane
    // A line from the lane arrives just short of a card, for its arrow; one from a card starts on its edge.
    const arrive = edge - 2 * up;
    const line = (id: string, from: NodeId, to: NodeId, ink: Ink, pts: [number, number][], label: string, at: Edge["at"], dashed?: boolean) =>
      edges.push({ id, from, to, ink, pts, label, at, dashed });
    const beside = l === below ? laneY(l) - 31 : up > 0 ? edge - 36 : edge + 20; // a label next to a line between a lane and the row
    const shift = l === below ? 44 : 0; // next to the TV lane's line to the same card, on the side that has no label
    const name = APP[l];
    const lacks = known[l] ?? {};
    const scans = (what: string, room: number) => (what.length * 7 + 6 <= room ? what : "scans"); // who does it, where it fits
    if (early(l)) titles[l] = { x: left(l) - 60, y };
    if (l === "music") {
      if (has("navi")) {
        const room = left("navi") - right(l);
        line("music-navi", l, "navi", l, [[right(l), y], [left("navi") - 2, y]], room > 44 ? scans("Navidrome scans", room - 6) : "", { x: right(l) + 2, y: y - 20, w: room - 6, align: "center" });
      }
      if (has("plex") && playsMusic) {
        // Around Navidrome: out of the folder's side facing the media server, and along between the lanes. From below
        // the TV lane it passes that lane's own line to the media server on the right.
        const out = laneY(l) + (up > 0 ? 106 : 18);
        const side = l === below ? laneY(l) : edge;
        const gy = l === below ? side - 20 : side - 26 * up;
        const px = l === below ? mid("plex") + 50 : mid("plex");
        line("music-plex", l, "plex", "plex", [[mid(l), out], [mid(l), gy], [px, gy], [px, arrive]], scans(scan, mid("plex") - mid(l) - 24), { x: mid(l) + 8, y: gy - 19, w: mid("plex") - mid(l) - 24, align: "center" });
      }
      if (!has(arr)) titles[l] ??= { x: (has("navi") ? right(l) + left("navi") : 2 * right(l) + 120) / 2, y: has("navi") ? y + 28 : y };
    }

    if (has("seerr") && has(arr) && l !== "music" && !lacks.requests)
      line("seerr-" + arr, "seerr", arr, l, [[mid("seerr"), edge], [mid("seerr"), y], [left(arr) - 1, y]], l === "movies" ? "movie" : "show", {
        x: mid("seerr") + 6, y: y - 20, w: left(arr) - mid("seerr") - 16, align: "center",
      });
    if (has(arr)) {
      // The app's lines leave side by side, the one with the shortest way innermost, so that none crosses another:
      // search, send, grab what arrived, and outermost its own copy into its folder.
      const lines = [searches && has("prowlarr") && !lacks.indexers && "search", has("qbit") && !lacks.client && "send", has("dl") && !lacks.client && "grab", has(l) && "put"].filter(Boolean);
      const at = (what: string) => y + ((lines.length - 1) / 2 - lines.indexOf(what)) * 22 * up;
      const label = (ly: number) => (up > 0 ? ly - 20 : ly + 4); // on the line's outer side
      let a = right(arr); // where the last line turned off: beyond it there is room for a label
      if (lines.includes("search")) {
        const sy = at("search");
        a = mid("prowlarr") + shift;
        line(arr + "-prowlarr", arr, "prowlarr", l, [[right(arr) + 2, sy], [a, sy], [a, arrive]], "search", { x: a - 74, y: beside, w: 64, align: "right" });
        edges.at(-1)!.both = true; // the releases found come back to the app, which picks one
      }
      if (lines.includes("send")) {
        const sy = at("send");
        const b = mid("qbit") + shift;
        line(arr + "-qbit", arr, "qbit", l, [[right(arr), sy], [b, sy], [b, arrive]], "sends release", { x: (a + b) / 2 - 60, y: label(sy), w: 120, align: "center" }, true);
        a = b;
      }
      if (lines.includes("grab")) {
        const gy = at("grab");
        const b = mid("dl") - shift;
        line("dl-" + arr, "dl", arr, l, [[b, edge], [b, gy], [right(arr) + 2, gy]], `${name} grabs`, { x: (a + b) / 2 - 60, y: label(gy), w: 120, align: "center" });
        a = b;
      }
      if (lines.includes("put")) {
        const py = at("put");
        const why = lacks.client && has("qbit") ? "not connected to the download client yet" : lacks.folder ? "no folder yet" : "";
        line(`${arr}-${l}`, arr, l, l, [[right(arr), py], [left(l) - 2, py]], why || (putsIn[l] ?? puts), { x: (a + left(l)) / 2 - 140, y: label(py), w: 280, align: "center" });
        if (why) edges.at(-1)!.off = true;
        // Music's line to Prowlarr comes up beside this lane's own: the title keeps clear of it.
        titles[l] = { x: Math.max((a + left(l)) / 2, below && l === lower && !has("dl") && lines.includes("search") ? a + 92 : 0), y: py + (lines.length > 2 ? 42 : 28) * up };
      }
    }
    if (has("ff") && has(l) && l !== "music") {
      const inner = laneY(l) + (up > 0 ? 106 : 18); // the folder card's side facing FileFlows
      line(l + "-ff", l, "ff", "ff", [[left(l) + 60, inner], [left(l) + 60, arrive]], "new file", { x: left(l) - 20, y: beside, w: 72, align: "right" });
      line("ff-" + l, "ff", l, "ff", [[left(l) + 112, edge], [left(l) + 112, inner + 2 * up]], "replace", { x: left(l) + 120, y: beside, w: 64 });
    }
    // Bazarr's line into the folder runs inside the one to the media server.
    const aside = has("subs") && has("plex") ? 11 * up : 0;
    if (has("subs") && has(l) && l !== "music") {
      const sy = y + aside;
      line("subs-" + l, "subs", l, "subs", [[mid("subs"), edge], [mid("subs"), sy], [right(l) + 2, sy]], "subtitles", {
        x: right(l) + 4, y: up > 0 ? sy + 4 : sy - 20, w: mid("subs") - right(l) - 10, align: "center",
      });
    }
    if (has("plex") && has(l) && l !== "music" && !lacks.player) {
      const py = y - aside;
      const a = has("subs") ? mid("subs") : right(l);
      line(l + "-plex", l, "plex", "plex", [[right(l), py], [mid("plex"), py], [mid("plex"), arrive]], scans(scan, mid("plex") - a - 10), { x: a + 4, y: py - 20, w: mid("plex") - a - 10, align: "center" });
      titles[l] ??= { x: (a + mid("plex")) / 2, y: py + 28 };
    }
    titles[l] ??= { x: (laneX(l) + w) / 2, y };
  }
  if (has("qbit") && has("dl"))
    edges.push({ id: "qbit-dl", from: "qbit", to: "dl", ink: "grey", pts: [[right("qbit"), top + 44], [left("dl") - 2, top + 44]], label: "saves", at: { x: right("qbit") - 2, y: top + 22, w: left("dl") - right("qbit"), align: "center" } });

  return { on, w, h, pos, edges, lanes: lanes.map((id) => ({ id, x: laneX(id), y: laneY(id), w: w - laneX(id), h: LANE_H, title: titles[id] })) };
}

/** Every app set up. */
export const FULL = layout(ALL);

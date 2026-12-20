// Where the Media diagram's cards sit and how its lines run, worked out from the cards there are (decision 0094): an
// app that isn't set up has no card, no line and no gap, and the lines join what is left. Pure; mediaFlow.ts says what
// the cards show, MediaFlow.tsx draws them.

export type Lane = "movies" | "tv";
export type NodeId = "seerr" | "radarr" | "sonarr" | "prowlarr" | "qbit" | "dl" | "movies" | "tv" | "ff" | "subs" | "plex";
/** A line's colour: its lane's, FileFlows' green, Bazarr's violet, the media server's yellow or grey. */
export type Ink = Lane | "ff" | "subs" | "plex" | "grey";

export interface Edge {
  id: string;
  /** Corner points, in canvas pixels; the last segment carries the arrow. */
  pts: [number, number][];
  ink: Ink;
  dashed?: boolean;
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

export const ARR: Record<Lane, "radarr" | "sonarr"> = { movies: "radarr", tv: "sonarr" };
/** Left to right. Cards in one column are above each other: the lanes' at the top and bottom, the others between. */
export const COLUMNS: NodeId[][] = [["seerr"], ["radarr", "sonarr"], ["prowlarr"], ["qbit"], ["dl"], ["movies", "tv", "ff"], ["subs"], ["plex"]];
export const ALL: ReadonlySet<NodeId> = new Set(COLUMNS.flat());

export interface Wording {
  /** The indexer card is Prowlarr. FlareSolverr alone has the card, but nothing searches through it. */
  searches?: boolean;
  /** What Radarr and Sonarr do with a finished download: a torrent's files stay in Downloads, Usenet's don't. */
  puts?: string;
}

export function layout(on: ReadonlySet<NodeId>, { searches = true, puts = "copies" }: Wording = {}): Layout {
  const has = (id: NodeId) => on.has(id);
  const lanes = (["movies", "tv"] as const).filter((l) => has(ARR[l]) || has(l));
  const inLane = (c: NodeId[] | undefined) => !!c && c.some((id) => lanes.some((l) => id === l || id === ARR[l]));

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

  // Down: the Movies lane, the row between, the TV lane.
  const row = has("seerr") || has("prowlarr") || has("qbit") || has("dl") || has("ff") || has("subs") || has("plex");
  const top = lanes.includes("movies") ? 170 : 0; // of the row between
  const tvTop = row ? top + 134 : top;
  const h = lanes.includes("tv") ? tvTop + LANE_H : row ? top + NODE.h : LANE_H;
  const laneY: Record<Lane, number> = { movies: 0, tv: tvTop };
  const bottom = top + NODE.h;

  const pos: Layout["pos"] = {};
  for (const id of xs.keys()) {
    if (!has(id)) continue;
    const l = lanes.find((k) => id === k || id === ARR[k]);
    pos[id] = { x: xs.get(id)!, y: l ? laneY[l] + 18 : top };
  }
  const left = (id: NodeId) => xs.get(id)!;
  const right = (id: NodeId) => left(id) + NODE.w;
  const mid = (id: NodeId) => left(id) + NODE.w / 2;

  const edges: Edge[] = [];
  const titles = {} as Record<Lane, { x: number; y: number }>;
  const laneX = (l: Lane) => Math.max(0, left(has(ARR[l]) ? ARR[l] : l) - PAD);
  for (const l of lanes) {
    const arr = ARR[l];
    const y = laneY[l] + LANE_H / 2; // the lane's middle line
    const up = l === "movies" ? 1 : -1; // towards the row between
    const edge = up > 0 ? top : bottom; // that row's side facing the lane
    // A line from the lane arrives just short of a card, for its arrow; one from a card starts on its edge.
    const arrive = edge - 2 * up;
    const line = (id: string, from: NodeId, to: NodeId, ink: Ink, pts: [number, number][], label: string, at: Edge["at"], dashed?: boolean) =>
      edges.push({ id, from, to, ink, pts, label, at, dashed });
    const beside = up > 0 ? edge - 36 : edge + 20; // a label next to a line between a lane and the row
    const name = arr === "radarr" ? "Radarr" : "Sonarr";

    if (has("seerr") && has(arr))
      line("seerr-" + arr, "seerr", arr, l, [[mid("seerr"), edge], [mid("seerr"), y], [left(arr) - 1, y]], l === "movies" ? "movie" : "show", {
        x: mid("seerr") + 6, y: y - 20, w: left(arr) - mid("seerr") - 16, align: "center",
      });
    if (has(arr)) {
      // The app's lines leave side by side, the one with the shortest way innermost, so that none crosses another:
      // search, send, grab what arrived, and outermost its own copy into its folder.
      const lines = [searches && has("prowlarr") && "search", has("qbit") && "send", has("dl") && "grab", has(l) && "put"].filter(Boolean);
      const at = (what: string) => y + ((lines.length - 1) / 2 - lines.indexOf(what)) * 22 * up;
      const label = (ly: number) => (up > 0 ? ly - 20 : ly + 4); // on the line's outer side
      let a = right(arr); // where the last line turned off: beyond it there is room for a label
      if (lines.includes("search")) {
        const sy = at("search");
        a = mid("prowlarr");
        line(arr + "-prowlarr", arr, "prowlarr", l, [[right(arr), sy], [a, sy], [a, arrive]], "search", { x: a - 74, y: beside, w: 64, align: "right" });
      }
      if (lines.includes("send")) {
        const sy = at("send");
        const b = mid("qbit");
        line(arr + "-qbit", arr, "qbit", l, [[right(arr), sy], [b, sy], [b, arrive]], "sends release", { x: (a + b) / 2 - 60, y: label(sy), w: 120, align: "center" }, true);
        a = b;
      }
      if (lines.includes("grab")) {
        const gy = at("grab");
        const b = mid("dl");
        line("dl-" + arr, "dl", arr, l, [[b, edge], [b, gy], [right(arr) + 2, gy]], `${name} grabs`, { x: (a + b) / 2 - 60, y: label(gy), w: 120, align: "center" });
        a = b;
      }
      if (lines.includes("put")) {
        const py = at("put");
        line(`${arr}-${l}`, arr, l, l, [[right(arr), py], [left(l) - 2, py]], puts, { x: (a + left(l)) / 2 - 40, y: label(py), w: 80, align: "center" });
        titles[l] = { x: (a + left(l)) / 2, y: py + (lines.length > 2 ? 42 : 28) * up };
      }
    }
    if (has("ff") && has(l)) {
      const inner = laneY[l] + (up > 0 ? 106 : 18); // the folder card's side facing FileFlows
      line(l + "-ff", l, "ff", "ff", [[left(l) + 60, inner], [left(l) + 60, arrive]], "new file", { x: left(l) - 20, y: beside, w: 72, align: "right" });
      line("ff-" + l, "ff", l, "ff", [[left(l) + 112, edge], [left(l) + 112, inner + 2 * up]], "replace", { x: left(l) + 120, y: beside, w: 64 });
    }
    // Bazarr's line into the folder runs inside the one to the media server.
    const aside = has("subs") && has("plex") ? 11 * up : 0;
    if (has("subs") && has(l)) {
      const sy = y + aside;
      line("subs-" + l, "subs", l, "subs", [[mid("subs"), edge], [mid("subs"), sy], [right(l) + 2, sy]], "subtitles", {
        x: right(l) + 4, y: up > 0 ? sy + 4 : sy - 20, w: mid("subs") - right(l) - 10, align: "center",
      });
    }
    if (has("plex") && has(l)) {
      const py = y - aside;
      const a = has("subs") ? mid("subs") : right(l);
      line(l + "-plex", l, "plex", "plex", [[right(l), py], [mid("plex"), py], [mid("plex"), arrive]], "scans", { x: a + 4, y: py - 20, w: mid("plex") - a - 10, align: "center" });
      titles[l] ??= { x: (a + mid("plex")) / 2, y: py + 28 };
    }
    titles[l] ??= { x: (laneX(l) + w) / 2, y };
  }
  if (has("qbit") && has("dl"))
    edges.push({ id: "qbit-dl", from: "qbit", to: "dl", ink: "grey", pts: [[right("qbit"), top + 44], [left("dl") - 2, top + 44]], label: "saves", at: { x: right("qbit") - 2, y: top + 22, w: left("dl") - right("qbit"), align: "center" } });

  return { on, w, h, pos, edges, lanes: lanes.map((id) => ({ id, x: laneX(id), y: laneY[id], w: w - laneX(id), h: LANE_H, title: titles[id] })) };
}

/** Every app set up. */
export const FULL = layout(ALL);

// The Media page's flow diagram as data (decisions 0086, 0087): where each stage sits, how the lines run, what each
// card says, and how one request lights up its route. Pure: MediaFlow.tsx draws it, mediaFlow.test.ts checks it.
import type { MediaAppDTO, MediaDTO, MediaLibraryDTO, MediaRequestDTO } from "./api";
import { ago, appName, bytes, isPlayer, KINDS, nameIn, PLAYERS, plural, scanning, sentence, serverName } from "./mediaNames";

export type Lane = "movies" | "tv";
export type NodeId = "seerr" | "radarr" | "sonarr" | "prowlarr" | "qbit" | "dl" | "movies" | "tv" | "ff" | "plex";
export type Tone = "ok" | "bad" | "warn" | "info" | "quiet";
/** How a stage looks while one request is traced: done, where it is now, stuck, still to come, or not on its route. */
export type Trace = "done" | "now" | "stuck" | "todo" | "off";

export const CANVAS = { w: 1396, h: 428 };
export const NODE = { w: 172, h: 88 };
/** The two lanes' tops and height. */
export const LANE_BOX: Record<Lane, { top: number; h: number }> = { movies: { top: 0, h: 124 }, tv: { top: 304, h: 124 } };

/** Top-left of each card, in canvas pixels. */
export const POS: Record<NodeId, { x: number; y: number }> = {
  seerr: { x: 0, y: 170 },
  radarr: { x: 200, y: 18 },
  sonarr: { x: 200, y: 322 },
  prowlarr: { x: 400, y: 170 },
  qbit: { x: 600, y: 170 },
  dl: { x: 824, y: 170 },
  movies: { x: 1024, y: 18 },
  tv: { x: 1024, y: 322 },
  ff: { x: 1024, y: 170 },
  plex: { x: 1224, y: 170 },
};

/** The same cards as steps, for a screen too narrow for the diagram. */
export const STEPS: { title: string; nodes: NodeId[] }[] = [
  { title: "Ask", nodes: ["seerr"] },
  { title: "Find", nodes: ["radarr", "sonarr", "prowlarr"] },
  { title: "Download", nodes: ["qbit", "dl"] },
  { title: "Store", nodes: ["movies", "tv", "ff"] },
  { title: "Watch", nodes: ["plex"] },
];

/** The app kind behind a card (the folders have none: they're read from the apps that name them). */
export const KIND: Partial<Record<NodeId, string>> = {
  seerr: "seerr",
  radarr: "radarr",
  sonarr: "sonarr",
  prowlarr: "prowlarr",
  qbit: "qbittorrent",
  ff: "fileflows",
  plex: "plex",
};

/** Every kind a card stands for: the last one is whichever media server there is. "plex" is its ID for any of them. */
export const kindsAt = (id: NodeId): string[] => (id === "plex" ? PLAYERS : KIND[id] ? [KIND[id]!] : []);

/** What a card is called when no app behind it says: the last one by the media servers set up. */
export const cardName = (id: NodeId, apps: Pick<MediaAppDTO, "name" | "kind">[]) => (id === "plex" && apps.some((a) => isPlayer(a.kind)) ? serverName(apps) : BRAND[id].name);

const app = (id: NodeId) => KINDS[KIND[id]!]!;
export const BRAND: Record<NodeId, { color: string; mark: string; name: string }> = {
  seerr: app("seerr"),
  radarr: app("radarr"),
  sonarr: app("sonarr"),
  prowlarr: app("prowlarr"),
  qbit: app("qbit"),
  dl: { color: "#7d8fb8", mark: "DL", name: "Downloads" },
  movies: { color: "#f5b544", mark: "MV", name: "Movies" },
  tv: { color: "#38bdf8", mark: "TV", name: "TV shows" },
  ff: app("ff"),
  plex: { color: "#e5a00d", mark: "▶", name: "Media server" },
};

/** A line's colour: its lane's, FileFlows' green, the media server's yellow or grey. */
export type Ink = Lane | "ff" | "plex" | "grey";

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

export const EDGES: Edge[] = [
  { id: "seerr-radarr", from: "seerr", to: "radarr", ink: "movies", pts: [[86, 170], [86, 62], [199, 62]], label: "movie", at: { x: 92, y: 42, w: 98, align: "center" } },
  { id: "seerr-sonarr", from: "seerr", to: "sonarr", ink: "tv", pts: [[86, 258], [86, 366], [199, 366]], label: "show", at: { x: 92, y: 346, w: 98, align: "center" } },
  { id: "radarr-prowlarr", from: "radarr", to: "prowlarr", ink: "movies", pts: [[372, 80], [486, 80], [486, 168]], label: "search", at: { x: 412, y: 134, w: 64, align: "right" } },
  { id: "sonarr-prowlarr", from: "sonarr", to: "prowlarr", ink: "tv", pts: [[372, 348], [486, 348], [486, 260]], label: "search", at: { x: 412, y: 278, w: 64, align: "right" } },
  { id: "radarr-qbit", from: "radarr", to: "qbit", ink: "movies", dashed: true, pts: [[372, 46], [686, 46], [686, 168]], label: "sends release", at: { x: 520, y: 26, w: 120, align: "center" } },
  { id: "sonarr-qbit", from: "sonarr", to: "qbit", ink: "tv", dashed: true, pts: [[372, 382], [686, 382], [686, 260]], label: "sends release", at: { x: 520, y: 386, w: 120, align: "center" } },
  { id: "qbit-dl", from: "qbit", to: "dl", ink: "grey", pts: [[772, 214], [822, 214]], label: "saves", at: { x: 770, y: 192, w: 52, align: "center" } },
  { id: "dl-movies", from: "dl", to: "movies", ink: "movies", pts: [[910, 170], [910, 62], [1023, 62]], label: "Radarr moves", at: { x: 914, y: 42, w: 104, align: "center" } },
  { id: "dl-tv", from: "dl", to: "tv", ink: "tv", pts: [[910, 258], [910, 366], [1023, 366]], label: "Sonarr moves", at: { x: 914, y: 346, w: 104, align: "center" } },
  { id: "movies-ff", from: "movies", to: "ff", ink: "ff", pts: [[1084, 106], [1084, 168]], label: "new file", at: { x: 1004, y: 134, w: 72, align: "right" } },
  { id: "ff-movies", from: "ff", to: "movies", ink: "ff", pts: [[1136, 170], [1136, 108]], label: "replace", at: { x: 1144, y: 134, w: 64 } },
  { id: "tv-ff", from: "tv", to: "ff", ink: "ff", pts: [[1084, 322], [1084, 260]], label: "new file", at: { x: 1004, y: 278, w: 72, align: "right" } },
  { id: "ff-tv", from: "ff", to: "tv", ink: "ff", pts: [[1136, 258], [1136, 320]], label: "replace", at: { x: 1144, y: 278, w: 64 } },
  { id: "movies-plex", from: "movies", to: "plex", ink: "plex", pts: [[1196, 62], [1310, 62], [1310, 168]], label: "scans", at: { x: 1200, y: 42, w: 104, align: "center" } },
  { id: "tv-plex", from: "tv", to: "plex", ink: "plex", pts: [[1196, 366], [1310, 366], [1310, 260]], label: "scans", at: { x: 1200, y: 346, w: 104, align: "center" } },
];

export const LANE_NODES: Record<Lane, NodeId[]> = {
  movies: ["seerr", "radarr", "prowlarr", "qbit", "dl", "movies", "ff", "plex"],
  tv: ["seerr", "sonarr", "prowlarr", "qbit", "dl", "tv", "ff", "plex"],
};

export const inFlight = (r: MediaRequestDTO) => r.stage !== "available" && r.stage !== "declined";
export const isStuck = (r: MediaRequestDTO) => !!(r.stuck || r.blocked);
export const laneOf = (r: MediaRequestDTO): Lane => (r.type === "movie" ? "movies" : "tv");

// Which card holds a request, for each stage it can be in. What is searched for is held by its Radarr / Sonarr: that
// is where it is wanted, and where you'd look.
const STAGE_NODE: Record<string, "seerr" | "arr" | "qbit" | "dl" | "ff" | "plex"> = {
  pending: "seerr",
  declined: "seerr",
  sending: "arr",
  unreleased: "arr",
  searching: "arr",
  downloading: "qbit",
  importing: "dl",
  processing: "ff",
  adding: "plex",
  available: "plex",
};

/** The card a request is at. */
export function at(r: MediaRequestDTO): NodeId {
  const n = STAGE_NODE[r.stage] ?? "arr";
  return n === "arr" ? LANE_NODES[laneOf(r)][1]! : n;
}

export interface NodeView {
  id: NodeId;
  name: string;
  color: string;
  mark: string; // shown while Home has no icon for it
  role: string; // the line under the name
  stat: string; // what it is doing: one live figure
  tone: Tone;
  badge?: { text: string; tone: Tone }; // what needs a look
  title: string; // the whole of it, for the tooltip
  /** The apps behind the card (none for a folder, or when the app isn't set up). */
  apps: MediaAppDTO[];
  missing: boolean; // the kind isn't set up
  down: boolean;
}

export interface Tile {
  label: string;
  value: number;
  sub: string;
  tone: Tone;
  /** What a click shows: these requests in the list, or this card's details. */
  show?: "open" | "stuck" | "done";
  node?: NodeId;
}

/** Items moving along one line of the diagram. */
export interface Dots {
  id: string;
  ink: Ink;
  path: string;
  seconds: number; // for one run along it
  n: number;
}

export interface FlowView {
  tiles: Tile[];
  nodes: Record<NodeId, NodeView>;
  dots: Dots[];
  inFlight: number;
}

/** Library figures for the folder cards (absent while the library isn't read). */
export type FlowLibrary = Pick<MediaLibraryDTO, "apps" | "storage" | "areas"> | null;

const stat = (a: MediaAppDTO[], label: string): number | undefined => {
  let n: number | undefined;
  for (const x of a) for (const s of x.stats) if (s.label === label && /^\d+$/.test(s.value)) n = (n ?? 0) + Number(s.value);
  return n;
};

const edgeById = (id: string) => EDGES.find((e) => e.id === id)!;
const pathOf = (pts: [number, number][]) => "M " + pts.map((p) => p.join(" ")).join(" L ");
const lengthOf = (pts: [number, number][]) => pts.reduce((n, p, i) => (i ? n + Math.abs(p[0] - pts[i - 1]![0]) + Math.abs(p[1] - pts[i - 1]![1]) : 0), 0);

// The lines a request moves along at each stage. Waiting (for approval, for a release, for a hand) isn't moving.
const MOVES: Record<string, (l: Lane) => string[]> = {
  sending: (l) => [l === "movies" ? "seerr-radarr" : "seerr-sonarr"],
  searching: (l) => [l === "movies" ? "radarr-prowlarr" : "sonarr-prowlarr"],
  downloading: () => ["qbit-dl"],
  importing: (l) => ["dl-" + l],
  processing: (l) => [`${l}-ff`, `ff-${l}`],
  adding: (l) => [l + "-plex"],
};
const MAX_DOTS = 3;

/** Where dots run: along the line each moving request is on now, at most three per line and lane. One that is stuck, or
 * that its app says it can't get on with, has none. */
export function liveDots(reqs: MediaRequestDTO[]): Dots[] {
  const count = new Map<string, { line: string; lane: Lane; n: number }>();
  for (const r of reqs) {
    if (!inFlight(r) || isStuck(r) || r.held) continue;
    for (const line of MOVES[r.stage]?.(laneOf(r)) ?? []) {
      const k = `${line}/${laneOf(r)}`;
      const c = count.get(k) ?? { line, lane: laneOf(r), n: 0 };
      c.n++;
      count.set(k, c);
    }
  }
  return [...count.entries()].map(([id, c]) => {
    const e = edgeById(c.line);
    return { id, ink: e.ink === "ff" ? "ff" : c.lane, path: pathOf(e.pts), seconds: Math.max(1.6, lengthOf(e.pts) / 70), n: Math.min(MAX_DOTS, c.n) };
  });
}

export function buildFlow(m: MediaDTO, lib: FlowLibrary, now = Date.now()): FlowView {
  const of = (...kinds: string[]) => m.apps.filter((a) => kinds.includes(a.kind));
  const players = of(...PLAYERS);
  const live = m.requests.filter(inFlight);
  const stuck = live.filter(isStuck);
  const here = (id: NodeId) => live.filter((r) => at(r) === id);
  const stuckAt = (id: NodeId) => here(id).filter(isStuck).length;
  const nodes = {} as Record<NodeId, NodeView>;

  type Says = Pick<NodeView, "stat" | "tone"> & { role?: string; bad?: string; warn?: string };
  const mk = (id: NodeId, role: string, f: (apps: MediaAppDTO[]) => Says, folder = false): void => {
    const apps = of(...kindsAt(id));
    const down = apps.some((a) => a.status === "down");
    const missing = !folder && apps.length === 0;
    const name = apps.length === 1 ? appName(apps[0]!.name, apps[0]!.kind) : cardName(id, missing ? [] : apps);
    const b = (id === "plex" && KINDS[apps[0]?.kind ?? ""]) || BRAND[id];
    const x: Says = missing ? { stat: "not set up", tone: "quiet" } : down ? { stat: "down", tone: "bad" } : f(apps);
    const badge = x.bad ? { text: x.bad, tone: "bad" as Tone } : x.warn ? { text: x.warn, tone: "warn" as Tone } : undefined;
    const says = [x.role ?? role, x.stat, badge?.text].filter(Boolean).join(" · ");
    nodes[id] = { id, name, color: b.color, mark: b.mark, role: x.role ?? role, stat: x.stat, tone: x.tone, badge, title: `${name}: ${says}`, apps, missing, down };
  };

  mk("seerr", "Requests", (a) => {
    const open = live.filter((r) => !r.monitored).length; // the rest were found by Radarr / Sonarr, not asked for
    const waiting = stat(a, "waiting for approval") ?? 0;
    return { stat: open > 0 ? `${open} open` : "nothing open", tone: open > 0 ? "info" : "quiet", warn: waiting > 0 ? `${waiting} to approve` : "" };
  });
  const arr = (id: "radarr" | "sonarr", role: string) =>
    mk(id, role, (a) => {
      const errs = stat(a, "queue problems") ?? 0;
      const q = stat(a, "queue") ?? 0;
      const st = stuckAt(id);
      const says: Says = errs > 0 ? { stat: plural(errs, "queue error"), tone: "bad" } : { stat: q > 0 ? `${q} in queue` : "idle", tone: q > 0 ? "info" : "quiet" };
      return { ...says, bad: st > 0 ? `${st} stuck` : "" };
    });
  arr("radarr", "Finds movies");
  arr("sonarr", "Finds TV");
  const flare = of("flaresolverr");
  mk("prowlarr", flare.length > 0 ? "+ FlareSolverr" : "Searches", (a) => {
    const on = stat(a, "indexers") ?? 0;
    const bad = stat(a, "indexers failing") ?? 0;
    const flareDown = flare.some((f) => f.status === "down");
    return {
      stat: bad > 0 ? `${on - bad} of ${on} work` : plural(on, "indexer"),
      tone: bad > 0 ? "warn" : "ok",
      bad: flareDown ? "FlareSolverr down" : bad > 0 ? `${bad} failing` : "",
    };
  });
  if (flare.length > 0) nodes.prowlarr.apps = [...nodes.prowlarr.apps, ...flare]; // its card shows both
  mk("qbit", "Downloads them", (a) => {
    const stalled = stat(a, "stalled") ?? 0;
    const errored = stat(a, "errored") ?? 0;
    const dl = stat(a, "downloading") ?? 0;
    const speed = a[0]?.stats.find((s) => s.label === "down")?.value;
    return {
      role: dl > 0 ? `${dl} downloading` : undefined,
      stat: dl > 0 ? `↓ ${speed ?? "active"}` : "idle",
      tone: dl > 0 ? "info" : "quiet",
      bad: [stalled > 0 && `${stalled} stalled`, errored > 0 && plural(errored, "error")].filter(Boolean).join(" · "),
    };
  });
  const nasUsed = of("qbittorrent").find((a) => a.nas)?.nas?.used ?? 0;
  const toMove = here("dl").length;
  mk(
    "dl",
    "Download folder",
    () => ({
      stat: nasUsed > 0 ? bytes(nasUsed) : toMove > 0 ? `${toMove} to move` : "nothing waiting",
      tone: nasUsed > 0 || toMove > 0 ? "info" : "quiet",
      [stuckAt("dl") > 0 ? "bad" : "warn"]: toMove > 0 ? `${toMove} waiting` : "",
    }),
    true,
  );
  const folder = (id: Lane, kind: "movies" | "shows", noun: string) =>
    mk(
      id,
      `${noun}s folder`,
      () => {
        const used = lib?.storage[id]?.used ?? 0;
        // The media servers and the *arr count the same titles: the fullest server, or the *arr, never the sum.
        const counts = (server: boolean) => (lib?.apps ?? []).filter((a) => isPlayer(a.kind) === server).map((a) => (server ? a[kind]?.titles : a[kind]?.with_file) ?? 0);
        const titles = Math.max(0, ...counts(true)) || counts(false).reduce((n, x) => n + x, 0);
        return {
          role: titles > 0 ? plural(titles, noun) : undefined,
          stat: used > 0 ? bytes(used) : "library",
          tone: used > 0 ? "info" : "quiet",
        };
      },
      true,
    );
  folder("movies", "movies", "movie");
  folder("tv", "shows", "show");
  // The tooltip names the storage area behind a folder.
  for (const id of ["movies", "tv"] as const) {
    const p = lib?.storage[id]?.picks.find((x) => x.counted);
    const area = p ? lib?.areas.find((a) => a.key === p.key) : undefined;
    if (area) nodes[id].title = `${nodes[id].title} · ${area.name}${area.device_name ? ` on ${area.device_name}` : ""}`;
  }
  const ffApps = of("fileflows");
  const processing = stat(ffApps, "processing"); // undefined: its API can't be read
  mk("ff", "Watches both", (a) => {
    const queue = stat(a, "queue") ?? 0;
    const failed = stat(a, "failed") ?? 0;
    if (processing === undefined) return { stat: "running", tone: "ok" };
    return {
      stat: processing > 0 ? `${processing} processing` : queue > 0 ? `${queue} waiting` : "idle",
      tone: processing > 0 || queue > 0 ? "info" : "quiet",
      bad: failed > 0 ? `${failed} failed` : "",
    };
  });
  const playing = stat(players, "playing") ?? 0;
  mk("plex", "Plays them", () => {
    const st = stuckAt("plex");
    const scans = players.map((a) => scanning(a.scan)).filter(Boolean);
    const scan = scans.length > 1 ? `${scans.length} scanning` : scans[0];
    return { stat: playing > 0 ? `${playing} streaming` : scan || "idle", tone: playing > 0 ? "ok" : scan ? "info" : "quiet", bad: st > 0 ? `${st} not showing` : "" };
  });

  const movies = live.filter((r) => r.type === "movie").length;
  const oldest = stuck.reduce<MediaRequestDTO | undefined>((o, r) => (!o || (r.since ?? "~") < (o.since ?? "~") ? r : o), undefined);
  const blockers = [...new Set(stuck.flatMap((r) => (r.blocked ? [nameIn(m.apps, r.blocked)] : [])))];
  const done = m.requests.filter((r) => r.stage === "available");
  // Seen arriving: one that was there at the first look has a single step and no known arrival.
  const week = done.filter((r) => r.steps.length > 1 && r.available_at && now - new Date(r.available_at).getTime() < 7 * 86400000).length;
  const tiles: Tile[] = [
    {
      label: "In flight",
      value: live.length,
      sub: live.length ? `${plural(movies, "movie")} · ${live.length - movies} TV` : "nothing on its way",
      tone: live.length ? "info" : "quiet",
      show: "open",
    },
    {
      label: "Stuck",
      value: stuck.length,
      sub: blockers.length ? `${blockers.join(", ")} down` : stuck.length ? `oldest ${ago(oldest?.since, now)}` : "nothing stuck",
      tone: stuck.length ? "bad" : "ok",
      show: "stuck",
    },
    { label: "Ready to watch", value: done.length, sub: week > 0 ? `${week} arrived this week` : "of the latest requests", tone: done.length ? "ok" : "quiet", show: "done" },
  ];
  if (processing !== undefined) tiles.push({ label: "FileFlows", value: processing, sub: "processing now", tone: processing > 0 ? "info" : "quiet", node: "ff" });
  if (players.length > 0) tiles.push({ label: new Set(players.map((a) => a.kind)).size > 1 ? "Streaming" : serverName(players), value: playing, sub: players.length > 1 ? "playing now" : "streaming now", tone: playing > 0 ? "ok" : "quiet", node: "plex" });
  return { tiles, nodes, dots: liveDots(m.requests), inFlight: live.length };
}

/** How each card looks while this request is traced. */
export function traceStates(r: MediaRequestDTO): Record<NodeId, Trace> {
  const route = LANE_NODES[laneOf(r)];
  const k = route.indexOf(at(r));
  const out = {} as Record<NodeId, Trace>;
  for (const id of Object.keys(POS) as NodeId[]) {
    const i = route.indexOf(id);
    if (i < 0) out[id] = "off";
    else if (id === "seerr" && r.monitored) out[id] = "off"; // nobody asked: the arr found it
    else if (r.stage === "available" || i < k) out[id] = "done";
    else if (i === k) out[id] = isStuck(r) ? "stuck" : r.stage === "declined" ? "todo" : "now";
    else out[id] = "todo";
  }
  // Being searched for: the indexers are being asked, without a result yet.
  if (r.stage === "searching") out.prowlarr = isStuck(r) ? "stuck" : "now";
  return out;
}

/** The lines a traced request travels: lane lines up to and including the stage it is at, plus the shared ones it uses. */
export function routeEdges(r: MediaRequestDTO): Set<string> {
  const route = LANE_NODES[laneOf(r)];
  const st = traceStates(r);
  const reached = (id: NodeId) => st[id] === "done" || st[id] === "now" || st[id] === "stuck";
  const out = new Set<string>();
  for (const e of EDGES) {
    const onRoute = route.includes(e.from) && route.includes(e.to);
    // FileFlows' way back ("replace") is lit once FileFlows is through with the file.
    const back = e.from === "ff";
    if (onRoute && reached(e.from) && reached(e.to) && (!back || st.ff === "done")) out.add(e.id);
  }
  return out;
}

/** Why a request is held up, in the app's own words; "" when there is only the time it has taken (shown beside it). */
export function why(r: MediaRequestDTO): string {
  const only = /^[a-z]+ for \d+ \S+(?: \([^)]*\))?(?:: (.+))?$/.exec(r.reason ?? "");
  const said = only ? only[1] ?? "" : (r.reason ?? "").replace(/^import blocked: /, "");
  return sentence(said || r.detail || "");
}

export interface TraceStep {
  t: string; // when: a time, "now" or "next"
  app: string;
  text: string;
  state: "done" | "now" | "stuck" | "todo";
}

// What each stage means, in the order a request goes through them: once done, while it lasts, and still to come.
const ORDER = ["pending", "sending", "searching", "downloading", "importing", "processing", "adding", "available"];
interface Says {
  app: string;
  done: string;
  now: string;
  next: string;
}
const SAYS: Record<string, (arr: string, server: string) => Says> = {
  pending: () => ({ app: "Seerr", done: "Approved", now: "Waiting for your approval", next: "" }),
  declined: () => ({ app: "Seerr", done: "Declined", now: "Declined", next: "" }),
  sending: (a) => ({ app: `Seerr → ${a}`, done: `Sent to ${a}`, now: `Sending it to ${a}`, next: `Send it to ${a}` }),
  unreleased: (a) => ({ app: a, done: "Released", now: "Waiting for its release", next: "" }),
  searching: (a) => ({ app: `${a} → Prowlarr`, done: "Found a release", now: "Searching the indexers", next: "Search the indexers for a release" }),
  downloading: () => ({ app: "qBittorrent", done: "Downloaded", now: "Downloading", next: "Download it" }),
  importing: (a) => ({ app: a, done: "Moved it to the library folder", now: "Moving it to the library folder", next: "Move it to the library folder" }),
  processing: () => ({ app: "FileFlows", done: "Processed and replaced the file", now: "Processing the file", next: "Process the file and replace it" }),
  adding: (_, server) => ({ app: server, done: "Found it in the folder", now: "Scanning the folder for it", next: "Find it in the folder" }),
  available: (_, server) => ({ app: server, done: "Ready to watch", now: "Ready to watch", next: "Ready to watch" }),
};

// A step's time; with its day unless it is the day of the step before.
const clock = (iso: string, before?: string) => {
  const d = new Date(iso);
  if (!Number.isFinite(d.getTime())) return "";
  const hm = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
  const same = before && new Date(before).toDateString() === d.toDateString();
  return same ? hm : `${d.toLocaleDateString([], { month: "short", day: "numeric" })} ${hm}`;
};

/** The route as a timeline: what happened, what is happening, what comes next. apps names the app behind each step. */
export function traceSteps(r: MediaRequestDTO, apps: Pick<MediaAppDTO, "name" | "kind">[] = []): TraceStep[] {
  const kind = r.type === "movie" ? "radarr" : "sonarr";
  const arr = r.manager ? nameIn(apps, r.manager) : KINDS[kind]!.name;
  const say = (stage: string): Says => (SAYS[stage] ?? (() => ({ app: stage, done: stage, now: stage, next: stage })))(arr, server);
  const server = sentence(serverName(apps, r.stage_app));
  const out: TraceStep[] = [];
  let before: string | undefined;
  // How it began: asked for in Seerr, or found by the app. Not when the first stage seen says the same.
  if (r.requested_at && r.steps[0]?.stage !== "pending") {
    out.push({
      t: clock(r.requested_at),
      app: r.monitored ? arr : "Seerr",
      text: r.monitored ? "Found by itself: nobody asked for it" : "Requested",
      state: "done",
    });
    before = r.requested_at;
  }
  r.steps.forEach((s, i) => {
    const last = i === r.steps.length - 1;
    const base = say(s.stage);
    if (!last || r.stage === "available" || r.stage === "declined") {
      out.push({ t: clock(s.at, before), app: base.app, text: last ? base.now : base.done, state: "done" });
      before = s.at;
      return;
    }
    const said = r.blocked ? `${nameIn(apps, r.blocked)} is down, so it can't move` : why(r);
    const pct = r.stage === "downloading" && r.progress !== undefined ? ` · ${Math.round(r.progress * 100)}%` : "";
    out.push({ t: "now", app: base.app, text: base.now + pct + (said ? `. ${said}` : ""), state: isStuck(r) ? "stuck" : "now" });
  });
  if (inFlight(r)) {
    const k = ORDER.indexOf(r.stage);
    const skip = apps.length > 0 && !apps.some((a) => a.kind === "fileflows") ? "processing" : ""; // not set up: not on its route
    for (const stage of ORDER.slice(k < 0 ? ORDER.indexOf("searching") : k + 1)) {
      if (stage === skip) continue;
      const b = say(stage);
      out.push({ t: "next", app: b.app, text: b.next, state: "todo" });
    }
  }
  return out;
}

const SHORT: Record<string, string> = {
  pending: "Waiting for approval",
  declined: "Declined",
  sending: "On its way to Sonarr or Radarr",
  unreleased: "Not released yet",
  searching: "Being searched for",
  downloading: "Downloading",
  importing: "Being moved to the library",
  processing: "In FileFlows",
  adding: "Being added to the media server",
};

/** Where a request is, in a few words. */
export function traceStatus(r: MediaRequestDTO, now = Date.now()): { text: string; tone: Tone } {
  const since = ago(r.since, now);
  const during = since ? ` · ${since}` : "";
  if (r.stage === "available") return { text: "Ready to watch", tone: "ok" };
  if (r.stage === "declined") return { text: "Declined", tone: "quiet" };
  if (r.blocked) return { text: `Held up${during}`, tone: "bad" };
  if (isStuck(r)) return { text: `Stuck${during}`, tone: "bad" };
  if (r.held) return { text: `Held up${during}`, tone: "warn" };
  return { text: (SHORT[r.stage] ?? r.stage) + during, tone: r.stage === "pending" ? "warn" : "info" };
}

// The Media page's flow diagram as data (decisions 0086, 0087, 0094, 0098, 0100, 0127, 0134, 0153): which cards there are, what each one says, and
// how one request lights up its route. Where they sit and how the lines run is in mediaLayout.ts. Pure: MediaFlowView.tsx
// draws it, mediaFlow.test.ts checks it.
import { dateLocale, language, tc, tr } from "./i18n";
import type { MediaAppDTO, MediaDTO, MediaLibraryDTO, MediaRequestDTO } from "./api";
import { ago, appName, bytes, DOWNLOADERS, downloaderName, initials, isDownloader, isPlayer, isWhole, KINDS, nameIn, PLAYERS, plural, scanning, sentence, serverName, sumSpeeds, takesRequests } from "./mediaNames";
import { cableDots, cables, type CableDots, type Cables } from "./mediaCables";
import { tracks, type Tracks } from "./mediaTracks";
import { ALL, ARR, FULL, LANES, layout, OWN, type Edge, type Ink, type Lane, type Layout, type NodeId, type Lacks } from "./mediaLayout";
import { clockTime } from "./timeFormat";

export type { NodeId } from "./mediaLayout";
export type Tone = "ok" | "bad" | "warn" | "info" | "quiet";
/** How a stage looks while one request is traced: done, where it is now, stuck, still to come, or not on its route. */
export type Trace = "done" | "now" | "stuck" | "todo" | "off";

/** The same cards as steps, for a screen too narrow for the diagram. */
export const STEPS: { title: string; nodes: NodeId[] }[] = [
  { title: tr("Ask"), nodes: ["ask", "seerr"] },
  { title: tr("Find"), nodes: ["radarr", "sonarr", "lidarr", "chaptarr", "prowlarr"] },
  { title: tr("Download"), nodes: ["qbit", "dl"] },
  { title: tc("media action", "Store"), nodes: ["movies", "tv", "music", "books", "ff", "subs"] },
  { title: tr("Play"), nodes: ["plex", "navi", "abs"] },
];

/** The app kind behind a card (the folders have none: they're read from the apps that name them). */
export const KIND: Partial<Record<NodeId, string>> = {
  ask: "custom",
  seerr: "seerr",
  radarr: "radarr",
  sonarr: "sonarr",
  lidarr: "lidarr",
  chaptarr: "chaptarr",
  prowlarr: "prowlarr",
  qbit: "qbittorrent",
  ff: "fileflows",
  subs: "bazarr",
  plex: "plex",
  navi: "navidrome",
  abs: "audiobookshelf",
};

/** Every kind a card stands for: "plex" is the ID of the last one, whichever media server there is, and "qbit" that of
 * the download clients. */
export const kindsAt = (id: NodeId): string[] => (id === "plex" ? PLAYERS : id === "qbit" ? DOWNLOADERS : KIND[id] ? [KIND[id]!] : []);

/** The apps behind a card. A media server that takes requests itself is behind two: where a title is asked for and
 * where it is played (decision 0127). HolyArrs is behind the request card and those of the apps whose work it does
 * (decision 0153). */
export const appsAt = <A extends Pick<MediaAppDTO, "kind" | "takes_requests" | "music">>(id: NodeId, apps: A[]): A[] =>
  apps.filter((a) =>
    id === "seerr" ? takesRequests(a) : kindsAt(id).includes(a.kind) || (isWhole(a.kind) && (id === "radarr" || id === "sonarr" || (id === "lidarr" && !!a.music))),
  );

const MANAGE: NodeId[] = Object.values(ARR);

/** What a card is called when no single app behind it says: the last one by the media servers set up. Short: it has to fit. */
export function cardName(id: NodeId, apps: Pick<MediaAppDTO, "name" | "kind" | "takes_requests" | "music">[]): string {
  if (id === "seerr") {
    const asked = [...new Set(appsAt(id, apps).map((a) => a.kind))];
    if (asked.length > 0) return asked.length > 1 ? tr("Requests") : KINDS[asked[0]!]!.name;
  }
  if (MANAGE.includes(id)) {
    const kinds = [...new Set(appsAt(id, apps).map((a) => KINDS[a.kind]!.name))];
    if (kinds.length > 0) return kinds.join(tr(" and "));
  }
  if (id === "ask" && apps.filter((a) => a.kind === "custom").length > 1) return tr("Custom apps");
  if (id === "qbit" && apps.filter((a) => isDownloader(a.kind)).length > 1) return tr("Downloaders");
  const servers = new Set(apps.filter((a) => isPlayer(a.kind)).map((a) => a.kind)).size;
  if (id === "plex" && servers > 0) return servers > 2 ? tr("Media servers") : serverName(apps);
  return BRAND[id].name;
}

const app = (id: NodeId) => KINDS[KIND[id]!]!;
export const BRAND: Record<NodeId, { color: string; mark: string; name: string }> = {
  ask: app("ask"),
  seerr: app("seerr"),
  radarr: app("radarr"),
  sonarr: app("sonarr"),
  lidarr: app("lidarr"),
  chaptarr: app("chaptarr"),
  prowlarr: app("prowlarr"),
  qbit: { color: app("qbit").color, mark: "↓", name: tr("Download client") },
  dl: { color: "#7d8fb8", mark: "DL", name: tr("Downloads") },
  movies: { color: "#f5b544", mark: "MV", name: tr("Movies") },
  tv: { color: "#38bdf8", mark: "TV", name: tr("TV shows") },
  music: { color: "#2dd4bf", mark: "MU", name: tr("Music") },
  books: { color: "#fb7185", mark: "BK", name: tr("Books") },
  ff: app("ff"),
  subs: app("subs"),
  plex: { color: "#e5a00d", mark: "▶", name: tr("Media server") },
  navi: app("navi"),
  abs: app("abs"),
};

/** The cards a request goes through. A custom app isn't one: nothing says whether a request came through it. */
export const LANE_NODES: Record<Lane, NodeId[]> = {
  movies: ["seerr", "radarr", "prowlarr", "qbit", "dl", "movies", "ff", "plex"],
  tv: ["seerr", "sonarr", "prowlarr", "qbit", "dl", "tv", "ff", "plex"],
  music: ["lidarr", "prowlarr", "qbit", "dl", "music", "navi"],
  books: ["chaptarr", "prowlarr", "qbit", "dl", "books", "abs"],
};

/** Its cards for one request. Music is asked for only in an app that finds it too (HolyArrs): its card comes first then. */
const routeOf = (r: MediaRequestDTO): NodeId[] => {
  const route = LANE_NODES[laneOf(r)];
  return !r.monitored && r.manager === r.app && !route.includes("seerr") ? ["seerr", ...route] : route;
};

export const inFlight = (r: MediaRequestDTO) => r.stage !== "available" && r.stage !== "declined";
export const isStuck = (r: MediaRequestDTO) => !!(r.stuck || r.blocked);
export const laneOf = (r: MediaRequestDTO): Lane => (r.type === "movie" ? "movies" : r.type === "book" ? "books" : r.type);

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

// Where a request is shown when its stage has no card: a download at the app that asked for it, the last step in the
// library.
const ELSE: Partial<Record<NodeId, NodeId[]>> = { qbit: Object.values(ARR), dl: Object.values(ARR), ff: ["movies", "tv"], plex: ["movies", "tv"], radarr: ["seerr"], sonarr: ["seerr"] };

/** The card a request is at, among those there are. */
export function at(r: MediaRequestDTO, on: ReadonlySet<NodeId> = ALL): NodeId {
  const n = r.waits ? "seerr" : (STAGE_NODE[r.stage] ?? "arr"); // no Radarr or Sonarr has it: it is still where it was asked for
  const route = routeOf(r);
  // Asked for, and no card for that: the media server took the request itself, and has the one card there is.
  const itself: NodeId[] = !r.monitored && !on.has("seerr") ? ["plex"] : [];
  const id = n === "arr" ? ARR[laneOf(r)] : n;
  return [id, ...(ELSE[id] ?? []).filter((x) => route.includes(x)), ...itself, ...route].find((x) => on.has(x)) ?? id;
}

/** The cards to draw: the apps that are set up, the download folder with a download client, and a folder for each
 * kind of title that is looked after or in the library. */
export function cards(m: Pick<MediaDTO, "apps" | "requests">, lib: FlowLibrary): Set<NodeId> {
  const on = new Set<NodeId>();
  for (const id of Object.keys(KIND) as NodeId[]) if (appsAt(id, m.apps).length > 0) on.add(id);
  // A media server that takes requests itself, with no Radarr or Sonarr to pass them to, is one card: a second would be joined to nothing, but for a custom app that asks there.
  if (!on.has("ask") && !on.has("radarr") && !on.has("sonarr") && appsAt("seerr", m.apps).every((a) => isPlayer(a.kind))) on.delete("seerr");
  if (m.apps.some((a) => a.kind === "flaresolverr")) on.add("prowlarr"); // they share a card
  if (on.has("qbit")) on.add("dl");
  for (const l of ["movies", "tv"] as const) {
    const titles = (lib?.apps ?? []).some((a) => isPlayer(a.kind) && (a[l === "movies" ? "movies" : "shows"]?.titles ?? 0) > 0);
    if (on.has(ARR[l]) || (on.has("plex") && titles)) on.add(l);
  }
  if (on.has("lidarr") || on.has("navi") || m.apps.some((a) => a.music)) on.add("music");
  if (on.has("chaptarr") || on.has("abs")) on.add("books");
  return on;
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
  /** What moves on each of layout()'s lines. */
  dots: Dots[];
  /** What is connected, and the lines' words. */
  layout: Layout;
  /** How it is drawn (decision 0102): as cables, with the dots on them, or as straight tracks. */
  cables: Cables;
  moving: CableDots[];
  tracks: Tracks;
  inFlight: number;
}

/** Library figures for the folder cards (absent while the library isn't read). */
export type FlowLibrary = (Pick<MediaLibraryDTO, "apps" | "storage" | "areas"> & Partial<Pick<MediaLibraryDTO, "sections">>) | null;

const stat = (a: MediaAppDTO[], label: string): number | undefined => {
  let n: number | undefined;
  for (const x of a) for (const s of x.stats) if (s.label === label && /^\d+$/.test(s.value)) n = (n ?? 0) + Number(s.value);
  return n;
};

const pathOf = (pts: [number, number][]) => "M " + pts.map((p) => p.join(" ")).join(" L ");
const lengthOf = (pts: [number, number][]) => pts.reduce((n, p, i) => (i ? n + Math.abs(p[0] - pts[i - 1]![0]) + Math.abs(p[1] - pts[i - 1]![1]) : 0), 0);

// The lines a request moves along at each stage. Waiting (for approval, for a release, for a hand) isn't moving.
// A line whose app isn't set up isn't there; without a download client, a download is on its app's line to the
// folder.
const MOVES: Record<string, (l: Lane) => string[]> = {
  sending: (l) => ["seerr-" + ARR[l]],
  searching: (l) => [ARR[l] + "-prowlarr"],
  downloading: () => ["qbit-dl"],
  importing: (l) => ["dl-" + ARR[l], `${ARR[l]}-${l}`],
  processing: (l) => [`${l}-ff`, `ff-${l}`],
  adding: (l) => [l + "-plex"],
};
const MAX_DOTS = 3;

/** Where dots run: along the line each moving request is on now, at most three per line and lane. One that is stuck, or
 * that its app says it can't get on with, has none. */
export function liveDots(reqs: MediaRequestDTO[], edges: Edge[] = FULL.edges): Dots[] {
  const byId = new Map(edges.map((e) => [e.id, e]));
  const count = new Map<string, { line: string; lane: Lane; n: number }>();
  for (const r of reqs) {
    if (!inFlight(r) || isStuck(r) || r.held || r.waits) continue;
    const stage = r.stage === "downloading" && !byId.has("qbit-dl") ? "importing" : r.stage;
    for (const line of MOVES[stage]?.(laneOf(r)) ?? []) {
      if (!byId.has(line)) continue;
      const k = `${line}/${laneOf(r)}`;
      const c = count.get(k) ?? { line, lane: laneOf(r), n: 0 };
      c.n++;
      count.set(k, c);
    }
  }
  return [...count.entries()].map(([id, c]) => {
    const e = byId.get(c.line)!;
    return { id, ink: e.ink === "ff" ? "ff" : c.lane, path: pathOf(e.pts), seconds: Math.max(1.6, lengthOf(e.pts) / 70), n: Math.min(MAX_DOTS, c.n) };
  });
}

/** What an app does with what these clients downloaded: a torrent's files stay in Downloads, Usenet's don't. */
const puts = (clients: MediaAppDTO[]) =>
  clients.length === 0 ? tr("adds") : clients.every((c) => c.kind === "sabnzbd") ? tr("moves") : clients.every((c) => c.kind !== "sabnzbd") ? tr("copies") : tr("copies or moves");

/** What isn't connected, as far as the apps say so (decision 0098). Only what is certain: an app whose link couldn't be
 * worked out (another address for the same app) still has its line. */
export function lacking(m: Pick<MediaDTO, "apps" | "edges">, lib: FlowLibrary): Partial<Record<Lane, Lacks>> {
  const of = (...kinds: string[]) => m.apps.filter((a) => kinds.includes(a.kind));
  const names = (...kinds: string[]) => of(...kinds).map((a) => a.name);
  const joined = (from: string[], to: string[]) => m.edges.some((e) => (from.includes(e.from) && to.includes(e.to)) || (from.includes(e.to) && to.includes(e.from)));
  const out: Partial<Record<Lane, Lacks>> = {};
  const unsaid = appsAt("seerr", m.apps).some((a) => a.kind !== "seerr"); // Tofa doesn't say where it sends its requests; HolyArrs keeps them
  const managers = MANAGE.flatMap((id) => appsAt(id, m.apps)).map((a) => a.name);
  for (const l of LANES) {
    const arrs = appsAt(ARR[l], m.apps);
    const me = arrs.map((a) => a.name);
    const all = (f: (a: MediaAppDTO) => boolean) => arrs.length > 0 && arrs.every(f);
    const says = (what: RegExp) => all((a) => a.issues.some((i) => what.test(i.message)));
    // Another one is known to be joined to it, and this one isn't.
    const only = (to: string[]) => me.length > 0 && joined(managers, to) && !joined(me, to);
    const type = l === "movies" ? "movie" : "show";
    const libraries = lib?.sections?.filter((s) => PLAYERS.includes(m.apps.find((a) => a.name === s.app)?.kind ?? "")) ?? [];
    out[l] = {
      requests: !OWN[l] && !unsaid && only(names("seerr")),
      indexers: says(/^no indexers available with automatic search/i) || only(names("prowlarr")),
      client: says(/^no download client is available/i),
      folder: all((a) => !!a.no_root),
      player: !OWN[l] && libraries.length > 0 && !libraries.some((s) => s.type === type),
    };
  }
  return out;
}

export function buildFlow(m: MediaDTO, lib: FlowLibrary, now = Date.now()): FlowView {
  const of = (...kinds: string[]) => m.apps.filter((a) => kinds.includes(a.kind));
  const players = of(...PLAYERS);
  const live = m.requests.filter(inFlight);
  const stuck = live.filter(isStuck);
  const on = cards(m, lib);
  const names = [...new Set(players.map((a) => KINDS[a.kind]!.name))];
  const asks = m.edges.some((e) => of("custom").some((a) => a.name === e.from) && appsAt("seerr", m.apps).some((a) => a.name === e.to));
  const plan = layout(on, {
    searches: of("prowlarr").length > 0,
    asks,
    puts: puts(of("qbittorrent", "sabnzbd")),
    putsIn: Object.fromEntries(Object.entries(ARR).flatMap(([l, kind]) => {
      const mine = of("qbittorrent", "sabnzbd").filter((c) => m.edges.some((e) => e.to === c.name && appsAt(kind, m.apps).some((a) => a.name === e.from)));
      return mine.length > 0 ? [[l, puts(mine)]] : [];
    })),
    names: Object.fromEntries(LANES.filter((l) => on.has(ARR[l])).map((l) => [l, cardName(ARR[l], m.apps)])),
    playsMusic: players.some((a) => a.music),
    scan: names.length === 1 ? tr("{value} scans", { value: names[0]! }) : tr("they scan"),
    lacks: lacking(m, lib),
  });
  const here = (id: NodeId) => live.filter((r) => at(r, on) === id);
  const stuckAt = (id: NodeId) => here(id).filter(isStuck).length;
  const nodes = {} as Record<NodeId, NodeView>;

  type Says = Pick<NodeView, "stat" | "tone"> & { role?: string; bad?: string; warn?: string };
  const mk = (id: NodeId, role: string, f: (apps: MediaAppDTO[]) => Says, folder = false): void => {
    const apps = appsAt(id, m.apps);
    const down = apps.some((a) => a.status === "down");
    const missing = !folder && apps.length === 0;
    const name = apps.length === 1 ? appName(apps[0]!.name, apps[0]!.kind) : cardName(id, missing ? [] : apps);
    const same = (id === "seerr" || MANAGE.includes(id)) && new Set(apps.map((a) => a.kind)).size === 1;
    const b = ((id === "plex" || id === "qbit" || same) && KINDS[apps[0]?.kind ?? ""]) || BRAND[id];
    const x: Says = missing ? { stat: tr("not set up"), tone: "quiet" } : down ? { stat: tr("down"), tone: "bad" } : f(apps);
    const badge = x.bad ? { text: x.bad, tone: "bad" as Tone } : x.warn ? { text: x.warn, tone: "warn" as Tone } : undefined;
    const says = [x.role ?? role, x.stat, badge?.text].filter(Boolean).join(" · ");
    nodes[id] = { id, name, color: b.color, mark: b.mark, role: x.role ?? role, stat: x.stat, tone: x.tone, badge, title: `${name}: ${says}`, apps, missing, down };
  };

  mk("ask", tr("Sends requests"), (a) => ({
    stat: a.every((x) => x.unchecked) ? tr("not checked") : tr("up"),
    tone: a.every((x) => x.unchecked) ? "quiet" : "ok",
    warn: !asks ? tr("not connected") : a.some((x) => x.issues.some((i) => i.level === "warning")) ? tr("needs a look") : "",
  }));
  if (nodes.ask.apps.length === 1) nodes.ask.mark = initials(nodes.ask.name);
  else if (nodes.ask.apps.length > 1) {
    const off = nodes.ask.apps.filter((a) => a.status === "down").length;
    if (off > 0 && off < nodes.ask.apps.length) nodes.ask.stat = tr("{off} of {apps} down", { off, apps: nodes.ask.apps.length });
    nodes.ask.title += ` (${nodes.ask.apps.map((a) => a.name + (a.status === "down" ? tr(": down") : "")).join(", ")})`;
  }
  const askers = appsAt("seerr", m.apps);
  const askedIn = [...new Set(askers.map((a) => KINDS[a.kind]!.name))];
  mk("seerr", askedIn.length > 1 ? askedIn.join(tr(" and ")) : tr("Requests"), (a) => {
    const open = live.filter((r) => !r.monitored).length; // the rest were found by Radarr / Sonarr, not asked for
    const waiting = stat(a, "waiting for approval") ?? 0;
    return { stat: open > 0 ? tr("{open} open", { open }) : tc("requests", "nothing open"), tone: open > 0 ? "info" : "quiet", warn: waiting > 0 ? tr("{waiting} to approve", { waiting }) : "" };
  });
  const arr = (id: (typeof ARR)[Lane], role: string, titles = "") =>
    mk(id, role, (a) => {
      const errs = stat(a, "queue problems") ?? 0;
      // HolyArrs counts each kind apart, for the card of each.
      const q = (stat(a, "queue") ?? 0) + (stat(a, `${titles} in queue`) ?? 0);
      const decide = stat(a, `${titles} needing a decision`) ?? 0;
      const st = stuckAt(id);
      const says: Says = errs > 0 ? { stat: plural(errs, "queue error"), tone: "bad" } : { stat: q > 0 ? tr("{value} in queue", { value: q }) : tr("idle"), tone: q > 0 ? "info" : "quiet" };
      const errors = a.flatMap((x) => x.issues).filter((x) => x.level === "error").length; // its own health page; its warnings are in its details
      return { ...says, bad: st > 0 ? tr("{st} stuck", { st }) : "", warn: errors > 0 ? plural(errors, "problem") : decide > 0 ? tr("{decide} to decide", { decide }) : "" };
    });
  arr("radarr", tr("Finds movies"), "movies");
  arr("sonarr", tr("Finds TV"), "shows");
  arr("lidarr", tr("Finds music"), "music");
  arr("chaptarr", tr("Finds books"));
  const flare = of("flaresolverr");
  mk("prowlarr", flare.length > 0 ? "+ FlareSolverr" : tr("Searches"), (a) => {
    const on = stat(a, "indexers") ?? 0;
    const bad = stat(a, "indexers failing") ?? 0;
    const flareDown = flare.some((f) => f.status === "down");
    return {
      stat: bad > 0 ? tr("{value} of {on} work", { value: on - bad, on }) : plural(on, "indexer"),
      tone: bad > 0 ? "warn" : "ok",
      bad: flareDown ? tr("FlareSolverr down") : bad > 0 ? tr("{bad} failing", { bad }) : "",
    };
  });
  if (flare.length > 0 && !nodes.prowlarr.missing) nodes.prowlarr.apps = [...nodes.prowlarr.apps, ...flare]; // its card shows both
  else if (flare.length > 0) {
    const down = flare.some((f) => f.status === "down");
    const b = KINDS.flaresolverr!;
    const says = { role: tr("Helps the indexers"), stat: down ? tr("down") : tr("running"), tone: (down ? "bad" : "ok") as Tone };
    nodes.prowlarr = { ...nodes.prowlarr, ...b, ...says, title: `${b.name}: ${says.role} · ${says.stat}`, apps: flare, missing: false, down };
  }
  mk("qbit", tr("Downloads them"), (a) => {
    const stalled = stat(a, "stalled") ?? 0;
    const errored = stat(a, "errored") ?? 0;
    const dl = stat(a, "downloading") ?? 0;
    const speeds = a.flatMap((x) => x.stats.filter((s) => s.label === "down").map((s) => s.value));
    // SABnzbd downloads one at a time and unpacks after: its queue and its unpacking say more.
    const unpacking = stat(a, "unpacking") ?? 0;
    const queue = stat(a, "queue") ?? 0;
    const paused = a.some((x) => x.stats.some((s) => s.label === "state" && s.value === "paused"));
    return {
      role: dl > 0 ? tr("{dl} downloading", { dl }) : undefined,
      stat: dl > 0 ? `↓ ${speeds.length ? sumSpeeds(speeds) : tr("active")}` : unpacking > 0 ? tr("{unpacking} unpacking", { unpacking }) : queue > 0 ? tr("{queue} in queue", { queue }) : tr("idle"),
      tone: dl > 0 || unpacking > 0 || queue > 0 ? "info" : "quiet",
      warn: paused ? tr("paused") : "",
      bad: [stalled > 0 && tr("{stalled} stalled", { stalled }), errored > 0 && plural(errored, "error")].filter(Boolean).join(" · "),
    };
  });
  const nasUsed = of(...DOWNLOADERS).find((a) => a.nas)?.nas?.used ?? 0;
  const toMove = here("dl").length;
  mk(
    "dl",
    tr("Download folder"),
    () => ({
      stat: nasUsed > 0 ? bytes(nasUsed) : toMove > 0 ? tr("{toMove} to pick up", { toMove }) : tr("nothing waiting"),
      tone: nasUsed > 0 || toMove > 0 ? "info" : "quiet",
      [stuckAt("dl") > 0 ? "bad" : "warn"]: toMove > 0 ? tr("{toMove} waiting", { toMove }) : "",
    }),
    true,
  );
  const folder = (id: Exclude<Lane, "books">, kind: "movies" | "shows" | "music", noun: "movie" | "show" | "artist", where: string) =>
    mk(
      id,
      where,
      () => {
        const used = lib?.storage[id]?.used ?? 0;
        // The media servers and the *arr count the same titles: the fullest server, or the *arr, never the sum.
        const counts = (server: boolean) => (lib?.apps ?? []).filter((a) => isPlayer(a.kind) === server).map((a) => (server ? a[kind]?.titles : a[kind]?.with_file) ?? 0);
        const titles = Math.max(0, ...counts(true)) || counts(false).reduce((n, x) => n + x, 0);
        return {
          role: titles > 0 ? plural(titles, noun) : undefined,
          stat: used > 0 ? bytes(used) : tr("library"),
          tone: used > 0 ? "info" : "quiet",
        };
      },
      true,
    );
  folder("movies", "movies", "movie", tr("movies folder"));
  folder("tv", "shows", "show", tr("shows folder"));
  folder("music", "music", "artist", tr("music folder"));
  mk(
    "books",
    tr("books folder"),
    () => {
      const used = lib?.storage.books?.used ?? 0;
      // Audiobookshelf counts what is there; without it, the books Chaptarr has a file of.
      const all = (kind: string, what: "titles" | "episodes") => (lib?.apps ?? []).reduce((n, a) => n + (a.kind === kind ? (a.books?.[what] ?? 0) : 0), 0);
      const books = all("audiobookshelf", "titles") || all("chaptarr", "episodes");
      return { role: books > 0 ? plural(books, "book") : undefined, stat: used > 0 ? bytes(used) : tr("library"), tone: used > 0 ? "info" : "quiet" };
    },
    true,
  );
  // The tooltip names the storage area behind a folder.
  for (const id of LANES) {
    const p = lib?.storage[id]?.picks.find((x) => x.counted);
    const area = p ? lib?.areas.find((a) => a.key === p.key) : undefined;
    if (area) nodes[id].title = `${nodes[id].title} · ${area.name}${area.device_name ? tr(" on {deviceName}", { deviceName: area.device_name }) : ""}`;
  }
  const ffApps = of("fileflows");
  const processing = stat(ffApps, "processing"); // undefined: its API can't be read
  mk("ff", on.has("movies") && on.has("tv") ? tr("Watches both") : tr("Processes files"), (a) => {
    const queue = stat(a, "queue") ?? 0;
    const failed = stat(a, "failed") ?? 0;
    if (processing === undefined) return { stat: "running", tone: "ok" };
    return {
      stat: processing > 0 ? tr("{processing} processing", { processing }) : queue > 0 ? tr("{queue} waiting", { queue }) : tr("idle"),
      tone: processing > 0 || queue > 0 ? "info" : "quiet",
      bad: failed > 0 ? tr("{failed} failed", { failed }) : "",
    };
  });
  mk("subs", tr("Finds subtitles"), (a) => {
    const missing = (stat(a, "movies missing subtitles") ?? 0) + (stat(a, "episodes missing subtitles") ?? 0);
    const trouble = a.flatMap((x) => x.issues).filter((x) => x.level === "warning" || x.level === "error").length;
    // Nothing is missing, says one that can't look yet.
    const idle = stat(a, "movies missing subtitles") === undefined && stat(a, "episodes missing subtitles") === undefined ? tr("no counts yet") : stat(a, "providers") === 0 ? tr("no providers") : "";
    if (idle) return { stat: idle, tone: "warn", warn: trouble > 0 ? plural(trouble, "problem") : "" };
    return { stat: missing > 0 ? tr("{missing} missing", { missing: missing.toLocaleString(language) }) : tr("none missing"), tone: missing > 0 ? "info" : "ok", warn: trouble > 0 ? plural(trouble, "problem") : "" };
  });
  const playing = stat(players, "playing") ?? 0;
  mk("plex", tr("Plays them"), () => {
    const st = stuckAt("plex");
    const scans = players.map((a) => scanning(a.scan)).filter(Boolean);
    const scan = scans.length > 1 ? tr("{length} scanning", { length: scans.length }) : scans[0];
    // It takes the requests itself, on this one card.
    const itself = !on.has("seerr") && askers.length > 0;
    const waiting = itself ? (stat(askers, "waiting for approval") ?? 0) : 0;
    return {
      stat: playing > 0 ? tr("{playing} streaming", { playing }) : scan || tr("idle"),
      tone: playing > 0 ? "ok" : scan ? "info" : "quiet",
      bad: st > 0 ? `${st} ${itself ? tr("stuck") : tr("not showing")}` : "",
      warn: waiting > 0 ? tr("{waiting} to approve", { waiting }) : "",
    };
  });
  mk("navi", tr("Plays music"), (a) => {
    const songs = stat(a, "songs");
    const n = stat(a, "playing") ?? 0;
    const scan = a.map((x) => scanning(x.scan)).find(Boolean);
    const trouble = a.flatMap((x) => x.issues).filter((x) => x.level === "warning" || x.level === "error").length;
    return {
      role: songs ? plural(songs, "song") : undefined,
      stat: n > 0 ? tr("{n} playing", { n }) : scan || (songs === 0 ? tr("no songs yet") : tr("idle")),
      tone: n > 0 ? "ok" : scan ? "info" : songs === 0 ? "warn" : "quiet",
      warn: trouble > 0 ? plural(trouble, "problem") : "",
    };
  });

  mk("abs", tr("Plays books"), (a) => {
    const books = stat(a, "books");
    const podcasts = stat(a, "podcasts") ?? 0;
    const n = stat(a, "playing") ?? 0;
    const scan = a.map((x) => scanning(x.scan)).find(Boolean);
    const trouble = a.flatMap((x) => x.issues).filter((x) => x.level === "warning" || x.level === "error").length;
    const empty = !books && !podcasts;
    return {
      role: books ? plural(books, "book") : podcasts > 0 ? plural(podcasts, "podcast") : undefined,
      stat: n > 0 ? tr("{n} listening", { n }) : scan || (empty ? tr("no books yet") : tr("idle")),
      tone: n > 0 ? "ok" : scan ? "info" : empty ? "warn" : "quiet",
      warn: trouble > 0 ? plural(trouble, "problem") : "",
    };
  });

  const albums = live.filter((r) => r.type === "music").length;
  const books = live.filter((r) => r.type === "book").length;
  const movies = live.filter((r) => r.type === "movie").length;
  const oldest = stuck.reduce<MediaRequestDTO | undefined>((o, r) => (!o || (r.since ?? "~") < (o.since ?? "~") ? r : o), undefined);
  const blockers = [...new Set(stuck.flatMap((r) => (r.blocked ? [nameIn(m.apps, r.blocked)] : [])))];
  const done = m.requests.filter((r) => r.stage === "available");
  // Seen arriving: one that was there at the first look has a single step and no known arrival.
  const week = done.filter((r) => r.steps.length > 1 && r.available_at && now - new Date(r.available_at).getTime() < 7 * 86400000).length;
  const tiles: Tile[] = [
    {
      label: tr("In flight"),
      value: live.length,
      sub: live.length ? [plural(movies, "movie"), tr("{live} TV", { live: live.length - movies - albums - books }), albums > 0 && plural(albums, "album"), books > 0 && plural(books, "book")].filter(Boolean).join(" · ") : tr("nothing on its way"),
      tone: live.length ? "info" : "quiet",
      show: "open",
    },
    {
      label: tr("Stuck"),
      value: stuck.length,
      sub: blockers.length ? tr("{value} down", { value: blockers.join(", ") }) : stuck.length ? tr("oldest {ago}", { ago: ago(oldest?.since, now) }) : tr("nothing stuck"),
      tone: stuck.length ? "bad" : "ok",
      show: "stuck",
    },
    { label: tr("Ready to watch"), value: done.length, sub: week > 0 ? tr("{week} arrived this week", { week }) : tr("of the latest requests"), tone: done.length ? "ok" : "quiet", show: "done" },
  ];
  if (processing !== undefined) tiles.push({ label: "FileFlows", value: processing, sub: tr("processing now"), tone: processing > 0 ? "info" : "quiet", node: "ff" });
  if (players.length > 0) tiles.push({ label: new Set(players.map((a) => a.kind)).size > 1 ? tr("Streaming") : serverName(players), value: playing, sub: players.length > 1 ? tr("playing now") : tr("streaming now"), tone: playing > 0 ? "ok" : "quiet", node: "plex" });
  const dots = liveDots(m.requests, plan.edges);
  const drawn = cables(plan);
  return { tiles, nodes, layout: plan, dots, cables: drawn, moving: cableDots(dots, drawn), tracks: tracks(plan), inFlight: live.length };
}

/** How each card looks while this request is traced. */
export function traceStates(r: MediaRequestDTO, on: ReadonlySet<NodeId> = ALL): Record<NodeId, Trace> {
  const route = routeOf(r).filter((id) => on.has(id));
  const k = route.indexOf(at(r, on));
  const out = {} as Record<NodeId, Trace>;
  // Still being asked for, at the media server's card: it hasn't been in the folder before it.
  const early = route[k] === "plex" && r.stage !== "adding" && r.stage !== "available";
  for (const id of ALL) {
    const i = route.indexOf(id);
    if (i < 0) out[id] = "off";
    else if (id === "seerr" && r.monitored) out[id] = "off"; // nobody asked: the arr found it
    else if (r.stage === "available" || (i < k && !early)) out[id] = "done";
    else if (i === k) out[id] = isStuck(r) ? "stuck" : r.stage === "declined" ? "todo" : "now";
    else out[id] = "todo";
  }
  // Being searched for: the indexers are being asked, without a result yet.
  if (r.stage === "searching" && on.has("prowlarr")) out.prowlarr = isStuck(r) ? "stuck" : "now";
  return out;
}

/** The lines a traced request travels: lane lines up to and including the stage it is at, plus the shared ones it uses. */
export function routeEdges(r: MediaRequestDTO, plan: Layout = FULL): Set<string> {
  const route = routeOf(r);
  const st = traceStates(r, plan.on);
  const reached = (id: NodeId) => st[id] === "done" || st[id] === "now" || st[id] === "stuck";
  const out = new Set<string>();
  for (const e of plan.edges) {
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
const SAYS: Record<string, (arr: string, server: string, client: string, indexer: string, asked: string) => Says> = {
  pending: (_, __, ___, ____, asked) => ({ app: asked, done: tr("Approved"), now: tr("Waiting for your approval"), next: "" }),
  declined: (_, __, ___, ____, asked) => ({ app: asked, done: tr("Declined"), now: tr("Declined"), next: "" }),
  sending: (a, _, __, ___, asked) => ({ app: `${asked} → ${a}`, done: tr("Sent to {link}", { link: a }), now: tr("Sending it to {link}", { link: a }), next: tr("Send it to {link}", { link: a }) }),
  unreleased: (a) => ({ app: a, done: tr("Released"), now: tr("Waiting for its release"), next: "" }),
  searching: (a, _, __, indexer) => ({ app: indexer ? `${a} → ${indexer}` : a, done: tr("Found a release"), now: tr("Searching the indexers"), next: tr("Search the indexers for a release") }),
  downloading: (_, __, client) => ({ app: client, done: tr("Downloaded"), now: tr("Downloading"), next: tr("Download it") }),
  importing: (a) => ({ app: a, done: tr("Put it in the library folder"), now: tr("Putting it in the library folder"), next: tr("Put it in the library folder") }),
  processing: () => ({ app: "FileFlows", done: tr("Processed and replaced the file"), now: tr("Processing the file"), next: tr("Process the file and replace it") }),
  adding: (_, server) => ({ app: server, done: tr("Found it in the folder"), now: tr("Scanning the folder for it"), next: tr("Find it in the folder") }),
  available: (_, server) => ({ app: server, done: tr("Ready to watch"), now: tr("Ready to watch"), next: tr("Ready to watch") }),
};

// A step's time; with its day unless it is the day of the step before.
const clock = (iso: string, before?: string) => {
  const d = new Date(iso);
  if (!Number.isFinite(d.getTime())) return "";
  const hm = clockTime(d, { hour: "2-digit", minute: "2-digit", hour12: false }, dateLocale);
  const same = before && new Date(before).toDateString() === d.toDateString();
  return same ? hm : `${d.toLocaleDateString(dateLocale, { month: "short", day: "numeric" })} ${hm}`;
};

/** The route as a timeline: what happened, what is happening, what comes next. apps names the app behind each step. */
export function traceSteps(r: MediaRequestDTO, apps: Pick<MediaAppDTO, "name" | "kind">[] = []): TraceStep[] {
  const kind = ARR[laneOf(r)];
  const own = OWN[laneOf(r)]; // music and books: no FileFlows, a player of their own
  const arr = r.manager ? nameIn(apps, r.manager) : KINDS[kind]!.name;
  const client = sentence(downloaderName(apps, r.steps.find((s) => s.stage === "downloading")?.app ?? (r.stage === "downloading" ? r.stage_app : undefined)));
  const indexer = apps.length === 0 || apps.some((a) => a.kind === "prowlarr") ? "Prowlarr" : "";
  const player = own && apps.find((a) => a.kind === KIND[own.node]);
  const asker = r.monitored ? undefined : apps.find((a) => a.name === r.app);
  const asked = asker ? appName(asker.name, asker.kind) : "Seerr";
  const itself = !!asker && isPlayer(asker.kind); // the media server took the request itself
  const whole = !!asker && asked === arr; // it was asked for in the app that does the rest too
  const byHand = !!r.waits || (itself && !apps.some((a) => a.kind === kind)); // no Radarr or Sonarr looks for it
  const server = player ? appName(player.name, player.kind) : sentence(serverName(apps, itself ? r.app : r.stage_app));
  const say = (stage: string): Says =>
    stage === "sending" && whole && r.waits ? { app: asked, done: tr("Approved"), now: tr("Approved, but nothing looks for it"), next: "" }
    : stage === "sending" && byHand ? { app: asked, done: tr("Added"), now: tr("Approved, waiting to be added"), next: tr("Wait until someone adds it") }
    : stage === "sending" && whole ? { app: asked, done: tr("Added to its library"), now: tr("Adding it to its library"), next: tr("Add it to its library") } : (SAYS[stage] ?? (() => ({ app: stage, done: stage, now: stage, next: stage })))(arr, server, client, indexer, asked);
  const out: TraceStep[] = [];
  let before: string | undefined;
  // How it began: asked for in Seerr, or found by the app. Not when the first stage seen says the same.
  if (r.requested_at && r.steps[0]?.stage !== "pending") {
    out.push({
      t: clock(r.requested_at),
      app: r.monitored ? arr : asked,
      text: r.monitored ? tr("Found by itself: nobody asked for it") : tr("Requested"),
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
    const said = r.blocked ? tr("{nameIn} is down, so it can't move", { nameIn: nameIn(apps, r.blocked) }) : why(r);
    const pct = r.stage === "downloading" && r.progress !== undefined ? ` · ${Math.round(r.progress * 100)}%` : "";
    out.push({ t: "now", app: base.app, text: base.now + pct + (said ? `. ${said}` : ""), state: isStuck(r) ? "stuck" : "now" });
  });
  if (inFlight(r)) {
    const k = ORDER.indexOf(r.stage);
    const skip: string[] = own || (apps.length > 0 && !apps.some((a) => a.kind === "fileflows")) ? ["processing"] : []; // not on its route
    if (own && !player) skip.push("adding", "available");
    if (byHand) skip.push("searching", "downloading", "importing", "processing");
    for (const stage of ORDER.slice(k < 0 ? ORDER.indexOf("searching") : k + 1)) {
      if (skip.includes(stage)) continue;
      const b = say(stage);
      out.push({ t: "next", app: b.app, text: own && stage === "available" ? tr("Ready to play") : b.next, state: "todo" });
    }
  }
  return out;
}

const SHORT: Record<string, string> = {
  pending: tr("Waiting for approval"),
  declined: tr("Declined"),
  sending: tr("On its way to Sonarr or Radarr"),
  unreleased: tr("Not released yet"),
  searching: tr("Being searched for"),
  downloading: tr("Downloading"),
  importing: tr("Being put in the library"),
  processing: tr("In FileFlows"),
  adding: tr("Being added to the media server"),
};

/** Where a request is, in a few words. */
export function traceStatus(r: MediaRequestDTO, now = Date.now()): { text: string; tone: Tone } {
  const since = ago(r.since, now);
  const during = since ? ` · ${since}` : "";
  if (r.stage === "available") return { text: tr("Ready to watch"), tone: "ok" };
  if (r.stage === "declined") return { text: tr("Declined"), tone: "quiet" };
  if (r.blocked) return { text: tr("Held up{during}", { during }), tone: "bad" };
  if (isStuck(r)) return { text: tr("Stuck{during}", { during }), tone: "bad" };
  if (r.held) return { text: tr("Held up{during}", { during }), tone: "warn" };
  const whole = r.manager === r.app; // it was asked for in the app that does the rest too (HolyArrs)
  if (r.waits) return { text: (whole ? tr("Not looked for") : tr("Waiting to be added")) + during, tone: "warn" };
  if (r.stage === "sending" && whole) return { text: tr("Being added to the library{during}", { during }), tone: "info" };
  return { text: (SHORT[r.stage] ?? r.stage) + during, tone: r.stage === "pending" ? "warn" : "info" };
}

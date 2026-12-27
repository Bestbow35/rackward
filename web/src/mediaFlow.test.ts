import { describe, expect, it } from "vitest";
import type { MediaAppDTO, MediaDTO, MediaRequestDTO } from "./api";
import type { FlowLibrary } from "./mediaFlow";
import { buildFlow, routeEdges, traceStates, traceSteps, traceStatus, why, at, cards, laneOf, LANE_NODES, STEPS } from "./mediaFlow";
import { ALL, ARR, FULL, LANES, layout, NODE, type Layout, type NodeId } from "./mediaLayout";
import { cables } from "./mediaCables";
import { tracks } from "./mediaTracks";
import { scanText } from "./mediaNames";

const NOW = Date.parse("2026-12-19T12:00:00Z");
const day = (d: number) => new Date(NOW - d * 86400000).toISOString();
const app = (kind: string, stats: [string, string, boolean?][] = [], extra: Partial<MediaAppDTO> = {}): MediaAppDTO => ({
  name: kind, kind, role: "manage", url: "", status: "up", health: "ok", issues: [], requests: 0, stuck: 0,
  stats: stats.map(([label, value, bad]) => ({ label, value, bad })), ...extra,
});
const req = (key: string, type: MediaRequestDTO["type"], stage: string, extra: Partial<MediaRequestDTO> = {}): MediaRequestDTO => ({
  key, app: "seerr", id: 1, type, title: key, stage, steps: [{ stage, at: day(1) }], since: day(1), ...extra,
});
const media = (apps: MediaAppDTO[], requests: MediaRequestDTO[]): MediaDTO => ({ apps, edges: [], requests, stages: [] });

describe("library scan", () => {
  const server = (scan: MediaAppDTO["scan"], playing = "0") => buildFlow(media([app("jellyfin", [["playing", playing]], { scan })], []), null, NOW).nodes.plex.stat;
  it("shows on the card while nothing plays", () => {
    expect(server({ running: true, percent: 34 })).toBe("scanning 34%");
    expect(server({ running: true })).toBe("scanning"); // Plex doesn't say how far
    expect(server({ running: true, percent: 34 }, "2")).toBe("2 streaming");
    expect(server({ running: false, ended_at: day(1), result: "ok" })).toBe("idle");
  });
  it("counts them when several scan", () => {
    const two = [app("emby", [], { scan: { running: true, percent: 87 } }), app("jellyfin", [], { scan: { running: true, percent: 66 } })];
    expect(buildFlow(media(two, []), null, NOW).nodes.plex.stat).toBe("2 scanning");
  });
  it("says how the last one ended", () => {
    expect(scanText({ running: false, ended_at: day(1), result: "failed" }, NOW)).toContain("failed");
    expect(scanText({ running: false, ended_at: day(1), result: "ok" }, NOW)).toContain("last scanned");
    expect(scanText({ running: false }, NOW)).toBe("");
  });
});

describe("buildFlow", () => {
  const apps = [
    app("seerr"),
    app("radarr", [["queue", "19"]]),
    app("sonarr", [["queue", "30"], ["queue problems", "30", true]]),
    app("prowlarr", [["indexers", "7"], ["indexers failing", "1", true]]),
    app("flaresolverr"),
    app("qbittorrent", [["downloading", "3"], ["stalled", "36", true]], { nas: { areas: [], within: [], used: 1024 ** 4, snapshots: 0 } }),
    app("fileflows", [["processing", "1"]]),
    app("plex", [["playing", "2"]]),
  ];
  const reqs = [
    req("a", "movie", "downloading"),
    req("b", "movie", "downloading", { stuck: true, since: day(11) }),
    req("c", "tv", "importing", { stuck: true, since: day(2) }),
    req("d", "tv", "available"),
    req("e", "movie", "pending"),
    req("f", "movie", "searching", { stuck: true, since: day(3) }),
    req("g", "tv", "importing", { held: true }),
    req("radarr/9", "movie", "downloading", { app: "radarr", monitored: true }),
  ];
  const v = buildFlow(media(apps, reqs), null, NOW);

  it("shows SABnzbd where qBittorrent is, alone or beside it", () => {
    const sab = app("sabnzbd", [["down", "2.0 MiB/s"], ["queue", "4"], ["downloading", "1"]]);
    const only = buildFlow(media([sab], []), null, NOW).nodes.qbit;
    expect([only.name, only.role, only.stat, only.missing]).toEqual(["SABnzbd", "1 downloading", "↓ 2.0 MiB/s", false]);
    const both = buildFlow(media([app("qbittorrent", [["down", "512 KiB/s"], ["downloading", "3"]]), sab], []), null, NOW).nodes.qbit;
    expect([both.name, both.role, both.stat]).toEqual(["Downloaders", "4 downloading", "↓ 2.5 MiB/s"]);
    const paused = buildFlow(media([app("sabnzbd", [["queue", "4"], ["downloading", "0"], ["state", "paused"]])], []), null, NOW).nodes.qbit;
    expect([paused.stat, paused.badge?.text]).toEqual(["4 in queue", "paused"]);
  });

  it("names the client that downloads a request", () => {
    const two = [app("qbittorrent"), app("sabnzbd")];
    const step = (r: Partial<MediaRequestDTO>, list = two) => traceSteps(req("x", "movie", "downloading", r), list).find((s) => /ownload/.test(s.text) && s.app !== "Radarr")?.app;
    expect(step({ stage_app: "sabnzbd", steps: [{ stage: "downloading", app: "sabnzbd", at: day(0) }] })).toBe("SABnzbd");
    expect(step({ stage: "searching", stage_app: "radarr", steps: [{ stage: "searching", app: "radarr", at: day(0) }] })).toBe("The download client");
  });

  it("counts what is on its way and what is stuck", () => {
    expect(v.tiles.map((t) => [t.label, t.value])).toEqual([["In flight", 7], ["Stuck", 3], ["Ready to watch", 1], ["FileFlows", 1], ["Plex", 2]]);
    expect(v.tiles[0]!.sub).toBe("5 movies · 2 TV");
    expect(v.tiles[1]!.sub).toBe("oldest 11 days");
  });
  it("counts what arrived this week only when it was seen arriving", () => {
    const steps = [{ stage: "adding", at: day(2) }, { stage: "available", at: day(1) }];
    const w = buildFlow(media(apps, [req("a", "movie", "available", { available_at: day(1), steps }), req("b", "tv", "available", { available_at: day(1) })]), null, NOW);
    expect(w.tiles[2]).toMatchObject({ value: 2, sub: "1 arrived this week" });
  });
  it("gives each card its live figure, and a badge for what needs a look", () => {
    expect(v.nodes.seerr.stat).toBe("6 open"); // not the one Radarr found by itself
    expect(v.nodes.radarr.stat).toBe("19 in queue");
    expect(v.nodes.radarr.badge?.text).toBe("1 stuck"); // the one it searches for, not the stuck download
    expect(v.nodes.sonarr.stat).toBe("30 queue errors");
    expect(v.nodes.sonarr.tone).toBe("bad");
    expect(v.nodes.prowlarr.stat).toBe("6 of 7 work");
    expect(v.nodes.prowlarr.role).toBe("+ FlareSolverr");
    expect(v.nodes.prowlarr.badge?.text).toBe("1 failing");
    expect(v.nodes.qbit.role).toBe("3 downloading");
    expect(v.nodes.qbit.badge?.text).toBe("36 stalled");
    expect(v.nodes.dl.stat).toBe("1.0 TiB");
    expect(v.nodes.dl.badge).toEqual({ text: "2 waiting", tone: "bad" });
    expect(v.nodes.plex.stat).toBe("2 streaming");
  });
  it("runs dots on the line each moving item is on, none for what waits, is held up or stuck", () => {
    expect(v.dots.map((d) => [d.id, d.ink, d.n])).toEqual([["qbit-dl/movies", "movies", 2]]);
    const ff = buildFlow(media(apps, [req("a", "tv", "processing")]), null, NOW).dots;
    expect(ff.map((d) => [d.id, d.ink])).toEqual([["tv-ff/tv", "ff"], ["ff-tv/tv", "ff"]]);
    const many = Array.from({ length: 9 }, (_, i) => req(`m${i}`, "movie", "searching"));
    expect(buildFlow(media(apps, many), null, NOW).dots[0]).toMatchObject({ id: "radarr-prowlarr/movies", n: 3 });
  });
  it("puts whichever media server there is on the last card", () => {
    const rest = apps.filter((a) => a.kind !== "plex");
    const jf = buildFlow(media([...rest, app("jellyfin", [["playing", "1"]])], []), null, NOW);
    expect(jf.nodes.plex).toMatchObject({ name: "Jellyfin", mark: "Jf", stat: "1 streaming", missing: false });
    expect(jf.tiles.at(-1)).toMatchObject({ label: "Jellyfin", value: 1 });
    const tofa = buildFlow(media([...rest, app("tofa", [["playing", "2"]])], []), null, NOW);
    expect(tofa.nodes.plex).toMatchObject({ name: "Tofa", mark: "Tf", stat: "2 streaming", missing: false });
    expect(tofa.tiles.at(-1)).toMatchObject({ label: "Tofa", value: 2 });
    const both = buildFlow(media([...apps, app("emby", [["playing", "3"]])], []), null, NOW);
    expect(both.nodes.plex.name).toBe("Plex and Emby");
    expect(buildFlow(media([...apps, app("emby"), app("jellyfin")], []), null, NOW).nodes.plex.name).toBe("Media servers");
    expect(both.tiles.at(-1)).toMatchObject({ label: "Streaming", value: 5 });
    expect(buildFlow(media(rest, []), null, NOW).nodes.plex).toMatchObject({ name: "Media server", missing: true });
  });
  it("names the media server in a request's steps", () => {
    const steps = traceSteps(req("a", "movie", "adding", { stage_app: "emby" }), [app("plex"), app("emby")]);
    expect(steps.at(-1)!.app).toBe("Emby");
  });
  it("counts a folder's titles once, though Plex and the app both list them", () => {
    const t = { titles: 10, with_file: 8, missing: 2, episodes: 0, size: 1 };
    const lib = { apps: [{ name: "radarr", kind: "radarr", movies: t }, { name: "plex", kind: "plex", movies: { ...t, titles: 9 } }], storage: {}, areas: [] } as unknown as FlowLibrary;
    expect(buildFlow(media(apps, []), lib, NOW).nodes.movies.role).toBe("9 movies");
    const noPlex = { ...lib!, apps: lib!.apps.slice(0, 1) };
    expect(buildFlow(media(apps, []), noPlex, NOW).nodes.movies.role).toBe("8 movies");
  });
  it("doesn't claim FileFlows is idle when its queue can't be read", () => {
    const w = buildFlow(media([app("fileflows")], []), null, NOW);
    expect(w.nodes.ff.stat).toBe("running");
    expect(w.tiles.some((t) => t.label === "FileFlows")).toBe(false);
  });
  it("shows an app that isn't set up as missing, and a down app as down", () => {
    const w = buildFlow(media([app("seerr"), app("radarr", [], { status: "down" })], []), null, NOW);
    expect(w.nodes.sonarr.missing).toBe(true);
    expect(w.nodes.radarr.down).toBe(true);
    expect(w.nodes.radarr.stat).toBe("down");
    expect(w.tiles[1]!.sub).toBe("nothing stuck");
  });
  it("names the app that holds things up", () => {
    const w = buildFlow(media([app("radarr", [], { status: "down" })], [req("a", "movie", "searching", { blocked: "radarr" })]), null, NOW);
    expect(w.tiles[1]).toMatchObject({ value: 1, sub: "Radarr down" });
  });
});

describe("trace", () => {
  it("marks the stages before the current one done and the current one stuck or now", () => {
    const st = traceStates(req("x", "movie", "downloading", { stuck: true }));
    expect(st.seerr).toBe("done");
    expect(st.radarr).toBe("done");
    expect(st.prowlarr).toBe("done");
    expect(st.qbit).toBe("stuck");
    expect(st.dl).toBe("todo");
    expect(st.sonarr).toBe("off");
    expect(st["tv"]).toBe("off");
    expect(traceStates(req("x", "tv", "processing")).ff).toBe("now");
    expect(traceStates(req("x", "tv", "available")).plex).toBe("done");
  });
  it("keeps what is searched for at its app, with the indexers being asked", () => {
    const st = traceStates(req("x", "movie", "searching", { stuck: true }));
    expect([st.radarr, st.prowlarr, st.qbit]).toEqual(["stuck", "stuck", "todo"]);
    expect(routeEdges(req("x", "movie", "searching")).has("radarr-prowlarr")).toBe(true);
  });
  it("lights the lines it travelled, FileFlows' way back only once it's through", () => {
    const a = routeEdges(req("x", "movie", "processing"));
    expect(a.has("seerr-radarr") && a.has("dl-radarr") && a.has("radarr-movies") && a.has("movies-ff")).toBe(true);
    expect(a.has("ff-movies") || a.has("movies-plex") || a.has("seerr-sonarr")).toBe(false);
    const b = routeEdges(req("x", "movie", "available"));
    expect(b.has("ff-movies") && b.has("movies-plex")).toBe(true);
  });
  it("lists what happened, what is happening and what comes next", () => {
    const r = req("x", "tv", "downloading", {
      stuck: true, progress: 0.4, requested_at: day(4), reason: "downloading for 3 days: stalled: nobody is sending it",
      steps: [{ stage: "searching", at: day(3) }, { stage: "downloading", at: day(3) }],
    });
    const steps = traceSteps(r);
    expect(steps.map((s) => s.state)).toEqual(["done", "done", "stuck", "todo", "todo", "todo", "todo"]);
    expect(steps.slice(0, 3).map((s) => s.text)).toEqual(["Requested", "Found a release", "Downloading · 40%. Stalled: nobody is sending it"]);
    expect(steps.at(-1)!.text).toBe("Ready to watch");
    expect(traceStatus(r, NOW).text).toBe("Stuck · 24 h");
  });
  it("names no indexer app that isn't set up", () => {
    const r = req("x", "movie", "searching");
    expect(traceSteps(r, [app("radarr")]).some((s) => /Prowlarr/.test(s.app))).toBe(false);
    expect(traceSteps(r, [app("radarr"), app("prowlarr")]).some((s) => /Prowlarr/.test(s.app))).toBe(true);
  });
  it("leaves FileFlows out of what comes next when it isn't set up", () => {
    const r = req("x", "movie", "importing");
    expect(traceSteps(r, [{ name: "radarr", kind: "radarr" }]).some((s) => s.app === "FileFlows")).toBe(false);
    expect(traceSteps(r, [{ name: "ff", kind: "fileflows" }]).some((s) => s.app === "FileFlows")).toBe(true);
  });
  it("says why, without repeating how long it has taken", () => {
    expect(why(req("x", "movie", "searching", { stuck: true, reason: "searching for 19 days" }))).toBe("");
    expect(why(req("x", "tv", "searching", { stuck: true, reason: "searching for 1 day", detail: "9 of 13 aired episodes downloaded" }))).toBe("9 of 13 aired episodes downloaded");
    expect(why(req("x", "tv", "importing", { stuck: true, reason: "import blocked: No files found" }))).toBe("No files found");
    expect(why(req("x", "tv", "processing", { stuck: true, reason: "FileFlows failed to process a.mkv" }))).toBe("FileFlows failed to process a.mkv");
  });
});

// An app Rackward has no reader for, in front of the one it sends requests to (decision 0134).
describe("a custom app", () => {
  const bot = (extra: Partial<MediaAppDTO> = {}) => app("custom", [], { name: "Discord bot", ...extra });
  const to = (seerr: string, from = "Discord bot") => [{ from, to: seerr, role: "requests", detail: "" }];
  const rest = ["seerr", "radarr", "sonarr", "plex"].map((k) => app(k));
  const see = (apps: MediaAppDTO[], edges = to("seerr"), reqs: MediaRequestDTO[] = []) => buildFlow({ ...media(apps, reqs), edges }, null, NOW);

  it("has a card in front of Seerr, with a line into it, in all three drawings", () => {
    const v = see([bot(), ...rest]);
    expect(v.nodes.ask).toMatchObject({ name: "Discord bot", mark: "DB", role: "Sends requests", stat: "up", tone: "ok", badge: undefined, missing: false });
    expect(v.layout.edges.some((e) => e.id === "ask-seerr")).toBe(true);
    expect(v.layout.pos.ask!.x).toBeLessThan(v.layout.pos.seerr!.x);
    // Above Seerr in the other two, and joined to it: they are no wider than without it.
    const bare = see(rest);
    expect([v.cables.w, v.tracks.w]).toEqual([bare.cables.w, bare.tracks.w]);
    for (const [cards, link] of [[v.cables.boxes, v.cables.link], [v.tracks.stops, v.tracks.link]] as const) {
      const [a, s] = ["ask", "seerr"].map((id) => cards.find((c) => c.id === id)!);
      expect([a!.y + a!.h, s!.y]).toEqual([link!.y, link!.y + link!.h]);
      expect(link!.h).toBeGreaterThan(20);
    }
  });
  it("has no card without one", () => {
    expect(see(rest).layout.on.has("ask")).toBe(false);
  });
  it("says so when it isn't connected, and claims no line then", () => {
    const v = see([bot(), ...rest], []);
    expect(v.nodes.ask.badge?.text).toBe("not connected");
    expect(v.layout.edges.some((e) => e.from === "ask")).toBe(false);
    expect([v.cables.link, v.tracks.link]).toEqual([undefined, undefined]);
  });
  it("doesn't claim to know that it is up", () => {
    expect(see([bot({ unchecked: true }), ...rest]).nodes.ask).toMatchObject({ stat: "not checked", tone: "quiet" });
    expect(see([bot({ status: "down", health: "down" }), ...rest]).nodes.ask).toMatchObject({ stat: "down", down: true });
  });
  it("isn't on a request's route: nothing says which came through it", () => {
    const r = req("a", "movie", "pending");
    const v = see([bot(), ...rest], undefined, [r]);
    expect(at(r, v.layout.on)).toBe("seerr");
    expect(traceStates(r, v.layout.on).ask).toBe("off");
    expect(routeEdges(req("b", "movie", "available"), v.layout).has("ask-seerr")).toBe(false);
  });
  it("shares a card with a second one", () => {
    const v = see([bot(), bot({ name: "Shortcut" }), ...rest]);
    expect(v.nodes.ask.name).toBe("Custom apps");
    expect(v.nodes.ask.title).toContain("Discord bot, Shortcut");
  });
  it("has a line to Seerr also before there is a Radarr or Sonarr", () => {
    const v = see([bot(), app("seerr")]);
    expect([!!v.cables.link, !!v.tracks.link, v.layout.edges.length]).toEqual([true, true, 1]);
  });
  it("gives a Tofa that is alone its request card", () => {
    const v = see([bot(), app("tofa", [], { takes_requests: true })], to("tofa"));
    expect(v.layout.on.has("seerr")).toBe(true);
    expect(v.nodes.seerr.name).toBe("Tofa");
    expect(v.layout.edges.map((e) => e.id)).toContain("ask-seerr");
  });
});

// A media server that takes requests itself (decision 0127).
describe("requests made in Tofa", () => {
  const tofa = (extra: Partial<MediaAppDTO> = {}) => app("tofa", [["playing", "1"], ["requests", "3"], ["waiting for approval", "2"]], { takes_requests: true, ...extra });
  const t = { titles: 5 };
  const lib = { apps: [{ name: "tofa", kind: "tofa", movies: t, shows: t }], storage: {}, areas: [] } as unknown as FlowLibrary;
  const mine = (stage: string, extra: Partial<MediaRequestDTO> = {}) => req("x", "movie", stage, { app: "tofa", stage_app: "tofa", ...extra });
  const on = (apps: MediaAppDTO[], l: FlowLibrary = lib) => [...cards({ apps, requests: [] }, l)].sort();

  it("is on both ends of the route when a Radarr or Sonarr is between them", () => {
    const v = buildFlow(media([tofa(), app("radarr")], [mine("pending")]), lib, NOW);
    expect(v.nodes.seerr).toMatchObject({ name: "Tofa", mark: "Tf", role: "Requests", stat: "1 open", badge: { text: "2 to approve", tone: "warn" } });
    expect(v.nodes.plex).toMatchObject({ name: "Tofa", stat: "1 streaming", badge: undefined });
    expect(v.layout.edges.some((e) => e.id === "seerr-radarr")).toBe(true);
    expect(on([tofa(), app("radarr")])).toEqual(["movies", "plex", "radarr", "seerr", "tv"]);
  });
  it("is one card when alone, or when it takes no requests", () => {
    expect(on([tofa()])).toEqual(["movies", "plex", "tv"]);
    expect(on([tofa()], null)).toEqual(["plex"]);
    expect(on([tofa({ takes_requests: false }), app("radarr")])).toEqual(["movies", "plex", "radarr", "tv"]);
  });
  it("leaves no card without a line, but a lone one", () => {
    const more = ["radarr", "sonarr", "prowlarr", "qbittorrent"];
    for (let i = 0; i < 2 ** more.length; i++) for (const l of [lib, null]) {
      const kinds = more.filter((_, k) => (i >> k) & 1);
      const plan = buildFlow(media([tofa(), ...kinds.map((k) => app(k))], []), l, NOW).layout;
      if (plan.on.size > 1 && plan.on.has("seerr")) expect([kinds, plan.edges.some((e) => e.from === "seerr")]).toEqual([kinds, true]);
    }
  });
  it("holds its requests at its one card, and says so there", () => {
    const v = buildFlow(media([tofa()], [mine("pending"), mine("sending", { waits: true })]), lib, NOW);
    expect(at(mine("pending"), v.layout.on)).toBe("plex");
    expect(at(mine("sending", { waits: true }), v.layout.on)).toBe("plex");
    expect(v.nodes.plex.badge).toEqual({ text: "2 to approve", tone: "warn" });
    const st = traceStates(mine("pending"), v.layout.on);
    expect([st.movies, st.plex]).toEqual(["todo", "now"]);
    expect(routeEdges(mine("pending"), v.layout).size).toBe(0);
  });
  it("shares the first card with a Seerr", () => {
    const v = buildFlow({ ...media([app("seerr", [["waiting for approval", "1"]]), tofa(), app("radarr"), app("sonarr")], []), edges: [{ from: "seerr", to: "sonarr", role: "server", detail: "" }] }, lib, NOW);
    expect(v.nodes.seerr).toMatchObject({ name: "Requests", mark: "Se", role: "Seerr and Tofa", badge: { text: "3 to approve" } });
    expect(v.layout.edges.some((e) => e.id === "seerr-radarr")).toBe(true); // Tofa may use it, and doesn't say
  });
  it("doesn't show one that has to be added by hand as being on its way", () => {
    const r = mine("sending", { waits: true, detail: "it is in Tofa's list: no Radarr has it" });
    const v = buildFlow(media([tofa(), app("radarr")], [r]), lib, NOW);
    expect(at(r, v.layout.on)).toBe("seerr");
    expect(v.dots).toEqual([]);
    expect(traceStatus(r, NOW).text).toBe("Waiting to be added · 24 h");
    const steps = traceSteps(r, [tofa(), app("radarr")]);
    expect(steps.map((s) => [s.app, s.text])).toEqual([
      ["Tofa", "Approved, waiting to be added. It is in Tofa's list: no Radarr has it"],
      ["Tofa", "Find it in the folder"],
      ["Tofa", "Ready to watch"],
    ]);
  });
  it("names Tofa where it would name Seerr, and only it as the server", () => {
    const r = mine("searching", { requested_at: day(2), steps: [{ stage: "sending", at: day(2) }, { stage: "searching", at: day(1) }] });
    const steps = traceSteps(r, [tofa(), app("plex"), app("radarr")]);
    expect(steps.map((s) => s.app)).toEqual(["Tofa", "Tofa → Radarr", "Radarr", "The download client", "Radarr", "Tofa", "Tofa"]);
  });
});

describe("layout", () => {
  // Every mix of apps that can be set up, with the folders that go with it.
  const APPS: NodeId[] = ["ask", "seerr", "radarr", "sonarr", "prowlarr", "qbit", "ff", "subs", "plex", "lidarr", "navi", "chaptarr", "abs"];
  const KINDS_OF: Record<string, string> = { ask: "custom", seerr: "seerr", radarr: "radarr", sonarr: "sonarr", prowlarr: "prowlarr", qbit: "sabnzbd", ff: "fileflows", subs: "bazarr", plex: "emby", lidarr: "lidarr", navi: "navidrome", chaptarr: "chaptarr", abs: "audiobookshelf" };
  const t = { titles: 5 };
  const library = { apps: [{ name: "emby", kind: "emby", movies: t, shows: t }], storage: {}, areas: [] } as unknown as FlowLibrary;
  const mixes = Array.from({ length: 2 ** APPS.length - 1 }, (_, i) => APPS.filter((_, k) => ((i + 1) >> k) & 1));
  const plans = mixes.flatMap((ids) => [null, library].map((lib) => ({ name: ids.join("+") + (lib ? " (library)" : " (new Lidarr)"), ids, plan: layout(cards({ apps: ids.map((id) => app(KINDS_OF[id]!)), requests: [] }, lib), lib ? { scan: "Jellyfin scans", puts: ids.includes("qbit") ? "copies or moves" : "adds" } : { scan: "they scan", lacks: { music: { indexers: ids.length % 2 === 0, client: ids.length % 3 === 0, folder: true }, books: { client: ids.length % 5 === 0 }, tv: { folder: ids.length % 2 === 0 } } }) })));
  type Box = { x: number; y: number; w: number; h: number };
  const hit = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
  const boxes = (p: Layout) => Object.entries(p.pos).map(([id, c]) => ({ id, ...c, ...NODE }));
  const segments = (p: Layout) => p.edges.flatMap((e) => e.pts.slice(1).map((b, i) => {
    const a = e.pts[i]!;
    return { id: e.id, from: e.from, to: e.to, x: Math.min(a[0], b[0]), y: Math.min(a[1], b[1]), w: Math.abs(a[0] - b[0]), h: Math.abs(a[1] - b[1]) };
  }));

  // For what is checked for every pair of cards in every mix: expect() is slow, and called only for what is wrong.
  const holds = (ok: boolean, ...what: unknown[]) => {
    if (!ok) expect([...what, ok]).toEqual([...what, true]);
  };

  it("has a card for each app set up, and none for the others", () => {
    for (const { name, ids, plan } of plans) expect([name, APPS.filter((id) => plan.pos[id])]).toEqual([name, ids]);
  });
  it("draws what is set up without a download client, Prowlarr or FileFlows", () => {
    const plan = layout(cards({ apps: ["seerr", "radarr", "sonarr", "emby", "plex"].map((k) => app(k)), requests: [] }, null));
    expect(Object.keys(plan.pos).sort()).toEqual(["movies", "plex", "radarr", "seerr", "sonarr", "tv"]);
    expect(plan.edges.map((e) => e.id).sort()).toEqual(["movies-plex", "radarr-movies", "seerr-radarr", "seerr-sonarr", "sonarr-tv", "tv-plex"]);
  });
  it("has Bazarr put subtitles in the folders, and says what is missing", () => {
    const bz = app("bazarr", [["movies missing subtitles", "3"], ["episodes missing subtitles", "17"]], { issues: [{ level: "warning", message: "x" }, { level: "info", message: "y" }] });
    const w = buildFlow(media([app("radarr"), app("sonarr"), bz, app("plex")], []), null, NOW);
    expect(w.nodes.subs).toMatchObject({ name: "Bazarr", stat: "20 missing", badge: { text: "1 problem" } });
    const says = (...stats: [string, string][]) => buildFlow(media([app("bazarr", stats)], []), null, NOW).nodes.subs.stat;
    expect([says(["movies missing subtitles", "0"], ["providers", "2"]), says(["movies missing subtitles", "0"], ["providers", "0"]), says(["providers", "0"])]).toEqual(["none missing", "no providers", "no counts yet"]);
    expect(w.layout.edges.filter((e) => e.from === "subs").map((e) => e.to)).toEqual(["movies", "tv"]);
    expect(traceStates(req("x", "movie", "available"), w.layout.on).subs).toBe("off"); // not on a request's way
  });
  it("has the app fetch from Downloads and put its own copy in its folder", () => {
    const edges = (...kinds: string[]) => buildFlow(media(kinds.map((k) => app(k)), []), null, NOW).layout.edges;
    const line = (es: typeof FULL.edges, id: string) => es.find((e) => e.id === id)?.label;
    const torrent = edges("radarr", "qbittorrent");
    expect([line(torrent, "qbit-dl"), line(torrent, "dl-radarr"), line(torrent, "radarr-movies")]).toEqual(["saves", "Radarr grabs", "copies"]);
    expect(line(edges("radarr", "sabnzbd"), "radarr-movies")).toBe("moves"); // nothing is left in Downloads
    expect(line(edges("radarr"), "radarr-movies")).toBe("adds");
  });
  // The mixes are many: what is wrong is gathered, and has to be nothing.
  const none = (look: (plan: Layout, say: (...what: string[]) => void) => void) => {
    const wrong: string[] = [];
    for (const { name, plan } of plans) look(plan, (...what) => void wrong.push([name, ...what].join(" | ")));
    expect(wrong.slice(0, 20)).toEqual([]);
  };
  it("crosses no line with another", () => {
    const cuts = (v: Box, h: Box) => v.w === 0 && h.h === 0 && h.x < v.x && v.x < h.x + h.w && v.y < h.y && h.y < v.y + v.h;
    none((plan, say) => {
      const all = segments(plan);
      // The one exception is a third and a fourth lane: their lines go straight through the lane next to them, over the lines along it.
      const order = [...plan.lanes].sort((a, b) => a.y - b.y).map((l) => ARR[l.id]);
      const pairs = order.length === 4 ? [[0, 1], [3, 2]] : order.length === 3 ? [[2, 1]] : [];
      const through = (v: string, h: string) => pairs.some(([o, i]) => [`${order[o!]}-prowlarr`, `${order[o!]}-qbit`, `dl-${order[o!]}`].includes(v) && (h.startsWith(order[i!] + "-") || h === "dl-" + order[i!]));
      for (const a of all) for (const b of all) if (cuts(a, b) && !through(a.id, b.id)) say(a.id, b.id);
    });
  });
  it("keeps everything on the canvas, cards apart", () => {
    none((plan, say) => {
      const b = boxes(plan);
      for (const c of [...b, ...plan.lanes]) if (c.x < 0 || c.y < 0 || c.x + c.w > plan.w || c.y + c.h > plan.h) say(c.id);
      for (const c of b) for (const d of b) if (c.id < d.id && hit(c, d)) say(c.id, d.id);
    });
  });
  it("joins cards edge to edge, and no line runs over another card", () => {
    const near = (p: Layout, id: NodeId, [x, y]: [number, number]) => {
      const c = p.pos[id]!;
      const inside = x > c.x && x < c.x + NODE.w && y > c.y && y < c.y + NODE.h;
      return !inside && x >= c.x - 2 && x <= c.x + NODE.w + 2 && y >= c.y - 2 && y <= c.y + NODE.h + 2;
    };
    none((plan, say) => {
      for (const e of plan.edges) if (!near(plan, e.from, e.pts[0]!) || !near(plan, e.to, e.pts.at(-1)!)) say(e.id);
      for (const x of segments(plan)) for (const c of boxes(plan)) if (hit(x, c)) say(x.id, c.id);
    });
  });
  it("never lays one line over another", () => {
    none((plan, say) => {
      const all = segments(plan);
      for (const a of all) for (const b of all) if (a.id < b.id) {
        const along = (a.w === 0 && b.w === 0 && a.x === b.x && Math.min(a.y + a.h, b.y + b.h) > Math.max(a.y, b.y)) || (a.h === 0 && b.h === 0 && a.y === b.y && Math.min(a.x + a.w, b.x + b.w) > Math.max(a.x, b.x));
        if (along) say(a.id, b.id);
      }
    });
  });
  it("keeps the lanes' titles and the labels clear of lines, cards and each other", () => {
    none((plan, say) => {
      const width = (x: string) => x.length * 7;
      const texts = [
        ...plan.edges.filter((e) => e.label).map((e) => {
          const w = width(e.label);
          const x = e.at.align === "right" ? e.at.x + e.at.w - w : e.at.align === "center" ? e.at.x + (e.at.w - w) / 2 : e.at.x;
          return { id: e.label, x, y: e.at.y + 1, w, h: 14 };
        }),
        ...plan.lanes.map((l) => ({ id: "title " + l.id, x: l.title.x - 44, y: l.title.y - 8, w: 88, h: 16 })),
      ];
      texts.forEach((a, k) => {
        for (const o of [...boxes(plan), ...segments(plan), ...texts.slice(k + 1)]) if (hit(a, o)) say(a.id, o.id);
      });
    });
  });
  it("puts a request on a card there is, and its dot on a line there is", () => {
    const stages = ["pending", "declined", "sending", "unreleased", "searching", "downloading", "importing", "processing", "adding", "available"];
    for (const { name, plan } of plans) for (const s of stages) for (const type of ["movie", "tv", "music", "book"] as const) {
      const r = req("x", type, s);
      if (LANE_NODES[laneOf(r)].some((id) => plan.on.has(id))) holds(plan.on.has(at(r, plan.on)), name, s, type);
    }
    const w = buildFlow(media([app("radarr"), app("plex")], [req("a", "movie", "downloading")]), null, NOW);
    expect(w.dots.map((d) => d.id)).toEqual(["radarr-movies/movies"]);
    expect(at(req("a", "movie", "downloading", { stuck: true }), w.layout.on)).toBe("radarr");
  });
  it("lights only lines there are", () => {
    for (const { name, plan } of plans) for (const id of routeEdges(req("x", "tv", "available"), plan)) expect([name, plan.edges.some((e) => e.id === id)]).toEqual([name, true]);
  });
  it("has every card once in the steps for a narrow screen", () => {
    expect(STEPS.flatMap((s) => s.nodes).sort()).toEqual([...ALL].sort());
    expect(Object.keys(FULL.pos).length).toBe(ALL.size);
    for (const l of LANES) expect(LANE_NODES[l]).toContain(ARR[l]);
  });
  // The cables (decision 0102) are drawn from the same lines.
  const drawn = plans.map((x) => ({ ...x, c: cables(x.plan) }));
  it("draws a card for each one there is, on the canvas and apart", () => {
    for (const { name, plan, c } of drawn) {
      expect([name, c.boxes.map((b) => b.id).sort()]).toEqual([name, [...plan.on].sort()]);
      for (const b of c.boxes) holds(b.x >= 0 && b.y >= 0 && b.x + b.w <= c.w && b.y + b.h <= c.h, name, b.id);
      for (const a of c.boxes) for (const b of c.boxes) if (a.id < b.id) holds(!hit(a, b), name, a.id, b.id);
    }
  });
  it("draws every line of a kind as a stretch of its cable, and claims none there isn't", () => {
    for (const { name, plan, c } of drawn) {
      const drawnIds = new Set(c.parts.flatMap((p) => p.edges));
      for (const e of plan.edges) if (e.id !== "qbit-dl" && e.id !== "ask-seerr") holds(drawnIds.has(e.id), name, e.id);
      holds(!!c.link === plan.edges.some((e) => e.id === "ask-seerr"), name, "ask-seerr");
      for (const id of drawnIds) holds(plan.edges.some((e) => e.id === id), name, id);
    }
  });
  it("lays the tracks out with a card for each one there is, on the canvas and apart", () => {
    for (const { name, plan } of plans) {
      const t = tracks(plan);
      expect([name, t.stops.map((b) => b.id).sort()]).toEqual([name, [...plan.on].sort()]);
      for (const b of t.stops) holds(b.x >= 0 && b.y >= 0 && b.x + b.w <= t.w && b.y + b.h <= t.h, name, b.id);
      for (const a of t.stops) for (const b of t.stops) if (a.id < b.id) holds(!hit(a, b), name, a.id, b.id);
      // Each kind's track runs through its own cards only: none of another kind's single cards is in its way.
      for (const l of t.rows) for (const b of t.stops) if (!b.tall && !b.lanes.includes(l) && b.x < t.to[l] && b.x + b.w > t.from[l]) holds(b.y > t.y[l] || b.y + b.h < t.y[l], name, l, b.id);
    }
  });
  it("runs a dot on the stretch its line is, but none between the shared cards", () => {
    const apps = ["seerr", "radarr", "sonarr", "lidarr", "prowlarr", "qbittorrent", "fileflows", "plex", "navidrome"].map((k) => app(k));
    const w = buildFlow(media(apps, [req("a", "movie", "sending"), req("b", "tv", "searching"), req("c", "music", "importing"), req("d", "tv", "processing"), req("e", "movie", "downloading")]), null, NOW);
    expect(w.moving.map((m) => [m.id, m.both])).toEqual([["seerr-radarr/movies", false], ["sonarr-prowlarr/tv", true], ["dl-music/music", false], ["tv-ff/tv", false]]);
  });
  it("shows FlareSolverr without Prowlarr as itself", () => {
    const w = buildFlow(media([app("radarr"), app("flaresolverr")], []), null, NOW);
    expect(w.nodes.prowlarr).toMatchObject({ name: "FlareSolverr", missing: false });
    expect(w.layout.edges.some((e) => e.to === "prowlarr")).toBe(false);
  });
});

describe("monitored downloads", () => {
  const m = req("radarr/5", "movie", "downloading", { app: "radarr", monitored: true, requested_at: day(2), steps: [{ stage: "downloading", at: day(2) }] });
  it("starts at the arr, not at Seerr", () => {
    const st = traceStates(m);
    expect(st["seerr"]).toBe("off");
    expect(st["radarr"]).toBe("done");
    expect(st["qbit"]).toBe("now");
    expect(routeEdges(m).has("seerr-radarr")).toBe(false);
    const steps = traceSteps(m);
    expect(steps[0]!.text).toBe("Found by itself: nobody asked for it");
    expect(steps[1]!.state).toBe("now");
  });
});

describe("music", () => {
  const ids = (...kinds: string[]) => buildFlow(media(kinds.map((k) => app(k, [], k === "plex" ? { music: true } : {})), []), null, NOW).layout;
  const lines = (l: Layout) => l.edges.filter((e) => e.ink === "music" || e.from === "music").map((e) => e.id).sort();
  it("has lines of its own, also as the third lane", () => {
    const own = ["dl-lidarr", "lidarr-music", "lidarr-prowlarr", "lidarr-qbit", "music-navi", "music-plex"];
    expect(lines(ids("lidarr", "prowlarr", "sabnzbd", "navidrome", "plex"))).toEqual(own);
    expect(lines(ids("sonarr", "lidarr", "prowlarr", "sabnzbd", "navidrome", "plex"))).toEqual(own);
    const third = ids("radarr", "sonarr", "lidarr", "prowlarr", "sabnzbd", "navidrome", "plex");
    expect(lines(third)).toEqual(own);
    expect(third.lanes.at(-1)!.id).toBe("music");
  });
  it("draws no line from a new Lidarr to what it says it has none of", () => {
    const issues = [
      { level: "error", message: "No indexers available with RSS sync enabled, Lidarr will not grab new releases automatically" },
      { level: "warning", message: "No indexers available with Automatic Search enabled, Lidarr will not provide any automatic search results" },
      { level: "warning", message: "No download client is available" },
    ] as MediaAppDTO["issues"];
    const w = buildFlow(media([app("radarr"), app("sonarr"), app("prowlarr"), app("sabnzbd"), app("lidarr", [], { issues })], []), null, NOW);
    expect(w.layout.edges.find((e) => e.id === "lidarr-music")!.label).toBe("not connected to the download client yet");
    expect(w.cables.parts.filter((p) => p.off).map((p) => [p.id, p.off])).toEqual([["lidarr-music/music", "not connected to the download client yet"]]);
    expect(lines(w.layout)).toEqual(["lidarr-music"]);
    expect(w.nodes.lidarr).toMatchObject({ stat: "idle", badge: { text: "1 problem", tone: "warn" } });
  });
  it("claims no connection the apps say isn't there", () => {
    const edge = (from: string, to: string) => ({ from, to, role: "", detail: "" });
    const m = media([app("seerr"), app("radarr"), app("sonarr"), app("lidarr", [], { no_root: true }), app("prowlarr"), app("qbittorrent"), app("plex")], []);
    m.edges = [edge("seerr", "radarr"), edge("radarr", "prowlarr"), edge("prowlarr", "lidarr"), edge("radarr", "qbittorrent")];
    const lib = { apps: [], storage: {}, areas: [], sections: [{ app: "plex", type: "movie" }] } as unknown as FlowLibrary;
    const e = buildFlow(m, lib, NOW).layout.edges;
    const has = (id: string) => e.some((x) => x.id === id);
    expect([has("seerr-radarr"), has("seerr-sonarr")]).toEqual([true, false]); // Seerr only sends to Radarr
    expect([has("radarr-prowlarr"), has("sonarr-prowlarr"), has("lidarr-prowlarr")]).toEqual([true, false, true]);
    expect([has("movies-plex"), has("tv-plex")]).toEqual([true, false]); // Plex has no TV library
    expect(has("sonarr-qbit")).toBe(true); // not worked out, and Sonarr doesn't say it has none
    expect(e.find((x) => x.id === "lidarr-music")).toMatchObject({ label: "no folder yet", off: true });
    expect(e.find((x) => x.id === "movies-plex")!.label).toBe("Plex scans");
  });
  it("says copies or moves by the client each app uses, where that is known", () => {
    const m = media([app("radarr"), app("sonarr"), app("qbittorrent"), app("sabnzbd")], []);
    m.edges = [{ from: "radarr", to: "qbittorrent", role: "download", detail: "" }];
    const e = buildFlow(m, null, NOW).layout.edges;
    expect(["radarr-movies", "sonarr-tv"].map((id) => e.find((x) => x.id === id)!.label)).toEqual(["copies", "copies or moves"]);
  });
  it("has an arrow at both ends of a search, and only there", () => {
    const both = ids("radarr", "sonarr", "lidarr", "prowlarr", "sabnzbd").edges.filter((e) => e.both).map((e) => e.id);
    expect(both).toEqual(["radarr-prowlarr", "sonarr-prowlarr", "lidarr-prowlarr"]);
  });
  it("draws no line to a media server without a music library", () => {
    const w = buildFlow(media([app("lidarr"), app("plex")], []), null, NOW);
    expect(w.layout.edges.some((e) => e.id === "music-plex")).toBe(false);
  });
  it("follows an album, and ends where it is played", () => {
    const r = req("lidarr/4", "music", "importing", { app: "lidarr", manager: "lidarr", monitored: true });
    const w = buildFlow(media([app("lidarr"), app("sabnzbd"), app("navidrome", [["songs", "1200"], ["playing", "0"]])], [r]), null, NOW);
    expect(w.tiles[0]).toMatchObject({ value: 1, sub: "0 movies · 0 TV · 1 album" });
    expect(w.dots.map((d) => d.id)).toEqual(["dl-lidarr/music", "lidarr-music/music"]);
    expect(w.nodes.navi).toMatchObject({ name: "Navidrome", role: "1,200 songs", stat: "idle" });
    expect(traceStates(r, w.layout.on)).toMatchObject({ lidarr: "done", dl: "now", music: "todo", navi: "todo", radarr: "off" });
    expect(traceSteps(r, [app("lidarr"), app("navidrome")]).slice(-2).map((s) => [s.app, s.text])).toEqual([["Navidrome", "Find it in the folder"], ["Navidrome", "Ready to play"]]);
    expect(traceSteps(r, [app("lidarr")]).at(-1)!.state).toBe("now"); // nobody says when it can be played
  });
});

describe("books", () => {
  const plan = (...kinds: string[]) => buildFlow(media(kinds.map((k) => app(k)), []), null, NOW).layout;
  const lines = (l: Layout) => l.edges.filter((e) => e.ink === "books").map((e) => e.id).sort();
  const own = ["books-abs", "chaptarr-books", "chaptarr-prowlarr", "chaptarr-qbit", "dl-chaptarr"];
  it("has lines of its own, as any lane", () => {
    const rest = ["prowlarr", "sabnzbd", "chaptarr", "audiobookshelf", "plex", "fileflows", "bazarr"];
    for (const more of [[], ["sonarr"], ["radarr", "sonarr"], ["radarr", "sonarr", "lidarr"]]) expect(lines(plan(...more, ...rest))).toEqual(own);
  });
  it("is above Movies as the fourth lane, and Music stays below TV", () => {
    const l = plan("radarr", "sonarr", "lidarr", "chaptarr");
    expect([...l.lanes].sort((a, b) => a.y - b.y).map((x) => x.id)).toEqual(["books", "movies", "tv", "music"]);
  });
  it("is a folder and its player when nothing looks for books", () => {
    const l = plan("radarr", "sonarr", "audiobookshelf");
    expect(lines(l)).toEqual(["books-abs"]);
    expect(l.pos.chaptarr).toBeUndefined();
  });
  it("says what Audiobookshelf holds and does", () => {
    const abs = (...stats: [string, string][]) => buildFlow(media([app("audiobookshelf", stats)], []), null, NOW).nodes.abs;
    expect(abs(["books", "1200"], ["podcasts", "4"], ["playing", "2"])).toMatchObject({ name: "Audiobookshelf", role: "1,200 books", stat: "2 listening" });
    expect(abs(["podcasts", "4"])).toMatchObject({ role: "4 podcasts", stat: "idle" });
    expect(abs(["books", "0"]).stat).toBe("no books yet");
  });
  it("counts Audiobookshelf's books on the folder, else those Chaptarr has", () => {
    const n = { titles: 3, with_file: 2, missing: 1, episodes: 9, wanted: 12, size: 1 };
    const role = (...apps: object[]) => buildFlow(media([app("chaptarr")], []), { apps, storage: {}, areas: [] } as unknown as FlowLibrary, NOW).nodes.books.role;
    const ch = { name: "chaptarr", kind: "chaptarr", books: n };
    expect(role(ch)).toBe("9 books");
    expect(role(ch, { name: "abs", kind: "audiobookshelf", books: { ...n, titles: 7 } })).toBe("7 books");
  });
  it("follows a book, and ends where it is played", () => {
    const r = req("chaptarr/4", "book", "importing", { app: "chaptarr", manager: "chaptarr", monitored: true });
    const w = buildFlow(media([app("chaptarr"), app("sabnzbd"), app("audiobookshelf")], [r]), null, NOW);
    expect(w.tiles[0]).toMatchObject({ value: 1, sub: "0 movies · 0 TV · 1 book" });
    expect(w.dots.map((d) => d.id)).toEqual(["dl-chaptarr/books", "chaptarr-books/books"]);
    expect(traceSteps(r, [app("chaptarr"), app("audiobookshelf")]).slice(-2).map((s) => [s.app, s.text])).toEqual([["Audiobookshelf", "Find it in the folder"], ["Audiobookshelf", "Ready to play"]]);
  });
});

// One app that is asked, finds, and keeps the library (decision 0145).
describe("HolyArrs", () => {
  const holy = (extra: Partial<MediaAppDTO> = {}) =>
    app("holyarrs", [["requests", "12"], ["waiting for approval", "2"], ["movies in queue", "1"], ["shows in queue", "3"], ["shows needing a decision", "1"]], { takes_requests: true, ...extra });
  const mine = (type: MediaRequestDTO["type"], stage: string, extra: Partial<MediaRequestDTO> = {}) => req("x", type, stage, { app: "holyarrs", manager: "holyarrs", stage_app: "holyarrs", ...extra });
  const rest = [app("prowlarr", [["indexers", "3"]]), app("sabnzbd"), app("jellyfin")];
  const edges = ["prowlarr", "sabnzbd", "jellyfin"].map((to) => ({ from: "holyarrs", to, role: "x", detail: "" }));
  const see = (apps: MediaAppDTO[], reqs: MediaRequestDTO[] = [], e = edges) => buildFlow({ ...media(apps, reqs), edges: e }, null, NOW);

  it("stands where people ask and where movies and shows are found", () => {
    const v = see([holy(), ...rest], [mine("movie", "pending")]);
    expect([...v.layout.on].sort()).toEqual(["dl", "movies", "plex", "prowlarr", "qbit", "radarr", "seerr", "sonarr", "tv"]);
    expect(v.nodes.seerr).toMatchObject({ name: "HolyArrs", mark: "HA", role: "Requests", stat: "1 open", badge: { text: "2 to approve", tone: "warn" } });
    expect(v.nodes.radarr).toMatchObject({ name: "HolyArrs", mark: "HA", role: "Finds movies", stat: "1 in queue", badge: undefined });
    expect(v.nodes.sonarr).toMatchObject({ name: "HolyArrs", role: "Finds TV", stat: "3 in queue", badge: { text: "1 to decide", tone: "warn" } });
    expect(v.layout.edges.filter((e) => e.off)).toEqual([]);
    expect(v.layout.edges.map((e) => e.label ?? "").join(" ")).not.toMatch(/Radarr|Sonarr/);
  });
  it("finds music only when it keeps some, and is no music player", () => {
    const v = see([holy({ music: true }), ...rest]);
    expect(v.nodes.lidarr).toMatchObject({ name: "HolyArrs", role: "Finds music", missing: false });
    expect(v.layout.edges.some((e) => e.from === "music" && e.to === "plex")).toBe(false);
    expect(see([holy(), ...rest]).layout.on.has("lidarr")).toBe(false);
  });
  it("shares the cards with the apps it may take over from", () => {
    const v = see([app("seerr"), app("radarr", [["queue", "4"]]), holy(), ...rest]);
    expect(v.nodes.radarr).toMatchObject({ name: "Radarr and HolyArrs", stat: "5 in queue" });
    expect(v.nodes.seerr).toMatchObject({ name: "Requests", role: "Seerr and HolyArrs" });
  });
  it("follows a request through itself", () => {
    const v = see([holy(), ...rest], [mine("movie", "downloading", { stage_app: "sabnzbd" })]);
    expect(at(mine("tv", "searching"), v.layout.on)).toBe("sonarr");
    expect(at(mine("movie", "pending"), v.layout.on)).toBe("seerr");
    expect(v.dots.map((d) => d.id)).toEqual(["qbit-dl/movies"]);
    const r = mine("movie", "searching", { requested_at: day(2), steps: [{ stage: "sending", at: day(2) }, { stage: "searching", at: day(1) }] });
    expect(traceSteps(r, [holy(), ...rest]).map((s) => [s.app, s.text])).toEqual([
      ["HolyArrs", "Requested"],
      ["HolyArrs", "Added to its library"],
      ["HolyArrs → Prowlarr", "Searching the indexers"],
      ["SABnzbd", "Download it"],
      ["HolyArrs", "Put it in the library folder"],
      ["Jellyfin", "Find it in the folder"],
      ["Jellyfin", "Ready to watch"],
    ]);
    expect(traceStatus(mine("movie", "sending"), NOW).text).toBe("Being added to the library · 24 h");
  });
  it("follows an artist asked for from its own request card", () => {
    const on = see([holy({ music: true }), ...rest]).layout.on;
    expect(traceStates(mine("music", "pending"), on)).toMatchObject({ seerr: "now", lidarr: "todo" });
    expect(traceStates(mine("music", "searching"), on)).toMatchObject({ seerr: "done", lidarr: "now" });
    expect(traceStates(mine("music", "searching", { monitored: true }), on)).toMatchObject({ seerr: "off", lidarr: "now" });
  });
  it("says when nothing looks for what was approved", () => {
    const r = mine("movie", "sending", { waits: true, detail: "it isn't kept up to date" });
    expect(traceStatus(r, NOW).text).toBe("Not looked for · 24 h");
    expect(traceSteps(r, [holy(), ...rest])[0]).toMatchObject({ app: "HolyArrs", text: "Approved, but nothing looks for it. It isn't kept up to date" });
  });
});

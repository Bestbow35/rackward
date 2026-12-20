import { describe, expect, it } from "vitest";
import type { MediaAppDTO, MediaDTO, MediaRequestDTO } from "./api";
import type { FlowLibrary } from "./mediaFlow";
import { buildFlow, routeEdges, traceStates, traceSteps, traceStatus, why, CANVAS, EDGES, NODE, POS, LANE_NODES, STEPS } from "./mediaFlow";
import { scanText } from "./mediaNames";

const NOW = Date.parse("2026-12-19T12:00:00Z");
const day = (d: number) => new Date(NOW - d * 86400000).toISOString();
const app = (kind: string, stats: [string, string, boolean?][] = [], extra: Partial<MediaAppDTO> = {}): MediaAppDTO => ({
  name: kind, kind, role: "manage", url: "", status: "up", health: "ok", issues: [], requests: 0, stuck: 0,
  stats: stats.map(([label, value, bad]) => ({ label, value, bad })), ...extra,
});
const req = (key: string, type: "movie" | "tv", stage: string, extra: Partial<MediaRequestDTO> = {}): MediaRequestDTO => ({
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
    const both = buildFlow(media([...apps, app("emby", [["playing", "3"]])], []), null, NOW);
    expect(both.nodes.plex.name).toBe("Plex and Emby");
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
    expect(a.has("seerr-radarr") && a.has("dl-movies") && a.has("movies-ff")).toBe(true);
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

describe("layout", () => {
  it("every line joins two cards on the map, and every lane visits cards that exist", () => {
    for (const e of EDGES) expect([e.from, e.to].every((id) => id in POS)).toBe(true);
    for (const l of Object.values(LANE_NODES)) expect(l.every((id) => id in POS)).toBe(true);
    expect(new Set(EDGES.map((e) => e.id)).size).toBe(EDGES.length);
  });
  it("fits the canvas, and the steps for a narrow screen hold every card once", () => {
    for (const p of Object.values(POS)) expect(p.x + NODE.w <= CANVAS.w && p.y + NODE.h <= CANVAS.h).toBe(true);
    expect(STEPS.flatMap((s) => s.nodes).sort()).toEqual(Object.keys(POS).sort());
  });
  it("every line starts and ends at the edge of its cards", () => {
    const near = (id: keyof typeof POS, [x, y]: [number, number]) =>
      x >= POS[id].x - 2 && x <= POS[id].x + NODE.w + 2 && y >= POS[id].y - 2 && y <= POS[id].y + NODE.h + 2;
    for (const e of EDGES) expect([e.id, near(e.from, e.pts[0]!), near(e.to, e.pts.at(-1)!)]).toEqual([e.id, true, true]);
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

import { describe, expect, it } from "vitest";
import type { MediaRequestDTO } from "./api";
import { cut, groupRequests, pick, ROWS } from "./mediaList";
import { ago, appName, bytes } from "./mediaNames";

const NOW = Date.parse("2026-12-19T12:00:00Z");
const day = (d: number) => new Date(NOW - d * 86400000).toISOString();
const req = (key: string, stage: string, extra: Partial<MediaRequestDTO> = {}): MediaRequestDTO => ({
  key, app: "seerr", id: 1, type: "movie", title: key, stage, steps: [], since: day(1), ...extra,
});
const apps = [
  { name: "seerr", kind: "seerr", url: "http://10.0.0.1:5055" },
  { name: "radarr", kind: "radarr", url: "http://10.0.0.2:7878" },
  { name: "tv", kind: "sonarr", url: "http://10.0.0.3:8989" },
];

describe("groupRequests", () => {
  it("puts what needs a hand first, then what moves, then what is done", () => {
    const got = groupRequests(
      [
        req("done", "available"),
        req("moving", "downloading"),
        req("lost", "searching", { stuck: true }),
        req("held", "importing", { held: true }),
        req("ask", "pending"),
        req("blocked", "importing", { stuck: true }),
        req("later", "unreleased"),
        req("airing", "unreleased", { detail: "up to date, next episode on 3 Jan" }),
      ],
      apps,
    );
    expect(got.map((g) => g.id)).toEqual(["pending", "stuck:importing", "stuck:searching", "held:importing", "downloading", "airing", "unreleased", "available"]);
  });
  it("gathers what waits for a down app, whatever stage it's at", () => {
    const got = groupRequests([req("a", "searching", { blocked: "tv" }), req("b", "importing", { blocked: "tv", stuck: true })], apps);
    expect(got).toHaveLength(1);
    expect(got[0]!.title).toBe("Waiting for tv, which is down");
  });
  it("links to the page of each app that can deal with the group", () => {
    const [g] = groupRequests([req("a", "searching", { stuck: true, manager: "radarr" }), req("b", "searching", { stuck: true, manager: "tv", type: "tv" })], apps);
    expect(g!.links).toEqual([
      { app: "radarr", path: "/wanted/missing", label: "Radarr missing list" },
      { app: "tv", path: "/wanted/missing", label: "tv missing list" },
    ]);
  });
  it("names and links the app the requests were made in", () => {
    const both = [...apps, { name: "tofa", kind: "tofa", url: "http://10.0.0.4:33333" }];
    const got = groupRequests([req("a", "pending", { app: "tofa" }), req("b", "sending", { app: "tofa", waits: true }), req("c", "sending", { app: "tofa", stuck: true }), req("d", "sending")], both);
    expect(got.map((g) => g.id)).toEqual(["pending", "stuck:sending", "waits", "sending"]);
    expect(got[0]).toMatchObject({ hint: "Nothing happens until you approve or decline it in Tofa.", links: [{ app: "tofa", path: "", label: "Tofa requests" }] });
    expect(got[1]!.hint).toContain("settings in Tofa");
    const [two] = groupRequests([req("a", "pending", { app: "tofa" }), req("b", "pending")], both);
    expect(two!.hint).toContain("in Tofa and Seerr");
    expect(two!.links.map((l) => [l.app, l.path])).toEqual([["seerr", "/requests"], ["tofa", ""]]);
  });
  it("shows the longest stuck first, and the latest arrival first", () => {
    const stuck = groupRequests([req("new", "searching", { stuck: true, since: day(2) }), req("old", "searching", { stuck: true, since: day(40) })], apps);
    expect(stuck[0]!.items.map((r) => r.key)).toEqual(["old", "new"]);
    const done = groupRequests([req("x", "available", { available_at: day(9) }), req("y", "available", { available_at: day(1) })], apps);
    expect(done[0]!.items.map((r) => r.key)).toEqual(["y", "x"]);
  });
  it("loses nothing: every request is in exactly one group", () => {
    const stages = ["pending", "declined", "sending", "unreleased", "searching", "downloading", "importing", "processing", "adding", "available"];
    const all = stages.flatMap((s) => [
      req(`${s}`, s), req(`${s}-stuck`, s, { stuck: true }), req(`${s}-held`, s, { held: true }), req(`${s}-down`, s, { blocked: "radarr" }),
    ]);
    const keys = groupRequests(all, apps).flatMap((g) => g.items.map((r) => r.key));
    expect(keys.sort()).toEqual(all.map((r) => r.key).sort());
  });
});

describe("pick", () => {
  const reqs = [req("Night Ferry", "searching", { stuck: true, year: 1999 }), req("Night Train", "downloading"), req("Old Harbor", "available")];
  it("filters by state, by card and by title", () => {
    expect(pick(reqs, "open", undefined, "").map((r) => r.key)).toEqual(["Night Ferry", "Night Train"]);
    expect(pick(reqs, "stuck", undefined, "").map((r) => r.key)).toEqual(["Night Ferry"]);
    expect(pick(reqs, "done", undefined, "").map((r) => r.key)).toEqual(["Old Harbor"]);
    expect(pick(reqs, "all", "qbit", "").map((r) => r.key)).toEqual(["Night Train"]);
    expect(pick(reqs, "all", undefined, "ferry 1999").map((r) => r.key)).toEqual(["Night Ferry"]);
  });
  it("doesn't call a declined request ready", () => {
    const all = [...reqs, req("Turned Away", "declined")];
    expect(pick(all, "done", undefined, "").map((r) => r.key)).toEqual(["Old Harbor"]);
    expect(pick(all, "all", undefined, "").map((r) => r.key)).toContain("Turned Away");
  });
  it("never hides a single row behind a button", () => {
    expect([cut(ROWS), cut(ROWS + 1), cut(ROWS + 2)]).toEqual([ROWS, ROWS + 1, ROWS]);
  });
});

describe("names", () => {
  it("writes the names setup proposes as the apps do, and leaves the person's own", () => {
    expect([appName("radarr", "radarr"), appName("radarr-2", "radarr"), appName("Radarr 4K", "radarr"), appName("tv", "sonarr")]).toEqual(["Radarr", "Radarr 2", "Radarr 4K", "tv"]);
  });
  it("says how long and how much in short", () => {
    expect([ago(new Date(NOW - 20000).toISOString(), NOW), ago(day(1), NOW), ago(day(11), NOW), ago(undefined, NOW)]).toEqual(["<1 min", "24 h", "11 days", ""]);
    expect([bytes(0), bytes(1536), bytes(34 * 1024 ** 4)]).toEqual(["0 B", "1.5 KiB", "34.0 TiB"]);
  });
});

// HolyArrs does all of it: no text sends you to Sonarr or Radarr, and no link to one of their pages (decision 0153).
it("speaks of HolyArrs when all of a group is there", () => {
  const both = [...apps, { name: "holyarrs", kind: "holyarrs", url: "http://10.0.0.5:6262" }];
  const mine = (key: string, stage: string, extra: Partial<MediaRequestDTO> = {}) => req(key, stage, { app: "holyarrs", manager: "holyarrs", stage_app: "holyarrs", ...extra });
  const got = groupRequests([
    mine("a", "pending"), mine("b", "sending", { waits: true }), mine("c", "sending", { stuck: true }), mine("d", "sending"),
    mine("e", "searching", { stuck: true }), mine("f", "importing", { stuck: true }), mine("g", "unreleased"),
  ], both);
  for (const g of got) {
    expect(`${g.title} ${g.hint}`).not.toMatch(/Sonarr|Radarr|\{/);
    for (const l of g.links) expect(l).toMatchObject({ app: "holyarrs", path: "" });
  }
  expect(got.find((g) => g.id === "waits")!.title).toBe("Approved, but not looked for");
  expect(got.find((g) => g.id === "stuck:importing")!.hint).toContain("in HolyArrs");
  const mixed = groupRequests([mine("a", "sending"), req("b", "sending")], both);
  expect(mixed[0]!.title).toBe("On its way to Sonarr or Radarr");
});

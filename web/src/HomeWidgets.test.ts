import { describe, expect, it } from "vitest";
import type { HomeTile, WidgetDefs } from "./api";
import { allSuggested, fmtValue, keptUntouched, parseRows, rowsValue } from "./HomeWidgets";

describe("fmtValue", () => {
  it("formats each kind", () => {
    expect(fmtValue(1536, "bytes")).toBe("1.5 KB");
    expect(fmtValue(10_000_000, "bitrate")).toBe("10.0 Mb/s");
    expect(fmtValue(14.25, "percent")).toBe("14 %");
    expect(fmtValue(3.5, "percent")).toBe("3.5 %");
    expect(fmtValue(90061, "duration")).toBe("1d 1h");
    expect(fmtValue(null, "number")).toBe("–");
    expect(fmtValue("2 / 5", "text")).toBe("2 / 5");
    expect(fmtValue([{ title: "a" }, { title: "b" }], "list")).toBe("2");
    expect(fmtValue(2048, "byterate")).toBe("2.0 KB/s");
    expect(fmtValue(48.25, "temperature")).toBe("48.3 °C");
    // M35: a calendar's events count, an embedded page shows its address, a camera that it answers.
    expect(fmtValue([{ title: "a", date: "2026-12-24" }], "month")).toBe("1");
    expect(fmtValue({ src: "http://10.0.0.40:3000/", height: 240, scroll: true }, "frame")).toBe("http://10.0.0.40:3000/");
    expect(fmtValue("contain", "stream")).toBe("camera answers");
  });
});

describe("rows inputs", () => {
  it("reads and writes rows, dropping empty ones", () => {
    expect(parseRows("")).toEqual([]);
    expect(parseRows("not json")).toEqual([]);
    expect(parseRows('[{"label":"Load","query":"node_load1","scale":2}]')).toEqual([{ label: "Load", query: "node_load1", scale: "2" }]);
    expect(rowsValue([{ label: "Load", query: "up", format: "" }, {}, { label: " " }])).toBe('[{"label":"Load","query":"up"}]');
    expect(rowsValue([{}])).toBe("");
  });
});

const tile = (key: string, app: string): HomeTile =>
  ({ key, kind: "service", name: app, app, category: "Media", url: "http://10.0.0.5", status: "up", uptime_24h: null,
    latency_ms: null, hidden: false, pinned: false, position: 0, widgets: [] }) as HomeTile;

describe("allSuggested", () => {
  const defs: WidgetDefs = {
    min_interval: 10,
    default_interval: 60,
    lendables: [{ from: "media", name: "sonarr", kind: "sonarr" }],
    defs: [
      { slug: "sonarr", name: "Sonarr", credentials: "required", credentials_what: ["API key"], apps: ["sonarr"], inputs: [], fields: [], docs: [],
        borrow: [{ from: "media", kind: "sonarr", inputs: ["key"] }], guide: { needs: "", steps: [], read_only: "", failures: [] }, list_len: 5 },
      { slug: "radarr", name: "Radarr", credentials: "required", credentials_what: ["API key"], apps: ["radarr"], inputs: [], fields: [], docs: [],
        borrow: [{ from: "media", kind: "radarr", inputs: ["key"] }], guide: { needs: "", steps: [], read_only: "", failures: [] }, list_len: 5 },
    ],
  };
  it("adds only what a source can lend, once", () => {
    const got = allSuggested([tile("service:1", "sonarr"), tile("service:2", "radarr"), tile("service:3", "sonarr")], defs, []);
    expect(got).toHaveLength(1);
    expect(got[0]).toMatchObject({ tile: "service:1", slug: "sonarr", borrow: { from: "media", name: "sonarr" }, url: "" });
  });
  it("skips cards that have a widget", () => {
    const cfg = { id: 1, tile: "service:1" } as never;
    expect(allSuggested([tile("service:1", "sonarr")], defs, [cfg])).toHaveLength(0);
  });
});

describe("keptUntouched: closing a new widget nobody changed", () => {
  const defs = [{ slug: "adguard", apps: ["adguard"] }, { slug: "pihole", apps: ["pihole"] }] as WidgetDefs["defs"];
  const tile = (app?: string) => ({ key: "source:x", app }) as HomeTile;
  it("keeps the app's own widget, and one picked beforehand", () => {
    expect(keptUntouched(defs, tile("pihole"), "pihole", false)).toBe(true);
    expect(keptUntouched(defs, tile(), "adguard", true)).toBe(true);
  });
  it("doesn't add the same one again to a card that has it", () => {
    expect(keptUntouched(defs, tile("pihole"), "pihole", false, ["pihole"])).toBe(false);
    expect(keptUntouched(defs, tile("pihole"), "pihole", false, ["adguard"])).toBe(true);
  });
  it("doesn't add the first kind of the list to an app it doesn't know", () => {
    expect(keptUntouched(defs, tile(), "adguard", false)).toBe(false);
  });
});

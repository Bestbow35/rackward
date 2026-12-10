import { describe, expect, it } from "vitest";
import type { HomeTile } from "./api";
import { applyTilePatch, tileEdit } from "./homeModel";

const svc: HomeTile = {
  key: "service:1", kind: "service", name: "Sonarr", app: "sonarr", app_name: "Sonarr", category: "Media", url: "http://10.0.0.5:8989",
  status: "up", uptime_24h: null, latency_ms: null, hidden: false, pinned: false, position: 0, widgets: [],
};
const link: HomeTile = { ...svc, key: "link:1", kind: "link", name: "Wiki", category: "Docs", url: "https://wiki.example.com", status: "" };

describe("tileEdit", () => {
  it("keeps a discovered card's name and group unset unless changed", () => {
    expect(tileEdit(svc, { pinned: true })).toEqual({ name: "", category: "", url: undefined, hidden: null, pinned: true,
      description: undefined, icon: undefined, span: undefined });
    expect(tileEdit(svc, { category: "Downloads", span: 2 })).toMatchObject({ category: "Downloads", span: 2, hidden: null });
    expect(tileEdit({ ...svc, renamed: true, name: "TV", custom_category: true, category: "Mine" }, {})).toMatchObject({ name: "TV", category: "Mine" });
  });
  it("sends hidden only when it differs from the card's default", () => {
    expect(tileEdit(svc, { hidden: true }).hidden).toBe(true);
    expect(tileEdit({ ...svc, auto_hidden: true, hidden: true }, {}).hidden).toBeNull();
    expect(tileEdit({ ...svc, auto_hidden: true, hidden: true }, { hidden: false }).hidden).toBe(false);
  });
  it("keeps a link's name, group and address", () => {
    expect(tileEdit(link, { name: "  " })).toMatchObject({ name: "Wiki", category: "Docs", url: "https://wiki.example.com", hidden: false });
    expect(tileEdit(link, { url: "https://docs.example.com" }).url).toBe("https://docs.example.com");
  });
});

describe("applyTilePatch", () => {
  it("draws the change", () => {
    const t = applyTilePatch(svc, { name: "TV", category: "Shows", span: 3, icon: "plex", iconURL: "/i/plex", pinned: true });
    expect(t).toMatchObject({ name: "TV", renamed: true, category: "Shows", custom_category: true, span: 3, icon_choice: "plex", icon: "/i/plex",
      icon_dark: "/i/plex", pinned: true });
    // Clearing a discovered card's name goes back to the app's.
    expect(applyTilePatch({ ...svc, name: "TV", renamed: true }, { name: "" })).toMatchObject({ name: "Sonarr", renamed: false });
  });
});

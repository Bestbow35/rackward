import { describe, expect, it } from "vitest";
import type { HomeTile, MediaAppDTO } from "./api";
import { appIcons, appLinks } from "./mediaIcons";
import { initials } from "./mediaNames";

const app = (name: string, kind: string, url: string) => ({ name, kind, url }) as MediaAppDTO;
const tile = (p: Partial<HomeTile>) => ({ key: "k", name: "n", icon: "/i/x.svg", ...p }) as HomeTile;

describe("appIcons", () => {
  it("takes the icon of the Home card identified as that app", () => {
    const got = appIcons([app("radarr", "radarr", "http://10.0.0.5:7878")], [tile({ app: "radarr", icon: "/i/r.svg", icon_dark: "/i/r-d.svg", url: "http://10.0.0.5:7878/" })]);
    expect(got["radarr"]).toEqual({ icon: "/i/r.svg", dark: "/i/r-d.svg" });
  });
  it("prefers the card at the same address when there are two", () => {
    const got = appIcons(
      [app("radarr4k", "radarr", "http://10.0.0.6:7878")],
      [tile({ app: "radarr", icon: "/i/a.svg", url: "http://10.0.0.5:7878/" }), tile({ app: "radarr", icon: "/i/b.svg", url: "http://10.0.0.6:7878/" })],
    );
    expect(got["radarr4k"]?.icon).toBe("/i/b.svg");
  });
  it("knows Seerr by any of its names, and falls back to the address", () => {
    expect(appIcons([app("req", "seerr", "http://10.0.0.7:5055")], [tile({ app: "jellyseerr", icon: "/i/j.svg", url: "http://x" })])["req"]?.icon).toBe("/i/j.svg");
    expect(appIcons([app("ff", "fileflows", "http://10.0.0.8:19200")], [tile({ icon: "/i/f.svg", url: "http://10.0.0.8:19200/" })])["ff"]?.icon).toBe("/i/f.svg");
  });
  it("puts a custom app's own icon before a card's", () => {
    const bot = { ...app("Discord bot", "custom", "http://10.0.0.5:8080"), icon: "/i/own.svg" };
    expect(appIcons([bot], [tile({ url: "http://10.0.0.5:8080/", icon: "/i/card.svg" })])["Discord bot"]?.icon).toBe("/i/own.svg");
  });
  it("leaves out an app with no card or no icon", () => {
    expect(appIcons([app("a", "plex", "http://10.0.0.9:32400")], [tile({ app: "plex", icon: "" })])).toEqual({});
  });
});

describe("a custom app", () => {
  it("has no page to open without an address, and its initials for an icon", () => {
    expect(appLinks([app("Discord bot", "custom", "")], [tile({ url: "http://10.0.0.5" })])["Discord bot"]!()).toBe("");
    expect(appIcons([app("Discord bot", "custom", "")], [tile({ url: "http://10.0.0.5" })])).toEqual({});
    expect(["Discord bot", "requestrr", "my-request-bot", " x "].map(initials)).toEqual(["DB", "RE", "MR", "X"]);
  });
});

describe("appLinks", () => {
  it("opens pages at the address the Home card uses", () => {
    const got = appLinks([app("radarr", "radarr", "http://10.0.0.5:7878/")], [tile({ app: "radarr", url: "https://radarr.example.com/" })]);
    expect(got["radarr"]!()).toBe("https://radarr.example.com/");
    expect(got["radarr"]!("/movie/603")).toBe("https://radarr.example.com/movie/603");
  });
  it("keeps the app's own base path", () => {
    const got = appLinks([app("sonarr", "sonarr", "http://10.0.0.5:8989/sonarr/")], [tile({ app: "sonarr", url: "https://media.example.com/sonarr/calendar" })]);
    expect(got["sonarr"]!("/activity/queue")).toBe("https://media.example.com/sonarr/activity/queue");
  });
  it("uses the app's own address with no card, or when it can't tell which card is which", () => {
    const apps = [app("radarr", "radarr", "http://10.0.0.5:7878"), app("radarr-2", "radarr", "http://10.0.0.6:7878")];
    const got = appLinks(apps, [tile({ app: "radarr", url: "https://radarr.example.com/" })]);
    expect(got["radarr"]!("/movie/1")).toBe("http://10.0.0.5:7878/movie/1");
    expect(got["radarr-2"]!()).toBe("http://10.0.0.6:7878");
  });
});

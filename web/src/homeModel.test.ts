import { describe, expect, it } from "vitest";
import type { HomeTile } from "./api";
import { addressesShown, addressPref, applyTilePatch, cardLines, cardSub, removal, serviceIDs, settleAddresses, tileEdit, toggleAddresses, withLine } from "./homeModel";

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

describe("removal", () => {
  const down = { ...svc, status: "down" as const, service_id: 1 };
  it("removes what was added by hand, and what doesn't answer any more", () => {
    expect(removal(link)).toBe("own");
    expect(removal({ ...svc, kind: "card", status: "" })).toBe("own");
    expect(removal(down)).toBe("check");
    expect(removal({ ...down, hidden: true })).toBe("check");
  });
  it("hides what would be found again", () => {
    expect(removal({ ...svc, service_id: 1 })).toBe("hide");
    expect(removal({ ...down, status: "paused" })).toBe("hide");
    expect(removal({ ...svc, kind: "source", status: "down" })).toBe("hide");
    expect(removal({ ...svc, service_id: 1, hidden: true })).toBeUndefined();
  });
  it("takes every service folded into the card", () => {
    expect(serviceIDs({ service_id: 4, members: ["service:4", "service:9", "source:nas"] })).toEqual([4, 9]);
    expect(serviceIDs({})).toEqual([]);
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

// Decision 0104: the lines under a card's name.
describe("cardLines", () => {
  const all = { show_address: true, show_device: true, show_guest: true, show_description: true };
  const guest: HomeTile = { ...svc, device_name: "media-01", description: "Downloads TV" };

  it("follows the page, and a card's own choice over it", () => {
    expect(cardLines(svc, all)).toEqual({ address: true, device: true, guest: true, description: true });
    const page = { ...all, show_address: false, show_guest: false };
    expect(cardLines(svc, page)).toEqual({ address: false, device: true, guest: false, description: true });
    expect(cardLines({ show: { address: true, description: false } }, page)).toEqual({ address: true, device: true, guest: false, description: false });
  });

  it("Hide IPs hides every address; Show IPs reads the page as showing them", () => {
    expect(cardLines({ show: { address: true } }, all, "hidden").address).toBe(false);
    expect(cardLines(svc, { ...all, show_address: false }, "shown").address).toBe(true);
    expect(cardLines({ show: { address: false } }, all, "shown").address).toBe(false);
  });

  it("puts the device's name in the description's place only when it is shown", () => {
    const l = cardLines(guest, all);
    expect(cardSub(guest, l)).toBe("Downloads TV");
    expect(cardSub(guest, { ...l, description: false })).toBe("media-01");
    expect(cardSub(guest, { ...l, description: false, device: false })).toBe("");
    expect(cardSub({ ...guest, description: "" }, { ...l, device: false })).toBe("");
    expect(cardSub({ ...guest, device_name: "sonarr" }, { ...l, description: false })).toBe(""); // the card's own name
  });

  it("sets one line, or takes it back to the page's", () => {
    expect(withLine(undefined, "address", false)).toEqual({ address: false });
    expect(withLine({ address: false, guest: true }, "address", undefined)).toEqual({ guest: true });
    const t = applyTilePatch(svc, { show: withLine({ address: false }, "address", undefined) });
    expect(t.show).toBeUndefined();
    expect(tileEdit(svc, { show: { guest: false } }).show).toEqual({ guest: false });
    expect(tileEdit(svc, { name: "x" }).show).toBeUndefined(); // left out: kept
  });
});

// Decision 0104: Hide IPs is this browser's choice over the page's, kept only while it differs.
describe("Hide IPs", () => {
  it("follows the page until clicked", () => {
    expect(addressesShown(null, true)).toBe(true);
    expect(addressesShown(null, false)).toBe(false);
  });
  it("overrides the page, and a second click goes back to it", () => {
    expect(toggleAddresses(null, true)).toBe("hidden");
    expect(toggleAddresses("hidden", true)).toBeNull();
    expect(toggleAddresses(null, false)).toBe("shown");
    expect(toggleAddresses("shown", false)).toBeNull();
  });
  it("keeps a browser's saved choice unless the page already makes it", () => {
    expect(addressPref("hidden")).toBe("hidden"); // saved before the page setting existed: still hidden
    expect(settleAddresses("hidden", true)).toBe("hidden");
    expect(settleAddresses("shown", true)).toBeNull(); // the old default: the page decides
    expect(settleAddresses("hidden", false)).toBeNull();
    expect(settleAddresses("shown", false)).toBe("shown");
    expect(addressPref(null)).toBeNull();
    expect(addressPref("junk")).toBeNull();
  });
});

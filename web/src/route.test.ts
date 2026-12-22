import { beforeEach, expect, test, vi } from "vitest";
import { closeTo, href, navigate, parseRoute } from "./route";

// A browser history in miniature: back() takes effect later, as in a browser.
let entries: { hash: string; state: unknown }[];
let at: number;
beforeEach(() => {
  entries = [{ hash: "#/home", state: null }];
  at = 0;
  const bus = new EventTarget();
  vi.stubGlobal("HashChangeEvent", Event);
  vi.stubGlobal("window", {
    addEventListener: bus.addEventListener.bind(bus),
    removeEventListener: bus.removeEventListener.bind(bus),
    dispatchEvent: bus.dispatchEvent.bind(bus),
    location: { get hash() { return entries[at]!.hash; } },
    history: {
      get state() { return entries[at]!.state; },
      pushState: (state: unknown, _: string, hash?: string) => {
        entries = [...entries.slice(0, at + 1), { state, hash: hash ?? entries[at]!.hash }];
        at++;
      },
      replaceState: (state: unknown, _: string, hash?: string) => void (entries[at] = { state, hash: hash ?? entries[at]!.hash }),
      back: () => setTimeout(() => (at--, bus.dispatchEvent(new Event("popstate")))),
    },
  });
});
const steps = () => entries.slice(0, at + 1).map((e) => e.hash);
const later = () => new Promise((r) => setTimeout(r, 5));

test("a tab is a step, so back returns to the one before", () => {
  navigate({ page: "media" });
  navigate({ page: "media", id: "library" });
  navigate({ page: "media", id: "library" }); // already there
  expect(steps()).toEqual(["#/home", "#/media", "#/media/library"]);
});

test("a filter adds no step", () => {
  navigate({ page: "logs" });
  navigate({ page: "logs", q: "q=a" }, true);
  expect(steps()).toEqual(["#/home", "#/logs?q=a"]);
});

test("closing goes back to where it was opened, and what follows at once waits for it", async () => {
  navigate({ page: "services" });
  navigate({ page: "services", id: 1 });
  closeTo({ page: "services" });
  navigate({ page: "services", id: 2 });
  await later();
  expect(steps()).toEqual(["#/home", "#/services", "#/services/2"]);
});

test("closing something opened from elsewhere doesn't leave the page", async () => {
  navigate({ page: "services", id: 1 });
  closeTo({ page: "services" });
  await later();
  expect(steps()).toEqual(["#/home", "#/services"]);
});

test("setup is in the Media address", () => {
  for (const r of [{ page: "media", setup: true }, { page: "media", id: "library", setup: true }] as const) expect(parseRoute(href(r))).toMatchObject(r);
});

test("a device on the map has an address", () => {
  expect(parseRoute("#/map")).toEqual({ page: "map", device: undefined });
  expect(parseRoute("#/map?device=dev%2F1")).toEqual({ page: "map", device: "dev/1" });
  expect(href({ page: "map", device: "dev/1" })).toBe("#/map?device=dev%2F1");
  expect(href({ page: "map" })).toBe("#/map");
});

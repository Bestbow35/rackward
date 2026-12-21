import { describe, expect, it } from "vitest";
import { inHomeLayout } from "./api";
import { freeLayoutName, layoutURL } from "./HomeLayouts";
import { shareFileName } from "./HomeShare";
import { href, parseRoute } from "./route";

// Decision 0109: Home's requests carry the layout; a layout opens by URL.
describe("layouts", () => {
  it("adds the layout to Home's requests only", () => {
    expect(inHomeLayout("/api/home", "wall-tablet")).toBe("/api/home?layout=wall-tablet");
    expect(inHomeLayout("/api/home/places?q=x", "wall-tablet")).toBe("/api/home/places?q=x&layout=wall-tablet");
    expect(inHomeLayout("/api/home/layouts", "wall-tablet")).toBe("/api/home/layouts");
    expect(inHomeLayout("/api/home/layouts/phone", "wall-tablet")).toBe("/api/home/layouts/phone");
    expect(inHomeLayout("/api/topology", "wall-tablet")).toBe("/api/topology");
    expect(inHomeLayout("/api/home", "")).toBe("/api/home");
  });
  it("opens a layout by URL", () => {
    expect(parseRoute("#/home?layout=wall-tablet")).toEqual({ page: "home", layout: "wall-tablet" });
    expect(parseRoute("#/home")).toEqual({ page: "home", layout: undefined });
    expect(href({ page: "home", layout: "phone" })).toBe("#/home?layout=phone");
    expect(layoutURL("http://10.0.0.5:8080/", "main")).toBe("http://10.0.0.5:8080/#/home");
    expect(layoutURL("http://10.0.0.5:8080/", "phone")).toBe("http://10.0.0.5:8080/#/home?layout=phone");
  });
  it("finds a free name", () => {
    expect(freeLayoutName([{ slug: "main", name: "Main" }])).toBe("New layout");
    expect(freeLayoutName([{ slug: "main", name: "Main" }, { slug: "new-layout", name: "new layout" }])).toBe("New layout 2");
  });
});


describe("shared layouts", () => {
  it("names the file after the layout", () => {
    expect(shareFileName("main")).toBe("rackward-layout.yaml");
    expect(shareFileName("wall-tablet")).toBe("rackward-layout-wall-tablet.yaml");
    expect(shareFileName("../x")).toBe("rackward-layout-x.yaml");
  });
});

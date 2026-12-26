import { describe, expect, it } from "vitest";
import { scaleFor } from "./capture";
import { frameSrc, lookOf, readLook, specOf } from "./ShowcasePage";

describe("how a picture looks", () => {
  it("starts with names replaced and addresses left out", () => {
    for (const s of [null, "", "not json", "null"]) {
      const l = readLook(s);
      expect(l.addresses).toBe(false);
      expect(l.titles).toBe(false);
      expect(frameSrc("map", l)).not.toMatch(/real=1|addresses=1|titles=1/);
    }
  });
  it("keeps what was chosen", () => {
    const l = { ...readLook(null), dark: true, addresses: true, sidebar: false };
    expect(readLook(JSON.stringify(l))).toEqual(l);
    expect(frameSrc("home", l)).toMatch(/^\/showcase-view\?.*theme=dark.*#\/home$/);
    expect(frameSrc("rack:7", l)).toMatch(/#\/racks\?rack=7$/);
  });
  it("asks for real names only when told to", () => {
    expect(frameSrc("map", readLook(null), true)).toContain("real=1");
  });
  it("takes a link's pictures again as they were", () => {
    const l = { ...readLook(null), dark: true, hide_names: true, size: "phone" as const };
    const back = lookOf(specOf(["map", "home", "card"], l, "My lab"));
    expect({ ...back, whole: {} }).toEqual({ ...l, title: "My lab", whole: {} });
  });
});

describe("the size of a picture", () => {
  it("is twice the page, less when that is more than a browser can hold", () => {
    expect(scaleFor(1600, 1000)).toBe(2);
    const k = scaleFor(2200, 8000);
    expect(k * 8000).toBeLessThanOrEqual(16000);
    expect(k * k * 2200 * 8000).toBeLessThanOrEqual(120e6 + 1);
  });
});

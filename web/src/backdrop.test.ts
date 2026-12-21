import { describe, expect, it } from "vitest";
import { backdropStyle, inkOn, wallpaperOf } from "./backdrop";
import { lookOf } from "./api";

describe("inkOn", () => {
  it("picks the text that reads better on a colour", () => {
    expect(inkOn("#000000")).toBe("#ffffff");
    expect(inkOn("#ffffff")).toBe("#111827");
    expect(inkOn("#1e3a5f")).toBe("#ffffff");
    expect(inkOn("#eab308")).toBe("#111827");
    expect(inkOn("red")).toBe("");
  });
});

describe("backdropStyle", () => {
  const look = lookOf({ bg_opacity: 40, bg_blur: 3 });
  it("draws nothing without an image", () => {
    expect(backdropStyle({ look }, "home")).toBeUndefined();
    expect(backdropStyle(undefined, "home")).toBeUndefined();
  });
  it("draws on every page, or on Home only", () => {
    const b = { background: "/api/home/background?v=1", look };
    expect(backdropStyle(b, "map")?.opacity).toBe(0.4);
    expect(String(backdropStyle(b, "map")?.filter)).toContain("blur(3px)");
    const home = { ...b, look: { ...look, bg_scope: "home" as const } };
    expect(backdropStyle(home, "map")).toBeUndefined();
    expect(backdropStyle(home, "home")).toBeDefined();
  });
  it("fills in what an older look lacks", () => {
    const l = lookOf({ title: "x" } as never);
    expect(l.side_opacity).toBe(55);
    expect(l.card_opacity).toBe(100);
    expect(l.tabs).toEqual([]);
  });
});

// Decision 0108: a built-in wallpaper is drawn in place of the uploaded image; with none, the image as before.
describe("backdropStyle", () => {
  it("draws the image, a wallpaper over it, or nothing", () => {
    expect(backdropStyle({ background: "/bg.png", look: lookOf({}) }, "home")?.backgroundImage).toBe('url("/bg.png")');
    expect(backdropStyle({ background: "/bg.png", look: lookOf({ wallpaper: "dusk" }) }, "home")?.backgroundImage).toBe("var(--wp-dusk)");
    expect(backdropStyle({ look: lookOf({ wallpaper: "tide" }) }, "map")?.backgroundImage).toBe("var(--wp-tide)");
    expect(backdropStyle({ look: lookOf({ wallpaper: "tide", bg_scope: "home" }) }, "map")).toBeUndefined();
    expect(backdropStyle({ look: lookOf({}) }, "home")).toBeUndefined();
  });
  it("draws only a known name", () => {
    expect(wallpaperOf('x"); background: url(https://example.invalid')).toBeUndefined();
    expect(backdropStyle({ look: lookOf({ wallpaper: "sunset" }) }, "home")).toBeUndefined();
  });
});

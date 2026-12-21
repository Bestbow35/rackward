import { describe, expect, it } from "vitest";
import { lookOf } from "./api";
import { applyPreset, PRESET_KEYS, PRESETS, presetOf } from "./homePresets";

describe("layout presets", () => {
  const mine = lookOf({ title: "Lab", tabs: ["Lab", "Media"], card_color: "#22c55e", equal_heights: true, max_group_columns: 3 });

  it("a page left as it came is Comfortable", () => {
    expect(presetOf(lookOf({}))).toBe("comfortable");
  });

  it("each preset sets only its own settings", () => {
    for (const p of PRESETS) {
      const l = applyPreset(mine, p.name);
      expect(presetOf(l)).toBe(p.name);
      for (const k of Object.keys(mine) as (keyof typeof mine)[]) {
        if (!(PRESET_KEYS as readonly string[]).includes(k)) expect(l[k]).toEqual(mine[k]);
      }
    }
  });

  it("is a mix of its own once a setting differs", () => {
    expect(presetOf({ ...applyPreset(mine, "compact"), live: true })).toBeNull();
  });

  it("Compact is smaller and has fewer lines than Comfortable; Wall display larger", () => {
    const c = applyPreset(mine, "compact");
    expect(c.card_size).toBe("sm");
    expect([c.show_address, c.show_device, c.show_guest, c.show_description, c.live, c.stats]).not.toContain(true);
    expect(applyPreset(mine, "wall").card_size).toBe("lg");
  });
});

import { describe, expect, it } from "vitest";
import { readLate } from "./time";

describe("readLate", () => {
  const now = Date.parse("2026-12-22T12:00:00Z");
  const ago = (s: number) => new Date(now - s * 1000).toISOString();
  it("says so once three reads are missed, and never within two minutes", () => {
    expect(readLate(ago(170), 60, now)).toBe(false);
    expect(readLate(ago(190), 60, now)).toBe(true);
    expect(readLate(ago(100), 10, now)).toBe(false);
    expect(readLate(ago(130), 10, now)).toBe(true);
  });
});

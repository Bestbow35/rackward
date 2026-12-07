import { describe, expect, it } from "vitest";

import { autoFactor } from "./uiSize";

describe("autoFactor", () => {
  it("leaves phones and ordinary screens at 1", () => {
    expect(autoFactor(390, 844)).toBe(1);
    expect(autoFactor(1920, 1080)).toBe(1);
    expect(autoFactor(2560, 1440)).toBe(1);
    expect(autoFactor(3440, 1440)).toBe(1); // ultrawide
    expect(autoFactor(2560, 1440 * 0.8)).toBe(1); // never below 1
  });

  it("draws a large screen about as a 1440p one", () => {
    expect(autoFactor(3840, 2160)).toBe(1.5); // 4K, no OS scaling
    expect(autoFactor(3072, 1728)).toBe(1.25); // 4K at 125 %
    expect(autoFactor(2560 * 1.5, 1440 * 1.5)).toBe(1.5);
    expect(autoFactor(5120, 2880)).toBe(2); // 5K
    expect(autoFactor(2160, 3840)).toBe(1.5); // a 4K screen on its side
  });

  it("copes with an unknown screen", () => {
    expect(autoFactor(0, 0)).toBe(1);
    expect(autoFactor(NaN, 1080)).toBe(1);
  });
});

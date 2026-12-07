import { describe, expect, it } from "vitest";

import { scalePx } from "./pxscale";

describe("scalePx", () => {
  it("writes px lengths as multiples of --px", () => {
    expect(scalePx("14px")).toBe("calc(14 * var(--px))");
    expect(scalePx("5px 12px")).toBe("calc(5 * var(--px)) calc(12 * var(--px))");
    expect(scalePx("-2px")).toBe("calc(-2 * var(--px))");
    expect(scalePx("13.5px")).toBe("calc(13.5 * var(--px))");
    expect(scalePx("14px/1.45 var(--font)")).toBe("calc(14 * var(--px))/1.45 var(--font)");
    expect(scalePx("minmax(0, 1fr) 340px")).toBe("minmax(0, 1fr) calc(340 * var(--px))");
    expect(scalePx("0 1px 2px rgb(15 23 42 / 6%)")).toBe("0 1px calc(2 * var(--px)) rgb(15 23 42 / 6%)");
  });

  it("keeps hairlines, other units, urls and names as they are", () => {
    expect(scalePx("1px solid var(--line)")).toBe("1px solid var(--line)");
    expect(scalePx("0.5px")).toBe("0.5px");
    expect(scalePx("0px")).toBe("0px");
    expect(scalePx("1.5em 50%")).toBe("1.5em 50%");
    expect(scalePx("url(data:image/svg+xml,width='12px')")).toBe("url(data:image/svg+xml,width='12px')");
    expect(scalePx("var(--side-2px)")).toBe("var(--side-2px)");
  });

  it("is idempotent", () => {
    const once = scalePx("8px 16px");
    expect(scalePx(once)).toBe(once);
  });
});

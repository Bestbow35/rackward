import { describe, expect, it } from "vitest";

import { poolSpace } from "./poolSpace";

const TiB = 1024 ** 4;

describe("poolSpace", () => {
  it("says it as TrueNAS does", () => {
    expect(poolSpace({ usable: 76.19 * TiB, used: 28.5 * TiB, available: 47.69 * TiB })).toEqual({ used: "28.5 of 76.19 TiB", free: "47.69 TiB free", total: "76.19 TiB" });
    expect(poolSpace({ usable: 2 * TiB, used: 512 * 1024 ** 3, available: 1.5 * TiB })!.used).toBe("512 GiB of 2 TiB");
  });
  it("says nothing of a pool with only its raw size", () => {
    expect(poolSpace({ size: 126e12, allocated: 42e12 })).toBeUndefined();
    expect(poolSpace(undefined)).toBeUndefined();
  });
});

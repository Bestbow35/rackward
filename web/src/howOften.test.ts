import { describe, expect, it } from "vitest";
import { every, EVERY, fromHours } from "./howOften";

describe("how often to remind", () => {
  it("says it in words", () => {
    expect(EVERY.map(every)).toEqual(["never", "every 6 hours", "every day", "every week"]);
    expect([3600, 5400, 3 * 86400, 36 * 3600].map(every)).toEqual(["every hour", "every 1.5 hours", "every 3 days", "every 36 hours"]);
  });
  it("takes 1 hour to 30 days", () => {
    expect(["1", "12", "720", "1,5"].map(fromHours)).toEqual([3600, 43200, 2592000, 5400]);
    expect(["", " ", "0", "0.5", "721", "-6", "often"].map(fromHours)).toEqual(Array(7).fill(undefined));
  });
});

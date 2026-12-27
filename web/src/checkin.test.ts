import { describe, expect, it } from "vitest";
import { every, fairLate, HOW, span, split } from "./checkin";

describe("check-in intervals", () => {
  it("uses the largest unit that fits", () => {
    expect(split(1440)).toEqual({ n: 1, unit: 1440 });
    expect(split(90)).toEqual({ n: 90, unit: 1 });
    expect([span(60), span(180), span(10080)]).toEqual(["1 hour", "3 hours", "7 days"]);
    expect([every(1440), every(360), every(15)]).toEqual(["every day", "every 6 hours", "every 15 minutes"]);
  });
  it("allows more for a job that runs less often", () => {
    expect([fairLate(5), fairLate(60), fairLate(1440), fairLate(10080)]).toEqual([5, 30, 180, 1440]);
  });
  it("puts the link in every example", () => {
    for (const h of HOW) expect(h.code("http://10.0.0.5:8080/checkin/x")).toContain("http://10.0.0.5:8080/checkin/x/$");
  });
});

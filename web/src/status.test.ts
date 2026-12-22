import { describe, expect, it } from "vitest";
import { noDataText, statusOf } from "./status";
import { sinceText } from "./time";

const no_data = { since: "2026-12-01T14:05:00", source: "unifi" };

describe("statusOf", () => {
  it("says gone first, then down, then no data", () => {
    expect(statusOf({ present: true, status: "up" })).toBe("up");
    expect(statusOf({ present: true, status: "up", no_data })).toBe("nodata");
    expect(statusOf({ present: true, status: "unknown", no_data })).toBe("nodata");
    expect(statusOf({ present: true, status: "down", no_data })).toBe("down");
    expect(statusOf({ present: false, status: "up", no_data })).toBe("gone");
  });
  it("names the source that doesn't answer", () => {
    expect(noDataText({ no_data })).toMatch(/^no data since .+: unifi doesn't answer$/);
    expect(noDataText({})).toBe("");
  });
});

describe("sinceText", () => {
  it("is a time today, with the day before that", () => {
    const today = sinceText("2026-12-01T14:05:00", new Date("2026-12-01T18:00:00"));
    const later = sinceText("2026-12-01T14:05:00", new Date("2026-12-03T18:00:00"));
    expect(later.endsWith(today)).toBe(true);
    expect(later.length).toBeGreaterThan(today.length);
    expect(sinceText("not a date")).toBe("");
  });
});

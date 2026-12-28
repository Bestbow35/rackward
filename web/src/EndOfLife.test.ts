import { describe, expect, it } from "vitest";
import { eolAccepted, inMonths } from "./EndOfLife";

describe("an accepted end of life", () => {
  const said = { for: "2026-12-01", at: "2026-12-27T10:00:00Z" };
  it("holds until it lapses", () => {
    expect(eolAccepted({})).toBe(false);
    expect(eolAccepted({ eol_accepted: said })).toBe(true);
    expect(eolAccepted({ eol_accepted: said, eol_lapsed: "date" })).toBe(false);
    expect(eolAccepted({ eol_accepted: said, eol_lapsed: "review" })).toBe(false);
  });
  it("is asked again on a day that exists", () => {
    expect(inMonths(12, new Date(2026, 11, 27))).toBe("2027-12-27");
    expect(inMonths(12, new Date(2028, 1, 29))).toBe("2029-02-28");
    expect(inMonths(1, new Date(2027, 0, 31))).toBe("2027-02-28");
  });
});

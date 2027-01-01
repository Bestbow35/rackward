import { describe, expect, it } from "vitest";
import { localeFor } from "./i18n";
import { clockTime, dateTime, savedTimeFormat } from "./timeFormat";

const sources = import.meta.glob<string>(["./*.ts", "./*.tsx", "!./*.test.*", "!./timeFormat.ts"], { query: "?raw", import: "default", eager: true });

const hm = { hour: "2-digit", minute: "2-digit" } as const;
const noon = new Date(2027, 0, 31, 15, 5, 9);
const midnight = new Date(2027, 0, 31, 0, 5, 9);

describe("the time format", () => {
  it("is the language's own unless one is chosen", () => {
    expect(clockTime(noon, hm, "en-US", "auto")).toMatch(/^03:05\sPM$/);
    expect(clockTime(noon, hm, "en-GB", "auto")).toBe("15:05");
  });

  it("is 24-hour or 12-hour in any language, with the language's own date", () => {
    expect(clockTime(noon, hm, "en-US", "24")).toBe("15:05");
    expect(clockTime(noon, hm, "en-GB", "12")).toMatch(/^03:05\spm$/i);
    expect(dateTime(noon, undefined, "en-US", "24")).toBe("1/31/2027, 15:05:09");
    expect(dateTime(noon, { dateStyle: "short", timeStyle: "short" }, "en-US", "24")).toBe("1/31/27, 15:05");
  });

  it("writes midnight as 00, and wins over a place that asks for 24-hour itself", () => {
    expect(clockTime(midnight, hm, "en-US", "24")).toBe("00:05");
    expect(clockTime(midnight, { ...hm, hour12: false }, "en-US", "24")).toBe("00:05");
    expect(clockTime(noon, { ...hm, hour12: false }, "en-US", "12")).toMatch(/^03:05\sPM$/);
  });

  it("is auto when nothing, something unknown or no storage is there", () => {
    expect(savedTimeFormat(() => null)).toBe("auto");
    expect(savedTimeFormat(() => "25")).toBe("auto");
    expect(savedTimeFormat(() => "24")).toBe("24");
    expect(savedTimeFormat(() => { throw new Error("blocked"); })).toBe("auto");
  });

  it("leaves dates in English to the browser: \"en\" alone means the American way", () => {
    expect(localeFor("en")).toBeUndefined();
    expect(localeFor("de")).toBe("de");
    const american = Object.entries(sources).flatMap(([f, text]) =>
      text.split("\n").filter((l) => /toLocale(Date|Time)String\(language\b|(clockTime|dateTime)\(.*, language\)/.test(l)).map((l) => `${f}: ${l.trim()}`),
    );
    expect(american).toEqual([]);
  });

  it("is used wherever a time of day is shown", () => {
    expect(Object.keys(sources).length).toBeGreaterThan(50);
    const missed = Object.entries(sources)
      .flatMap(([f, text]) =>
        text.split("\n")
          .filter((l) => /toLocaleTimeString|new Date\([^()]*(\([^()]*\)[^()]*)*\)\.toLocaleString/.test(l))
          .map((l) => `${f}: ${l.trim()}`),
      )
      .filter((l) => !l.startsWith("./HomeOwn.tsx: time = now.toLocaleTimeString(dateLocale, {")); // a clock card has its own choice
    expect(missed).toEqual([]);
  });
});

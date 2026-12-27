import { describe, expect, it } from "vitest";
import type { UsageDTO } from "./api";
import { cpuText, isOld, memText, upText, usageLine } from "./usage";

const G = 1024 ** 3;
const now = Date.parse("2026-01-10T12:00:00Z");
const u = (x: Partial<UsageDTO>): UsageDTO => ({ read_at: "2026-01-10T11:59:00Z", ...x });

describe("what a machine uses", () => {
  it("says what is known, and only that", () => {
    expect(cpuText(u({ cpu_pct: 12.4, cpus: 8 }))).toBe("12% of 8 cores");
    expect(cpuText(u({ cpu_pct: 0.3, cpus: 1 }))).toBe("<1% of 1 core");
    expect(cpuText(u({ cpu_pct: 0 }))).toBe("0%");
    expect(cpuText(u({ cpus: 4 }))).toBe("4 cores"); // a stopped guest
    expect(cpuText(undefined)).toBe("");
    expect(memText(u({ mem_used: 3 * G, mem_total: 8 * G, mem_pct: 37.5 }))).toBe("3.0 GiB of 8.0 GiB");
    expect(memText(u({ mem_pct: 41.6 }))).toBe("42%"); // UniFi says a share only
    expect(memText(u({ mem_total: 2 * G }))).toBe("2.0 GiB");
    expect(memText(u({}))).toBe("");
  });
  it("says how long it runs", () => {
    expect(upText("2026-01-10T11:59:40Z", now)).toBe("1 min");
    expect(upText("2026-01-10T05:00:00Z", now)).toBe("7 h");
    expect(upText("2025-12-29T12:00:00Z", now)).toBe("12 days");
    expect(upText(undefined, now)).toBe("");
  });
  it("puts it in one line", () => {
    expect(usageLine(u({ cpu_pct: 5, cpus: 2, mem_used: G, mem_total: 2 * G, started: "2026-01-10T05:00:00Z" }), now)).toBe("Processor 5% of 2 cores · memory 1.0 GiB of 2.0 GiB · running for 7 h");
    expect(usageLine(u({ cpus: 2, mem_total: 2 * G }), now)).toBe("2 cores · memory 2.0 GiB");
    expect(usageLine(undefined, now)).toBe("");
  });
  it("tells an old reading", () => {
    expect(isOld(u({}), now)).toBe(false);
    expect(isOld(u({ read_at: "2026-01-10T11:00:00Z" }), now)).toBe(true);
  });
});

import { describe, expect, it } from "vitest";
import type { AlertList, SourceInfo, SourceKind } from "./api";
import { progressOf, type SetupState } from "./setup";

const kinds = [["unifi", "network"], ["pihole", "network"], ["docker", "servers"], ["cups", "servers"], ["truenas", "storage"], ["nut", "power"]].map(
  ([kind, category]) => ({ kind, category }) as SourceKind,
);
const lab = (...sources: string[]): SetupState => ({
  sources: sources.map((kind) => ({ kind, name: kind, enabled: true, last_run: { ok: true } }) as SourceInfo),
  kinds, alerts: { targets: [], rules: [] } as unknown as AlertList, mediaApps: 0, demo: false,
});

describe("progressOf", () => {
  it("ticks a step for what draws the map or runs the apps, not for names and printers", () => {
    expect(progressOf(lab("unifi", "docker"))).toMatchObject({ network: true, servers: true, scanned: true, done: 3, total: 4 });
    expect(progressOf(lab("truenas"))).toMatchObject({ network: false, servers: true });
    expect(progressOf(lab("pihole", "cups", "nut"))).toMatchObject({ network: false, servers: false, scanned: true, done: 1 });
  });
  it("leaves a skipped step out, unless it's done anyway", () => {
    expect(progressOf(lab("docker"), ["network", "alerts"])).toMatchObject({ network: false, done: 2, total: 2 });
    expect(progressOf(lab("unifi", "docker"), ["network"])).toMatchObject({ network: true, done: 3, total: 4 });
  });
});

import { describe, expect, it } from "vitest";
import type { OneClick } from "./api";
import { failedUpdate, GIVE_UP_MS, updatingTo } from "./updateState";

const about = (version: string, one_click?: OneClick) => ({ version, one_click });
const asked = { to: "v1.2.0", at: 1000 };

describe("updating from the app", () => {
  it("is running when the server says so, also on a page that didn't ask", () => {
    expect(updatingTo(about("v1.1.0", { state: "running", to: "v1.2.0" }), null, 0)).toBe("v1.2.0");
  });
  it("is still running while the server is away or has just restarted", () => {
    expect(updatingTo(about("v1.1.0", { state: "ready" }), asked, 2000)).toBe("v1.2.0");
  });
  it("is over when the new version runs, it failed, or nothing came of it", () => {
    expect(updatingTo(about("v1.2.0", { state: "ready" }), asked, 2000)).toBe("");
    expect(updatingTo(about("1.2.0", { state: "ready" }), asked, 2000)).toBe("");
    expect(updatingTo(about("v1.1.0", { state: "failed", to: "v1.2.0" }), asked, 2000)).toBe("");
    expect(updatingTo(about("v1.1.0", { state: "ready" }), asked, 1001 + GIVE_UP_MS)).toBe("");
  });
  it("an older failure doesn't end a newer try", () => {
    expect(updatingTo(about("v1.1.0", { state: "failed", to: "v1.1.5" }), asked, 2000)).toBe("v1.2.0");
  });
  it("nothing was asked for", () => {
    expect(updatingTo(about("v1.1.0", { state: "ready" }), null, 2000)).toBe("");
    expect(updatingTo(about("v1.1.0"), null, 2000)).toBe("");
  });
});

describe("an update that didn't work", () => {
  const latest = (version: string) => ({ version, newer: true, checked: "" });
  const failed: OneClick = { state: "failed", to: "v1.2.0", reason: "no space" };
  it("is told with its reason", () => {
    expect(failedUpdate({ ...about("v1.1.0", failed), latest: latest("1.2.0") })).toEqual({ to: "v1.2.0", reason: "no space" });
    expect(failedUpdate(about("v1.1.0", failed))).toEqual({ to: "v1.2.0", reason: "no space" });
  });
  it("says a rollback in plain words", () => {
    const reason = "the upgrade failed and was rolled back: rackward v1.1.0 (built x) is running again (log above)";
    expect(failedUpdate(about("v1.1.0", { ...failed, reason }))?.reason).toBe("it didn't start, so the version before was put back");
  });
  it("makes way for a newer release", () => {
    expect(failedUpdate({ ...about("v1.1.0", failed), latest: latest("1.2.1") })).toBeNull();
  });
  it("isn't there otherwise", () => {
    expect(failedUpdate(about("v1.1.0", { state: "ready" }))).toBeNull();
    expect(failedUpdate(about("v1.1.0"))).toBeNull();
  });
});

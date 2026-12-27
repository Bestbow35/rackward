import { describe, expect, it } from "vitest";
import { autheliaClient, kindOf, originOf, returnAddress, signInApps } from "./signInApps";
import { pageBefore, problemText } from "./signInReturn";

describe("signing in with another app", () => {
  it("knows which app is set up", () => {
    for (const a of signInApps) expect(kindOf(a.id === "other" ? "Our login" : a.label, a.issuer)).toBe(a.id);
    expect(kindOf("Our login", "https://auth.example.com/application/o/rackward/")).toBe("authentik");
  });
  it("makes the return address the server accepts", () => {
    expect(returnAddress("https://rack.example.com")).toBe("https://rack.example.com/api/oidc/callback");
    expect(returnAddress("")).toBe("");
    expect(originOf("https://rack.example.com:8443/api/oidc/callback")).toBe("https://rack.example.com:8443");
    expect(originOf("")).toBe("");
    expect(autheliaClient("https://rack.example.com/api/oidc/callback")).toContain("- 'https://rack.example.com/api/oidc/callback'");
  });
  it("says one of its own sentences, never the address's text", () => {
    for (const code of ["refused", "expired", "failed", "waiting"]) expect(problemText(`?signin=${code}`)).toMatch(/\.$/);
    for (const s of ["", "?signin=", "?signin=<b>hello</b>", "?signin=constructor", "?other=failed"]) expect(problemText(s)).toBe("");
  });
  it("goes back only to a page of Rackward", () => {
    expect(pageBefore("#/device/pve1?tab=ports")).toBe("#/device/pve1?tab=ports");
    for (const s of [null, "", "#", "https://evil.example", "//evil.example", "javascript:alert(1)", "#//x y"]) expect(pageBefore(s)).toBe("");
  });
});

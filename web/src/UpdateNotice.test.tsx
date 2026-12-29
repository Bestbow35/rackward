import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SeveralReleases } from "./UpdateNotice";

const latest = { version: "1.29.0", newer: true, checked: "2026-12-29T00:00:00Z" };
const text = (a: Parameters<typeof SeveralReleases>[0]["a"]) => renderToStaticMarkup(<SeveralReleases a={a} />).replace(/<[^>]+>/g, "");

describe("before an update, several releases behind (decision 0177)", () => {
  it("says how many, which one it installs, and names each", () => {
    const t = text({ version: "v1.27.1", latest: { ...latest, releases: [{ version: "1.29.0", url: "https://example.invalid/n" }, { version: "1.28.0" }] } });
    expect(t).toContain("Heads up: 2 releases have come out since v1.27.1.");
    expect(t).toContain("straight to the newest, v1.29.0");
    expect(t).toContain("v1.29.0 (the one you get)");
    expect(t).toContain("v1.28.0");
  });
  it("says nothing one release behind, or when the newest runs", () => {
    expect(text({ version: "v1.28.0", latest })).toBe("");
    expect(text({ version: "v1.29.0", latest: { ...latest, newer: false } })).toBe("");
  });
});

import { describe, expect, it } from "vitest";
import { arrangeSuggestions } from "./HomeArrange";

// Decision 0106: Arrange Home sends only the widgets that borrow a login; nothing typed goes with them.
describe("arrangeSuggestions", () => {
  it("keeps the borrowing ones, without keys or addresses", () => {
    const out = arrangeSuggestions([
      { tile: "service:1", slug: "sonarr", url: "", borrow: { from: "source", name: "sonarr-01" }, settings: { a: "1" }, secrets: { key: "typed" } },
      { tile: "service:2", slug: "plex", url: "http://10.0.0.9:32400" },
      { tile: "service:3", slug: "radarr", borrow: null },
      { slug: "pihole", borrow: { from: "media", name: "x" } },
    ]);
    expect(out).toEqual([{ tile: "service:1", slug: "sonarr", borrow: { from: "source", name: "sonarr-01" }, settings: { a: "1" }, insecure: undefined }]);
    expect(JSON.stringify(out)).not.toContain("typed");
  });
});

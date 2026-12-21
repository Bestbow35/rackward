import { describe, expect, it } from "vitest";
import { withArticle } from "./GettingStarted";

describe("withArticle", () => {
  it("says a or an as the gateway's name is spoken", () => {
    expect(["UniFi", "OPNsense", "OpenWrt", "pfSense", "FRITZ!Box", "MikroTik RouterOS"].map(withArticle)).toEqual([
      "a UniFi", "an OPNsense", "an OpenWrt", "a pfSense", "a FRITZ!Box", "a MikroTik RouterOS",
    ]);
  });
});

import { describe, expect, it } from "vitest";
import type { Blocked } from "./api";
import { allow, left, unblock, what, why } from "./blocked";

const x = (o: Partial<Blocked>): Blocked => ({ id: 1, scope: "ip", value: "10.0.0.71", type: "ban", until: "2027-01-01T12:00:00Z", ...o });

describe("blocked addresses", () => {
  it("says why in plain words, or the scenario's own name", () => {
    expect(why("crowdsecurity/ssh-bf")).toBe("Guessing SSH passwords");
    expect(why("crowdsecurity/http-cve-2021-41773")).toContain("CVE-2021-41773");
    expect(why("someone/my-own-rule")).toBe("my-own-rule");
    expect(why("")).toBe("Blocked by hand");
  });
  it("has the command for an address and for a range, safe to paste", () => {
    expect(unblock(x({}))).toBe("cscli decisions delete --ip 10.0.0.71");
    expect(unblock(x({ scope: "range", value: "10.0.0.0/24" }))).toBe("cscli decisions delete --range 10.0.0.0/24");
    expect(unblock(x({ value: "1;reboot" }))).toContain("'1;reboot'");
    expect(allow(x({}))).toContain("allowlists add home 10.0.0.71");
  });
  it("names countries and providers, and the time left", () => {
    expect(what(x({ scope: "country", value: "XX" }))).toBe("Country XX");
    expect(what(x({ scope: "as", value: "64500" }))).toBe("Provider AS64500");
    const now = Date.parse("2027-01-01T08:00:00Z");
    expect(left("2027-01-01T12:00:00Z", now)).toBe("4 h");
    expect(left("2027-01-20T08:00:00Z", now)).toBe("19 days");
    expect(left("2027-01-01T07:00:00Z", now)).toBe("ending now");
  });
});

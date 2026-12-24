import { describe, expect, it } from "vitest";
import type { UncheckedDTO } from "./api";
import { addedText, canCheckPort, uncheckedDetail, uncheckedGroups, whyUnchecked } from "./unchecked";

const u = (name: string, reason: UncheckedDTO["reason"], more: Partial<UncheckedDTO> = {}): UncheckedDTO => ({ device_id: name, name, host_name: "docker-01", reason, ...more });

describe("containers that aren't checked", () => {
  const list = [u("db", "no_ports"), u("app", "no_answer", { ports: [80, 81] }), u("torrent", "shares", { with: "vpn" }), u("cache", "no_ports")];
  it("groups them, what may need a look first", () => {
    expect(uncheckedGroups(list).map((g) => [g.reason, g.items.map((x) => x.name)])).toEqual([
      ["no_answer", ["app"]],
      ["shares", ["torrent"]],
      ["no_ports", ["db", "cache"]],
    ]);
  });
  it("filters by container, host and the container it shares with", () => {
    expect(uncheckedGroups(list, "VPN").flatMap((g) => g.items.map((x) => x.name))).toEqual(["torrent"]);
    expect(uncheckedGroups(list, "docker-01")).toHaveLength(3);
    expect(uncheckedGroups(list, "nope")).toEqual([]);
  });
  it("says which ports and whose network", () => {
    expect(uncheckedDetail(list[1]!)).toBe("ports 80, 81");
    expect(uncheckedDetail(list[2]!)).toBe("uses vpn");
    expect(uncheckedDetail(list[0]!)).toBe("");
  });
  it("tells ports added by hand from the ones a source names", () => {
    const both = u("app", "no_answer", { ports: [80, 8123], added: [{ port: 8123, looking: false }] });
    expect(uncheckedDetail(both)).toBe("port 80");
    expect(addedText(both.added![0]!)).toContain("8123");
    expect(addedText({ port: 1, looking: true })).toContain("looking");
  });
  it("asks for a port only where one can help", () => {
    expect(canCheckPort(u("ha", "host_network"))).toBe(true);
    expect(canCheckPort(u("torrent", "shares"))).toBe(false);
    expect(canCheckPort(u("local", "loopback"))).toBe(false);
  });
  it("still lists a reason it doesn't know", () => {
    const odd = u("x", "later" as UncheckedDTO["reason"]);
    expect(uncheckedGroups([odd])[0]?.items).toEqual([odd]);
    expect(whyUnchecked(odd)).toContain("no service");
  });
});

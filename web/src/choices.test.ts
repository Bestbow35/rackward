import { describe, expect, it } from "vitest";
import type { AlertChoices, AlertTopic } from "./api";
import { apply, before, often, quickOf, quickSet, search, topicsOf } from "./choices";
import { href, parseRoute } from "./route";

const topic = (id: string, x: Partial<AlertTopic> = {}): AlertTopic => ({ id, label: id, level: "essential", on: false, notify: [], remind_s: 0, past: 0, rules: [], ...x });
const list: AlertChoices = {
  chosen: true,
  editable: true,
  days: 30,
  targets: [],
  categories: [
    { id: "storage", label: "Disks and storage", help: "", topics: [topic("disk", { label: "A disk is failing", on: true, notify: ["phone"] }), topic("disk.early", { label: "Also early: too hot", level: "recommended", early_of: "disk" })] },
    { id: "devices", label: "Devices", help: "", topics: [topic("roam", { label: "A device moves to another Wi-Fi access point", level: "optional" })] },
    { id: "upkeep", label: "Updates", help: "", topics: [topic("rackward_release", { label: "A new version of Rackward", level: "optional", own: true, on: true })] },
  ],
};
const ids = (cs: AlertChoices["categories"]) => cs.flatMap((g) => g.topics.map((t) => t.id));

describe("quick choices", () => {
  it("change only what differs, and keep where messages go", () => {
    expect(quickSet(list, "recommended")).toEqual({ "disk.early": { on: true, notify: [], remind_s: 0 } });
    expect(quickSet(list, "none")).toEqual({ disk: { on: false, notify: ["phone"], remind_s: 0 }, rackward_release: { on: false, notify: [], remind_s: 0 } });
  });
  it("never switch on the check for new versions of Rackward: it asks GitHub", () => {
    const off = apply(list, { rackward_release: { on: false, notify: [], remind_s: 0 } });
    expect(Object.keys(quickSet(off, "all"))).toEqual(["disk.early", "roam"]);
  });
  it("say which one is in effect", () => {
    expect(quickOf(list)).toBe("essential");
    expect(quickOf(apply(list, quickSet(list, "all")))).toBe("all");
    expect(quickOf(apply(list, { roam: { on: true, notify: [], remind_s: 0 } }))).toBeUndefined();
  });
  it("can be undone", () => {
    const set = quickSet(list, "none");
    expect(topicsOf(apply(apply(list, set), before(list, set)))).toEqual(topicsOf(list).map((t) => (set[t.id] ? { ...t, new: false } : t)));
  });
});

describe("search", () => {
  it("finds a word in any spelling, with the early warning beside its problem", () => {
    expect(ids(search(list, "wifi"))).toEqual(["roam"]);
    expect(ids(search(list, "Disk fail"))).toEqual(["disk", "disk.early"]);
    expect(ids(search(list, "hot"))).toEqual(["disk", "disk.early"]);
  });
  it("falls back to what a group is about", () => {
    expect(ids(search(list, "nvme"))).toEqual(["disk", "disk.early"]);
    expect(search(list, "zzz")).toEqual([]);
    expect(search(list, " ")).toBe(list.categories);
  });
});

it("says how often something happened", () => {
  expect([0, 1, 5].map((past) => often(topic("x", { past }), 30))).toEqual(["", "Happened once in the last 30 days", "Happened 5 times in the last 30 days"]);
});

it("has an address for the list and for one switch in it", () => {
  for (const r of [{ page: "alerts", tab: "choose" }, { page: "alerts", tab: "choose", topic: "disk.early" }, { page: "alerts", id: 7 }] as const) expect(parseRoute(href(r))).toMatchObject(r);
});

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { LinkTargets, NoteChangeCategory } from "./api";
import { Markdown, parseWikiLink } from "./markdown";
import { makeResolver, openLink, pickItems } from "./noteLinks";
import { ChangesSince } from "./NotesPage";

const targets: LinkTargets = {
  notes: [
    { id: 1, title: "Power cut", kind: "runbook" },
    { id: 2, title: "power CUT", kind: "note", about: "pve-01" },
    { id: 5, title: "Rack [A]", kind: "note" },
  ],
  devices: [
    { id: "d1", name: "pve-01", kind: "server", present: true },
    { id: "d2", name: "old-switch", kind: "switch", present: false },
  ],
  services: [{ id: 7, name: "HTTP :8006", device_id: "d1", device_name: "pve-01" }],
};
const html = (text: string, t: LinkTargets | null = targets) => renderToStaticMarkup(<Markdown text={text} links={makeResolver(t)} />);

describe("wiki links", () => {
  it("reads links the way the server does", () => {
    expect(parseWikiLink("Power cut")).toMatchObject({ kind: "title", target: "Power cut", label: "" });
    expect(parseWikiLink("note:12|the runbook")).toMatchObject({ kind: "note", target: "12", label: "the runbook" });
    expect(parseWikiLink("device:d1|pve-01")).toMatchObject({ kind: "device", target: "d1", label: "pve-01" });
    expect(parseWikiLink("service:7")).toMatchObject({ kind: "service", target: "7" });
    for (const bad of ["", "  ", "device:", "device:a b", "service:x", "service:0", "note:0", "note:abc"]) expect(parseWikiLink(bad)).toBeNull();
  });

  it("links notes by title (the oldest of a title) and by ID", () => {
    const out = html("See [[power  cut]] and [[note:2|the second]].");
    expect(out).toContain('href="#/notes/1"');
    expect(out).toContain('href="#/notes/2"');
    expect(out).toContain(">power  cut<");
    expect(out).toContain(">the second<");
  });

  it("shows a missing note as one to write, and a deleted one as missing", () => {
    const out = html("[[Rack move]] and [[note:99]]");
    expect(out).toContain('href="#/notes/new?title=Rack%20move"');
    expect(out).toContain("md-missing");
    expect(out).toContain("note 99");
    expect(out).not.toContain('href="#/notes/99"');
  });

  it("links devices and services, and says a removed device is gone", () => {
    const out = html("[[device:d1|the host]] [[service:7]] [[device:d2|the old switch]] [[device:zz]]");
    expect(out).toContain('href="#/device/d1"');
    expect(out).toContain('href="#/services/7"');
    expect(out).toContain("pve-01 · HTTP :8006");
    expect(out).toContain('<span class="md-wiki md-gone" title="This device is no longer in the inventory.">the old switch</span>');
    expect(out).toContain("a device</span>");
  });

  it("leaves code, escapes and unfinished links as text", () => {
    const out = html("`[[Power cut]]` \\[[Power cut]] [[Power cut and [[unclosed\n\n```\n[[Power cut]]\n```");
    expect(out).not.toContain("md-wiki");
    expect(out).toContain("[[Power cut]]");
  });

  it("works inside emphasis, lists and tables, and not before the targets load", () => {
    expect(html("**[[Power cut]]**")).toContain("<strong><a");
    expect(html("- [[device:d1|x]]")).toContain("<li><a");
    expect(html("| a |\n|---|\n| [[Power cut]] |")).toContain("<td><a");
    const early = html("[[note:3|x]] [[Power cut]]", null);
    expect(early).toContain('href="#/notes/3"');
    expect(early).not.toContain("md-missing");
  });
});

describe("the link picker", () => {
  it("finds the open [[ at the caret", () => {
    expect(openLink("a [[po", 6)).toEqual({ start: 2, query: "po" });
    expect(openLink("a [[po]] b", 10)).toBeNull();
    expect(openLink("a [[po", 3)).toBeNull();
    expect(openLink("\\[[po", 5)).toBeNull();
    expect(openLink("[[device:x|la", 13)).toBeNull();
  });

  it("offers matches, starts first, written in the ID form with a safe label", () => {
    const items = pickItems(targets, "pow");
    expect(items.map((i) => i.link).sort()).toEqual(["note:1|Power cut", "note:2|power CUT"]);
    expect(pickItems(targets, "rack")[0]?.link).toBe("note:5|Rack (A)");
    expect(pickItems(targets, "pve").map((i) => i.link)).toContain("device:d1|pve-01");
    expect(pickItems(targets, "").length).toBeLessThanOrEqual(8);
    expect(pickItems(targets, "old")).toEqual([]); // removed devices aren't offered
    expect(pickItems(null, "x")).toEqual([]);
  });
});

describe("changed since written", () => {
  const base = { since: new Date(Date.now() - 3 * 864e5).toISOString(), device_id: "d1", device_name: "pve-01" };
  const ev = (kind: string, category: NoteChangeCategory, summary: string, device = "d1") => ({
    ts: new Date(Date.now() - 864e5).toISOString(), category, kind, summary, device_id: device, device_name: device === "d1" ? "pve-01" : "wiki-01",
  });

  it("lists what changed, counts them, and links to the Logs page for the device", () => {
    const out = renderToStaticMarkup(
      <ChangesSince
        c={{ ...base, total: 3, counts: { config: 1, version: 1, guest: 1 }, items: [ev("config_changed", "config", "config changed"), ev("version_changed", "version", "PVE 9.2 → 9.3"), ev("device_new", "guest", "guest wiki-01 appeared", "g1")] }}
      />,
    );
    expect(out).toContain("3 changes");
    expect(out).toContain("1 config change, 1 update, 1 guest added or removed");
    expect(out).toContain("PVE 9.2 → 9.3");
    expect(out).toContain("(wiki-01)"); // a guest's event names the guest
    expect(out).toContain('href="#/logs?device=d1&amp;from=');
  });

  it("says when nothing changed, and when there are more than shown", () => {
    expect(renderToStaticMarkup(<ChangesSince c={{ ...base, total: 0, counts: {}, items: [] }} />)).toContain("Nothing has changed on pve-01");
    const many = renderToStaticMarkup(<ChangesSince c={{ ...base, total: 11, counts: { link: 11 }, items: [ev("link_moved", "link", "cable moved")] }} />);
    expect(many).toContain("11 cable changes");
    expect(many).toContain("…and 10 more.");
  });
});

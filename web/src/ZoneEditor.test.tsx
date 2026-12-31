import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { MapZone, TopoNode } from "./api";
import { ZoneEditor } from "./ZoneEditor";

const draft: MapZone = { id: "z", name: "Rack 01", members: [], color: "blue", x: 0, y: 0, w: 360, h: 200, locked: false };

it("says why the zone wasn't saved, with what was filled in", () => {
  const show = (error?: string) => renderToStaticMarkup(<ZoneEditor draft={draft} zones={[]} follows={new Map()} devices={[]} error={error} onSave={() => {}} onRemove={() => {}} onClose={() => {}} />);
  expect(show()).not.toContain('role="alert"');
  expect(show("Not saved")).toMatch(/role="alert"[^>]*>Not saved</);
  expect(show("Not saved")).toContain('value="Rack 01"');
});

it("checks the devices that follow their switch while the option is on, but for those unchecked by hand", () => {
  const devices = ["cam", "pc", "ups"].map((id) => ({ id, name: id, kind: "client" }) as TopoNode);
  const show = (follow: boolean, out?: string[]) => {
    const zone = { ...draft, follow, members: ["ups"] };
    const html = renderToStaticMarkup(<ZoneEditor draft={zone} out={out} zones={[zone]} follows={new Map([["cam", "z"], ["pc", "z"]])} devices={devices} onSave={() => {}} onRemove={() => {}} onClose={() => {}} />);
    const rows = [...html.matchAll(/<label><input type="checkbox"([^>]*)>.*?<\/label>/g)].map((m) => m[1]!.includes("checked"));
    return { rows, html };
  };
  expect(show(true).rows).toEqual([true, true, true]);
  expect(show(true).html).toContain("3 devices selected");
  expect(show(true).html).toContain("Follows its switch");
  expect(show(true, ["pc"]).rows).toEqual([true, false, true]);
  expect(show(false).rows).toEqual([false, false, true]);
});

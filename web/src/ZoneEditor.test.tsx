import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { MapZone } from "./api";
import { ZoneEditor } from "./ZoneEditor";

it("says why the zone wasn't saved, with what was filled in", () => {
  const draft: MapZone = { id: "z", name: "Rack 01", members: [], color: "blue", x: 0, y: 0, w: 360, h: 200, locked: false };
  const show = (error?: string) => renderToStaticMarkup(<ZoneEditor draft={draft} zones={[]} devices={[]} error={error} onSave={() => {}} onRemove={() => {}} onClose={() => {}} />);
  expect(show()).not.toContain('role="alert"');
  expect(show("Not saved")).toMatch(/role="alert"[^>]*>Not saved</);
  expect(show("Not saved")).toContain('value="Rack 01"');
});

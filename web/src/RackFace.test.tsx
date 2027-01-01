import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { RackItem } from "./api";
import { presets } from "./hardware";
import { earWidth, RackBack, RackFace, ShelfThing } from "./RackFace";

const preset = presets.find((p) => p.id === "generic-switch-48")!;
const item: RackItem = { id: 1, rack_id: 1, kind: "switch", label: "sw-01", model: "", preset: preset.id, ports: 48, position: 1, height: 1 };
const face = { item, preset, narrow: false, widthPx: 486, heightPx: 28 };
const ears = (html: string) => html.match(/class="hw-ear/g)?.length ?? 0;

it("draws ears on what is screwed to a rack, front and rear", () => {
  expect(ears(renderToStaticMarkup(<RackFace {...face} />))).toBe(2);
  expect(ears(renderToStaticMarkup(<RackBack {...face} />))).toBe(2);
});

it("draws none in a media box or on a shelf", () => {
  expect(ears(renderToStaticMarkup(<RackFace {...face} ears={false} />))).toBe(0);
  expect(ears(renderToStaticMarkup(<ShelfThing {...face} />))).toBe(0);
});

it("keeps every port of a 48-port switch beside the ears, also at one unit in the compact view", () => {
  const html = renderToStaticMarkup(<RackFace {...face} />);
  for (let n = 1; n <= 48; n++) expect(html).toContain(`data-pk="1:p${n}"`);
  // 24 columns with their gaps fit in what the ears and the name plate leave.
  const ptw = Number(/--ptw:(\d+)px/.exec(html)![1]);
  expect(24 * (ptw + 2)).toBeLessThan((486 - 2 * earWidth({ narrow: false })) * 0.75);
});

const panel = {
  ...face, heightPx: 44,
  item: { ...item, kind: "patch", preset: "patch-24", label: "Offices", ports: 24 } satisfies RackItem,
  preset: presets.find((p) => p.id === "patch-24")!,
};
const numbers = Array.from({ length: 24 }, (_, i) => String(i + 1));

it.each(["A", "AA"])("prints panel %s on both faces without renaming or moving its cable targets", (panel_id) => {
  const props = { ...panel, item: { ...panel.item, panel_id }, plugs: new Map([["7", "cyan"], ["r7", "orange"]]) };
  const front = renderToStaticMarkup(<RackFace {...props} />);
  const back = renderToStaticMarkup(<RackBack {...props} />);
  const labels = (html: string) => [...html.matchAll(/<small>([^<]+)<\/small>/g)].map((m) => m[1]);
  const keys = (html: string) => [...html.matchAll(/data-pk="1:([^"]+)"/g)].map((m) => m[1]);
  expect(labels(front)).toEqual(numbers.map((n) => panel_id + n));
  expect(labels(back)).toEqual(labels(front).reverse());
  expect(keys(front)).toEqual(numbers);
  expect(keys(back)).toEqual(numbers.map((n) => "r" + n).reverse());
  for (const html of [front, back]) {
    expect(html).toContain(`class="hw-panel-id">${panel_id}</b>`);
    expect(html).toContain(">Offices</span>");
  }
  expect(front).toContain(`title="Port ${panel_id}7"`);
  expect(back).toContain(`title="Back of port ${panel_id}7"`);
  expect(front).toContain("--cc:cyan");
  expect(back).toContain("--cc:orange");
});

it("keeps a plain panel's original numbers and size when the ID is cleared", () => {
  const original = renderToStaticMarkup(<RackFace {...panel} />);
  const draw = (panel_id: string) => renderToStaticMarkup(<RackFace {...panel} item={{ ...panel.item, panel_id }} />);
  expect(draw("")).toBe(original);
  expect(original).toContain("<small>24</small>");
  expect(original).not.toContain("hw-panel-id");
  const width = (html: string) => /--ptw:\d+px/.exec(html)![0];
  expect(width(draw("AA"))).toBe(width(original));
});

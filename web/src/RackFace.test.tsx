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

import { expect, it } from "vitest";

import type { Layout } from "./api";
import { clearNames, clearPins, copyGroups, previewBlocks } from "./layoutPreview";

it("keeps the printed cage numbers separate from sparse controller port indices", () => {
  const layout: Layout = {
    model: "test",
    height_u: 1,
    groups: [
      { type: "console", count: 1 },
      { type: "sfp28", count: 14 },
      { type: "qsfp28", count: 4, port_indices: [15, 19, 23, 27] },
    ],
  };
  const groups = copyGroups(clearPins(clearNames(layout)));
  const blocks = previewBlocks({ ...layout, groups });
  expect(blocks[0]!.ports[0]!.index).toBeUndefined();
  expect(blocks[1]!.ports[13]!.index).toBe(14);
  expect(blocks[2]!.ports.map((p) => [p.number, p.index, p.title])).toEqual([
    [15, 15, undefined],
    [16, 19, "QSFP28 16"],
    [17, 23, "QSFP28 17"],
    [18, 27, "QSFP28 18"],
  ]);
});
